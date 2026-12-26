package http_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	"panel/internal/adapter/xray"
	"panel/internal/agent"
	deliveryHTTP "panel/internal/delivery/http"
	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"
	"panel/internal/xrayrpc"
	"panel/internal/xrayrpc/proto"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	protobuf "google.golang.org/protobuf/proto"
)

type spyResponseWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *spyResponseWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *spyResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.body.Write(p)
	return w.ResponseWriter.Write(p)
}

type mockCmdCall struct {
	name string
	args []string
}

type mockAgentCommandRunner struct {
	mu    sync.Mutex
	calls []mockCmdCall
}

func (r *mockAgentCommandRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, mockCmdCall{name: name, args: append([]string(nil), args...)})
	if len(args) > 0 && args[0] == "version" {
		return []byte("Xray 25.1.1 (Xray, Penetrates Everything.)\n"), nil
	}
	return []byte("ok"), nil
}

func (r *mockAgentCommandRunner) reloadCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.calls {
		if c.name == "systemctl" && len(c.args) > 0 && c.args[0] == "reload-or-restart" {
			n++
		}
	}
	return n
}

func (r *mockAgentCommandRunner) testCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, c := range r.calls {
		if len(c.args) >= 2 && c.args[0] == "run" && c.args[1] == "-test" {
			n++
		}
	}
	return n
}

type mockAgentProber struct {
	mu     sync.Mutex
	probes int
}

func (p *mockAgentProber) Probe(_ context.Context) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.probes++
	return nil
}

type mockAgentUserController struct {
	mu      sync.Mutex
	added   []agent.RemoteUser
	removed []string
}

func (u *mockAgentUserController) AddUser(_ context.Context, user agent.RemoteUser) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.added = append(u.added, user)
	return nil
}

func (u *mockAgentUserController) RemoveUser(_ context.Context, inboundTag, email string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.removed = append(u.removed, inboundTag+":"+email)
	return nil
}

type mockAgentTrafficCollector struct {
	mu      sync.Mutex
	batches []*agent.TrafficBatch
}

func (c *mockAgentTrafficCollector) push(b *agent.TrafficBatch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.batches = append(c.batches, b)
}

func (c *mockAgentTrafficCollector) CollectTrafficStats(_ context.Context) (*agent.TrafficBatch, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.batches) == 0 {
		return nil, nil
	}
	b := c.batches[0]
	c.batches = c.batches[1:]
	return b, nil
}

