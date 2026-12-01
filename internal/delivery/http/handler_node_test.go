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

type faultNodeRepo struct {
	domain.NodeRepository
	listErr   error
	getErr    error
	createErr error
	updateErr error
	deleteErr error
}

func (f *faultNodeRepo) ListAll(ctx context.Context) ([]domain.Node, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.NodeRepository.ListAll(ctx)
}

func (f *faultNodeRepo) GetByID(ctx context.Context, id uint) (*domain.Node, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return f.NodeRepository.GetByID(ctx, id)
}

func (f *faultNodeRepo) Create(ctx context.Context, node *domain.Node) error {
	if f.createErr != nil {
		return f.createErr
	}
	return f.NodeRepository.Create(ctx, node)
}

func (f *faultNodeRepo) Update(ctx context.Context, node *domain.Node) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	return f.NodeRepository.Update(ctx, node)
}

func (f *faultNodeRepo) Delete(ctx context.Context, id uint) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	return f.NodeRepository.Delete(ctx, id)
}

func setupNodeHandlerTestEnv(t *testing.T) (http.Handler, string, *faultNodeRepo, domain.InboundRepository) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "handler_node_test.db")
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
	faultRepo := &faultNodeRepo{NodeRepository: realNodeRepo}
	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	auditRepo := repository.NewGormAuditLogRepository(db)
	compiler := xray.NewXrayCompiler(8080)

	nodeSvc := service.NewNodeService(faultRepo, inboundRepo, userRepo, compiler)
	auditSvc := service.NewAuditLogService(auditRepo)

	jwtSecret := "node-handler-test-secret"
	token, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		Sub:  deliveryHTTP.NewSubHandler(nil),
		Node: deliveryHTTP.NewNodeHandler(nodeSvc, auditSvc),
	}, jwtSecret, nil)

	return router, token, faultRepo, inboundRepo
}

