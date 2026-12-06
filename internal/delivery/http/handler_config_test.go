package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	"panel/internal/adapter/xray"
	deliveryHTTP "panel/internal/delivery/http"
	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"
)

type faultConfigStorage struct {
	service.ConfigStorage
	readErr  error
	writeErr error
}

func (f *faultConfigStorage) ReadRawConfig() ([]byte, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.ConfigStorage.ReadRawConfig()
}

func (f *faultConfigStorage) WriteConfig(ctx context.Context, rawJSON []byte) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	return f.ConfigStorage.WriteConfig(ctx, rawJSON)
}

type faultSnapshotRepo struct {
	domain.ConfigSnapshotRepository
	listErr error
	getErr  error
}

func (f *faultSnapshotRepo) List(ctx context.Context, limit int) ([]domain.ConfigSnapshot, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.ConfigSnapshotRepository.List(ctx, limit)
}

func (f *faultSnapshotRepo) GetByID(ctx context.Context, id uint) (*domain.ConfigSnapshot, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.ConfigSnapshotRepository.GetByID(ctx, id)
}

type stubConfigSupervisor struct {
	restarted  bool
	restartErr error
}

func (s *stubConfigSupervisor) Reload(ctx context.Context) error { return nil }
func (s *stubConfigSupervisor) Restart(ctx context.Context) error {
	s.restarted = true
	return s.restartErr
}
func (s *stubConfigSupervisor) GetStatus(ctx context.Context) (domain.ServiceStatus, error) {
	return domain.ServiceStatus{Active: true}, nil
}

func setupConfigHandlerTestEnv(t *testing.T) (http.Handler, string, *faultConfigStorage, *faultSnapshotRepo, *stubConfigSupervisor, domain.NodeRepository) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "handler_config_test.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() {
			_ = sqlDB.Close()
		})
	}

	nodeRepo := repository.NewNodeRepository(db)
	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	realSnapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	faultSnap := &faultSnapshotRepo{ConfigSnapshotRepository: realSnapshotRepo}
	auditRepo := repository.NewGormAuditLogRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	configPath := filepath.Join(t.TempDir(), "xray_config.json")
	realMgr := xray.NewConfigManager(configPath, "")
	initialRaw := []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom","settings":{}}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[]}}`)
	if err := realMgr.WriteConfig(context.Background(), initialRaw); err != nil {
		t.Fatalf("seed config failed: %v", err)
	}
	faultMgr := &faultConfigStorage{ConfigStorage: realMgr}
	sup := &stubConfigSupervisor{}

	configSvc := service.NewConfigService(faultMgr, sup, inboundRepo, userRepo, faultSnap, compiler).
		WithNodeRepo(nodeRepo)
	auditSvc := service.NewAuditLogService(auditRepo)

	jwtSecret := "config-handler-test-secret"
	token, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		Sub:    deliveryHTTP.NewSubHandler(nil),
		Config: deliveryHTTP.NewConfigHandler(configSvc, auditSvc),
	}, jwtSecret, nil)

	return router, token, faultMgr, faultSnap, sup, nodeRepo
}