func TestMasterAgent_E2E_Integration(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "e2e_master.db")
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
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	auditLogRepo := repository.NewGormAuditLogRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	masterConfigMgr := xray.NewConfigManager(filepath.Join(t.TempDir(), "master_xray.json"), "")

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)
	configSvc := service.NewConfigService(masterConfigMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc).
		WithNodeRepo(nodeRepo)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc).
		WithNodeCacheInvalidator(nodeSvc)
	auditSvc := service.NewAuditLogService(auditLogRepo)

	jwtSecret := "e2e-test-jwt-secret"
	adminJWT, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	handlers := &deliveryHTTP.Handlers{
		Sub:       deliveryHTTP.NewSubHandler(nil),
		User:      deliveryHTTP.NewUserHandler(userSvc, nil, auditSvc),
		Inbound:   deliveryHTTP.NewInboundHandler(configSvc, auditSvc),
		Outbound:  deliveryHTTP.NewOutboundHandler(configSvc, auditSvc),
		Node:      deliveryHTTP.NewNodeHandler(nodeSvc, auditSvc),
		Agent:     deliveryHTTP.NewAgentHandler(nodeSvc),
		AgentAuth: deliveryHTTP.AgentAuth(nodeSvc),
	}
	router := deliveryHTTP.SetupRouter(handlers, jwtSecret, nil)

	var (
		spyMu          sync.Mutex
		lastSyncStatus int
		lastSyncBody   string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/agent/sync" {
			sw := &spyResponseWriter{ResponseWriter: w}
			router.ServeHTTP(sw, r)
			spyMu.Lock()
			lastSyncStatus = sw.status
			lastSyncBody = sw.body.String()
			spyMu.Unlock()
			return
		}
		router.ServeHTTP(w, r)
	}))
	defer srv.Close()

	// Helper to call Admin HTTP API over real httptest.Server
	adminCall := func(method, path string, payload interface{}) (int, []byte) {
		t.Helper()
		var body bytes.Buffer
		if payload != nil {
			if err := json.NewEncoder(&body).Encode(payload); err != nil {
				t.Fatalf("encode payload failed: %v", err)
			}
		}
		req, err := http.NewRequest(method, srv.URL+path, &body)
		if err != nil {
			t.Fatalf("NewRequest failed: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminJWT)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("admin http %s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp.StatusCode, out.Bytes()
	}

	// Provision remote node, local inbound (NodeID=0), remote inbound (NodeID=created.ID), and initial user
	code, rawNode := adminCall(http.MethodPost, "/api/admin/nodes", map[string]interface{}{
		"name":   "E2E Tokyo Edge",
		"host":   "127.0.0.1",
		"region": "JP",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node expected 201, got %d: %s", code, string(rawNode))
	}
	var created domain.CreateNodeResponse
	if err := json.Unmarshal(rawNode, &created); err != nil {
		t.Fatalf("unmarshal created node: %v", err)
	}

	code, rawLocalInb := adminCall(http.MethodPost, "/api/inbounds", map[string]interface{}{
		"nodeId":   0,
		"tag":      "local-only-vless",
		"port":     8443,
		"protocol": "vless",
		"enabled":  true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create local inbound expected 201, got %d: %s", code, string(rawLocalInb))
	}

	code, rawRemoteInb := adminCall(http.MethodPost, "/api/inbounds", map[string]interface{}{
		"nodeId":         created.ID,
		"tag":            "edge-vless",
		"port":           443,
		"protocol":       "vless",
		"streamSettings": `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc"}}`,
		"enabled":        true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create remote inbound expected 201, got %d: %s", code, string(rawRemoteInb))
	}

	code, rawUser := adminCall(http.MethodPost, "/api/users", map[string]interface{}{
		"email":       "alice@example.com",
		"inboundTags": []string{"edge-vless"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create user expected 201, got %d: %s", code, string(rawUser))
	}

	// 1. Invalid token -> 401; Disabled node -> 403
	badClient, err := agent.NewClient(srv.URL, "invalid-agent-token", srv.Client())
	if err != nil {
		t.Fatalf("NewClient bad: %v", err)
	}
	if _, err := badClient.Sync(context.Background(), &agent.SyncRequest{}); err == nil || !strings.Contains(err.Error(), "status 401") {
		t.Fatalf("expected 401 error for invalid token, got: %v", err)
	}

	code, _ = adminCall(http.MethodPut, fmt.Sprintf("/api/admin/nodes/%d", created.ID), map[string]interface{}{
		"enabled": false,
	})
	if code != http.StatusOK {
		t.Fatalf("disable node expected 200, got %d", code)
	}

	agentClient, err := agent.NewClient(srv.URL, created.Token, srv.Client())
	if err != nil {
		t.Fatalf("NewClient valid: %v", err)
	}
	if _, err := agentClient.Sync(context.Background(), &agent.SyncRequest{}); err == nil || !strings.Contains(err.Error(), "status 403") {
		t.Fatalf("expected 403 error for disabled node, got: %v", err)
	}

	code, _ = adminCall(http.MethodPut, fmt.Sprintf("/api/admin/nodes/%d", created.ID), map[string]interface{}{
		"enabled": true,
	})
	if code != http.StatusOK {
		t.Fatalf("re-enable node expected 200, got %d", code)
	}

	// Wire real Agent Runner components
	agentDir := t.TempDir()
	agentCfgPath := filepath.Join(agentDir, "config.json")
	spoolDir := filepath.Join(agentDir, "spool")

	spool, err := agent.NewSpool(spoolDir)
	if err != nil {
		t.Fatalf("NewSpool: %v", err)
	}
	cmdRunner := &mockAgentCommandRunner{}
	prober := &mockAgentProber{}
	agentCfgMgr, err := agent.NewConfigManager(agent.ConfigManagerConfig{
		ConfigPath:    agentCfgPath,
		ServiceName:   "xray",
		ProbeTimeout:  500 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, cmdRunner, prober)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	userCtrl := &mockAgentUserController{}
	userSync, err := agent.NewUserSyncer(userCtrl)
	if err != nil {
		t.Fatalf("NewUserSyncer: %v", err)
	}
	trafficCol := &mockAgentTrafficCollector{}

	runner, err := agent.NewRunner(
		agent.RunnerConfig{AgentVersion: "0.1.0-e2e", Interval: time.Second},
		agentClient,
		spool,
		agentCfgMgr,
		userSync,
		trafficCol,
		agent.NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	ctx := context.Background()

	// 2. First sync: pulls compiled configJson + users and hot-reloads
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("first SyncOnce failed: %v", err)
	}
	if cmdRunner.testCount() != 1 || cmdRunner.reloadCount() != 1 {
		t.Fatalf("expected 1 xray -test and 1 reload, got test=%d reload=%d", cmdRunner.testCount(), cmdRunner.reloadCount())
	}
	cfgBytes, err := os.ReadFile(agentCfgPath)
	if err != nil {
		t.Fatalf("read agent config.json failed: %v", err)
	}
	cfgText := string(cfgBytes)
	if !strings.Contains(cfgText, `"edge-vless"`) || !strings.Contains(cfgText, `"freedom"`) || !strings.Contains(cfgText, `"127.0.0.1"`) {
		t.Fatalf("agent config.json missing expected remote inbound/direct/api blocks: %s", cfgText)
	}
	if strings.Contains(cfgText, "local-only-vless") {
		t.Fatalf("agent config.json must not include local NodeID=0 inbound: %s", cfgText)
	}
	if !strings.Contains(cfgText, "alice@example.com") {
		t.Fatalf("agent config.json missing active user alice@example.com: %s", cfgText)
	}

	// Verify Master reflects online state & hashes
	code, rawGetNode := adminCall(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("get node expected 200, got %d", code)
	}
	var nodeAfter1 domain.Node
	if err := json.Unmarshal(rawGetNode, &nodeAfter1); err != nil {
		t.Fatalf("unmarshal node: %v", err)
	}
	if !nodeAfter1.Online || nodeAfter1.AgentVersion != "0.1.0-e2e" || nodeAfter1.XrayVersion != "25.1.1" {
		t.Fatalf("unexpected node state after sync1: %+v", nodeAfter1)
	}

	// 3. Second sync: sends configHash + usersHash -> hits configUnchanged=true, usersUnchanged=true short-circuit
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("second SyncOnce failed: %v", err)
	}
	if cmdRunner.testCount() != 1 || cmdRunner.reloadCount() != 1 {
		t.Fatalf("expected no reload on hash short-circuit, got test=%d reload=%d", cmdRunner.testCount(), cmdRunner.reloadCount())
	}
	spyMu.Lock()
	sync2Body := lastSyncBody
	sync2Status := lastSyncStatus
	spyMu.Unlock()
	if sync2Status != http.StatusOK {
		t.Fatalf("expected 200 on second sync, got %d", sync2Status)
	}
	var wireResp2 domain.AgentSyncResponse
	if err := json.Unmarshal([]byte(sync2Body), &wireResp2); err != nil {
		t.Fatalf("unmarshal wireResp2: %v", err)
	}
	if !wireResp2.ConfigUnchanged || !wireResp2.UsersUnchanged || wireResp2.ConfigJSON != "" || len(wireResp2.Users) != 0 {
		t.Fatalf("expected short-circuit response with empty payloads, got %+v (raw=%s)", wireResp2, sync2Body)
	}
	if strings.Contains(sync2Body, `"configJson"`) || strings.Contains(sync2Body, `"users"`) {
		t.Fatalf("expected omitted configJson/users keys on short-circuit, got raw: %s", sync2Body)
	}

	// Differential user addition: adding bob@example.com triggers gRPC AddUser without config reload
	code, _ = adminCall(http.MethodPost, "/api/users", map[string]interface{}{
		"email":       "bob@example.com",
		"inboundTags": []string{"edge-vless"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create bob expected 201, got %d", code)
	}
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("user diff SyncOnce failed: %v", err)
	}
	if cmdRunner.reloadCount() != 1 {
		t.Fatalf("expected zero config reloads on user diff, got %d", cmdRunner.reloadCount())
	}
	userCtrl.mu.Lock()
	if len(userCtrl.added) != 1 || userCtrl.added[0].Email != "bob@example.com" {
		userCtrl.mu.Unlock()
		t.Fatalf("expected differential AddUser for bob@example.com, got %+v", userCtrl.added)
	}
	userCtrl.mu.Unlock()

	// 4. TrafficBatch reporting + strict idempotency on duplicate batchId
	batch := &agent.TrafficBatch{
		BatchID: "e2e-batch-001",
		Users: []agent.UserTrafficDelta{
			{Email: "alice@example.com", UpBytes: 1234, DownBytes: 5678},
		},
		Inbounds: []agent.InboundTrafficDelta{
			{Tag: "edge-vless", UpBytes: 1234, DownBytes: 5678},
		},
	}
	trafficCol.push(batch)
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("traffic SyncOnce failed: %v", err)
	}
	if spooled, err := spool.Load(); err != nil || spooled != nil {
		t.Fatalf("expected spool cleared after 200 OK, got spooled=%+v err=%v", spooled, err)
	}

	// Simulate lost ACK / retry with exact same batchId -> Master must remain strictly idempotent
	if err := spool.Save(batch); err != nil {
		t.Fatalf("spool.Save duplicate failed: %v", err)
	}
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("duplicate batch SyncOnce failed: %v", err)
	}
	if spooled, err := spool.Load(); err != nil || spooled != nil {
		t.Fatalf("expected duplicate batch spool cleared, got spooled=%+v err=%v", spooled, err)
	}

	// Assert User / Inbound / Node counters incremented exactly once
	code, rawUsers := adminCall(http.MethodGet, "/api/users", nil)
	if code != http.StatusOK {
		t.Fatalf("list users expected 200, got %d", code)
	}
	var listedUsers []domain.User
	_ = json.Unmarshal(rawUsers, &listedUsers)
	var alice *domain.User
	for i := range listedUsers {
		if listedUsers[i].Email == "alice@example.com" {
			alice = &listedUsers[i]
			break
		}
	}
	if alice == nil || alice.UpBytes != 1234 || alice.DownBytes != 5678 {
		t.Fatalf("expected alice traffic 1234/5678 (counted once), got %+v", alice)
	}

	code, rawInbs := adminCall(http.MethodGet, fmt.Sprintf("/api/inbounds?nodeId=%d", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("list node inbounds expected 200, got %d", code)
	}
	var nodeInbs []domain.Inbound
	_ = json.Unmarshal(rawInbs, &nodeInbs)
	if len(nodeInbs) != 1 || nodeInbs[0].UpBytes != 1234 || nodeInbs[0].DownBytes != 5678 {
		t.Fatalf("expected edge-vless traffic 1234/5678 (counted once), got %+v", nodeInbs)
	}

	code, rawNodeStats := adminCall(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("get node stats expected 200, got %d", code)
	}
	var nodeStats domain.Node
	_ = json.Unmarshal(rawNodeStats, &nodeStats)
	if nodeStats.XrayUpBytes != 1234 || nodeStats.XrayDownBytes != 5678 {
		t.Fatalf("expected node xray traffic 1234/5678 (counted once), got %+v", nodeStats)
	}

	// 5. Master switches desiredState -> circuit_broken (Agent suspends business inbounds) -> active (restores)
	code, _ = adminCall(http.MethodPut, fmt.Sprintf("/api/admin/nodes/%d", created.ID), map[string]interface{}{
		"desiredState": domain.NodeStateCircuitBroken,
	})
	if code != http.StatusOK {
		t.Fatalf("set circuit_broken expected 200, got %d", code)
	}
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("circuit_broken SyncOnce failed: %v", err)
	}
	if cmdRunner.reloadCount() != 2 {
		t.Fatalf("expected reload #2 for circuit_broken silence config, got %d", cmdRunner.reloadCount())
	}
	silenceBytes, err := os.ReadFile(agentCfgPath)
	if err != nil {
		t.Fatalf("read silence config.json failed: %v", err)
	}
	if strings.Contains(string(silenceBytes), "edge-vless") {
		t.Fatalf("circuit_broken silence config must remove business inbound edge-vless: %s", string(silenceBytes))
	}
	if !strings.Contains(string(silenceBytes), `"api"`) {
		t.Fatalf("circuit_broken silence config must preserve api inbound: %s", string(silenceBytes))
	}

	// Steady-state while circuit_broken must not re-apply
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("steady circuit_broken SyncOnce failed: %v", err)
	}
	if cmdRunner.reloadCount() != 2 {
		t.Fatalf("expected no extra reload while already circuit_broken, got %d", cmdRunner.reloadCount())
	}

	// Recover back to active -> Agent restores full business config
	code, _ = adminCall(http.MethodPut, fmt.Sprintf("/api/admin/nodes/%d", created.ID), map[string]interface{}{
		"desiredState": domain.NodeStateActive,
	})
	if code != http.StatusOK {
		t.Fatalf("set active expected 200, got %d", code)
	}
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("recovery SyncOnce failed: %v", err)
	}
	if cmdRunner.reloadCount() != 3 {
		t.Fatalf("expected reload #3 when recovering to active, got %d", cmdRunner.reloadCount())
	}
	recoveredBytes, err := os.ReadFile(agentCfgPath)
	if err != nil {
		t.Fatalf("read recovered config.json failed: %v", err)
	}
	if !strings.Contains(string(recoveredBytes), `"edge-vless"`) || !strings.Contains(string(recoveredBytes), "bob@example.com") {
		t.Fatalf("recovered config.json missing edge-vless or bob@example.com: %s", string(recoveredBytes))
	}
}

func TestMasterAgent_E2E_QuotaAutoAndOfflineCircuitBreaker(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "e2e_quota.db")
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
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	settingRepo := repository.NewSettingRepository(db)
	auditLogRepo := repository.NewGormAuditLogRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	masterConfigMgr := xray.NewConfigManager(filepath.Join(t.TempDir(), "master_xray.json"), "")

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)
	configSvc := service.NewConfigService(masterConfigMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc).
		WithNodeRepo(nodeRepo)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc).
		WithNodeCacheInvalidator(nodeSvc)
	subSvc := service.NewSubService(userRepo, inboundRepo, settingRepo).WithNodeRepo(nodeRepo)
	auditSvc := service.NewAuditLogService(auditLogRepo)

	jwtSecret := "e2e-quota-jwt-secret"
	adminJWT, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	handlers := &deliveryHTTP.Handlers{
		Sub:       deliveryHTTP.NewSubHandler(subSvc),
		User:      deliveryHTTP.NewUserHandler(userSvc, subSvc, auditSvc),
		Inbound:   deliveryHTTP.NewInboundHandler(configSvc, auditSvc),
		Node:      deliveryHTTP.NewNodeHandler(nodeSvc, auditSvc),
		Agent:     deliveryHTTP.NewAgentHandler(nodeSvc),
		AgentAuth: deliveryHTTP.AgentAuth(nodeSvc),
	}
	router := deliveryHTTP.SetupRouter(handlers, jwtSecret, nil)

	srv := httptest.NewServer(router)
	defer srv.Close()

	adminCall := func(method, path string, payload interface{}) (int, []byte) {
		t.Helper()
		var body bytes.Buffer
		if payload != nil {
			if err := json.NewEncoder(&body).Encode(payload); err != nil {
				t.Fatalf("encode payload failed: %v", err)
			}
		}
		req, err := http.NewRequest(method, srv.URL+path, &body)
		if err != nil {
			t.Fatalf("NewRequest failed: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminJWT)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("admin http %s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp.StatusCode, out.Bytes()
	}

	fetchSubRaw := func(subToken string) string {
		t.Helper()
		resp, err := srv.Client().Get(fmt.Sprintf("%s/sub/%s?format=raw", srv.URL, subToken))
		if err != nil {
			t.Fatalf("get subscription failed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("subscription expected 200, got %d", resp.StatusCode)
		}
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return out.String()
	}

	// 1. Create remote node with 1000-byte monthly limit (80/90/95 thresholds), local fallback inbound, remote inbound, and user.
	code, rawNode := adminCall(http.MethodPost, "/api/admin/nodes", map[string]interface{}{
		"name":              "E2E-Quota-Edge",
		"host":              "198.51.100.10",
		"region":            "JP",
		"trafficLimitBytes": 1000,
		"trafficCountMode":  domain.TrafficCountModeBoth,
		"trafficMultiplier": 1.0,
		"warnThresholdPct":  80,
		"drainThresholdPct": 90,
		"breakThresholdPct": 95,
	})
	if code != http.StatusCreated {
		t.Fatalf("create quota node expected 201, got %d: %s", code, string(rawNode))
	}
	var created domain.CreateNodeResponse
	if err := json.Unmarshal(rawNode, &created); err != nil {
		t.Fatalf("unmarshal created node: %v", err)
	}

	code, rawLocal := adminCall(http.MethodPost, "/api/inbounds", map[string]interface{}{
		"nodeId":       0,
		"tag":          "local-vless",
		"port":         8443,
		"protocol":     "vless",
		"externalHost": "198.51.100.1",
		"remark":       "MasterLocal",
		"enabled":      true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create local inbound expected 201, got %d: %s", code, string(rawLocal))
	}

	code, rawRemote := adminCall(http.MethodPost, "/api/inbounds", map[string]interface{}{
		"nodeId":         created.ID,
		"tag":            "edge-vless",
		"port":           443,
		"protocol":       "vless",
		"remark":         "EdgeNode",
		"streamSettings": `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc"}}`,
		"enabled":        true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create remote inbound expected 201, got %d: %s", code, string(rawRemote))
	}

	code, rawUser := adminCall(http.MethodPost, "/api/users", map[string]interface{}{
		"email":       "quota-user@example.com",
		"inboundTags": []string{"local-vless", "edge-vless"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create user expected 201, got %d: %s", code, string(rawUser))
	}
	var createdUser domain.User
	if err := json.Unmarshal(rawUser, &createdUser); err != nil {
		t.Fatalf("unmarshal created user: %v", err)
	}

	// Wire real Agent Runner + QuotaStore.
	agentDir := t.TempDir()
	agentCfgPath := filepath.Join(agentDir, "config.json")
	spoolDir := filepath.Join(agentDir, "spool")

	agentClient, err := agent.NewClient(srv.URL, created.Token, srv.Client())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	spool, err := agent.NewSpool(spoolDir)
	if err != nil {
		t.Fatalf("NewSpool: %v", err)
	}
	quotaStore, err := agent.NewQuotaStore(spoolDir)
	if err != nil {
		t.Fatalf("NewQuotaStore: %v", err)
	}
	cmdRunner := &mockAgentCommandRunner{}
	prober := &mockAgentProber{}
	agentCfgMgr, err := agent.NewConfigManager(agent.ConfigManagerConfig{
		ConfigPath:    agentCfgPath,
		ServiceName:   "xray",
		ProbeTimeout:  500 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, cmdRunner, prober)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	userCtrl := &mockAgentUserController{}
	userSync, err := agent.NewUserSyncer(userCtrl)
	if err != nil {
		t.Fatalf("NewUserSyncer: %v", err)
	}
	trafficCol := &mockAgentTrafficCollector{}

	runner, err := agent.NewRunner(
		agent.RunnerConfig{AgentVersion: "0.2.0-e2e", Interval: time.Second},
		agentClient,
		spool,
		agentCfgMgr,
		userSync,
		trafficCol,
		agent.NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithQuotaStore(quotaStore)

	ctx := context.Background()
	quotaStatePath := filepath.Join(spoolDir, "quota_state.json")
	readQuotaState := func() agent.LocalQuotaState {
		t.Helper()
		raw, readErr := os.ReadFile(quotaStatePath)
		if readErr != nil {
			t.Fatalf("read quota_state.json failed: %v", readErr)
		}
		var st agent.LocalQuotaState
		if jsonErr := json.Unmarshal(raw, &st); jsonErr != nil {
			t.Fatalf("unmarshal quota_state.json failed: %v", jsonErr)
		}
		return st
	}

	// Initial sync: active node, both local & remote in subscription, business config applied.
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("initial SyncOnce failed: %v", err)
	}
	subBefore := fetchSubRaw(createdUser.SubToken)
	if !strings.Contains(subBefore, "198.51.100.10") || !strings.Contains(subBefore, "198.51.100.1") {
		t.Fatalf("expected both local and remote nodes in initial subscription, got:\n%s", subBefore)
	}

	// 2. Report 910 bytes (91% >= 90% drain, < 95% break) -> Master switches to draining, removes from sub, persists quota_state.json.
	trafficCol.push(&agent.TrafficBatch{
		BatchID:  "quota-batch-910",
		Users:    []agent.UserTrafficDelta{{Email: "quota-user@example.com", UpBytes: 450, DownBytes: 460}},
		Inbounds: []agent.InboundTrafficDelta{{Tag: "edge-vless", UpBytes: 450, DownBytes: 460}},
	})
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("91%% SyncOnce failed: %v", err)
	}

	code, rawGetNode := adminCall(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("get node expected 200, got %d", code)
	}
	var drainedNode domain.Node
	if err := json.Unmarshal(rawGetNode, &drainedNode); err != nil {
		t.Fatalf("unmarshal drained node: %v", err)
	}
	if drainedNode.DesiredState != domain.NodeStateDraining || drainedNode.AutoStateReason != domain.AutoReasonDrainQuota || drainedNode.CycleUsedBytes != 910 {
		t.Fatalf("expected draining/auto_drain_quota/910, got state=%q reason=%q used=%d", drainedNode.DesiredState, drainedNode.AutoStateReason, drainedNode.CycleUsedBytes)
	}

	subDrained := fetchSubRaw(createdUser.SubToken)
	if strings.Contains(subDrained, "198.51.100.10") {
		t.Fatalf("draining remote node must be excluded from subscription, got:\n%s", subDrained)
	}
	if !strings.Contains(subDrained, "198.51.100.1") {
		t.Fatalf("local node must remain in subscription, got:\n%s", subDrained)
	}

	st := readQuotaState()
	if st.Policy.TrafficLimitBytes != 1000 || st.Policy.CycleUsedBytes != 910 || st.Policy.BreakThresholdPct != 95 || st.LocalPendingUsedBytes != 0 || st.LocalCircuitBroken {
		t.Fatalf("unexpected persisted quota_state.json after 91%% sync: %+v", st)
	}

	// 3. Report another 50 bytes (total 960 >= 95%) -> Master switches to circuit_broken, Agent immediately applies silence config.
	trafficCol.push(&agent.TrafficBatch{
		BatchID:  "quota-batch-960",
		Users:    []agent.UserTrafficDelta{{Email: "quota-user@example.com", UpBytes: 25, DownBytes: 25}},
		Inbounds: []agent.InboundTrafficDelta{{Tag: "edge-vless", UpBytes: 25, DownBytes: 25}},
	})
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("96%% SyncOnce failed: %v", err)
	}

	code, rawBrokenNode := adminCall(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("get broken node expected 200, got %d", code)
	}
	var brokenNode domain.Node
	if err := json.Unmarshal(rawBrokenNode, &brokenNode); err != nil {
		t.Fatalf("unmarshal broken node: %v", err)
	}
	if brokenNode.DesiredState != domain.NodeStateCircuitBroken || brokenNode.AutoStateReason != domain.AutoReasonBreakQuota || brokenNode.CycleUsedBytes != 960 {
		t.Fatalf("expected circuit_broken/auto_break_quota/960, got state=%q reason=%q used=%d", brokenNode.DesiredState, brokenNode.AutoStateReason, brokenNode.CycleUsedBytes)
	}

	silenceBytes, err := os.ReadFile(agentCfgPath)
	if err != nil {
		t.Fatalf("read silence config.json failed: %v", err)
	}
	if strings.Contains(string(silenceBytes), "edge-vless") || !strings.Contains(string(silenceBytes), `"api"`) {
		t.Fatalf("expected silence config without edge-vless, got: %s", string(silenceBytes))
	}
	st = readQuotaState()
	if !st.LocalCircuitBroken || st.Policy.CycleUsedBytes != 960 {
		t.Fatalf("expected LocalCircuitBroken=true and CycleUsedBytes=960, got %+v", st)
	}

	// 4. Admin calls POST /api/admin/nodes/:id/reset-traffic -> restores active, Agent restores full business config & sub restores node.
	code, rawReset := adminCall(http.MethodPost, fmt.Sprintf("/api/admin/nodes/%d/reset-traffic", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("reset-traffic expected 200, got %d: %s", code, string(rawReset))
	}
	var resetNode domain.Node
	if err := json.Unmarshal(rawReset, &resetNode); err != nil {
		t.Fatalf("unmarshal reset node: %v", err)
	}
	if resetNode.DesiredState != domain.NodeStateActive || resetNode.CycleUsedBytes != 0 || resetNode.AutoStateReason != "" {
		t.Fatalf("expected reset active node with 0 cycleUsedBytes, got %+v", resetNode)
	}

	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("post-reset SyncOnce failed: %v", err)
	}
	restoredBytes, err := os.ReadFile(agentCfgPath)
	if err != nil {
		t.Fatalf("read restored config.json failed: %v", err)
	}
	if !strings.Contains(string(restoredBytes), `"edge-vless"`) || !strings.Contains(string(restoredBytes), "quota-user@example.com") {
		t.Fatalf("expected restored business config with edge-vless and user, got: %s", string(restoredBytes))
	}
	subRestored := fetchSubRaw(createdUser.SubToken)
	if !strings.Contains(subRestored, "198.51.100.10") {
		t.Fatalf("expected remote node restored in subscription, got:\n%s", subRestored)
	}
	st = readQuotaState()
	if st.LocalCircuitBroken || st.LocalPendingUsedBytes != 0 || st.Policy.CycleUsedBytes != 0 {
		t.Fatalf("expected cleared quota state after reset sync, got %+v", st)
	}

	// 5. Push baseline to 920 bytes (92%), sync to disk, then close httptest.Server to simulate Master outage.
	trafficCol.push(&agent.TrafficBatch{
		BatchID:  "quota-batch-pre-outage",
		Users:    []agent.UserTrafficDelta{{Email: "quota-user@example.com", UpBytes: 460, DownBytes: 460}},
		Inbounds: []agent.InboundTrafficDelta{{Tag: "edge-vless", UpBytes: 460, DownBytes: 460}},
	})
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("pre-outage SyncOnce failed: %v", err)
	}
	st = readQuotaState()
	if st.Policy.CycleUsedBytes != 920 || st.LocalCircuitBroken {
		t.Fatalf("expected baseline 920 and not broken before outage, got %+v", st)
	}

	// Simulate Master completely unreachable.
	srv.Close()

	// Offline local traffic delta (40 bytes -> 920 + 40 = 960 >= 950) triggers autonomous ApplyCircuitBreaker!
	trafficCol.push(&agent.TrafficBatch{
		BatchID:  "quota-batch-offline-break",
		Users:    []agent.UserTrafficDelta{{Email: "quota-user@example.com", UpBytes: 20, DownBytes: 20}},
		Inbounds: []agent.InboundTrafficDelta{{Tag: "edge-vless", UpBytes: 20, DownBytes: 20}},
	})
	if err := runner.SyncOnce(ctx); err == nil {
		t.Fatalf("expected SyncOnce error when Master server is closed")
	}

	offlineSilenceBytes, err := os.ReadFile(agentCfgPath)
	if err != nil {
		t.Fatalf("read offline silence config.json failed: %v", err)
	}
	if strings.Contains(string(offlineSilenceBytes), "edge-vless") || !strings.Contains(string(offlineSilenceBytes), `"api"`) {
		t.Fatalf("expected autonomous offline circuit breaker to remove edge-vless, got: %s", string(offlineSilenceBytes))
	}
	st = readQuotaState()
	if !st.LocalCircuitBroken || st.LocalPendingUsedBytes != 40 || st.Policy.CycleUsedBytes != 920 {
		t.Fatalf("expected LocalCircuitBroken=true, LocalPendingUsedBytes=40, CycleUsedBytes=920, got %+v", st)
	}
	if spooled, err := spool.Load(); err != nil || spooled == nil || spooled.BatchID != "quota-batch-offline-break" {
		t.Fatalf("expected offline batch retained in spool for future recovery, got spooled=%+v err=%v", spooled, err)
	}
}

type mockAgentLogCollector struct {
	mu      sync.Mutex
	calls   int
	service string
	lines   int
	output  []string
	err     error
}

func (c *mockAgentLogCollector) Collect(_ context.Context, service string, lines int) ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.service = service
	c.lines = lines
	if c.err != nil {
		return nil, c.err
	}
	out := make([]string, len(c.output))
	copy(out, c.output)
	return out, nil
}

func (c *mockAgentLogCollector) callCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func TestMasterAgent_E2E_FullConfigAutoRelayAndOnDemandLogs(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "e2e_fullcfg.db")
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
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	auditLogRepo := repository.NewGormAuditLogRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	masterCfgPath := filepath.Join(t.TempDir(), "master_xray.json")
	if err := os.WriteFile(masterCfgPath, []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"},{"tag":"block","protocol":"blackhole"}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[]}}`), 0644); err != nil {
		t.Fatalf("seed master config failed: %v", err)
	}
	masterConfigMgr := xray.NewConfigManager(masterCfgPath, "")

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)
	configSvc := service.NewConfigService(masterConfigMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc).
		WithNodeRepo(nodeRepo)
	nodeSvc.WithLocalOutboundsProvider(configSvc.ListOutbounds)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc).
		WithNodeCacheInvalidator(nodeSvc)
	auditSvc := service.NewAuditLogService(auditLogRepo)

	jwtSecret := "e2e-fullcfg-jwt-secret"
	adminJWT, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	handlers := &deliveryHTTP.Handlers{
		Sub:       deliveryHTTP.NewSubHandler(nil),
		User:      deliveryHTTP.NewUserHandler(userSvc, nil, auditSvc),
		Inbound:   deliveryHTTP.NewInboundHandler(configSvc, auditSvc),
		Outbound:  deliveryHTTP.NewOutboundHandler(configSvc, auditSvc),
		Routing:   deliveryHTTP.NewRoutingHandler(configSvc, auditSvc),
		DNS:       deliveryHTTP.NewDNSHandler(configSvc),
		Config:    deliveryHTTP.NewConfigHandler(configSvc, auditSvc),
		Log:       deliveryHTTP.NewLogHandler(nil, auditSvc).WithNodeService(nodeSvc),
		Node:      deliveryHTTP.NewNodeHandler(nodeSvc, auditSvc),
		Agent:     deliveryHTTP.NewAgentHandler(nodeSvc),
		AgentAuth: deliveryHTTP.AgentAuth(nodeSvc),
	}
	router := deliveryHTTP.SetupRouter(handlers, jwtSecret, nil)

	var (
		spyMu        sync.Mutex
		syncRequests []agent.SyncRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/agent/sync" {
			var bodyBuf bytes.Buffer
			_, _ = bodyBuf.ReadFrom(r.Body)
			_ = r.Body.Close()
			var decoded agent.SyncRequest
			if err := json.Unmarshal(bodyBuf.Bytes(), &decoded); err == nil {
				spyMu.Lock()
				syncRequests = append(syncRequests, decoded)
				spyMu.Unlock()
			}
			reqClone := r.Clone(r.Context())
			reqClone.Body = io.NopCloser(bytes.NewReader(bodyBuf.Bytes()))
			reqClone.ContentLength = int64(bodyBuf.Len())
			router.ServeHTTP(w, reqClone)
			return
		}
		router.ServeHTTP(w, r)
	}))
	defer srv.Close()

	adminCall := func(method, path string, payload interface{}) (int, []byte) {
		t.Helper()
		var body bytes.Buffer
		if payload != nil {
			if err := json.NewEncoder(&body).Encode(payload); err != nil {
				t.Fatalf("encode payload failed: %v", err)
			}
		}
		req, err := http.NewRequest(method, srv.URL+path, &body)
		if err != nil {
			t.Fatalf("NewRequest failed: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminJWT)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("admin http %s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp.StatusCode, out.Bytes()
	}

	// 1. Create remote node & remote inbound (default xtls-rprx-vision flow to prove static relay flow="" is NOT overridden)
	code, rawNode := adminCall(http.MethodPost, "/api/admin/nodes", map[string]interface{}{
		"name":   "US Warp Edge",
		"host":   "198.51.100.20",
		"region": "US",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node expected 201, got %d: %s", code, string(rawNode))
	}
	var created domain.CreateNodeResponse
	if err := json.Unmarshal(rawNode, &created); err != nil {
		t.Fatalf("unmarshal created node: %v", err)
	}

	code, rawRemoteInb := adminCall(http.MethodPost, "/api/inbounds", map[string]interface{}{
		"nodeId":         created.ID,
		"tag":            "edge-vless",
		"port":           443,
		"protocol":       "vless",
		"settingsJson":   `{"decryption":"none","flow":"xtls-rprx-vision"}`,
		"streamSettings": `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc"}}`,
		"enabled":        true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create remote inbound expected 201, got %d: %s", code, string(rawRemoteInb))
	}

	code, rawUser := adminCall(http.MethodPost, "/api/users", map[string]interface{}{
		"email":       "normal@example.com",
		"inboundTags": []string{"edge-vless"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create user expected 201, got %d: %s", code, string(rawUser))
	}

	// Save custom warp-out outbound, routing rule, and DNS on remote node
	code, rawObResp := adminCall(http.MethodPost, fmt.Sprintf("/api/outbounds?nodeId=%d", created.ID), map[string]interface{}{
		"tag":          "warp-out",
		"protocol":     "socks",
		"settingsJson": `{"servers":[{"address":"127.0.0.1","port":40000}]}`,
	})
	if code != http.StatusOK {
		t.Fatalf("save remote outbound expected 200, got %d: %s", code, string(rawObResp))
	}

	code, rawRouteResp := adminCall(http.MethodPost, fmt.Sprintf("/api/routing?nodeId=%d", created.ID), map[string]interface{}{
		"domainStrategy": "IPIfNonMatch",
		"rules": []map[string]interface{}{
			{
				"type":        "field",
				"domain":      []string{"domain:example.org"},
				"outboundTag": "warp-out",
			},
		},
	})
	if code != http.StatusOK {
		t.Fatalf("save remote routing expected 200, got %d: %s", code, string(rawRouteResp))
	}

	code, rawDNSResp := adminCall(http.MethodPost, fmt.Sprintf("/api/dns?nodeId=%d", created.ID), map[string]interface{}{
		"queryStrategy": "UseIPv4",
		"servers":       []interface{}{"1.1.1.1", "8.8.8.8"},
	})
	if code != http.StatusOK {
		t.Fatalf("save remote dns expected 200, got %d: %s", code, string(rawDNSResp))
	}

	// Configure a local Master VLESS outbound (flow: "") pointing to the remote node's Host:Port
	const relayUUID = "11111111-1111-1111-1111-111111111111"
	code, rawLocalOb := adminCall(http.MethodPost, "/api/outbounds?nodeId=0", map[string]interface{}{
		"tag":          "to-us-edge",
		"protocol":     "vless",
		"settingsJson": fmt.Sprintf(`{"vnext":[{"address":"198.51.100.20","port":443,"users":[{"id":%q,"encryption":"none","flow":""}]}]}`, relayUUID),
	})
	if code != http.StatusOK {
		t.Fatalf("save local relay outbound expected 200, got %d: %s", code, string(rawLocalOb))
	}

	// Verify GET /api/config/raw?nodeId=<id> returns read-only compiled preview
	code, rawPreviewBytes := adminCall(http.MethodGet, fmt.Sprintf("/api/config/raw?nodeId=%d", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("get remote config raw expected 200, got %d: %s", code, string(rawPreviewBytes))
	}
	var rawPreview struct {
		Raw      string `json:"raw"`
		ReadOnly bool   `json:"readOnly"`
	}
	if err := json.Unmarshal(rawPreviewBytes, &rawPreview); err != nil {
		t.Fatalf("unmarshal config raw preview: %v", err)
	}
	if !rawPreview.ReadOnly || !strings.Contains(rawPreview.Raw, `"warp-out"`) || !strings.Contains(rawPreview.Raw, relayUUID) {
		t.Fatalf("unexpected remote config preview: readOnly=%v raw=%s", rawPreview.ReadOnly, rawPreview.Raw)
	}

	// Wire real Agent Runner with mockLogCollector
	agentClient, err := agent.NewClient(srv.URL, created.Token, srv.Client())
	if err != nil {
		t.Fatalf("NewClient valid: %v", err)
	}
	agentDir := t.TempDir()
	agentCfgPath := filepath.Join(agentDir, "config.json")
	spool, err := agent.NewSpool(filepath.Join(agentDir, "spool"))
	if err != nil {
		t.Fatalf("NewSpool: %v", err)
	}
	cmdRunner := &mockAgentCommandRunner{}
	agentCfgMgr, err := agent.NewConfigManager(agent.ConfigManagerConfig{
		ConfigPath:    agentCfgPath,
		ServiceName:   "xray",
		ProbeTimeout:  500 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, cmdRunner, &mockAgentProber{})
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	userCtrl := &mockAgentUserController{}
	userSync, err := agent.NewUserSyncer(userCtrl)
	if err != nil {
		t.Fatalf("NewUserSyncer: %v", err)
	}
	trafficCol := &mockAgentTrafficCollector{}
	logCol := &mockAgentLogCollector{
		output: []string{"Nov 19 21:00:01 xray started", "Nov 19 21:00:02 xray ready"},
	}

	runner, err := agent.NewRunner(
		agent.RunnerConfig{AgentVersion: "0.2.0-e2e", Interval: time.Second},
		agentClient,
		spool,
		agentCfgMgr,
		userSync,
		trafficCol,
		agent.NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithLogCollector(logCol)

	ctx := context.Background()

	// 2. First sync: verify persisted config.json contains warp-out, custom routing/DNS, api inbound/rule, and static relay client with empty flow
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("first SyncOnce failed: %v", err)
	}
	cfgBytes, err := os.ReadFile(agentCfgPath)
	if err != nil {
		t.Fatalf("read agent config.json failed: %v", err)
	}
	var diskCfg struct {
		DNS struct {
			QueryStrategy string        `json:"queryStrategy"`
			Servers       []interface{} `json:"servers"`
		} `json:"dns"`
		Inbounds []struct {
			Tag      string `json:"tag"`
			Protocol string `json:"protocol"`
			Settings struct {
				Clients []struct {
					ID    string `json:"id"`
					Flow  string `json:"flow"`
					Email string `json:"email"`
				} `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
		Outbounds []struct {
			Tag      string          `json:"tag"`
			Protocol string          `json:"protocol"`
			Settings json.RawMessage `json:"settings"`
		} `json:"outbounds"`
		Routing struct {
			Rules []struct {
				InboundTag  []string `json:"inboundTag"`
				OutboundTag string   `json:"outboundTag"`
				Domain      []string `json:"domain"`
			} `json:"rules"`
		} `json:"routing"`
	}
	if err := json.Unmarshal(cfgBytes, &diskCfg); err != nil {
		t.Fatalf("unmarshal agent disk config.json: %v", err)
	}

	if diskCfg.DNS.QueryStrategy != "UseIPv4" || len(diskCfg.DNS.Servers) != 2 {
		t.Fatalf("expected custom DNS on remote config, got %+v", diskCfg.DNS)
	}
	var foundAPIInbound, foundStaticRelay bool
	for _, inb := range diskCfg.Inbounds {
		if inb.Tag == "api" {
			foundAPIInbound = true
		}
		if inb.Tag == "edge-vless" {
			for _, cl := range inb.Settings.Clients {
				if cl.ID == relayUUID {
					foundStaticRelay = true
					if cl.Flow != "" {
						t.Fatalf("static relay client must preserve empty flow \"\", got %q", cl.Flow)
					}
					if cl.Email != "relay-auto:to-us-edge@internal" {
						t.Fatalf("unexpected static relay email: %q", cl.Email)
					}
				}
			}
		}
	}
	if !foundAPIInbound || !foundStaticRelay {
		t.Fatalf("missing api inbound (%v) or static relay client (%v) in %s", foundAPIInbound, foundStaticRelay, string(cfgBytes))
	}

	var foundWarpOut, foundDirect, foundBlock bool
	for _, ob := range diskCfg.Outbounds {
		if len(ob.Settings) > 0 {
			var sm map[string]interface{}
			if err := json.Unmarshal(ob.Settings, &sm); err == nil {
				for k := range sm {
					if strings.EqualFold(k, "vnext") || strings.EqualFold(k, "servers") {
						t.Fatalf("agent config outbound %q still contains legacy key %q: %s", ob.Tag, k, string(ob.Settings))
					}
				}
			}
		}
		switch ob.Tag {
		case "warp-out":
			foundWarpOut = true
			var warp map[string]interface{}
			if err := json.Unmarshal(ob.Settings, &warp); err != nil {
				t.Fatalf("unmarshal warp-out settings failed: %v", err)
			}
			if warp["address"] != "127.0.0.1" || int(warp["port"].(float64)) != 40000 {
				t.Fatalf("expected flattened warp-out address/port, got %+v", warp)
			}
		case "direct":
			foundDirect = true
		case "block":
			foundBlock = true
		}
	}
	if !foundWarpOut || !foundDirect || !foundBlock {
		t.Fatalf("expected warp-out, direct, block outbounds, got %+v", diskCfg.Outbounds)
	}

	if len(diskCfg.Routing.Rules) < 2 ||
		len(diskCfg.Routing.Rules[0].InboundTag) != 1 || diskCfg.Routing.Rules[0].InboundTag[0] != "api" || diskCfg.Routing.Rules[0].OutboundTag != "api" {
		t.Fatalf("expected Layer 1 api -> api rule first, got %+v", diskCfg.Routing.Rules)
	}
	if diskCfg.Routing.Rules[1].OutboundTag != "warp-out" || len(diskCfg.Routing.Rules[1].Domain) == 0 || diskCfg.Routing.Rules[1].Domain[0] != "domain:example.org" {
		t.Fatalf("expected custom warp-out rule second, got %+v", diskCfg.Routing.Rules)
	}

	// Verify BuildRemoteNodeUsers excluded static relay client, and subsequent user add/delete never removes it
	code, rawExtraUser := adminCall(http.MethodPost, "/api/users", map[string]interface{}{
		"email":       "extra@example.com",
		"inboundTags": []string{"edge-vless"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create extra user expected 201, got %d: %s", code, string(rawExtraUser))
	}
	var extraUser domain.User
	_ = json.Unmarshal(rawExtraUser, &extraUser)

	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("add user SyncOnce failed: %v", err)
	}
	code, _ = adminCall(http.MethodDelete, fmt.Sprintf("/api/users/%d", extraUser.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("delete extra user expected 200, got %d", code)
	}
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("delete user SyncOnce failed: %v", err)
	}
	userCtrl.mu.Lock()
	for _, added := range userCtrl.added {
		if strings.Contains(added.Email, "relay-auto") || added.UUID == relayUUID {
			userCtrl.mu.Unlock()
			t.Fatalf("BuildRemoteNodeUsers must not emit static relay client: %+v", added)
		}
	}
	for _, removed := range userCtrl.removed {
		if strings.Contains(removed, "relay-auto") {
			userCtrl.mu.Unlock()
			t.Fatalf("UserSyncer must never remove static relay client: %q", removed)
		}
	}
	userCtrl.mu.Unlock()

	// 3. Async on-demand remote log retrieval + immediate POST /api/agent/commands/:id/result + no duplicate traffic accounting
	trafficCol.push(&agent.TrafficBatch{
		BatchID: "fullcfg-batch-1",
		Users: []agent.UserTrafficDelta{
			{Email: "normal@example.com", UpBytes: 500, DownBytes: 700},
		},
		Inbounds: []agent.InboundTrafficDelta{
			{Tag: "edge-vless", UpBytes: 500, DownBytes: 700},
		},
	})

	spyMu.Lock()
	syncRequests = nil
	spyMu.Unlock()

	// Admin requests remote logs -> immediately returns 200 OK with pending=true and commandId
	logStatus, logBody := adminCall(http.MethodGet, fmt.Sprintf("/api/logs?nodeId=%d&service=xray&lines=50&refresh=true", created.ID), nil)
	if logStatus != http.StatusOK {
		t.Fatalf("GET /api/logs remote expected 200, got %d: %s", logStatus, string(logBody))
	}
	var logPayload service.RemoteNodeLogsResponse
	if err := json.Unmarshal(logBody, &logPayload); err != nil {
		t.Fatalf("unmarshal remote logs response: %v", err)
	}
	if logPayload.NodeID != created.ID || logPayload.Service != "xray" || logPayload.Cached || !logPayload.Pending || logPayload.CommandID == "" || logPayload.Status != domain.NodeCommandStatusQueued {
		t.Fatalf("unexpected async remote logs enqueue payload: %+v", logPayload)
	}

	// Single Agent SyncOnce receives command, executes asynchronously, and POSTs /api/agent/commands/:id/result
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("log-cycle SyncOnce failed: %v", err)
	}
	runner.WaitCommands()

	if logCol.callCount() != 1 {
		t.Fatalf("expected LogCollector to be called once, got %d", logCol.callCount())
	}

	// Admin polls GET /api/admin/nodes/:id/commands/:commandId -> succeeded with collected lines
	cmdStatus, cmdBody := adminCall(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d/commands/%s", created.ID, logPayload.CommandID), nil)
	if cmdStatus != http.StatusOK {
		t.Fatalf("GET command status expected 200, got %d: %s", cmdStatus, string(cmdBody))
	}
	var cmdSnap service.NodeCommandSnapshot
	if err := json.Unmarshal(cmdBody, &cmdSnap); err != nil {
		t.Fatalf("unmarshal command snapshot: %v", err)
	}
	if cmdSnap.Status != domain.NodeCommandStatusSucceeded || cmdSnap.Type != domain.NodeCommandTypeLogTail || cmdSnap.LogResult == nil {
		t.Fatalf("unexpected completed log command snapshot: %+v", cmdSnap)
	}
	if len(cmdSnap.LogResult.Lines) != 2 || cmdSnap.LogResult.Lines[0] != "Nov 19 21:00:01 xray started" {
		t.Fatalf("unexpected remote log lines: %+v", cmdSnap.LogResult.Lines)
	}

	// Verify only 1 /api/agent/sync occurred (result was reported via /api/agent/commands/:id/result, not a redundant sync)
	spyMu.Lock()
	capturedReqs := append([]agent.SyncRequest(nil), syncRequests...)
	spyMu.Unlock()
	if len(capturedReqs) != 1 {
		t.Fatalf("expected exactly 1 /api/agent/sync request in log cycle, got %d", len(capturedReqs))
	}

	// Verify traffic was counted strictly once
	code, rawNodeStats := adminCall(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("get node stats expected 200, got %d", code)
	}
	var nodeStats domain.Node
	_ = json.Unmarshal(rawNodeStats, &nodeStats)
	if nodeStats.XrayUpBytes != 500 || nodeStats.XrayDownBytes != 700 {
		t.Fatalf("expected node xray traffic 500/700 (counted once), got up=%d down=%d", nodeStats.XrayUpBytes, nodeStats.XrayDownBytes)
	}

	// Verify 30s cache hit without calling LogCollector again, and invalid service returns 400
	code, cachedBody := adminCall(http.MethodGet, fmt.Sprintf("/api/logs?nodeId=%d&service=xray&lines=50", created.ID), nil)
	if code != http.StatusOK {
		t.Fatalf("cached GET /api/logs expected 200, got %d", code)
	}
	var cachedPayload service.RemoteNodeLogsResponse
	_ = json.Unmarshal(cachedBody, &cachedPayload)
	if !cachedPayload.Cached || cachedPayload.Pending || len(cachedPayload.Lines) != 2 || logCol.callCount() != 1 {
		t.Fatalf("expected cache hit with 1 collector call, got cached=%v pending=%v calls=%d", cachedPayload.Cached, cachedPayload.Pending, logCol.callCount())
	}

	code, _ = adminCall(http.MethodGet, fmt.Sprintf("/api/logs?nodeId=%d&service=bash&lines=50", created.ID), nil)
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid log service, got %d", code)
	}
}

type mockAgentGeoDataUpdater struct {
	mu          sync.Mutex
	calls       int
	geoipSize   int64
	geositeSize int64
	delay       time.Duration
	err         error
}

func (u *mockAgentGeoDataUpdater) Update(_ context.Context) (int64, int64, error) {
	if u.delay > 0 {
		time.Sleep(u.delay)
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	if u.err != nil {
		return 0, 0, u.err
	}
	return u.geoipSize, u.geositeSize, nil
}

func (u *mockAgentGeoDataUpdater) callCount() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.calls
}

func TestMasterAgent_E2E_SyncStatusAckAndRemoteGeoUpdate(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "e2e_polish.db")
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
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	auditLogRepo := repository.NewGormAuditLogRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	masterCfgPath := filepath.Join(t.TempDir(), "master_xray.json")
	if err := os.WriteFile(masterCfgPath, []byte(`{"inbounds":[],"outbounds":[{"tag":"direct","protocol":"freedom"}],"routing":{"domainStrategy":"IPIfNonMatch","rules":[]}}`), 0644); err != nil {
		t.Fatalf("seed master config failed: %v", err)
	}
	masterConfigMgr := xray.NewConfigManager(masterCfgPath, "")

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)
	configSvc := service.NewConfigService(masterConfigMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc).
		WithNodeRepo(nodeRepo)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc).
		WithNodeCacheInvalidator(nodeSvc)
	auditSvc := service.NewAuditLogService(auditLogRepo)

	jwtSecret := "e2e-polish-jwt-secret"
	adminJWT, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	handlers := &deliveryHTTP.Handlers{
		Sub:       deliveryHTTP.NewSubHandler(nil),
		User:      deliveryHTTP.NewUserHandler(userSvc, nil, auditSvc),
		Inbound:   deliveryHTTP.NewInboundHandler(configSvc, auditSvc),
		Outbound:  deliveryHTTP.NewOutboundHandler(configSvc, auditSvc),
		Routing:   deliveryHTTP.NewRoutingHandler(configSvc, auditSvc),
		DNS:       deliveryHTTP.NewDNSHandler(configSvc),
		Config:    deliveryHTTP.NewConfigHandler(configSvc, auditSvc),
		GeoData:   deliveryHTTP.NewGeoDataHandler(nil).WithNodeService(nodeSvc),
		Node:      deliveryHTTP.NewNodeHandler(nodeSvc, auditSvc),
		Agent:     deliveryHTTP.NewAgentHandler(nodeSvc),
		AgentAuth: deliveryHTTP.AgentAuth(nodeSvc),
	}
	router := deliveryHTTP.SetupRouter(handlers, jwtSecret, nil)

	var (
		spyMu        sync.Mutex
		syncRequests []agent.SyncRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/agent/sync" {
			var bodyBuf bytes.Buffer
			_, _ = bodyBuf.ReadFrom(r.Body)
			_ = r.Body.Close()
			var decoded agent.SyncRequest
			if err := json.Unmarshal(bodyBuf.Bytes(), &decoded); err == nil {
				spyMu.Lock()
				syncRequests = append(syncRequests, decoded)
				spyMu.Unlock()
			}
			reqClone := r.Clone(r.Context())
			reqClone.Body = io.NopCloser(bytes.NewReader(bodyBuf.Bytes()))
			reqClone.ContentLength = int64(bodyBuf.Len())
			router.ServeHTTP(w, reqClone)
			return
		}
		router.ServeHTTP(w, r)
	}))
	defer srv.Close()

	adminCall := func(method, path string, payload interface{}) (int, []byte) {
		t.Helper()
		var body bytes.Buffer
		if payload != nil {
			if err := json.NewEncoder(&body).Encode(payload); err != nil {
				t.Fatalf("encode payload failed: %v", err)
			}
		}
		req, err := http.NewRequest(method, srv.URL+path, &body)
		if err != nil {
			t.Fatalf("NewRequest failed: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminJWT)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("admin http %s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp.StatusCode, out.Bytes()
	}

	findNodeFromList := func(nodeID uint) domain.Node {
		t.Helper()
		code, raw := adminCall(http.MethodGet, "/api/admin/nodes", nil)
		if code != http.StatusOK {
			t.Fatalf("GET /api/admin/nodes expected 200, got %d: %s", code, string(raw))
		}
		var nodes []domain.Node
		if err := json.Unmarshal(raw, &nodes); err != nil {
			t.Fatalf("unmarshal nodes list: %v", err)
		}
		for _, n := range nodes {
			if n.ID == nodeID {
				return n
			}
		}
		t.Fatalf("node %d not found in GET /api/admin/nodes", nodeID)
		return domain.Node{}
	}

	// Provision remote node, inbound, and user.
	code, rawNode := adminCall(http.MethodPost, "/api/admin/nodes", map[string]interface{}{
		"name":   "Polish E2E Edge",
		"host":   "198.51.100.30",
		"region": "SG",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node expected 201, got %d: %s", code, string(rawNode))
	}
	var created domain.CreateNodeResponse
	if err := json.Unmarshal(rawNode, &created); err != nil {
		t.Fatalf("unmarshal created node: %v", err)
	}

	code, rawRemoteInb := adminCall(http.MethodPost, "/api/inbounds", map[string]interface{}{
		"nodeId":         created.ID,
		"tag":            "edge-vless",
		"port":           443,
		"protocol":       "vless",
		"streamSettings": `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc"}}`,
		"enabled":        true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create remote inbound expected 201, got %d: %s", code, string(rawRemoteInb))
	}

	code, rawUser := adminCall(http.MethodPost, "/api/users", map[string]interface{}{
		"email":       "polish@example.com",
		"inboundTags": []string{"edge-vless"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create user expected 201, got %d: %s", code, string(rawUser))
	}

	// Wire real Agent Runner with mock GeoDataUpdater.
	agentClient, err := agent.NewClient(srv.URL, created.Token, srv.Client())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	agentDir := t.TempDir()
	agentCfgMgr, err := agent.NewConfigManager(agent.ConfigManagerConfig{
		ConfigPath:    filepath.Join(agentDir, "config.json"),
		ServiceName:   "xray",
		ProbeTimeout:  500 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &mockAgentCommandRunner{}, &mockAgentProber{})
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	spool, err := agent.NewSpool(filepath.Join(agentDir, "spool"))
	if err != nil {
		t.Fatalf("NewSpool: %v", err)
	}
	userSync, err := agent.NewUserSyncer(&mockAgentUserController{})
	if err != nil {
		t.Fatalf("NewUserSyncer: %v", err)
	}
	trafficCol := &mockAgentTrafficCollector{}
	geoUpdater := &mockAgentGeoDataUpdater{
		geoipSize:   10485760,
		geositeSize: 5242880,
		delay:       10 * time.Millisecond,
	}

	runner, err := agent.NewRunner(
		agent.RunnerConfig{AgentVersion: "0.3.0-e2e", Interval: time.Second},
		agentClient,
		spool,
		agentCfgMgr,
		userSync,
		trafficCol,
		agent.NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithGeoDataUpdater(geoUpdater)

	ctx := context.Background()

	// 1. Initial sync -> GET /api/admin/nodes reports configSyncStatus == "synced".
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("initial SyncOnce failed: %v", err)
	}
	node1 := findNodeFromList(created.ID)
	if node1.ConfigSyncStatus != domain.NodeSyncStatusSynced || node1.ExpectedConfigHash == "" || node1.LastConfigHash != node1.ExpectedConfigHash {
		t.Fatalf("expected initial configSyncStatus=synced with matching hashes, got status=%q expected=%q last=%q",
			node1.ConfigSyncStatus, node1.ExpectedConfigHash, node1.LastConfigHash)
	}

	// 2. Modify remote node outbound -> immediately pending and expectedConfigHash != lastConfigHash.
	code, rawObResp := adminCall(http.MethodPost, fmt.Sprintf("/api/outbounds?nodeId=%d", created.ID), map[string]interface{}{
		"tag":          "socks-out",
		"protocol":     "socks",
		"settingsJson": `{"servers":[{"address":"127.0.0.1","port":40000}]}`,
	})
	if code != http.StatusOK {
		t.Fatalf("save remote outbound expected 200, got %d: %s", code, string(rawObResp))
	}
	node2 := findNodeFromList(created.ID)
	if node2.ConfigSyncStatus != domain.NodeSyncStatusPending || node2.ExpectedConfigHash == "" || node2.ExpectedConfigHash == node2.LastConfigHash {
		t.Fatalf("expected configSyncStatus=pending with diverged hashes after outbound edit, got status=%q expected=%q last=%q",
			node2.ConfigSyncStatus, node2.ExpectedConfigHash, node2.LastConfigHash)
	}

	// 3. Single Runner.SyncOnce with traffic batch -> applies config, sends lightweight ack -> synced immediately and traffic counted once.
	trafficCol.push(&agent.TrafficBatch{
		BatchID: "polish-batch-1",
		Users: []agent.UserTrafficDelta{
			{Email: "polish@example.com", UpBytes: 2048, DownBytes: 4096},
		},
		Inbounds: []agent.InboundTrafficDelta{
			{Tag: "edge-vless", UpBytes: 2048, DownBytes: 4096},
		},
	})
	spyMu.Lock()
	syncRequests = nil
	spyMu.Unlock()

	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("outbound update SyncOnce failed: %v", err)
	}
	node3 := findNodeFromList(created.ID)
	if node3.ConfigSyncStatus != domain.NodeSyncStatusSynced || node3.LastConfigHash != node2.ExpectedConfigHash {
		t.Fatalf("expected immediate synced status after single SyncOnce ack, got status=%q last=%q expected=%q",
			node3.ConfigSyncStatus, node3.LastConfigHash, node2.ExpectedConfigHash)
	}
	if node3.XrayUpBytes != 2048 || node3.XrayDownBytes != 4096 {
		t.Fatalf("expected node xray traffic 2048/4096 (counted once), got up=%d down=%d", node3.XrayUpBytes, node3.XrayDownBytes)
	}

	code, rawUsers := adminCall(http.MethodGet, "/api/users", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/users expected 200, got %d", code)
	}
	var listedUsers []domain.User
	_ = json.Unmarshal(rawUsers, &listedUsers)
	if len(listedUsers) != 1 || listedUsers[0].UpBytes != 2048 || listedUsers[0].DownBytes != 4096 {
		t.Fatalf("expected user traffic 2048/4096 (counted once), got %+v", listedUsers)
	}

	spyMu.Lock()
	step3Reqs := append([]agent.SyncRequest(nil), syncRequests...)
	syncRequests = nil
	spyMu.Unlock()
	if len(step3Reqs) != 2 {
		t.Fatalf("expected 2 sync requests in step 3 (heartbeat+batch, then lightweight ack), got %d", len(step3Reqs))
	}
	if step3Reqs[1].HostMetrics != nil || step3Reqs[1].TrafficBatch != nil || step3Reqs[1].ConfigHash != node2.ExpectedConfigHash {
		t.Fatalf("expected lightweight config ack with nil metrics/batch and new hash %q, got %+v", node2.ExpectedConfigHash, step3Reqs[1])
	}

	// 4. Async POST /api/geodata/update?nodeId=<id> (202 Accepted) + Runner.SyncOnce + immediate command result POST + admin poll
	trafficCol.push(&agent.TrafficBatch{
		BatchID: "polish-batch-2",
		Users: []agent.UserTrafficDelta{
			{Email: "polish@example.com", UpBytes: 300, DownBytes: 700},
		},
		Inbounds: []agent.InboundTrafficDelta{
			{Tag: "edge-vless", UpBytes: 300, DownBytes: 700},
		},
	})

	geoStatus, geoBody := adminCall(http.MethodPost, fmt.Sprintf("/api/geodata/update?nodeId=%d", created.ID), nil)
	if geoStatus != http.StatusAccepted {
		t.Fatalf("POST /api/geodata/update?nodeId=%d expected 202, got %d: %s", created.ID, geoStatus, string(geoBody))
	}
	var geoPayload service.RemoteGeoUpdateResponse
	if err := json.Unmarshal(geoBody, &geoPayload); err != nil {
		t.Fatalf("unmarshal remote geodata response: %v", err)
	}
	if !geoPayload.Pending || geoPayload.NodeID != created.ID || geoPayload.CommandID == "" || geoPayload.Status != domain.NodeCommandStatusQueued {
		t.Fatalf("unexpected remote geodata enqueue response: %+v", geoPayload)
	}

	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("geo-cycle SyncOnce failed: %v", err)
	}
	runner.WaitCommands()

	if geoUpdater.callCount() != 1 {
		t.Fatalf("expected GeoDataUpdater called once, got %d", geoUpdater.callCount())
	}

	// Admin polls command status -> succeeded with geoResult
	pollCode, pollBody := adminCall(http.MethodGet, fmt.Sprintf("/api/admin/nodes/%d/commands/%s", created.ID, geoPayload.CommandID), nil)
	if pollCode != http.StatusOK {
		t.Fatalf("GET geo command status expected 200, got %d: %s", pollCode, string(pollBody))
	}
	var geoSnap service.NodeCommandSnapshot
	if err := json.Unmarshal(pollBody, &geoSnap); err != nil {
		t.Fatalf("unmarshal geo command snapshot: %v", err)
	}
	if geoSnap.Status != domain.NodeCommandStatusSucceeded || geoSnap.Type != domain.NodeCommandTypeGeoDataUpdate || geoSnap.GeoResult == nil ||
		geoSnap.GeoResult.GeoIPSize != 10485760 || geoSnap.GeoResult.GeoSiteSize != 5242880 || geoSnap.GeoResult.DurationMs < 5 || geoSnap.GeoResult.UpdatedAt == "" {
		t.Fatalf("unexpected completed geo command snapshot: %+v", geoSnap)
	}

	spyMu.Lock()
	step4Reqs := append([]agent.SyncRequest(nil), syncRequests...)
	spyMu.Unlock()
	if len(step4Reqs) != 1 {
		t.Fatalf("expected exactly 1 /api/agent/sync in geo cycle, got %d", len(step4Reqs))
	}

	// Traffic must be 2048+300 = 2348 and 4096+700 = 4796 (counted strictly once per batch).
	node4 := findNodeFromList(created.ID)
	if node4.XrayUpBytes != 2348 || node4.XrayDownBytes != 4796 {
		t.Fatalf("expected node xray traffic 2348/4796 (no recount on geo ack), got up=%d down=%d", node4.XrayUpBytes, node4.XrayDownBytes)
	}
	code, rawUsers4 := adminCall(http.MethodGet, "/api/users", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/users expected 200, got %d", code)
	}
	var users4 []domain.User
	_ = json.Unmarshal(rawUsers4, &users4)
	if len(users4) != 1 || users4[0].UpBytes != 2348 || users4[0].DownBytes != 4796 {
		t.Fatalf("expected user traffic 2348/4796 (no recount on geo ack), got %+v", users4)
	}
}

type e2eLocalHandlerServer struct {
	proto.UnimplementedHandlerServiceServer
	mu         sync.Mutex
	localTags  map[string]bool
	calledTags []string
}

func (s *e2eLocalHandlerServer) AlterInbound(ctx context.Context, req *proto.AlterInboundRequest) (*proto.AlterInboundResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calledTags = append(s.calledTags, req.GetTag())
	if !s.localTags[req.GetTag()] {
		return nil, status.Errorf(codes.Unknown, "app/proxyman/command: failed to get handler: handler not found: %s", req.GetTag())
	}
	return &proto.AlterInboundResponse{}, nil
}

func TestAgentE2E_NonNilXrayManager_LocalAndRemoteInboundCoexistence(t *testing.T) {
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	grpcSrv := grpc.NewServer()
	fakeXray := &e2eLocalHandlerServer{
		localTags: map[string]bool{"local-vless": true},
	}
	proto.RegisterHandlerServiceServer(grpcSrv, fakeXray)
	go func() { _ = grpcSrv.Serve(lis) }()
	defer grpcSrv.Stop()

	dbPath := filepath.Join(t.TempDir(), "e2e_non_nil_xray.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	nodeRepo := repository.NewNodeRepository(db)
	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	masterConfigMgr := xray.NewConfigManager(filepath.Join(t.TempDir(), "master_xray.json"), "")
	grpcClient := xray.NewGRPCClient(lis.Addr().String())
	defer func() { _ = grpcClient.Close() }()
	xrayMgr := xray.NewManager(grpcClient, masterConfigMgr, nil, inboundRepo)

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)
	configSvc := service.NewConfigService(masterConfigMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc).
		WithNodeRepo(nodeRepo)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, xrayMgr, configSvc).
		WithNodeCacheInvalidator(nodeSvc)

	ctx := context.Background()
	node, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "JP Edge",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   0,
		Tag:      "local-vless",
		Port:     18441,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create local inbound failed: %v", err)
	}
	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   node.ID,
		Tag:      "remote-jp-vless",
		Port:     18442,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create remote inbound failed: %v", err)
	}

	// 1. CreateUser with both local + remote inbounds
	createdUser, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "coexist@example.com",
		InboundTags: []string{"local-vless", "remote-jp-vless"},
		TotalBytes:  10 * 1024 * 1024 * 1024,
	})
	if err != nil {
		t.Fatalf("CreateUser failed with local+remote coexistence: %v", err)
	}

	// 2. UpdateUser
	if _, err := userSvc.UpdateUser(ctx, createdUser.ID, domain.UpdateUserDTO{
		TotalBytes:  20 * 1024 * 1024 * 1024,
		InboundTags: []string{"local-vless", "remote-jp-vless"},
	}); err != nil {
		t.Fatalf("UpdateUser failed: %v", err)
	}

	// 3. ResetTraffic
	if err := userSvc.ResetTraffic(ctx, createdUser.ID); err != nil {
		t.Fatalf("ResetTraffic failed: %v", err)
	}

	// 4. ResetSubToken
	if _, err := userSvc.ResetSubToken(ctx, createdUser.ID); err != nil {
		t.Fatalf("ResetSubToken failed: %v", err)
	}

	// 5. DeleteUser
	if err := userSvc.DeleteUser(ctx, createdUser.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}

	fakeXray.mu.Lock()
	defer fakeXray.mu.Unlock()
	if len(fakeXray.calledTags) == 0 {
		t.Fatalf("expected local gRPC calls for local-vless, got none")
	}
	for _, tag := range fakeXray.calledTags {
		if tag != "local-vless" {
			t.Fatalf("local Xray gRPC must NEVER be called for remote tag %q (all calls: %v)", tag, fakeXray.calledTags)
		}
	}
}

type callbackAgentCommandRunner struct {
	fn func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (c *callbackAgentCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if c.fn != nil {
		return c.fn(ctx, name, args...)
	}
	return []byte("ok"), nil
}

type liveXrayGRPCSimulator struct {
	proto.UnimplementedHandlerServiceServer
	proto.UnimplementedStatsServiceServer

	mu         sync.Mutex
	uptime     atomic.Uint32
	usersByTag map[string]map[string]*proto.User
}

func newLiveXrayGRPCSimulator() *liveXrayGRPCSimulator {
	sim := &liveXrayGRPCSimulator{
		usersByTag: make(map[string]map[string]*proto.User),
	}
	sim.uptime.Store(100)
	return sim
}

func (s *liveXrayGRPCSimulator) reloadFromDisk(cfgPath string) {
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return
	}
	var doc struct {
		Inbounds []struct {
			Tag      string `json:"tag"`
			Protocol string `json:"protocol"`
			Settings struct {
				Method  string `json:"method"`
				Clients []struct {
					ID       string `json:"id"`
					Password string `json:"password"`
					Flow     string `json:"flow"`
					Email    string `json:"email"`
				} `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return
	}

	next := make(map[string]map[string]*proto.User)
	for _, ib := range doc.Inbounds {
		if ib.Tag == "" || ib.Tag == "api" {
			continue
		}
		m := make(map[string]*proto.User)
		for _, cl := range ib.Settings.Clients {
			uid := cl.ID
			if uid == "" {
				uid = cl.Password
			}
			domInb := &domain.Inbound{
				Tag:      ib.Tag,
				Protocol: ib.Protocol,
			}
			if cl.Flow != "" {
				domInb.StreamSettings = `{"network":"tcp","security":"tls"}`
			}
			if ib.Settings.Method != "" {
				domInb.SettingsJSON = fmt.Sprintf(`{"method":%q}`, ib.Settings.Method)
			}
			accMsg, accErr := xrayrpc.BuildAccountMessage(domInb, &domain.User{
				Email: cl.Email,
				UUID:  uid,
				Flow:  cl.Flow,
			})
			if accErr != nil {
				continue
			}
			m[cl.Email] = &proto.User{
				Level:   0,
				Email:   cl.Email,
				Account: accMsg,
			}
		}
		next[ib.Tag] = m
	}

	s.mu.Lock()
	s.usersByTag = next
	s.mu.Unlock()
}

func (s *liveXrayGRPCSimulator) AlterInbound(_ context.Context, req *proto.AlterInboundRequest) (*proto.AlterInboundResponse, error) {
	inst, err := req.GetOperation().GetInstance()
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decode op: %v", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tagUsers, ok := s.usersByTag[req.GetTag()]
	if !ok {
		return nil, status.Errorf(codes.Unknown, "app/proxyman/command: handler not found: %s", req.GetTag())
	}

	switch op := inst.(type) {
	case *proto.AddUserOperation:
		u := op.GetUser()
		if _, exists := tagUsers[u.GetEmail()]; exists {
			return nil, status.Errorf(codes.Unknown, "User %s already exists.", u.GetEmail())
		}
		tagUsers[u.GetEmail()] = protobuf.Clone(u).(*proto.User)
	case *proto.RemoveUserOperation:
		if _, exists := tagUsers[op.GetEmail()]; !exists {
			return nil, status.Errorf(codes.Unknown, "User %s not found.", op.GetEmail())
		}
		delete(tagUsers, op.GetEmail())
	default:
		return nil, status.Errorf(codes.InvalidArgument, "unsupported op %T", inst)
	}
	return &proto.AlterInboundResponse{}, nil
}

func (s *liveXrayGRPCSimulator) GetInboundUsers(_ context.Context, req *proto.GetInboundUserRequest) (*proto.GetInboundUserResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tagUsers, ok := s.usersByTag[req.GetTag()]
	if !ok {
		return nil, status.Errorf(codes.Unknown, "app/proxyman/command: handler not found: %s", req.GetTag())
	}
	out := make([]*proto.User, 0, len(tagUsers))
	for _, u := range tagUsers {
		out = append(out, protobuf.Clone(u).(*proto.User))
	}
	return &proto.GetInboundUserResponse{Users: out}, nil
}

func (s *liveXrayGRPCSimulator) QueryStats(_ context.Context, _ *proto.QueryStatsRequest) (*proto.QueryStatsResponse, error) {
	return &proto.QueryStatsResponse{}, nil
}

func (s *liveXrayGRPCSimulator) GetSysStats(_ context.Context, _ *proto.SysStatsRequest) (*proto.SysStatsResponse, error) {
	return &proto.SysStatsResponse{Uptime: s.uptime.Load()}, nil
}

func (s *liveXrayGRPCSimulator) liveEmails(tag string) map[string]bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]bool)
	for email := range s.usersByTag[tag] {
		out[email] = true
	}
	return out
}

func TestMasterAgent_E2E_DiskPersistAndRuntimeSelfHeal(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "e2e_ssot.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	nodeRepo := repository.NewNodeRepository(db)
	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	snapshotRepo := repository.NewGormConfigSnapshotRepository(db)
	auditLogRepo := repository.NewGormAuditLogRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	masterConfigMgr := xray.NewConfigManager(filepath.Join(t.TempDir(), "master_xray.json"), "")

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)
	configSvc := service.NewConfigService(masterConfigMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc).
		WithNodeRepo(nodeRepo)
	nodeSvc.WithLocalOutboundsProvider(func(ctx context.Context) ([]domain.Outbound, error) {
		return configSvc.ListOutbounds(ctx)
	})
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc).
		WithNodeCacheInvalidator(nodeSvc)
	auditSvc := service.NewAuditLogService(auditLogRepo)

	jwtSecret := "e2e-ssot-jwt-secret"
	adminJWT, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}

	handlers := &deliveryHTTP.Handlers{
		Sub:       deliveryHTTP.NewSubHandler(nil),
		User:      deliveryHTTP.NewUserHandler(userSvc, nil, auditSvc),
		Inbound:   deliveryHTTP.NewInboundHandler(configSvc, auditSvc),
		Outbound:  deliveryHTTP.NewOutboundHandler(configSvc, auditSvc),
		Node:      deliveryHTTP.NewNodeHandler(nodeSvc, auditSvc),
		Agent:     deliveryHTTP.NewAgentHandler(nodeSvc),
		AgentAuth: deliveryHTTP.AgentAuth(nodeSvc),
	}
	router := deliveryHTTP.SetupRouter(handlers, jwtSecret, nil)
	srv := httptest.NewServer(router)
	defer srv.Close()

	adminCall := func(method, path string, payload interface{}) (int, []byte) {
		t.Helper()
		var body bytes.Buffer
		if payload != nil {
			_ = json.NewEncoder(&body).Encode(payload)
		}
		req, _ := http.NewRequest(method, srv.URL+path, &body)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+adminJWT)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("admin http %s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp.StatusCode, out.Bytes()
	}

	// Provision node + local relay outbound + remote VLESS & Trojan (with fixed password) inbounds + alice.
	code, rawNode := adminCall(http.MethodPost, "/api/admin/nodes", map[string]interface{}{
		"name": "SSOT Node", "host": "127.0.0.1", "region": "US",
	})
	if code != http.StatusCreated {
		t.Fatalf("create node failed (%d): %s", code, string(rawNode))
	}
	var created domain.CreateNodeResponse
	_ = json.Unmarshal(rawNode, &created)

	relayUUID := "99999999-8888-7777-6666-555555555555"
	if code, raw := adminCall(http.MethodPost, "/api/outbounds?nodeId=0", map[string]interface{}{
		"tag":          "to-us-edge",
		"protocol":     "vless",
		"settingsJson": fmt.Sprintf(`{"vnext":[{"address":"127.0.0.1","port":14443,"users":[{"id":%q,"encryption":"none"}]}]}`, relayUUID),
	}); code != http.StatusOK {
		t.Fatalf("save local relay outbound expected 200, got %d: %s", code, string(raw))
	}
	if code, raw := adminCall(http.MethodPost, "/api/inbounds", map[string]interface{}{
		"nodeId":   created.ID,
		"tag":      "edge-vless",
		"port":     14443,
		"protocol": "vless",
		"enabled":  true,
	}); code != http.StatusCreated {
		t.Fatalf("create edge-vless failed (%d): %s", code, string(raw))
	}
	if code, raw := adminCall(http.MethodPost, "/api/inbounds", map[string]interface{}{
		"nodeId":       created.ID,
		"tag":          "edge-trojan",
		"port":         14444,
		"protocol":     "trojan",
		"settingsJson": `{"password":"fixed-trojan-password"}`,
		"enabled":      true,
	}); code != http.StatusCreated {
		t.Fatalf("create edge-trojan failed (%d): %s", code, string(raw))
	}
	if code, raw := adminCall(http.MethodPost, "/api/users", map[string]interface{}{
		"email":       "alice@example.com",
		"inboundTags": []string{"edge-vless", "edge-trojan"},
	}); code != http.StatusCreated {
		t.Fatalf("create alice failed (%d): %s", code, string(raw))
	}

	// Start real loopback gRPC server wired to XrayGRPCAdapter.
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen tcp failed: %v", err)
	}
	grpcSrv := grpc.NewServer()
	sim := newLiveXrayGRPCSimulator()
	proto.RegisterHandlerServiceServer(grpcSrv, sim)
	proto.RegisterStatsServiceServer(grpcSrv, sim)
	go func() { _ = grpcSrv.Serve(lis) }()
	defer grpcSrv.Stop()

	grpcClient := xray.NewGRPCClient(lis.Addr().String())
	defer func() { _ = grpcClient.Close() }()
	grpcAdapter, err := agent.NewXrayGRPCAdapter(grpcClient)
	if err != nil {
		t.Fatalf("NewXrayGRPCAdapter: %v", err)
	}

	agentDir := t.TempDir()
	agentCfgPath := filepath.Join(agentDir, "config.json")
	spoolDir := filepath.Join(agentDir, "spool")

	var reloadCalls atomic.Int32
	cmdRunner := &callbackAgentCommandRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name == "systemctl" {
				reloadCalls.Add(1)
				sim.reloadFromDisk(agentCfgPath)
			}
			return []byte("ok"), nil
		},
	}

	agentClient, _ := agent.NewClient(srv.URL, created.Token, srv.Client())
	spool, _ := agent.NewSpool(spoolDir)
	cfgMgr, _ := agent.NewConfigManager(agent.ConfigManagerConfig{
		ConfigPath:    agentCfgPath,
		ProbeTimeout:  300 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, cmdRunner, grpcAdapter)
	userSync, _ := agent.NewUserSyncer(grpcAdapter)
	runner, _ := agent.NewRunner(agent.RunnerConfig{AgentVersion: "2.0.0"}, agentClient, spool, cfgMgr, userSync, grpcAdapter, agent.NewMetricsCollector())

	ctx := context.Background()

	// 1. Initial sync -> Apply (reload=1).
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("initial SyncOnce failed: %v", err)
	}
	if reloadCalls.Load() != 1 {
		t.Fatalf("expected 1 reload on initial Apply, got %d", reloadCalls.Load())
	}

	// 2. Add bob@example.com on Master -> ConfigUnchanged=true -> Persist updates disk config.json (0 reloads!) + gRPC adds bob.
	code, rawBob := adminCall(http.MethodPost, "/api/users", map[string]interface{}{
		"email":       "bob@example.com",
		"inboundTags": []string{"edge-vless", "edge-trojan"},
	})
	if code != http.StatusCreated {
		t.Fatalf("create bob failed (%d): %s", code, string(rawBob))
	}
	var bobUser domain.User
	_ = json.Unmarshal(rawBob, &bobUser)

	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("bob add SyncOnce failed: %v", err)
	}
	if reloadCalls.Load() != 1 {
		t.Fatalf("expected 0 extra reloads on user add, got %d", reloadCalls.Load())
	}
	diskCfgAfterBob, err := os.ReadFile(agentCfgPath)
	if err != nil {
		t.Fatalf("read disk config after bob: %v", err)
	}
	if !strings.Contains(string(diskCfgAfterBob), "bob@example.com") {
		t.Fatalf("disk config.json must persist bob@example.com without Xray reload")
	}
	sumExpected := sha256.Sum256(diskCfgAfterBob)
	expectedFullHash := hex.EncodeToString(sumExpected[:])

	// 3. Simulate external Xray restart (boots from stale config lacking bob, drops uptime) AND tamper disk config.
	staleDisk := strings.ReplaceAll(string(diskCfgAfterBob), "bob@example.com", "stale-placeholder@example.com")
	if err := os.WriteFile(agentCfgPath, []byte(staleDisk), 0o644); err != nil {
		t.Fatalf("write stale disk config: %v", err)
	}
	sim.reloadFromDisk(agentCfgPath)
	sim.uptime.Store(1) // dropped from 100 -> 1

	// Single SyncOnce must heal BOTH disk config.json (0 reloads!) AND Xray runtime via gRPC,
	// while preserving relay-auto:to-us-edge@internal and edge-trojan@trojan.local!
	if err := runner.SyncOnce(ctx); err != nil {
		t.Fatalf("self-heal SyncOnce failed: %v", err)
	}
	if reloadCalls.Load() != 1 {
		t.Fatalf("expected 0 reloads during disk+runtime self-heal, got %d", reloadCalls.Load())
	}
	healedDisk, _ := os.ReadFile(agentCfgPath)
	sumHealed := sha256.Sum256(healedDisk)
	healedHash := hex.EncodeToString(sumHealed[:])
	if !strings.Contains(string(healedDisk), "bob@example.com") || strings.Contains(string(healedDisk), "stale-placeholder@example.com") {
		t.Fatalf("disk config.json was not healed: %s", string(healedDisk))
	}
	vlessEmails := sim.liveEmails("edge-vless")
	trojanEmails := sim.liveEmails("edge-trojan")
	if !vlessEmails["alice@example.com"] || !vlessEmails["bob@example.com"] || !vlessEmails["relay-auto:to-us-edge@internal"] || vlessEmails["stale-placeholder@example.com"] {
		t.Fatalf("unexpected edge-vless runtime emails after self-heal: %+v", vlessEmails)
	}
	if !trojanEmails["alice@example.com"] || !trojanEmails["bob@example.com"] || !trojanEmails["edge-trojan@trojan.local"] {
		t.Fatalf("unexpected edge-trojan runtime emails after self-heal: %+v", trojanEmails)
	}

	// 4. Simulate xray-agent process restart (brand-new Runner sharing spoolDir + config.json) -> 0 reloads!
	userSync2, _ := agent.NewUserSyncer(grpcAdapter)
	runner2, err := agent.NewRunner(agent.RunnerConfig{AgentVersion: "2.0.0"}, agentClient, spool, cfgMgr, userSync2, grpcAdapter, agent.NewMetricsCollector())
	if err != nil {
		t.Fatalf("NewRunner #2: %v", err)
	}
	if err := runner2.SyncOnce(ctx); err != nil {
		t.Fatalf("runner2 SyncOnce failed: %v", err)
	}
	if reloadCalls.Load() != 1 {
		t.Fatalf("expected 0 reloads on healthy xray-agent restart, got %d", reloadCalls.Load())
	}

	// 5. Simulate geodata_update ReloadAndProbe + concurrent user delete -> bob is deleted cleanly and alice+static clients survive!
	if code, _ := adminCall(http.MethodDelete, fmt.Sprintf("/api/users/%d", bobUser.ID), nil); code != http.StatusOK {
		t.Fatalf("delete bob expected 200, got %d", code)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = cfgMgr.ReloadAndProbe(ctx)
	}()
	go func() {
		defer wg.Done()
		_ = runner2.SyncOnce(ctx)
	}()
	wg.Wait()

	// Run one steady-state convergence sync after concurrent reload+sync to ensure deterministic final convergence.
	if err := runner2.SyncOnce(ctx); err != nil {
		t.Fatalf("post-concurrency SyncOnce failed: %v", err)
	}

	finalDisk, _ := os.ReadFile(agentCfgPath)
	if strings.Contains(string(finalDisk), "bob@example.com") || !strings.Contains(string(finalDisk), "alice@example.com") {
		t.Fatalf("expected bob removed and alice kept in final disk config, got %s", string(finalDisk))
	}
	finalVless := sim.liveEmails("edge-vless")
	if finalVless["bob@example.com"] || !finalVless["alice@example.com"] || !finalVless["relay-auto:to-us-edge@internal"] {
		t.Fatalf("unexpected final runtime edge-vless emails: %+v", finalVless)
	}
	if healedHash != expectedFullHash {
		t.Fatalf("healed disk sha256 %q != expected Master FullConfigHash %q", healedHash, expectedFullHash)
	}
}
