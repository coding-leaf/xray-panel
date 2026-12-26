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

	"panel/internal/adapter/reality"
	"panel/internal/adapter/repository"
	"panel/internal/adapter/xray"
	deliveryHTTP "panel/internal/delivery/http"
	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"
)

type faultInboundRepo struct {
	domain.InboundRepository
	listErr   error
	updateErr error
	deleteErr error
}

func (f *faultInboundRepo) ListAll(ctx context.Context) ([]domain.Inbound, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.InboundRepository.ListAll(ctx)
}

func (f *faultInboundRepo) Update(ctx context.Context, inbound *domain.Inbound) error {
	if f.updateErr != nil {
		return f.updateErr
	}
	return f.InboundRepository.Update(ctx, inbound)
}

func (f *faultInboundRepo) Delete(ctx context.Context, id uint) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	return f.InboundRepository.Delete(ctx, id)
}

type stubInboundRealityProber struct{}

func (p *stubInboundRealityProber) Probe(ctx context.Context, dest string, port int, serverName string) (*reality.ProbeResult, error) {
	return &reality.ProbeResult{
		TLSVersion: 0x0304,
		ALPN:       "h2",
		LatencyMs:  12,
		Headers:    make(http.Header),
	}, nil
}

func setupInboundHandlerTestEnv(t *testing.T) (http.Handler, string, *faultInboundRepo, domain.NodeRepository) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "handler_inbound_test.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() {
			_ = sqlDB.Close()
		})
	}

	realInboundRepo := repository.NewInboundRepository(db)
	faultRepo := &faultInboundRepo{InboundRepository: realInboundRepo}
	userRepo := repository.NewUserRepository(db)
	nodeRepo := repository.NewNodeRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	auditRepo := repository.NewGormAuditLogRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	configPath := filepath.Join(t.TempDir(), "xray_config.json")
	configMgr := xray.NewConfigManager(configPath, "")

	configSvc := service.NewConfigService(configMgr, nil, faultRepo, userRepo, snapshotRepo, compiler).
		WithNodeRepo(nodeRepo)
	auditSvc := service.NewAuditLogService(auditRepo)
	realitySvc := service.NewRealityMonitorService(faultRepo, &stubInboundRealityProber{}, nil)

	jwtSecret := "inbound-handler-test-secret"
	token, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		Sub:     deliveryHTTP.NewSubHandler(nil),
		Inbound: deliveryHTTP.NewInboundHandler(configSvc, auditSvc, realitySvc),
	}, jwtSecret, nil)

	return router, token, faultRepo, nodeRepo
}