func execNodeJSONReq(t *testing.T, router http.Handler, method, path, bearer string, body interface{}) *httptest.ResponseRecorder {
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

func TestNodeHandler_CRUD_And_CascadeDelete(t *testing.T) {
	router, token, _, inboundRepo := setupNodeHandlerTestEnv(t)

	// 1. Invalid create payloads return 400
	badCreate := execNodeJSONReq(t, router, http.MethodPost, "/api/admin/nodes", token, map[string]interface{}{
		"name": "MissingHost",
	})
	if badCreate.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing host, got %d: %s", badCreate.Code, badCreate.Body.String())
	}

	// 2. Create node returns 201 with plaintext token and no-store cache header
	createRes := execNodeJSONReq(t, router, http.MethodPost, "/api/admin/nodes", token, map[string]interface{}{
		"name":   "SG Edge",
		"host":   "198.51.100.10",
		"region": "SG",
	})
	if createRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", createRes.Code, createRes.Body.String())
	}
	if cc := createRes.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected no-store Cache-Control on create, got %q", cc)
	}
	var created domain.CreateNodeResponse
	if err := json.Unmarshal(createRes.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal CreateNodeResponse failed: %v", err)
	}
	if created.ID == 0 || len(created.Token) != 64 {
		t.Fatalf("unexpected created node response: %+v", created)
	}

	// 3. List & Get node
	listRes := execNodeJSONReq(t, router, http.MethodGet, "/api/admin/nodes", token, nil)
	if listRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on list, got %d", listRes.Code)
	}
	var listed []domain.Node
	if err := json.Unmarshal(listRes.Body.Bytes(), &listed); err != nil || len(listed) != 1 {
		t.Fatalf("expected 1 node in list, got err=%v len=%d", err, len(listed))
	}

	getRes := execNodeJSONReq(t, router, http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d", created.ID), token, nil)
	if getRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on get, got %d", getRes.Code)
	}
	getMissing := execNodeJSONReq(t, router, http.MethodGet, "/api/admin/nodes/9999", token, nil)
	if getMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing node, got %d", getMissing.Code)
	}
	getInvalidID := execNodeJSONReq(t, router, http.MethodGet, "/api/admin/nodes/0", token, nil)
	if getInvalidID.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for id=0, got %d", getInvalidID.Code)
	}

	// 4. Update node (valid, invalid input, missing)
	newRegion := "SG-2"
	updRes := execNodeJSONReq(t, router, http.MethodPut, fmt.Sprintf("/api/admin/nodes/%d", created.ID), token, map[string]interface{}{
		"region": newRegion,
	})
	if updRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on update, got %d: %s", updRes.Code, updRes.Body.String())
	}
	updBadState := execNodeJSONReq(t, router, http.MethodPut, fmt.Sprintf("/api/admin/nodes/%d", created.ID), token, map[string]interface{}{
		"desiredState": "invalid_state",
	})
	if updBadState.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid desiredState, got %d", updBadState.Code)
	}
	updMissing := execNodeJSONReq(t, router, http.MethodPut, "/api/admin/nodes/9999", token, map[string]interface{}{
		"region": "US",
	})
	if updMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on update missing node, got %d", updMissing.Code)
	}

	// 5. Bind an inbound to node, test 409 ErrNodeHasInbounds and ?action=cascade
	if err := inboundRepo.Create(context.Background(), &domain.Inbound{
		NodeID:   created.ID,
		Tag:      "sg-vless",
		Port:     443,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("seed inbound failed: %v", err)
	}

	delConflict := execNodeJSONReq(t, router, http.MethodDelete, fmt.Sprintf("/api/admin/nodes/%d", created.ID), token, nil)
	if delConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when deleting node with bound inbounds, got %d: %s", delConflict.Code, delConflict.Body.String())
	}

	delBadAction := execNodeJSONReq(t, router, http.MethodDelete, fmt.Sprintf("/api/admin/nodes/%d?action=force", created.ID), token, nil)
	if delBadAction.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on unsupported delete action, got %d", delBadAction.Code)
	}

	delCascade := execNodeJSONReq(t, router, http.MethodDelete, fmt.Sprintf("/api/admin/nodes/%d?action=cascade", created.ID), token, nil)
	if delCascade.Code != http.StatusOK {
		t.Fatalf("expected 200 on cascade delete, got %d: %s", delCascade.Code, delCascade.Body.String())
	}
	var delBody struct {
		Message            string   `json:"message"`
		DeletedInboundTags []string `json:"deletedInboundTags"`
	}
	if err := json.Unmarshal(delCascade.Body.Bytes(), &delBody); err != nil {
		t.Fatalf("unmarshal delete response failed: %v", err)
	}
	if len(delBody.DeletedInboundTags) != 1 || delBody.DeletedInboundTags[0] != "sg-vless" {
		t.Fatalf("expected deletedInboundTags=[sg-vless], got %+v", delBody.DeletedInboundTags)
	}

	// Delete missing node returns 404
	delMissing := execNodeJSONReq(t, router, http.MethodDelete, fmt.Sprintf("/api/admin/nodes/%d", created.ID), token, nil)
	if delMissing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting already deleted node, got %d", delMissing.Code)
	}
}