func execConfigReq(t *testing.T, router http.Handler, method, path, bearer, rawBody string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if rawBody != "" {
		buf.WriteString(rawBody)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

func TestConfigHandler_Raw_Snapshots_Rollback_And_Errors(t *testing.T) {
	router, token, faultMgr, faultSnap, sup, nodeRepo := setupConfigHandlerTestEnv(t)

	// Seed a remote node for read-only raw config preview
	remoteNode := &domain.Node{
		Name:      "Edge-Config",
		Host:      "198.51.100.80",
		TokenHash: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
	}
	if err := nodeRepo.Create(context.Background(), remoteNode); err != nil {
		t.Fatalf("seed node failed: %v", err)
	}

	// 1. GetRaw local & remote preview
	rawLocal := execConfigReq(t, router, http.MethodGet, "/api/config/raw", token, "")
	if rawLocal.Code != http.StatusOK || !strings.Contains(rawLocal.Body.String(), "IPIfNonMatch") {
		t.Fatalf("expected 200 raw local config, got %d: %s", rawLocal.Code, rawLocal.Body.String())
	}

	rawRemote := execConfigReq(t, router, http.MethodGet, fmt.Sprintf("/api/config/raw?nodeId=%d", remoteNode.ID), token, "")
	if rawRemote.Code != http.StatusOK {
		t.Fatalf("expected 200 raw remote config, got %d: %s", rawRemote.Code, rawRemote.Body.String())
	}
	var remotePayload struct {
		Raw      string `json:"raw"`
		ReadOnly bool   `json:"readOnly"`
	}
	if err := json.Unmarshal(rawRemote.Body.Bytes(), &remotePayload); err != nil || !remotePayload.ReadOnly || remotePayload.Raw == "" {
		t.Fatalf("unexpected remote raw config payload: err=%v payload=%+v", err, remotePayload)
	}

	// 2. ValidateRaw valid vs invalid JSON
	valOK := execConfigReq(t, router, http.MethodPost, "/api/config/validate", token, `{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}]}`)
	if valOK.Code != http.StatusOK || !strings.Contains(valOK.Body.String(), `"valid":true`) {
		t.Fatalf("expected 200 valid config, got %d: %s", valOK.Code, valOK.Body.String())
	}
	valBad := execConfigReq(t, router, http.MethodPost, "/api/config/validate", token, `{broken-json`)
	if valBad.Code != http.StatusBadRequest || !strings.Contains(valBad.Body.String(), `"valid":false`) || !strings.Contains(valBad.Body.String(), `"code":"INVALID_INPUT"`) {
		t.Fatalf("expected 400 invalid config with code, got %d: %s", valBad.Code, valBad.Body.String())
	}

	// 3. SaveAndApply creates snapshot of previous config
	updatedRaw := `{"inbounds":[],"outbounds":[{"tag":"direct-v2","protocol":"freedom","settings":{}}],"routing":{"domainStrategy":"AsIs","rules":[]}}`
	saveOK := execConfigReq(t, router, http.MethodPost, "/api/config/save", token, updatedRaw)
	if saveOK.Code != http.StatusOK {
		t.Fatalf("expected 200 saving raw config, got %d: %s", saveOK.Code, saveOK.Body.String())
	}
	saveBad := execConfigReq(t, router, http.MethodPost, "/api/config/save", token, `{invalid`)
	if saveBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 saving malformed raw config, got %d", saveBad.Code)
	}

	// 4. ListSnapshots & RollbackSnapshot (including 400 invalid id, 404 missing snapshot, 200 rollback)
	snapsRes := execConfigReq(t, router, http.MethodGet, "/api/config/snapshots", token, "")
	if snapsRes.Code != http.StatusOK {
		t.Fatalf("expected 200 listing snapshots, got %d", snapsRes.Code)
	}
	var snaps []domain.ConfigSnapshot
	if err := json.Unmarshal(snapsRes.Body.Bytes(), &snaps); err != nil || len(snaps) == 0 {
		t.Fatalf("expected >= 1 snapshot after SaveAndApply, got err=%v len=%d", err, len(snaps))
	}

	for _, badSnapID := range []string{"not-an-id", "0", "-1", "12abc"} {
		rbBadID := execConfigReq(t, router, http.MethodPost, "/api/config/snapshots/"+badSnapID+"/rollback", token, "")
		if rbBadID.Code != http.StatusBadRequest || !strings.Contains(rbBadID.Body.String(), `"code":"INVALID_INPUT"`) {
			t.Fatalf("expected 400 INVALID_INPUT on invalid snapshot id %q, got %d: %s", badSnapID, rbBadID.Code, rbBadID.Body.String())
		}
	}
	rbMissing := execConfigReq(t, router, http.MethodPost, "/api/config/snapshots/99999/rollback", token, "")
	if rbMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on missing snapshot, got %d: %s", rbMissing.Code, rbMissing.Body.String())
	}

	rbOK := execConfigReq(t, router, http.MethodPost, fmt.Sprintf("/api/config/snapshots/%d/rollback", snaps[0].ID), token, "")
	if rbOK.Code != http.StatusOK {
		t.Fatalf("expected 200 rolling back snapshot, got %d: %s", rbOK.Code, rbOK.Body.String())
	}
	rawAfterRollback := execConfigReq(t, router, http.MethodGet, "/api/config/raw", token, "")
	if !strings.Contains(rawAfterRollback.Body.String(), "IPIfNonMatch") {
		t.Fatalf("expected config to roll back to IPIfNonMatch, got %s", rawAfterRollback.Body.String())
	}

	// 5. RestartService
	restartOK := execConfigReq(t, router, http.MethodPost, "/api/service/restart", token, "")
	if restartOK.Code != http.StatusOK || !sup.restarted {
		t.Fatalf("expected 200 restart service, got %d (restarted=%v)", restartOK.Code, sup.restarted)
	}

	// 6. 500 error redaction
	secretErr := errors.New("secret_config_internal_failure_999")

	faultMgr.readErr = secretErr
	raw500 := execConfigReq(t, router, http.MethodGet, "/api/config/raw", token, "")
	if raw500.Code != http.StatusInternalServerError || strings.Contains(raw500.Body.String(), secretErr.Error()) {
		t.Fatalf("GetRaw 500 leaked internal error or wrong status: %d %s", raw500.Code, raw500.Body.String())
	}
	faultMgr.readErr = nil

	faultSnap.listErr = secretErr
	snaps500 := execConfigReq(t, router, http.MethodGet, "/api/config/snapshots", token, "")
	if snaps500.Code != http.StatusInternalServerError || strings.Contains(snaps500.Body.String(), secretErr.Error()) {
		t.Fatalf("ListSnapshots 500 leaked internal error or wrong status: %d %s", snaps500.Code, snaps500.Body.String())
	}
	faultSnap.listErr = nil

	faultSnap.getErr = secretErr
	rb500 := execConfigReq(t, router, http.MethodPost, fmt.Sprintf("/api/config/snapshots/%d/rollback", snaps[0].ID), token, "")
	if rb500.Code != http.StatusInternalServerError || strings.Contains(rb500.Body.String(), secretErr.Error()) {
		t.Fatalf("RollbackSnapshot 500 leaked internal error or wrong status: %d %s", rb500.Code, rb500.Body.String())
	}
	faultSnap.getErr = nil

	sup.restartErr = secretErr
	restart500 := execConfigReq(t, router, http.MethodPost, "/api/service/restart", token, "")
	if restart500.Code != http.StatusInternalServerError || strings.Contains(restart500.Body.String(), secretErr.Error()) {
		t.Fatalf("RestartService 500 leaked internal error or wrong status: %d %s", restart500.Code, restart500.Body.String())
	}
	sup.restartErr = nil

	faultMgr.writeErr = secretErr
	save500 := execConfigReq(t, router, http.MethodPost, "/api/config/save", token, updatedRaw)
	if save500.Code != http.StatusInternalServerError || strings.Contains(save500.Body.String(), secretErr.Error()) || !strings.Contains(save500.Body.String(), `"code":"INTERNAL_ERROR"`) {
		t.Fatalf("SaveAndApply 500 leaked internal error or wrong status: %d %s", save500.Code, save500.Body.String())
	}
	faultMgr.writeErr = nil
}
