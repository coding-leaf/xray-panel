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

type faultDNSConfigStorage struct {
	service.ConfigStorage
	readErr error
}

func (f *faultDNSConfigStorage) ReadRawConfig() ([]byte, error) {
	if f.readErr != nil {
		return nil, f.readErr
	}
	return f.ConfigStorage.ReadRawConfig()
}

type faultDNSNodeRepo struct {
	domain.NodeRepository
	getErr error
}

func (f *faultDNSNodeRepo) GetByID(ctx context.Context, id uint) (*domain.Node, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.NodeRepository.GetByID(ctx, id)
}

func setupDNSHandlerTestEnv(t *testing.T) (http.Handler, string, *faultDNSConfigStorage, *faultDNSNodeRepo) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "handler_dns_test.db")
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
	faultNode := &faultDNSNodeRepo{NodeRepository: realNodeRepo}
	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	configPath := filepath.Join(t.TempDir(), "xray_config.json")
	realMgr := xray.NewConfigManager(configPath, "")
	if err := realMgr.WriteConfig(context.Background(), []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom","settings":{}}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[]},"dns":{"servers":["1.1.1.1"],"queryStrategy":"UseIP"}}`)); err != nil {
		t.Fatalf("seed config failed: %v", err)
	}
	faultMgr := &faultDNSConfigStorage{ConfigStorage: realMgr}

	configSvc := service.NewConfigService(faultMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeRepo(faultNode)

	jwtSecret := "dns-handler-test-secret"
	token, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		Sub: deliveryHTTP.NewSubHandler(nil),
		DNS: deliveryHTTP.NewDNSHandler(configSvc),
	}, jwtSecret, nil)

	return router, token, faultMgr, faultNode
}

func execDNSReq(t *testing.T, router http.Handler, method, path, bearer string, body interface{}) *httptest.ResponseRecorder {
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

func TestDNSHandler_ReadWrite_NodeIsolation_And_Errors(t *testing.T) {
	router, token, faultMgr, faultNode := setupDNSHandlerTestEnv(t)

	remoteNode := &domain.Node{
		Name:      "Edge-DNS",
		Host:      "198.51.100.70",
		TokenHash: "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd",
	}
	if err := faultNode.Create(context.Background(), remoteNode); err != nil {
		t.Fatalf("seed node failed: %v", err)
	}

	// 1. Save local DNS (nodeId=0)
	localSave := execDNSReq(t, router, http.MethodPost, "/api/dns", token, domain.DNSConfig{
		QueryStrategy: "UseIPv4",
		Servers:       []interface{}{"8.8.4.4"},
	})
	if localSave.Code != http.StatusOK {
		t.Fatalf("expected 200 saving local dns, got %d: %s", localSave.Code, localSave.Body.String())
	}

	// 2. Save remote node DNS (?nodeId=<id>)
	remoteSave := execDNSReq(t, router, http.MethodPost, fmt.Sprintf("/api/dns?nodeId=%d", remoteNode.ID), token, domain.DNSConfig{
		QueryStrategy: "UseIPv6",
		Servers:       []interface{}{"9.9.9.9"},
	})
	if remoteSave.Code != http.StatusOK {
		t.Fatalf("expected 200 saving remote dns, got %d: %s", remoteSave.Code, remoteSave.Body.String())
	}

	localGet := execDNSReq(t, router, http.MethodGet, "/api/dns?nodeId=0", token, nil)
	if localGet.Code != http.StatusOK || !strings.Contains(localGet.Body.String(), "8.8.4.4") || strings.Contains(localGet.Body.String(), "9.9.9.9") {
		t.Fatalf("local dns isolation failed: code=%d body=%s", localGet.Code, localGet.Body.String())
	}

	remoteGet := execDNSReq(t, router, http.MethodGet, fmt.Sprintf("/api/dns?nodeId=%d", remoteNode.ID), token, nil)
	if remoteGet.Code != http.StatusOK || !strings.Contains(remoteGet.Body.String(), "9.9.9.9") || strings.Contains(remoteGet.Body.String(), "8.8.4.4") {
		t.Fatalf("remote dns isolation failed: code=%d body=%s", remoteGet.Code, remoteGet.Body.String())
	}

	// 3. Invalid JSON / nodeId -> 400; missing nodeId -> 404
	if res := execDNSReq(t, router, http.MethodPost, "/api/dns", token, `{invalid-json`); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid JSON, got %d", res.Code)
	}
	if res := execDNSReq(t, router, http.MethodGet, "/api/dns?nodeId=bad", token, nil); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid nodeId, got %d", res.Code)
	}
	if res := execDNSReq(t, router, http.MethodGet, "/api/dns?nodeId=99999", token, nil); res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown nodeId, got %d", res.Code)
	}

	// 4. 500 error redaction
	secretErr := errors.New("secret_dns_file_error_888")
	faultMgr.readErr = secretErr
	get500 := execDNSReq(t, router, http.MethodGet, "/api/dns", token, nil)
	if get500.Code != http.StatusInternalServerError || strings.Contains(get500.Body.String(), secretErr.Error()) {
		t.Fatalf("Get 500 leaked internal error or wrong status: %d %s", get500.Code, get500.Body.String())
	}
	faultMgr.readErr = nil

	faultNode.getErr = secretErr
	remote500 := execDNSReq(t, router, http.MethodPost, fmt.Sprintf("/api/dns?nodeId=%d", remoteNode.ID), token, domain.DNSConfig{
		QueryStrategy: "UseIP",
		Servers:       []interface{}{"1.1.1.1"},
	})
	if remote500.Code != http.StatusInternalServerError || strings.Contains(remote500.Body.String(), secretErr.Error()) {
		t.Fatalf("Remote Save 500 leaked internal error or wrong status: %d %s", remote500.Code, remote500.Body.String())
	}
}