func execInboundReq(t *testing.T, router http.Handler, method, path, bearer string, body interface{}) *httptest.ResponseRecorder {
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

func TestInboundHandler_CRUD_NodeScope_And_Errors(t *testing.T) {
	router, token, _, nodeRepo := setupInboundHandlerTestEnv(t)

	// Seed a remote node
	remoteNode := &domain.Node{
		Name:      "Tokyo",
		Host:      "198.51.100.40",
		TokenHash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	if err := nodeRepo.Create(context.Background(), remoteNode); err != nil {
		t.Fatalf("seed node failed: %v", err)
	}

	// 1. Validation 400 cases
	badJSON := execInboundReq(t, router, http.MethodPost, "/api/inbounds", token, `{not-json`)
	if badJSON.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on malformed JSON, got %d", badJSON.Code)
	}
	missingTag := execInboundReq(t, router, http.MethodPost, "/api/inbounds", token, map[string]interface{}{
		"port":     443,
		"protocol": "vless",
	})
	if missingTag.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on missing tag, got %d", missingTag.Code)
	}

	// 2. Create local (nodeId=0) and remote (nodeId=remoteNode.ID) inbounds
	localCreate := execInboundReq(t, router, http.MethodPost, "/api/inbounds", token, map[string]interface{}{
		"tag":      "local-vmess",
		"port":     10001,
		"protocol": "vmess",
		"enabled":  true,
	})
	if localCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 for local inbound, got %d: %s", localCreate.Code, localCreate.Body.String())
	}
	var localInb domain.Inbound
	_ = json.Unmarshal(localCreate.Body.Bytes(), &localInb)

	remoteCreate := execInboundReq(t, router, http.MethodPost, "/api/inbounds", token, map[string]interface{}{
		"nodeId":         remoteNode.ID,
		"tag":            "remote-reality",
		"port":           443,
		"protocol":       "vless",
		"streamSettings": `{"network":"tcp","security":"reality","realitySettings":{"dest":"example.com:443","serverNames":["example.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc"}}`,
		"enabled":        true,
	})
	if remoteCreate.Code != http.StatusCreated {
		t.Fatalf("expected 201 for remote inbound, got %d: %s", remoteCreate.Code, remoteCreate.Body.String())
	}
	var remoteInb domain.Inbound
	_ = json.Unmarshal(remoteCreate.Body.Bytes(), &remoteInb)

	// 3. List scoped by nodeId + invalid nodeId 400
	badScope := execInboundReq(t, router, http.MethodGet, "/api/inbounds?nodeId=abc", token, nil)
	if badScope.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid nodeId, got %d", badScope.Code)
	}

	localList := execInboundReq(t, router, http.MethodGet, "/api/inbounds?nodeId=0", token, nil)
	if localList.Code != http.StatusOK {
		t.Fatalf("expected 200 listing nodeId=0, got %d", localList.Code)
	}
	var localItems []domain.Inbound
	_ = json.Unmarshal(localList.Body.Bytes(), &localItems)
	if len(localItems) != 1 || localItems[0].Tag != "local-vmess" {
		t.Fatalf("expected only local-vmess for nodeId=0, got %+v", localItems)
	}

	remoteList := execInboundReq(t, router, http.MethodGet, fmt.Sprintf("/api/inbounds?nodeId=%d", remoteNode.ID), token, nil)
	if remoteList.Code != http.StatusOK {
		t.Fatalf("expected 200 listing remote nodeId, got %d", remoteList.Code)
	}
	var remoteItems []domain.Inbound
	_ = json.Unmarshal(remoteList.Body.Bytes(), &remoteItems)
	if len(remoteItems) != 1 || remoteItems[0].Tag != "remote-reality" {
		t.Fatalf("expected only remote-reality for nodeId=%d, got %+v", remoteNode.ID, remoteItems)
	}

	// 4. Update missing ID -> 400, non-existent ID -> 404, valid update -> 200
	missingIDUpd := execInboundReq(t, router, http.MethodPut, "/api/inbounds", token, map[string]interface{}{
		"tag": "no-id",
	})
	if missingIDUpd.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when updating without id, got %d", missingIDUpd.Code)
	}

	updRes := execInboundReq(t, router, http.MethodPut, fmt.Sprintf("/api/inbounds/%d", localInb.ID), token, map[string]interface{}{
		"tag":      "local-vmess",
		"port":     10002,
		"protocol": "vmess",
		"remark":   "updated-remark",
		"enabled":  true,
	})
	if updRes.Code != http.StatusOK {
		t.Fatalf("expected 200 updating inbound, got %d: %s", updRes.Code, updRes.Body.String())
	}

	// 5. Delete validation 400, missing 404, valid 200
	badDel := execInboundReq(t, router, http.MethodDelete, "/api/inbounds/notanumber", token, nil)
	if badDel.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid delete id, got %d", badDel.Code)
	}
	missingDel := execInboundReq(t, router, http.MethodDelete, "/api/inbounds/99999", token, nil)
	if missingDel.Code != http.StatusNotFound {
		t.Fatalf("expected 404 deleting non-existent inbound, got %d: %s", missingDel.Code, missingDel.Body.String())
	}

	okDel := execInboundReq(t, router, http.MethodDelete, fmt.Sprintf("/api/inbounds/%d", remoteInb.ID), token, nil)
	if okDel.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting remote inbound, got %d: %s", okDel.Code, okDel.Body.String())
	}
}

