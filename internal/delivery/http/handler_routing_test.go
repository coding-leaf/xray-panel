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

type faultRoutingConfigStorage struct {
	service.ConfigStorage
	readErr error
}

func (f *faultRoutingConfigStorage) ReadRawConfig() ([]byte, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.ConfigStorage.ReadRawConfig()
}

type faultRoutingNodeRepo struct {
	domain.NodeRepository
	getErr error
}

func (f *faultRoutingNodeRepo) GetByID(ctx context.Context, id uint) (*domain.Node, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.NodeRepository.GetByID(ctx, id)
}

func setupRoutingHandlerTestEnv(t *testing.T) (http.Handler, string, *faultRoutingConfigStorage, *faultRoutingNodeRepo) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "handler_routing_test.db")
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
	faultNode := &faultRoutingNodeRepo{NodeRepository: realNodeRepo}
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
	faultMgr := &faultRoutingConfigStorage{ConfigStorage: realMgr}

	configSvc := service.NewConfigService(faultMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeRepo(faultNode)
	auditSvc := service.NewAuditLogService(auditRepo)

	jwtSecret := "routing-handler-test-secret"
	token, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		Sub:     deliveryHTTP.NewSubHandler(nil),
		Routing: deliveryHTTP.NewRoutingHandler(configSvc, auditSvc),
	}, jwtSecret, nil)

	return router, token, faultMgr, faultNode
}

func execRoutingReq(t *testing.T, router http.Handler, method, path, bearer string, body interface{}) *httptest.ResponseRecorder {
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

func TestRoutingHandler_ReadWrite_NodeIsolation_And_Errors(t *testing.T) {
	router, token, faultMgr, faultNode := setupRoutingHandlerTestEnv(t)

	remoteNode := &domain.Node{
		Name:      "Edge-Routing",
		Host:      "198.51.100.60",
		TokenHash: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
	}
	if err := faultNode.Create(context.Background(), remoteNode); err != nil {
		t.Fatalf("seed node failed: %v", err)
	}

	// 1. Save and read local routing (nodeId=0)
	localSave := execRoutingReq(t, router, http.MethodPost, "/api/routing", token, domain.RoutingConfig{
		DomainStrategy: "AsIs",
		Rules: []domain.RoutingRule{
			{
				Type:        "field",
				Domain:      []string{"geosite:category-ads-all"},
				OutboundTag: "block",
			},
		},
	})
	if localSave.Code != http.StatusOK {
		t.Fatalf("expected 200 saving local routing, got %d: %s", localSave.Code, localSave.Body.String())
	}

	// 2. Save and read remote node routing (?nodeId=<id>)
	remoteSave := execRoutingReq(t, router, http.MethodPost, fmt.Sprintf("/api/routing?nodeId=%d", remoteNode.ID), token, domain.RoutingConfig{
		DomainStrategy: "IPOnDemand",
		Rules: []domain.RoutingRule{
			{
				Type:        "field",
				IP:          []string{"geoip:private"},
				OutboundTag: "direct",
			},
		},
	})
	if remoteSave.Code != http.StatusOK {
		t.Fatalf("expected 200 saving remote routing, got %d: %s", remoteSave.Code, remoteSave.Body.String())
	}

	localGet := execRoutingReq(t, router, http.MethodGet, "/api/routing?nodeId=0", token, nil)
	if localGet.Code != http.StatusOK || !strings.Contains(localGet.Body.String(), "AsIs") || strings.Contains(localGet.Body.String(), "IPOnDemand") {
		t.Fatalf("local routing isolation failed: code=%d body=%s", localGet.Code, localGet.Body.String())
	}

	remoteGet := execRoutingReq(t, router, http.MethodGet, fmt.Sprintf("/api/routing?nodeId=%d", remoteNode.ID), token, nil)
	if remoteGet.Code != http.StatusOK || !strings.Contains(remoteGet.Body.String(), "IPOnDemand") || strings.Contains(remoteGet.Body.String(), "AsIs") {
		t.Fatalf("remote routing isolation failed: code=%d body=%s", remoteGet.Code, remoteGet.Body.String())
	}

	// 3. Invalid JSON / nodeId -> 400; unknown nodeId -> 404
	if res := execRoutingReq(t, router, http.MethodPost, "/api/routing", token, `{bad-json`); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on malformed JSON, got %d", res.Code)
	}
	if res := execRoutingReq(t, router, http.MethodGet, "/api/routing?nodeId=xyz", token, nil); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid nodeId, got %d", res.Code)
	}
	if res := execRoutingReq(t, router, http.MethodGet, "/api/routing?nodeId=99999", token, nil); res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on missing nodeId, got %d", res.Code)
	}

	// 4. 500 error redaction
	secretErr := errors.New("secret_routing_disk_error_777")
	faultMgr.readErr = secretErr
	get500 := execRoutingReq(t, router, http.MethodGet, "/api/routing", token, nil)
	if get500.Code != http.StatusInternalServerError || strings.Contains(get500.Body.String(), secretErr.Error()) {
		t.Fatalf("Get 500 leaked internal error or wrong status: %d %s", get500.Code, get500.Body.String())
	}
	faultMgr.readErr = nil

	faultNode.getErr = secretErr
	remote500 := execRoutingReq(t, router, http.MethodPost, fmt.Sprintf("/api/routing?nodeId=%d", remoteNode.ID), token, domain.RoutingConfig{
		DomainStrategy: "IPIfNonMatch",
	})
	if remote500.Code != http.StatusInternalServerError || strings.Contains(remote500.Body.String(), secretErr.Error()) {
		t.Fatalf("Remote Save 500 leaked internal error or wrong status: %d %s", remote500.Code, remote500.Body.String())
	}
}
