package service

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	"panel/internal/adapter/xray"
	"panel/internal/domain"
)

type mockOnlineQuerier struct {
	mu      sync.Mutex
	results map[string][]string
	err     error
}

func (m *mockOnlineQuerier) QueryUsersOnlineIPs(ctx context.Context, emails []string) (map[string][]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	out := make(map[string][]string, len(m.results))
	for k, v := range m.results {
		out[k] = append([]string(nil), v...)
	}
	return out, nil
}

type mockIPLimitXrayMgr struct {
	mu      sync.Mutex
	added   []string
	removed []string
}

func (m *mockIPLimitXrayMgr) AddUser(ctx context.Context, inboundTag string, user *domain.User) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.added = append(m.added, inboundTag+":"+user.Email)
	return nil
}

func (m *mockIPLimitXrayMgr) RemoveUser(ctx context.Context, inboundTag string, email string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.removed = append(m.removed, inboundTag+":"+email)
	return nil
}

type mockIPLimitCacheInv struct {
	mu             sync.Mutex
	userInvalidCnt int
}

func (m *mockIPLimitCacheInv) InvalidateNode(nodeID uint) {}
func (m *mockIPLimitCacheInv) InvalidateAll()             {}
func (m *mockIPLimitCacheInv) InvalidateUsers() {
	m.mu.Lock()
	m.userInvalidCnt++
	m.mu.Unlock()
}

type mockIPLimitNotifier struct {
	mu         sync.Mutex
	violations []domain.IPLimitAlert
	recoveries []string
}

func (m *mockIPLimitNotifier) NotifyIPLimitViolation(ctx context.Context, alert domain.IPLimitAlert, cooldown time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.violations = append(m.violations, alert)
	return nil
}

func (m *mockIPLimitNotifier) NotifyIPLimitRecovered(ctx context.Context, email string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recoveries = append(m.recoveries, email)
	return nil
}

