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

type faultOutboundConfigStorage struct {
	service.ConfigStorage
	readErr error
}

func (f *faultOutboundConfigStorage) ReadRawConfig() ([]byte, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.ConfigStorage.ReadRawConfig()
}

type faultOutboundNodeRepo struct {
	domain.NodeRepository
	getErr error
}

func (f *faultOutboundNodeRepo) GetByID(ctx context.Context, id uint) (*domain.Node, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.NodeRepository.GetByID(ctx, id)
}

func setupOutboundHandlerTestEnv(t *testing.T) (http.Handler, string, *faultOutboundConfigStorage, *faultOutboundNodeRepo) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "handler_outbound_test.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() {
			_ = sqlDB.Close()
		})
	}

	realNodeRepo := repository.NewNodeRepository(db)
	faultNode := &faultOutboundNodeRepo{NodeRepository: realNodeRepo}
	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	auditRepo := repository.NewGormAuditLogRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	configPath := filepath.Join(t.TempDir(), "xray_config.json")
	realMgr := xray.NewConfigManager(configPath, "")
	if err := realMgr.WriteConfig(context.Background(), []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom","settings":{}}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[]}}`)); err != nil {
		t.Fatalf("seed config failed: %v", err)
	}
	faultMgr := &faultOutboundConfigStorage{ConfigStorage: realMgr}

	configSvc := service.NewConfigService(faultMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeRepo(faultNode)
	auditSvc := service.NewAuditLogService(auditRepo)

	jwtSecret := "outbound-handler-test-secret"
	token, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		Sub:      deliveryHTTP.NewSubHandler(nil),
		Outbound: deliveryHTTP.NewOutboundHandler(configSvc, auditSvc),
	}, jwtSecret, nil)

	return router, token, faultMgr, faultNode
}

func execOutboundReq(t *testing.T, router http.Handler, method, path, bearer string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if raw, ok := body.(string); ok {
			buf.WriteString(raw)
		} else if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body failed: %v", err)
		}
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