func TestInboundHandler_TagRenameValidationAndStatusCodes(t *testing.T) {
	router, token, _, _ := setupInboundHandlerTestEnv(t)

	// Seed two local inbounds
	resA := execInboundReq(t, router, http.MethodPost, "/api/inbounds", token, map[string]interface{}{
		"tag":      "alpha-in",
		"port":     11001,
		"protocol": "vmess",
		"enabled":  true,
	})
	if resA.Code != http.StatusCreated {
		t.Fatalf("seed alpha-in failed: %d %s", resA.Code, resA.Body.String())
	}
	var inA domain.Inbound
	_ = json.Unmarshal(resA.Body.Bytes(), &inA)

	resB := execInboundReq(t, router, http.MethodPost, "/api/inbounds", token, map[string]interface{}{
		"tag":      "beta-in",
		"port":     11002,
		"protocol": "vmess",
		"enabled":  true,
	})
	if resB.Code != http.StatusCreated {
		t.Fatalf("seed beta-in failed: %d %s", resB.Code, resB.Body.String())
	}

	// Empty / whitespace / reserved "api" on create -> 400
	for _, bad := range []string{"", "   ", "api", "API"} {
		r := execInboundReq(t, router, http.MethodPost, "/api/inbounds", token, map[string]interface{}{
			"tag":      bad,
			"port":     11003,
			"protocol": "vmess",
		})
		if r.Code != http.StatusBadRequest {
			t.Fatalf("POST tag=%q expected 400, got %d: %s", bad, r.Code, r.Body.String())
		}
	}

	// Empty / whitespace / reserved "api" on update -> 400
	for _, bad := range []string{"", "   ", "api", "API"} {
		r := execInboundReq(t, router, http.MethodPut, fmt.Sprintf("/api/inbounds/%d", inA.ID), token, map[string]interface{}{
			"tag":      bad,
			"port":     11001,
			"protocol": "vmess",
		})
		if r.Code != http.StatusBadRequest {
			t.Fatalf("PUT tag=%q expected 400, got %d: %s", bad, r.Code, r.Body.String())
		}
	}

	// Non-existent ID -> 404
	notFound := execInboundReq(t, router, http.MethodPut, "/api/inbounds/99999", token, map[string]interface{}{
		"tag":      "ghost-in",
		"port":     11004,
		"protocol": "vmess",
	})
	if notFound.Code != http.StatusNotFound {
		t.Fatalf("PUT non-existent ID expected 404, got %d: %s", notFound.Code, notFound.Body.String())
	}

	// Duplicate tag -> 409
	dup := execInboundReq(t, router, http.MethodPut, fmt.Sprintf("/api/inbounds/%d", inA.ID), token, map[string]interface{}{
		"tag":      "beta-in",
		"port":     11001,
		"protocol": "vmess",
	})
	if dup.Code != http.StatusConflict {
		t.Fatalf("PUT duplicate tag expected 409, got %d: %s", dup.Code, dup.Body.String())
	}

	// Valid tag rename (with surrounding whitespace trimmed) -> 200
	ok := execInboundReq(t, router, http.MethodPut, fmt.Sprintf("/api/inbounds/%d", inA.ID), token, map[string]interface{}{
		"tag":      "  alpha-renamed  ",
		"port":     11001,
		"protocol": "vmess",
		"enabled":  true,
	})
	if ok.Code != http.StatusOK {
		t.Fatalf("PUT valid rename expected 200, got %d: %s", ok.Code, ok.Body.String())
	}
	var renamed domain.Inbound
	_ = json.Unmarshal(ok.Body.Bytes(), &renamed)
	if renamed.Tag != "alpha-renamed" {
		t.Fatalf("expected trimmed tag 'alpha-renamed', got %q", renamed.Tag)
	}
}