func TestNodeHandler_InstallScript_HostBoundaries(t *testing.T) {
	router, token, _, _ := setupNodeHandlerTestEnv(t)

	createRes := execNodeJSONReq(t, router, http.MethodPost, "/api/admin/nodes", token, map[string]interface{}{
		"name": "Edge-Host-Test",
		"host": "198.51.100.20",
	})
	if createRes.Code != http.StatusCreated {
		t.Fatalf("seed node failed: %d", createRes.Code)
	}
	var created domain.CreateNodeResponse
	_ = json.Unmarshal(createRes.Body.Bytes(), &created)

	t.Run("untrusted remote IP ignores spoofed X-Forwarded-Host and uses Host header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d/install-script", created.ID), nil)
		req.Host = "panel.example.com:8443"
		req.RemoteAddr = "198.51.100.55:4444"
		req.Header.Set("X-Forwarded-Host", "evil.example.com")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
		var resp struct {
			Script string `json:"script"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if !strings.Contains(resp.Script, "http://panel.example.com:8443") || strings.Contains(resp.Script, "evil.example.com") {
			t.Fatalf("unexpected masterUrl resolution in script: %s", resp.Script)
		}
	})

	t.Run("trusted loopback proxy honors X-Forwarded-Host and X-Forwarded-Proto", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d/install-script?format=raw", created.ID), nil)
		req.Host = "127.0.0.1:9000"
		req.RemoteAddr = "127.0.0.1:50001"
		req.Header.Set("X-Forwarded-Host", "proxy.example.com")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if !strings.Contains(w.Body.String(), "https://proxy.example.com") {
			t.Fatalf("expected forwarded origin in raw script, got %s", w.Body.String())
		}
	})

	t.Run("rejects unsafe Host fallback to placeholder and rejects injected masterUrl query", func(t *testing.T) {
		// Unsafe Host header causes ResolveRequestOrigin to return "", falling back to placeholder
		reqBadHost := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d/install-script", created.ID), nil)
		reqBadHost.Host = "evil.example.com/../../etc"
		reqBadHost.RemoteAddr = "198.51.100.55:4444"
		reqBadHost.Header.Set("Authorization", "Bearer "+token)
		wBadHost := httptest.NewRecorder()
		router.ServeHTTP(wBadHost, reqBadHost)
		if wBadHost.Code != http.StatusOK || !strings.Contains(wBadHost.Body.String(), "https://YOUR_PANEL_DOMAIN") {
			t.Fatalf("expected fallback placeholder on invalid Host, got %d %s", wBadHost.Code, wBadHost.Body.String())
		}

		// Injection characters in masterUrl query return 400
		reqInject := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d/install-script?masterUrl=https://panel.example.com%%3Bid", created.ID), nil)
		reqInject.Header.Set("Authorization", "Bearer "+token)
		wInject := httptest.NewRecorder()
		router.ServeHTTP(wInject, reqInject)
		if wInject.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for shell-injected masterUrl, got %d: %s", wInject.Code, wInject.Body.String())
		}
	})
}

func TestNodeHandler_InternalErrorsRedacted(t *testing.T) {
	router, token, faultRepo, _ := setupNodeHandlerTestEnv(t)

	// Seed one node before enabling fault injection
	createRes := execNodeJSONReq(t, router, http.MethodPost, "/api/admin/nodes", token, map[string]interface{}{
		"name": "FaultNode",
		"host": "198.51.100.30",
	})
	if createRes.Code != http.StatusCreated {
		t.Fatalf("seed node failed: %d", createRes.Code)
	}
	var created domain.CreateNodeResponse
	_ = json.Unmarshal(createRes.Body.Bytes(), &created)

	secretErr := errors.New("sqlite_internal_secret_dsn_leak_999")

	faultRepo.listErr = secretErr
	listW := execNodeJSONReq(t, router, http.MethodGet, "/api/admin/nodes", token, nil)
	if listW.Code != http.StatusInternalServerError || strings.Contains(listW.Body.String(), secretErr.Error()) {
		t.Fatalf("List 500 leaked internal error or wrong status: code=%d body=%s", listW.Code, listW.Body.String())
	}
	faultRepo.listErr = nil

	faultRepo.createErr = secretErr
	createW := execNodeJSONReq(t, router, http.MethodPost, "/api/admin/nodes", token, map[string]interface{}{
		"name": "N2",
		"host": "198.51.100.31",
	})
	if createW.Code != http.StatusInternalServerError || strings.Contains(createW.Body.String(), secretErr.Error()) {
		t.Fatalf("Create 500 leaked internal error or wrong status: code=%d body=%s", createW.Code, createW.Body.String())
	}
	faultRepo.createErr = nil

	faultRepo.getErr = secretErr
	getW := execNodeJSONReq(t, router, http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d", created.ID), token, nil)
	if getW.Code != http.StatusInternalServerError || strings.Contains(getW.Body.String(), secretErr.Error()) {
		t.Fatalf("Get 500 leaked internal error or wrong status: code=%d body=%s", getW.Code, getW.Body.String())
	}
	faultRepo.getErr = nil

	faultRepo.updateErr = secretErr
	updW := execNodeJSONReq(t, router, http.MethodPut, fmt.Sprintf("/api/admin/nodes/%d", created.ID), token, map[string]interface{}{
		"region": "US",
	})
	if updW.Code != http.StatusInternalServerError || strings.Contains(updW.Body.String(), secretErr.Error()) {
		t.Fatalf("Update 500 leaked internal error or wrong status: code=%d body=%s", updW.Code, updW.Body.String())
	}
	faultRepo.updateErr = nil

	faultRepo.deleteErr = secretErr
	delW := execNodeJSONReq(t, router, http.MethodDelete, fmt.Sprintf("/api/admin/nodes/%d", created.ID), token, nil)
	if delW.Code != http.StatusInternalServerError || strings.Contains(delW.Body.String(), secretErr.Error()) {
		t.Fatalf("Delete 500 leaked internal error or wrong status: code=%d body=%s", delW.Code, delW.Body.String())
	}
}