func TestOutboundHandler_CRUD_NodeIsolation_And_Errors(t *testing.T) {
	router, token, faultMgr, faultNode := setupOutboundHandlerTestEnv(t)

	// Seed a remote node
	remoteNode := &domain.Node{
		Name:      "Edge-Outbound",
		Host:      "198.51.100.50",
		TokenHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
	}
	if err := faultNode.Create(context.Background(), remoteNode); err != nil {
		t.Fatalf("seed node failed: %v", err)
	}

	// 1. Local outbounds (nodeId=0)
	listLocal := execOutboundReq(t, router, http.MethodGet, "/api/outbounds", token, nil)
	if listLocal.Code != http.StatusOK {
		t.Fatalf("expected 200 on list local outbounds, got %d: %s", listLocal.Code, listLocal.Body.String())
	}

	saveLocal := execOutboundReq(t, router, http.MethodPost, "/api/outbounds", token, domain.Outbound{
		Tag:          "block-out",
		Protocol:     "blackhole",
		SettingsJSON: `{}`,
	})
	if saveLocal.Code != http.StatusOK {
		t.Fatalf("expected 200 saving local outbound, got %d: %s", saveLocal.Code, saveLocal.Body.String())
	}

	// 2. Remote node outbound isolation (?nodeId=<id>)
	saveRemote := execOutboundReq(t, router, http.MethodPost, fmt.Sprintf("/api/outbounds?nodeId=%d", remoteNode.ID), token, domain.Outbound{
		Tag:          "edge-socks",
		Protocol:     "socks",
		SettingsJSON: `{"servers":[{"address":"198.51.100.99","port":1080}]}`,
	})
	if saveRemote.Code != http.StatusOK {
		t.Fatalf("expected 200 saving remote outbound, got %d: %s", saveRemote.Code, saveRemote.Body.String())
	}

	// Verify local list does NOT contain edge-socks, and remote list does NOT contain block-out
	localCheck := execOutboundReq(t, router, http.MethodGet, "/api/outbounds?nodeId=0", token, nil)
	if strings.Contains(localCheck.Body.String(), "edge-socks") || !strings.Contains(localCheck.Body.String(), "block-out") {
		t.Fatalf("local outbounds isolation broken: %s", localCheck.Body.String())
	}
	remoteCheck := execOutboundReq(t, router, http.MethodGet, fmt.Sprintf("/api/outbounds?nodeId=%d", remoteNode.ID), token, nil)
	if !strings.Contains(remoteCheck.Body.String(), "edge-socks") || strings.Contains(remoteCheck.Body.String(), "block-out") {
		t.Fatalf("remote outbounds isolation broken: %s", remoteCheck.Body.String())
	}

	// Verify flat outbound round-trip on remote node persists flat without vnext/servers
	saveRemoteFlat := execOutboundReq(t, router, http.MethodPost, fmt.Sprintf("/api/outbounds?nodeId=%d", remoteNode.ID), token, domain.Outbound{
		Tag:          "edge-vless-flat",
		Protocol:     "vless",
		SettingsJSON: `{"address":"198.51.100.88","port":443,"id":"11111111-1111-1111-1111-111111111111","encryption":"none"}`,
	})
	if saveRemoteFlat.Code != http.StatusOK {
		t.Fatalf("expected 200 saving flat remote outbound, got %d: %s", saveRemoteFlat.Code, saveRemoteFlat.Body.String())
	}
	remoteFlatCheck := execOutboundReq(t, router, http.MethodGet, fmt.Sprintf("/api/outbounds?nodeId=%d", remoteNode.ID), token, nil)
	if !strings.Contains(remoteFlatCheck.Body.String(), "edge-vless-flat") || strings.Contains(strings.ToLower(remoteFlatCheck.Body.String()), `"vnext"`) {
		t.Fatalf("expected flat remote outbound without vnext, got: %s", remoteFlatCheck.Body.String())
	}
	delRemoteFlat := execOutboundReq(t, router, http.MethodDelete, fmt.Sprintf("/api/outbounds/edge-vless-flat?nodeId=%d", remoteNode.ID), token, nil)
	if delRemoteFlat.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting flat remote outbound, got %d: %s", delRemoteFlat.Code, delRemoteFlat.Body.String())
	}

	// Delete remote outbound
	delRemote := execOutboundReq(t, router, http.MethodDelete, fmt.Sprintf("/api/outbounds/edge-socks?nodeId=%d", remoteNode.ID), token, nil)
	if delRemote.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting remote outbound, got %d: %s", delRemote.Code, delRemote.Body.String())
	}

	// 3. Invalid params -> 400; missing nodeId -> 404
	if res := execOutboundReq(t, router, http.MethodGet, "/api/outbounds?nodeId=bad", token, nil); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid nodeId, got %d", res.Code)
	}
	if res := execOutboundReq(t, router, http.MethodPost, "/api/outbounds", token, `{invalid`); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid JSON, got %d", res.Code)
	}
	if res := execOutboundReq(t, router, http.MethodPost, "/api/outbounds", token, map[string]interface{}{"protocol": "freedom"}); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing tag, got %d", res.Code)
	}
	if res := execOutboundReq(t, router, http.MethodGet, "/api/outbounds?nodeId=99999", token, nil); res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown nodeId, got %d", res.Code)
	}

	// 4. 500 error redaction
	secretErr := errors.New("secret_outbound_storage_failure_xyz")
	faultMgr.readErr = secretErr
	list500 := execOutboundReq(t, router, http.MethodGet, "/api/outbounds", token, nil)
	if list500.Code != http.StatusInternalServerError || strings.Contains(list500.Body.String(), secretErr.Error()) {
		t.Fatalf("List 500 leaked internal error or wrong status: %d %s", list500.Code, list500.Body.String())
	}
	faultMgr.readErr = nil

	faultNode.getErr = secretErr
	remote500 := execOutboundReq(t, router, http.MethodPost, fmt.Sprintf("/api/outbounds?nodeId=%d", remoteNode.ID), token, domain.Outbound{
		Tag:      "any",
		Protocol: "freedom",
	})
	if remote500.Code != http.StatusInternalServerError || strings.Contains(remote500.Body.String(), secretErr.Error()) {
		t.Fatalf("Remote Save 500 leaked internal error or wrong status: %d %s", remote500.Code, remote500.Body.String())
	}
}