func setupIPLimitTestDB(t *testing.T) *repository.SQLitePool {
	t.Helper()
	t.Setenv("PANEL_INIT_PASSWORD", "IPLimit-Test-Pass-2026!")
	dbPath := filepath.Join(t.TempDir(), "iplimit.db")
	pool, err := repository.InitSQLitePool(dbPath)
	if err != nil {
		t.Fatalf("InitSQLitePool failed: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })
	return pool
}

func TestIPLimitService_AlertOnlyDefaultAndAutoSuspendRecovery(t *testing.T) {
	pool := setupIPLimitTestDB(t)
	ctx := context.Background()

	userRepo := repository.NewUserRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	settingRepo := repository.NewSettingRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	auditRepo := repository.NewGormAuditLogRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	auditSvc := NewAuditLogService(auditRepo)

	u := &domain.User{
		UUID:        "44444444-4444-4444-8444-444444444444",
		Email:       "multi@example.com",
		InboundTag:  "vless-local",
		InboundTags: "vless-local",
		SubToken:    "multi-sub-token-1",
		IPLimit:     2,
		Enabled:     true,
	}
	if err := userRepo.Create(ctx, u); err != nil {
		t.Fatalf("Create user failed: %v", err)
	}

	now := time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)
	querier := &mockOnlineQuerier{
		results: map[string][]string{
			"multi@example.com": {"203.0.113.1", "203.0.113.2"},
		},
	}
	xrayMgr := &mockIPLimitXrayMgr{}
	cacheInv := &mockIPLimitCacheInv{}
	notifier := &mockIPLimitNotifier{}

	svc := NewIPLimitService(
		domain.NewUserOnlineIPTracker(),
		userRepo,
		settingRepo,
		xrayMgr,
		querier,
		cacheInv,
		notifier,
		auditSvc,
	).WithNowFunc(func() time.Time { return now })

	// Remote node reports 1 overlapping IP + 1 new IP -> cluster union = 3 > IPLimit(2)
	svc.ReportRemoteNodeOnlineIPs(2, map[string][]string{
		"multi@example.com": {"203.0.113.2", "198.51.100.9"},
	}, domain.RemoteOnlineIPTTL(60))

	// 1. Default policy (alert-only): alerts, does NOT suspend
	if err := svc.Evaluate(ctx); err != nil {
		t.Fatalf("Evaluate(alert-only) failed: %v", err)
	}
	if len(notifier.violations) != 1 || notifier.violations[0].OnlineIPCount != 3 || notifier.violations[0].AutoSuspended {
		t.Fatalf("unexpected alert-only violation: %+v", notifier.violations)
	}
	afterAlertOnly, _ := userRepo.GetByID(ctx, u.ID)
	if afterAlertOnly.SuspendedUntil != 0 || !afterAlertOnly.Enabled || len(xrayMgr.removed) != 0 {
		t.Fatalf("alert-only mode must not suspend user: suspendedUntil=%d removed=%v", afterAlertOnly.SuspendedUntil, xrayMgr.removed)
	}

	// Verify EnrichUserSpeeds exposes onlineIpCount/onlineIps and marks isOnline=true even with 0 traffic
	speeds := svc.EnrichUserSpeeds(ctx, map[string]domain.UserSpeedStatus{})
	st, ok := speeds["multi@example.com"]
	if !ok || !st.IsOnline || st.OnlineIPCount != 3 || len(st.OnlineIPs) != 3 {
		t.Fatalf("unexpected enriched speed status: %+v", st)
	}

	// 2. Enable auto-suspend (10 min): suspends user, kicks local gRPC, invalidates remote cache, keeps enabled=true
	_ = settingRepo.Set(ctx, domain.SettingIPLimitAutoSuspend, "true")
	_ = settingRepo.Set(ctx, domain.SettingIPLimitSuspendMinutes, "10")

	if err := svc.Evaluate(ctx); err != nil {
		t.Fatalf("Evaluate(auto-suspend) failed: %v", err)
	}
	suspended, _ := userRepo.GetByID(ctx, u.ID)
	wantUntil := now.Add(10 * time.Minute).UnixMilli()
	if suspended.SuspendedUntil != wantUntil {
		t.Fatalf("expected SuspendedUntil=%d, got %d", wantUntil, suspended.SuspendedUntil)
	}
	if !suspended.Enabled {
		t.Fatalf("auto-suspend must NOT overwrite user.Enabled")
	}
	if len(xrayMgr.removed) != 1 || xrayMgr.removed[0] != "vless-local:multi@example.com" {
		t.Fatalf("expected immediate local gRPC removal, got %v", xrayMgr.removed)
	}
	if cacheInv.userInvalidCnt != 1 {
		t.Fatalf("expected InvalidateUsers called once on suspend, got %d", cacheInv.userInvalidCnt)
	}

	// EnrichUserSpeeds now carries SuspendedUntil
	speedsSuspended := svc.EnrichUserSpeeds(ctx, map[string]domain.UserSpeedStatus{})
	if speedsSuspended["multi@example.com"].SuspendedUntil != wantUntil {
		t.Fatalf("expected speed status SuspendedUntil=%d, got %+v", wantUntil, speedsSuspended["multi@example.com"])
	}

	// 3. Advance clock past 10 minutes -> auto-recovery clears SuspendedUntil, restores gRPC, notifies TG, audits
	querier.mu.Lock()
	querier.results = nil
	querier.mu.Unlock()
	now = now.Add(10*time.Minute + time.Second)

	if err := svc.Evaluate(ctx); err != nil {
		t.Fatalf("Evaluate(recovery) failed: %v", err)
	}
	recovered, _ := userRepo.GetByID(ctx, u.ID)
	if recovered.SuspendedUntil != 0 || !recovered.Enabled {
		t.Fatalf("expected user recovered with SuspendedUntil=0, got %+v", recovered)
	}
	if len(xrayMgr.added) != 1 || xrayMgr.added[0] != "vless-local:multi@example.com" {
		t.Fatalf("expected local gRPC AddUser on recovery, got %v", xrayMgr.added)
	}
	if len(notifier.recoveries) != 1 || notifier.recoveries[0] != "multi@example.com" {
		t.Fatalf("expected TG recovery notice, got %v", notifier.recoveries)
	}
	if cacheInv.userInvalidCnt != 2 {
		t.Fatalf("expected InvalidateUsers called again on recovery, got %d", cacheInv.userInvalidCnt)
	}

	logs, _, err := auditRepo.List(ctx, 0, 20, "", "", "")
	if err != nil {
		t.Fatalf("list audit logs failed: %v", err)
	}
	var hasSuspend, hasRecover bool
	for _, l := range logs {
		if l.Action == domain.ActionIPLimitSuspend {
			hasSuspend = true
		}
		if l.Action == domain.ActionIPLimitRecover {
			hasRecover = true
		}
	}
	if !hasSuspend || !hasRecover {
		t.Fatalf("expected both ip_limit_suspend and ip_limit_recover audit logs, got %+v", logs)
	}
}

func TestIPLimitService_PureControlMasterAndRemoteNodeAuthIsolation(t *testing.T) {
	pool := setupIPLimitTestDB(t)
	ctx := context.Background()

	userRepo := repository.NewUserRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	inboundRepo := repository.NewInboundRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	nodeRepo := repository.NewNodeRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	settingRepo := repository.NewSettingRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	_ = settingRepo.Set(ctx, domain.SettingIPLimitAutoSuspend, "true")
	_ = settingRepo.Set(ctx, domain.SettingIPLimitSuspendMinutes, "5")

	compiler := xray.NewXrayCompiler(8080)
	nodeSvc := NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)

	// Create node 1 (attacker/compromised) and node 2 (victim's node)
	n1Resp, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "node-1", Host: "node1.example.com"})
	if err != nil {
		t.Fatalf("CreateNode 1 failed: %v", err)
	}
	n2Resp, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "node-2", Host: "node2.example.com"})
	if err != nil {
		t.Fatalf("CreateNode 2 failed: %v", err)
	}

	inb1 := &domain.Inbound{NodeID: n1Resp.Node.ID, Tag: "n1-vless", Protocol: "vless", Port: 443, Enabled: true, SettingsJSON: `{"decryption":"none"}`, StreamSettings: `{"network":"tcp","security":"none"}`}
	inb2 := &domain.Inbound{NodeID: n2Resp.Node.ID, Tag: "n2-vless", Protocol: "vless", Port: 443, Enabled: true, SettingsJSON: `{"decryption":"none"}`, StreamSettings: `{"network":"tcp","security":"none"}`}
	if err := inboundRepo.Create(ctx, inb1); err != nil {
		t.Fatalf("create inb1 failed: %v", err)
	}
	if err := inboundRepo.Create(ctx, inb2); err != nil {
		t.Fatalf("create inb2 failed: %v", err)
	}

	legitUser := &domain.User{
		UUID:        "55555555-5555-4555-8555-555555555555",
		Email:       "legit@example.com",
		InboundTag:  "n1-vless",
		InboundTags: "n1-vless",
		SubToken:    "legit-sub-1",
		IPLimit:     1,
		Enabled:     true,
	}
	victimUser := &domain.User{
		UUID:        "66666666-6666-4666-8666-666666666666",
		Email:       "victim@example.com",
		InboundTag:  "n2-vless",
		InboundTags: "n2-vless",
		SubToken:    "victim-sub-1",
		IPLimit:     1,
		Enabled:     true,
	}
	_ = userRepo.Create(ctx, legitUser)
	_ = userRepo.Create(ctx, victimUser)

	// Pure-control Master: xrayManager == nil, onlineQuerier == nil!
	ipLimitSvc := NewIPLimitService(
		domain.NewUserOnlineIPTracker(),
		userRepo,
		settingRepo,
		nil,
		nil,
		nodeSvc,
		&mockIPLimitNotifier{},
		nil,
	)
	nodeSvc.WithOnlineIPReporter(ipLimitSvc)

	// Compromised node 1 tries to spoof 3 IPs for victim@example.com (who only belongs to node 2!)
	// while also reporting 2 real IPs for legit@example.com (authorized on node 1)
	_, err = nodeSvc.HandleAgentSync(ctx, n1Resp.Node.ID, &domain.AgentSyncRequest{
		HostMetrics: &domain.AgentHostMetrics{CPUPercent: 10},
		OnlineUsers: []domain.UserOnlineIPs{
			{Email: "legit@example.com", IPs: []string{"198.51.100.1", "198.51.100.2"}},
			{Email: "victim@example.com", IPs: []string{"203.0.113.1", "203.0.113.2", "203.0.113.3"}},
		},
	})
	if err != nil {
		t.Fatalf("HandleAgentSync failed: %v", err)
	}

	// Verify victim was completely ignored (0 IPs), legit accepted (2 IPs)
	if snap := ipLimitSvc.GetUserOnlineSnapshot("victim@example.com"); snap.Count != 0 {
		t.Fatalf("cross-node spoofed email must be dropped, got %+v", snap)
	}
	if snap := ipLimitSvc.GetUserOnlineSnapshot("legit@example.com"); snap.Count != 2 {
		t.Fatalf("expected legit user 2 IPs, got %+v", snap)
	}

	// Evaluate on pure-control Master suspends legit only; victim remains untouched!
	if err := ipLimitSvc.Evaluate(ctx); err != nil {
		t.Fatalf("Evaluate on pure-control master failed: %v", err)
	}
	freshLegit, _ := userRepo.GetByID(ctx, legitUser.ID)
	freshVictim, _ := userRepo.GetByID(ctx, victimUser.ID)
	if freshLegit.SuspendedUntil <= 0 {
		t.Fatalf("expected legit user suspended on pure-control master")
	}
	if freshVictim.SuspendedUntil != 0 {
		t.Fatalf("expected victim user NOT suspended by spoofed node 1 report, got SuspendedUntil=%d", freshVictim.SuspendedUntil)
	}

	// Next HandleAgentSync for node 1 must exclude suspended legitUser from Users snapshot!
	respAfter, err := nodeSvc.HandleAgentSync(ctx, n1Resp.Node.ID, &domain.AgentSyncRequest{
		HostMetrics: &domain.AgentHostMetrics{CPUPercent: 10},
	})
	if err != nil {
		t.Fatalf("HandleAgentSync after suspend failed: %v", err)
	}
	for _, u := range respAfter.Users {
		if u.Email == "legit@example.com" {
			t.Fatalf("expected suspended user excluded from remote node sync snapshot")
		}
	}
}