func TestInboundHandler_RealityContract_And_500Redaction(t *testing.T) {
	router, token, faultRepo, _ := setupInboundHandlerTestEnv(t)

	// Reality status & check contracts (converged direct DTO)
	statusRes := execInboundReq(t, router, http.MethodGet, "/api/inbounds/reality-status", token, nil)
	if statusRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on reality-status, got %d", statusRes.Code)
	}
	var statusPayload domain.RealitySummaryStatus
	if err := json.Unmarshal(statusRes.Body.Bytes(), &statusPayload); err != nil {
		t.Fatalf("unmarshal reality-status failed: %v", err)
	}
	if statusPayload.Items == nil {
		t.Fatalf("expected non-nil items in reality-status: %+v", statusPayload)
	}

	checkRes := execInboundReq(t, router, http.MethodPost, "/api/inbounds/reality-status/check", token, nil)
	if checkRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on reality-status/check, got %d", checkRes.Code)
	}
	var checkPayload domain.RealitySummaryStatus
	if err := json.Unmarshal(checkRes.Body.Bytes(), &checkPayload); err != nil {
		t.Fatalf("unmarshal reality check failed: %v", err)
	}
	if checkPayload.Items == nil {
		t.Fatalf("expected non-nil items in reality check: %+v", checkPayload)
	}

	// Fault injection for 500 redaction
	secretErr := errors.New("internal_sqlite_lock_secret_leak")
	faultRepo.listErr = secretErr

	list500 := execInboundReq(t, router, http.MethodGet, "/api/inbounds", token, nil)
	if list500.Code != http.StatusInternalServerError || strings.Contains(list500.Body.String(), secretErr.Error()) {
		t.Fatalf("List 500 leaked internal error or wrong code: %d %s", list500.Code, list500.Body.String())
	}

	realityCheck500 := execInboundReq(t, router, http.MethodPost, "/api/inbounds/reality-status/check", token, nil)
	if realityCheck500.Code != http.StatusInternalServerError || strings.Contains(realityCheck500.Body.String(), secretErr.Error()) {
		t.Fatalf("Reality check 500 leaked internal error or wrong code: %d %s", realityCheck500.Code, realityCheck500.Body.String())
	}
	var realityErrBody map[string]interface{}
	_ = json.Unmarshal(realityCheck500.Body.Bytes(), &realityErrBody)
	if realityErrBody["code"] != deliveryHTTP.ErrCodeInternal || realityErrBody["error"] != "reality check failed" {
		t.Fatalf("unexpected reality error contract: %+v", realityErrBody)
	}
	faultRepo.listErr = nil

	// Seed an inbound then inject update & delete internal errors
	seedRes := execInboundReq(t, router, http.MethodPost, "/api/inbounds", token, map[string]interface{}{
		"tag":      "local-trojan",
		"port":     10443,
		"protocol": "trojan",
		"enabled":  true,
	})
	if seedRes.Code != http.StatusCreated {
		t.Fatalf("seed inbound failed: %d", seedRes.Code)
	}
	var seeded domain.Inbound
	_ = json.Unmarshal(seedRes.Body.Bytes(), &seeded)

	faultRepo.updateErr = secretErr
	upd500 := execInboundReq(t, router, http.MethodPut, fmt.Sprintf("/api/inbounds/%d", seeded.ID), token, map[string]interface{}{
		"tag":      "local-trojan",
		"port":     10444,
		"protocol": "trojan",
	})
	if upd500.Code != http.StatusInternalServerError || strings.Contains(upd500.Body.String(), secretErr.Error()) {
		t.Fatalf("Update 500 leaked internal error or wrong code: %d %s", upd500.Code, upd500.Body.String())
	}
	faultRepo.updateErr = nil

	faultRepo.deleteErr = secretErr
	del500 := execInboundReq(t, router, http.MethodDelete, fmt.Sprintf("/api/inbounds/%d", seeded.ID), token, nil)
	if del500.Code != http.StatusInternalServerError || strings.Contains(del500.Body.String(), secretErr.Error()) {
		t.Fatalf("Delete 500 leaked internal error or wrong code: %d %s", del500.Code, del500.Body.String())
	}
}