func TestUserService_UnsuspendAndEnableClearSuspension(t *testing.T) {
	pool := setupIPLimitTestDB(t)
	ctx := context.Background()

	userRepo := repository.NewUserRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	inboundRepo := repository.NewInboundRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	_ = inboundRepo.Create(ctx, &domain.Inbound{NodeID: 0, Tag: "local-vless", Protocol: "vless", Port: 443, Enabled: true})

	u := &domain.User{
		UUID:           "77777777-7777-4777-8777-777777777777",
		Email:          "unsuspend@example.com",
		InboundTag:     "local-vless",
		InboundTags:    "local-vless",
		SubToken:       "unsuspend-sub-1",
		Enabled:        true,
		SuspendedUntil: time.Now().Add(15 * time.Minute).UnixMilli(),
	}
	if err := userRepo.Create(ctx, u); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	xrayMgr := &mockIPLimitXrayMgr{}
	cacheInv := &mockIPLimitCacheInv{}
	ipSvc := NewIPLimitService(domain.NewUserOnlineIPTracker(), userRepo, nil, xrayMgr, nil, cacheInv, nil, nil)
	userSvc := NewUserService(userRepo, inboundRepo, nil, xrayMgr, nil).
		WithNodeCacheInvalidator(cacheInv).
		WithOnlineIPProvider(ipSvc)

	// 1. UnsuspendUser clears SuspendedUntil, re-adds gRPC, invalidates remote cache, non-nil OnlineIPs
	res, err := userSvc.UnsuspendUser(ctx, u.ID)
	if err != nil {
		t.Fatalf("UnsuspendUser failed: %v", err)
	}
	if res.SuspendedUntil != 0 || res.OnlineIPs == nil {
		t.Fatalf("unexpected UnsuspendUser result: %+v", res)
	}
	if len(xrayMgr.added) != 1 || cacheInv.userInvalidCnt != 1 {
		t.Fatalf("expected gRPC AddUser & InvalidateUsers, added=%v invalidCnt=%d", xrayMgr.added, cacheInv.userInvalidCnt)
	}

	// 2. Re-suspend and verify SetUserEnabled(true) also clears SuspendedUntil
	if err := userRepo.UpdateSuspendedUntil(ctx, u.ID, time.Now().Add(15*time.Minute).UnixMilli()); err != nil {
		t.Fatalf("re-suspend failed: %v", err)
	}
	enabledRes, err := userSvc.SetUserEnabled(ctx, u.ID, true)
	if err != nil {
		t.Fatalf("SetUserEnabled(true) failed: %v", err)
	}
	if enabledRes.SuspendedUntil != 0 {
		t.Fatalf("expected SetUserEnabled(true) to clear SuspendedUntil, got %d", enabledRes.SuspendedUntil)
	}

	// 3. Re-suspend and verify BatchSetStatus(true) clears SuspendedUntil
	if err := userRepo.UpdateSuspendedUntil(ctx, u.ID, time.Now().Add(15*time.Minute).UnixMilli()); err != nil {
		t.Fatalf("re-suspend failed: %v", err)
	}
	if err := userSvc.BatchSetStatus(ctx, []uint{u.ID}, true); err != nil {
		t.Fatalf("BatchSetStatus(true) failed: %v", err)
	}
	loaded, _ := userRepo.GetByID(ctx, u.ID)
	if loaded.SuspendedUntil != 0 {
		t.Fatalf("expected BatchSetStatus(true) to clear SuspendedUntil, got %d", loaded.SuspendedUntil)
	}
}
