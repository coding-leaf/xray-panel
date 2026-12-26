package service_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	"panel/internal/adapter/xray"
	"panel/internal/agent"
	"panel/internal/domain"
	"panel/internal/protocol"
	"panel/internal/service"
)

func setupNodeServiceTestEnv(t *testing.T) (
	*service.NodeService,
	*service.ConfigService,
	*service.UserService,
	*repository.GORMNodeRepository,
	*repository.GORMInboundRepository,
	*repository.GORMUserRepository,
) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "node_service_test.db")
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

	compiler := xray.NewXrayCompiler(8080)
	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)

	configPath := filepath.Join(t.TempDir(), "xray_config.json")
	configMgr := xray.NewConfigManager(configPath, "")
	configSvc := service.NewConfigService(configMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc).
		WithNodeCacheInvalidator(nodeSvc)

	return nodeSvc, configSvc, userSvc, nodeRepo, inboundRepo, userRepo
}

func TestNodeService_CRUD_TokenSecurity_Rotate_DeleteConflict(t *testing.T) {
	nodeSvc, _, _, nodeRepo, inboundRepo, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:   "SG Node",
		Host:   "127.0.0.1",
		Region: "SG",
		Remark: "edge",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	if len(created.Token) != 64 {
		t.Fatalf("expected 64-hex token (32 bytes), got len=%d", len(created.Token))
	}
	if created.TokenPrefix != created.Token[:8] {
		t.Fatalf("expected tokenPrefix %q, got %q", created.Token[:8], created.TokenPrefix)
	}

	// Verify DB stores SHA-256 hash, not plaintext
	stored, err := nodeRepo.GetByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetByID failed: %v", err)
	}
	sum := sha256.Sum256([]byte(created.Token))
	expectedHash := hex.EncodeToString(sum[:])
	if stored.TokenHash != expectedHash {
		t.Fatalf("expected SHA-256 tokenHash %q, got %q", expectedHash, stored.TokenHash)
	}

	// Verify JSON serialization of Node never exposes tokenHash
	nodeJSON, err := json.Marshal(stored)
	if err != nil {
		t.Fatalf("marshal node failed: %v", err)
	}
	if strings.Contains(string(nodeJSON), expectedHash) || strings.Contains(string(nodeJSON), "tokenHash") {
		t.Fatalf("node JSON leaked tokenHash: %s", string(nodeJSON))
	}

	// Authenticate valid / invalid / disabled
	authed, err := nodeSvc.AuthenticateAgent(ctx, created.Token)
	if err != nil || authed.ID != created.ID {
		t.Fatalf("expected AuthenticateAgent success, got %+v err=%v", authed, err)
	}
	if _, err := nodeSvc.AuthenticateAgent(ctx, "wrong-token"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for bad token, got %v", err)
	}

	disabled := false
	if _, err := nodeSvc.UpdateNode(ctx, created.ID, domain.UpdateNodeDTO{Enabled: &disabled}); err != nil {
		t.Fatalf("UpdateNode disable failed: %v", err)
	}
	if _, err := nodeSvc.AuthenticateAgent(ctx, created.Token); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for disabled node, got %v", err)
	}

	enabled := true
	if _, err := nodeSvc.UpdateNode(ctx, created.ID, domain.UpdateNodeDTO{Enabled: &enabled}); err != nil {
		t.Fatalf("UpdateNode enable failed: %v", err)
	}

	// RotateToken revokes old token and issues new 64-hex token
	rotated, err := nodeSvc.RotateToken(ctx, created.ID)
	if err != nil {
		t.Fatalf("RotateToken failed: %v", err)
	}
	if rotated.Token == created.Token || len(rotated.Token) != 64 {
		t.Fatalf("expected new distinct 64-hex token, got %q", rotated.Token)
	}
	if _, err := nodeSvc.AuthenticateAgent(ctx, created.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected old token to be revoked (ErrUnauthorized), got %v", err)
	}
	if _, err := nodeSvc.AuthenticateAgent(ctx, rotated.Token); err != nil {
		t.Fatalf("expected new token to authenticate, got %v", err)
	}

	// Delete conflict when inbound is bound
	ib := &domain.Inbound{
		NodeID:   created.ID,
		Tag:      "sg-vless",
		Port:     443,
		Protocol: "vless",
		Enabled:  true,
	}
	if err := inboundRepo.Create(ctx, ib); err != nil {
		t.Fatalf("create bound inbound failed: %v", err)
	}
	if err := nodeSvc.DeleteNode(ctx, created.ID); !errors.Is(err, domain.ErrNodeHasInbounds) {
		t.Fatalf("expected ErrNodeHasInbounds on delete with bound inbound, got %v", err)
	}

	// Install script contains master URL and placeholder token (no real token leak)
	script, err := nodeSvc.RenderInstallScript(ctx, created.ID, "https://panel.example.test")
	if err != nil {
		t.Fatalf("RenderInstallScript failed: %v", err)
	}
	if !strings.Contains(script, "https://panel.example.test") || strings.Contains(script, rotated.Token) {
		t.Fatalf("unexpected install script content: %s", script)
	}

	if err := inboundRepo.Delete(ctx, ib.ID); err != nil {
		t.Fatalf("delete inbound failed: %v", err)
	}
	if err := nodeSvc.DeleteNode(ctx, created.ID); err != nil {
		t.Fatalf("DeleteNode after unbinding inbound failed: %v", err)
	}
}

func TestNodeService_HandleAgentSync_ShortCircuit_CacheInvalidation_Idempotency(t *testing.T) {
	nodeSvc, configSvc, userSvc, nodeRepo, inboundRepo, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	createdNode, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "JP Direct",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// Local inbound (NodeID = 0) and remote inbound (NodeID = createdNode.ID)
	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   0,
		Tag:      "local-vless",
		Port:     8443,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create local inbound failed: %v", err)
	}
	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   createdNode.ID,
		Tag:      "jp-vless",
		Port:     443,
		Protocol: "vless",
		StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc"}}`,
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create remote inbound failed: %v", err)
	}

	// Verify local config.json excludes remote inbound jp-vless
	localRaw, err := configSvc.GetRawConfig(ctx)
	if err != nil {
		t.Fatalf("GetRawConfig failed: %v", err)
	}
	if strings.Contains(string(localRaw), "jp-vless") {
		t.Fatalf("local config.json must NOT contain remote inbound jp-vless: %s", string(localRaw))
	}
	if !strings.Contains(string(localRaw), "local-vless") {
		t.Fatalf("local config.json must contain local-vless: %s", string(localRaw))
	}

	// Create user with finite quota authorized on jp-vless
	user, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "alice@example.com",
		InboundTags: []string{"jp-vless"},
		TotalBytes:  1000,
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// 1. First sync: full config + users returned
	resp1, err := nodeSvc.HandleAgentSync(ctx, createdNode.ID, &domain.AgentSyncRequest{
		AgentVersion: "0.1.0",
		XrayVersion:  "25.1.1",
	})
	if err != nil {
		t.Fatalf("first HandleAgentSync failed: %v", err)
	}
	if resp1.ConfigUnchanged || resp1.UsersUnchanged {
		t.Fatalf("expected initial sync unchanged=false/false, got %+v", resp1)
	}
	if !strings.Contains(resp1.ConfigJSON, "jp-vless") || strings.Contains(resp1.ConfigJSON, "local-vless") {
		t.Fatalf("remote configJson must contain jp-vless and exclude local-vless: %s", resp1.ConfigJSON)
	}
	if !strings.Contains(resp1.ConfigJSON, `"freedom"`) || !strings.Contains(resp1.ConfigJSON, `"127.0.0.1"`) {
		t.Fatalf("remote configJson missing direct outbound or api inbound: %s", resp1.ConfigJSON)
	}
	if len(resp1.Users) != 1 || resp1.Users[0].Email != user.Email || resp1.Users[0].Flow != "xtls-rprx-vision" {
		t.Fatalf("unexpected sync users: %+v", resp1.Users)
	}

	// 2. Second sync with matching hashes: short-circuit
	resp2, err := nodeSvc.HandleAgentSync(ctx, createdNode.ID, &domain.AgentSyncRequest{
		ConfigHash: resp1.ConfigHash,
		UsersHash:  resp1.UsersHash,
	})
	if err != nil {
		t.Fatalf("second HandleAgentSync failed: %v", err)
	}
	if !resp2.ConfigUnchanged || !resp2.UsersUnchanged {
		t.Fatalf("expected short-circuit unchanged=true/true, got %+v", resp2)
	}
	if resp2.ConfigJSON != "" || len(resp2.Users) != 0 {
		t.Fatalf("expected empty configJson and users on short-circuit, got configLen=%d users=%d", len(resp2.ConfigJSON), len(resp2.Users))
	}

	// 3. Create another user -> ConfigHash stays unchanged (no Xray restart), UsersHash updates!
	if _, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "bob@example.com",
		InboundTags: []string{"jp-vless"},
	}); err != nil {
		t.Fatalf("CreateUser bob failed: %v", err)
	}
	resp3, err := nodeSvc.HandleAgentSync(ctx, createdNode.ID, &domain.AgentSyncRequest{
		ConfigHash: resp1.ConfigHash,
		UsersHash:  resp1.UsersHash,
	})
	if err != nil {
		t.Fatalf("third HandleAgentSync failed: %v", err)
	}
	if !resp3.ConfigUnchanged || resp3.UsersUnchanged {
		t.Fatalf("expected configUnchanged=true and usersUnchanged=false after user change, got config=%v users=%v", resp3.ConfigUnchanged, resp3.UsersUnchanged)
	}
	if len(resp3.Users) != 2 {
		t.Fatalf("expected 2 users, got %+v", resp3.Users)
	}

	// 4. Duplicate traffic batch is idempotent; exceeding quota drops alice from users immediately
	batch := &domain.AgentTrafficBatch{
		BatchID: "b-quota-1",
		Users: []domain.AgentUserTrafficDelta{
			{Email: "alice@example.com", UpBytes: 600, DownBytes: 500},
		},
		Inbounds: []domain.AgentInboundTrafficDelta{
			{Tag: "jp-vless", UpBytes: 600, DownBytes: 500},
		},
	}
	resp4, err := nodeSvc.HandleAgentSync(ctx, createdNode.ID, &domain.AgentSyncRequest{
		ConfigHash:   resp3.ConfigHash,
		UsersHash:    resp3.UsersHash,
		TrafficBatch: batch,
	})
	if err != nil {
		t.Fatalf("fourth HandleAgentSync failed: %v", err)
	}
	if resp4.UsersUnchanged || len(resp4.Users) != 1 || resp4.Users[0].Email != "bob@example.com" {
		t.Fatalf("expected alice evicted after exceeding quota, got users=%+v", resp4.Users)
	}

	// Repeat exact same batchId -> must not double count
	if _, err := nodeSvc.HandleAgentSync(ctx, createdNode.ID, &domain.AgentSyncRequest{
		ConfigHash:   resp4.ConfigHash,
		UsersHash:    resp4.UsersHash,
		TrafficBatch: batch,
	}); err != nil {
		t.Fatalf("fifth HandleAgentSync failed: %v", err)
	}
	nAfter, _ := nodeRepo.GetByID(ctx, createdNode.ID)
	if nAfter.XrayUpBytes != 600 || nAfter.XrayDownBytes != 500 {
		t.Fatalf("expected node xray traffic 600/500, got %d/%d", nAfter.XrayUpBytes, nAfter.XrayDownBytes)
	}
	ibAfter, _ := inboundRepo.GetByTag(ctx, "jp-vless")
	if ibAfter.UpBytes != 600 || ibAfter.DownBytes != 500 {
		t.Fatalf("expected jp-vless traffic 600/500, got %d/%d", ibAfter.UpBytes, ibAfter.DownBytes)
	}

	// 5. Concurrent sync + invalidation race safety
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if idx%3 == 0 {
				nodeSvc.InvalidateNode(createdNode.ID)
			}
			_, syncErr := nodeSvc.HandleAgentSync(ctx, createdNode.ID, &domain.AgentSyncRequest{
				ConfigHash: resp4.ConfigHash,
				UsersHash:  resp4.UsersHash,
			})
			if syncErr != nil {
				t.Errorf("concurrent HandleAgentSync failed: %v", syncErr)
			}
		}(i)
	}
	wg.Wait()
}

func TestNode_CalcCycleUsedBytes_DualAccounting(t *testing.T) {
	// NIC preferred over Xray
	n1 := &domain.Node{
		TrafficCountMode:   domain.TrafficCountModeBoth,
		TrafficMultiplier:  1.05,
		CycleNicUpBytes:    1000,
		CycleNicDownBytes:  2000,
		CycleXrayUpBytes:   500,
		CycleXrayDownBytes: 500,
	}
	if got := n1.CalcCycleUsedBytes(); got != 3150 {
		t.Fatalf("expected NIC both*1.05 = 3150, got %d", got)
	}

	// Fallback to Xray when NIC is zero
	n2 := &domain.Node{
		TrafficCountMode:   domain.TrafficCountModeBoth,
		TrafficMultiplier:  1.0,
		CycleXrayUpBytes:   400,
		CycleXrayDownBytes: 600,
	}
	if got := n2.CalcCycleUsedBytes(); got != 1000 {
		t.Fatalf("expected Xray fallback both = 1000, got %d", got)
	}

	// Outbound mode uses up only
	n3 := &domain.Node{
		TrafficCountMode:  domain.TrafficCountModeOutbound,
		TrafficMultiplier: 1.0,
		CycleNicUpBytes:   700,
		CycleNicDownBytes: 3000,
	}
	if got := n3.CalcCycleUsedBytes(); got != 700 {
		t.Fatalf("expected outbound = 700, got %d", got)
	}

	// Max mode uses max(up, down)
	n4 := &domain.Node{
		TrafficCountMode:  domain.TrafficCountModeMax,
		TrafficMultiplier: 1.0,
		CycleNicUpBytes:   700,
		CycleNicDownBytes: 3000,
	}
	if got := n4.CalcCycleUsedBytes(); got != 3000 {
		t.Fatalf("expected max = 3000, got %d", got)
	}
}

func TestNodeService_QuotaValidation(t *testing.T) {
	nodeSvc, _, _, _, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	badWarn := 95
	badDrain := 90
	if _, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:              "Bad Threshold",
		Host:              "127.0.0.1",
		WarnThresholdPct:  &badWarn,
		DrainThresholdPct: &badDrain,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for warn > drain, got %v", err)
	}

	zeroMult := 0.0
	if _, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:              "Bad Mult",
		Host:              "127.0.0.1",
		TrafficMultiplier: &zeroMult,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for multiplier <= 0, got %v", err)
	}

	badReset := 32
	if _, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:            "Bad ResetDay",
		Host:            "127.0.0.1",
		BillingResetDay: &badReset,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for billingResetDay > 31, got %v", err)
	}

	if _, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:             "Bad Mode",
		Host:             "127.0.0.1",
		TrafficCountMode: "inbound_only",
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for unsupported trafficCountMode, got %v", err)
	}
}

func TestNodeService_HandleAgentSync_AutoDrainBreakAndReset(t *testing.T) {
	nodeSvc, _, _, nodeRepo, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	var transitions []string
	nodeSvc.WithStateChangeNotifier(func(ctx context.Context, node *domain.Node, oldState, newState, reason string) {
		transitions = append(transitions, oldState+"->"+newState+":"+reason)
	})

	limit := int64(1000)
	resetDay := 31
	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:              "Quota Edge",
		Host:              "127.0.0.1",
		TrafficLimitBytes: &limit,
		BillingResetDay:   &resetDay,
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// 1. 85% -> remains active, QuotaPolicy populated
	resp1, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		HostMetrics: &domain.AgentHostMetrics{NicUpDelta: 400, NicDownDelta: 450},
	})
	if err != nil {
		t.Fatalf("sync 85%% failed: %v", err)
	}
	if resp1.DesiredState != domain.NodeStateActive {
		t.Fatalf("expected active at 85%%, got %q", resp1.DesiredState)
	}
	if resp1.QuotaPolicy == nil || resp1.QuotaPolicy.CycleUsedBytes != 850 || resp1.QuotaPolicy.TrafficLimitBytes != 1000 {
		t.Fatalf("unexpected QuotaPolicy at 85%%: %+v", resp1.QuotaPolicy)
	}

	// 2. +50 -> 90% => auto draining
	resp2, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		HostMetrics: &domain.AgentHostMetrics{NicUpDelta: 50},
	})
	if err != nil {
		t.Fatalf("sync 90%% failed: %v", err)
	}
	if resp2.DesiredState != domain.NodeStateDraining {
		t.Fatalf("expected draining at 90%%, got %q", resp2.DesiredState)
	}

	// 3. +50 -> 95% => auto circuit_broken
	resp3, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		HostMetrics: &domain.AgentHostMetrics{NicDownDelta: 50},
	})
	if err != nil {
		t.Fatalf("sync 95%% failed: %v", err)
	}
	if resp3.DesiredState != domain.NodeStateCircuitBroken {
		t.Fatalf("expected circuit_broken at 95%%, got %q", resp3.DesiredState)
	}

	if len(transitions) != 2 ||
		transitions[0] != "active->draining:auto_drain_quota" ||
		transitions[1] != "draining->circuit_broken:auto_break_quota" {
		t.Fatalf("unexpected transitions: %v", transitions)
	}

	// 4. Short-month billing reset (BillingResetDay=31 in Feb 2024 leap year: Feb 28 does NOT reset, Feb 29 DOES reset)
	feb28 := time.Date(2024, 2, 28, 12, 0, 0, 0, time.UTC)
	if err := nodeSvc.CheckAndResetMonthlyTrafficAt(ctx, feb28); err != nil {
		t.Fatalf("CheckAndResetMonthlyTrafficAt feb28 failed: %v", err)
	}
	stillBroken, _ := nodeRepo.GetByID(ctx, created.ID)
	if stillBroken.DesiredState != domain.NodeStateCircuitBroken || stillBroken.CycleUsedBytes != 0 && stillBroken.CalcCycleUsedBytes() != 950 {
		t.Fatalf("expected no reset on leap year feb 28, got state=%q used=%d", stillBroken.DesiredState, stillBroken.CalcCycleUsedBytes())
	}

	feb29 := time.Date(2024, 2, 29, 12, 0, 0, 0, time.UTC)
	if err := nodeSvc.CheckAndResetMonthlyTrafficAt(ctx, feb29); err != nil {
		t.Fatalf("CheckAndResetMonthlyTrafficAt feb29 failed: %v", err)
	}
	recovered, _ := nodeRepo.GetByID(ctx, created.ID)
	if recovered.DesiredState != domain.NodeStateActive || recovered.CalcCycleUsedBytes() != 0 || recovered.LastResetMonth != 202402 {
		t.Fatalf("expected reset & recovery on feb 29, got state=%q used=%d month=%d", recovered.DesiredState, recovered.CalcCycleUsedBytes(), recovered.LastResetMonth)
	}
	if len(transitions) != 3 || transitions[2] != "circuit_broken->active:monthly_reset_recovered" {
		t.Fatalf("expected recovery notification, got %v", transitions)
	}

	// 5. Repeat on same month must not double-reset; manual drain must not be overridden by auto-break
	if _, err := nodeSvc.SetNodeDesiredState(ctx, created.ID, domain.NodeStateDraining); err != nil {
		t.Fatalf("SetNodeDesiredState manual failed: %v", err)
	}
	respManual, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		HostMetrics: &domain.AgentHostMetrics{NicUpDelta: 990},
	})
	if err != nil {
		t.Fatalf("sync under manual state failed: %v", err)
	}
	if respManual.DesiredState != domain.NodeStateDraining {
		t.Fatalf("manual draining state must not be overwritten by auto breaker, got %q", respManual.DesiredState)
	}
}

func TestNodeService_AutoStaticRelayInjection_PreservesFlowAndConfigHash(t *testing.T) {
	nodeSvc, configSvc, userSvc, _, _, _ := setupNodeServiceTestEnv(t)
	configSvc.WithNodeRepo(nil) // not required for SaveOutbound(0)
	nodeSvc.WithLocalOutboundsProvider(configSvc.ListOutbounds)
	ctx := context.Background()

	// Initialize local config.json
	if err := configSvc.SaveConfigQuietly(ctx, "init"); err != nil {
		t.Fatalf("SaveConfigQuietly failed: %v", err)
	}

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "US Relay Target",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// Remote VLESS TCP+REALITY inbound (default flow=xtls-rprx-vision, port=443, externalPort=8443)
	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:         created.ID,
		Tag:            "us-vless",
		Port:           443,
		ExternalPort:   8443,
		Protocol:       "vless",
		SettingsJSON:   `{"decryption":"none","flow":"xtls-rprx-vision"}`,
		StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"SL552CAJYk9fBNX_MvMJCaFmDQ-LHhugYSHYZ4bZXU8","shortIds":["0123456789abcdef"]}}`,
		Enabled:        true,
	}); err != nil {
		t.Fatalf("create remote vless inbound failed: %v", err)
	}
	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   created.ID,
		Tag:      "us-trojan",
		Port:     9443,
		Protocol: "trojan",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create remote trojan inbound failed: %v", err)
	}

	if _, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "normal-user@example.com",
		InboundTags: []string{"us-vless"},
	}); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Baseline sync without local relay outbounds
	baseResp, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("baseline HandleAgentSync failed: %v", err)
	}

	// Save Master local outbounds:
	// 1. VLESS matching ExternalPort 8443 with EMPTY flow (must remain empty!)
	// 2. VLESS matching Port 443 with explicit xtls-rprx-vision
	// 3. Trojan matching Port 9443
	// 4. Unrelated host (must NOT inject)
	if err := configSvc.SaveOutbound(ctx, domain.Outbound{
		Tag:          "relay-us-noflow",
		Protocol:     "vless",
		SettingsJSON: `{"vnext":[{"address":"127.0.0.1","port":8443,"users":[{"id":"22222222-2222-2222-2222-222222222222","encryption":"none"}]}]}`,
	}); err != nil {
		t.Fatalf("SaveOutbound relay-us-noflow failed: %v", err)
	}
	if err := configSvc.SaveOutbound(ctx, domain.Outbound{
		Tag:          "relay-us-vision",
		Protocol:     "vless",
		SettingsJSON: `{"vnext":[{"address":"127.0.0.1","port":443,"users":[{"id":"33333333-3333-3333-3333-333333333333","encryption":"none","flow":"xtls-rprx-vision"}]}]}`,
	}); err != nil {
		t.Fatalf("SaveOutbound relay-us-vision failed: %v", err)
	}
	if err := configSvc.SaveOutbound(ctx, domain.Outbound{
		Tag:          "relay-us-trojan",
		Protocol:     "trojan",
		SettingsJSON: `{"servers":[{"address":"127.0.0.1","port":9443,"password":"trojan-relay-pw"}]}`,
	}); err != nil {
		t.Fatalf("SaveOutbound relay-us-trojan failed: %v", err)
	}
	if err := configSvc.SaveOutbound(ctx, domain.Outbound{
		Tag:          "other-host",
		Protocol:     "vless",
		SettingsJSON: `{"vnext":[{"address":"10.9.9.9","port":443,"users":[{"id":"44444444-4444-4444-4444-444444444444","encryption":"none"}]}]}`,
	}); err != nil {
		t.Fatalf("SaveOutbound other-host failed: %v", err)
	}

	syncResp, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		ConfigHash: baseResp.ConfigHash,
		UsersHash:  baseResp.UsersHash,
	})
	if err != nil {
		t.Fatalf("HandleAgentSync after local relay add failed: %v", err)
	}
	if syncResp.ConfigUnchanged {
		t.Fatalf("expected ConfigHash to change when matching local relay outbounds are added")
	}

	var cfgMap map[string]interface{}
	if err := json.Unmarshal([]byte(syncResp.ConfigJSON), &cfgMap); err != nil {
		t.Fatalf("unmarshal ConfigJSON failed: %v", err)
	}
	var vlessClients, trojanClients []interface{}
	for _, item := range cfgMap["inbounds"].([]interface{}) {
		inb := item.(map[string]interface{})
		switch inb["tag"] {
		case "us-vless":
			vlessClients = inb["settings"].(map[string]interface{})["clients"].([]interface{})
		case "us-trojan":
			trojanClients = inb["settings"].(map[string]interface{})["clients"].([]interface{})
		}
	}

	if len(vlessClients) != 3 {
		t.Fatalf("expected 3 vless clients (1 db + 2 static), got %d: %+v", len(vlessClients), vlessClients)
	}
	byEmail := make(map[string]map[string]interface{})
	for _, cl := range vlessClients {
		cm := cl.(map[string]interface{})
		byEmail[cm["email"].(string)] = cm
	}
	if _, hasUnrelated := byEmail["relay-auto:other-host@internal"]; hasUnrelated {
		t.Fatalf("unrelated host outbound must not be injected")
	}
	if noFlowCl := byEmail["relay-auto:relay-us-noflow@internal"]; noFlowCl == nil {
		t.Fatalf("missing relay-auto:relay-us-noflow@internal")
	} else if _, hasFlow := noFlowCl["flow"]; hasFlow {
		t.Fatalf("CRITICAL: empty outbound flow was erroneously filled with %v", noFlowCl["flow"])
	}
	if visionCl := byEmail["relay-auto:relay-us-vision@internal"]; visionCl == nil || visionCl["flow"] != "xtls-rprx-vision" {
		t.Fatalf("expected vision flow preserved, got %+v", visionCl)
	}
	if len(trojanClients) != 1 || trojanClients[0].(map[string]interface{})["email"] != "relay-auto:relay-us-trojan@internal" {
		t.Fatalf("unexpected trojan static clients: %+v", trojanClients)
	}

	// BuildRemoteNodeUsers (UsersHash & fresh sync Users) must ONLY contain normal DB users
	if !syncResp.UsersUnchanged {
		t.Fatalf("expected UsersUnchanged=true when only static relay credentials changed")
	}
	freshSync, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("fresh HandleAgentSync failed: %v", err)
	}
	if len(freshSync.Users) != 1 || freshSync.Users[0].Email != "normal-user@example.com" {
		t.Fatalf("static relay credentials leaked into freshSync.Users: %+v", freshSync.Users)
	}
}

func TestNodeService_RemoteLogs_AsyncCommandDedupCancelSafeCacheTTLAndPurge(t *testing.T) {
	nodeSvc, _, _, _, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	nodeSvc.WithNowFunc(func() time.Time { return now })

	node1, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Log Node 1", Host: "127.0.0.1"})
	if err != nil {
		t.Fatalf("CreateNode node1 failed: %v", err)
	}
	node2, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Log Node 2", Host: "127.0.0.2"})
	if err != nil {
		t.Fatalf("CreateNode node2 failed: %v", err)
	}

	// 1. Whitelist & input checks
	if _, err := nodeSvc.RequestNodeLogs(ctx, 0, "xray", 100, false); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for nodeId=0, got %v", err)
	}
	if _, err := nodeSvc.RequestNodeLogs(ctx, node1.ID, "bash;rm", 100, false); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for disallowed service, got %v", err)
	}
	if _, err := nodeSvc.RequestNodeLogs(ctx, 99999, "xray", 100, false); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing node, got %v", err)
	}

	// 2. Immediate async enqueue returns pending=true + commandId + status="queued"
	reqCtx, cancel := context.WithCancel(ctx)
	resp1, err := nodeSvc.RequestNodeLogs(reqCtx, node1.ID, "xray", 50, false)
	if err != nil {
		t.Fatalf("RequestNodeLogs #1 failed: %v", err)
	}
	if !resp1.Pending || resp1.Cached || resp1.CommandID == "" || resp1.Status != domain.NodeCommandStatusQueued {
		t.Fatalf("unexpected async log enqueue response: %+v", resp1)
	}
	// Cancelling the HTTP caller context must NEVER delete the queued command!
	cancel()

	// 3. Duplicate trigger for same (nodeID, service) reuses commandId and bumps lines if larger while queued
	resp2, err := nodeSvc.RequestNodeLogs(ctx, node1.ID, "xray", 120, false)
	if err != nil {
		t.Fatalf("RequestNodeLogs #2 failed: %v", err)
	}
	if resp2.CommandID != resp1.CommandID || resp2.Status != domain.NodeCommandStatusQueued {
		t.Fatalf("expected deduplicated commandId %q, got %+v", resp1.CommandID, resp2)
	}

	// Different service on same node gets its own command (no overwrite!)
	respAgentSvc, err := nodeSvc.RequestNodeLogs(ctx, node1.ID, "xray-agent", 60, false)
	if err != nil {
		t.Fatalf("RequestNodeLogs xray-agent failed: %v", err)
	}
	if respAgentSvc.CommandID == "" || respAgentSvc.CommandID == resp1.CommandID {
		t.Fatalf("expected independent command for xray-agent, got %+v", respAgentSvc)
	}

	// 4. HandleAgentSync pops both queued commands in order and transitions them to dispatched
	syncResp, err := nodeSvc.HandleAgentSync(ctx, node1.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("HandleAgentSync failed: %v", err)
	}
	if len(syncResp.Commands) != 2 {
		t.Fatalf("expected 2 dispatched commands, got %+v", syncResp.Commands)
	}
	if syncResp.Commands[0].ID != resp1.CommandID || syncResp.Commands[0].Lines != 120 || syncResp.Commands[0].Service != "xray" {
		t.Fatalf("expected bumped lines=120 for first command, got %+v", syncResp.Commands[0])
	}
	if syncResp.Commands[1].ID != respAgentSvc.CommandID || syncResp.Commands[1].Service != "xray-agent" {
		t.Fatalf("unexpected second command: %+v", syncResp.Commands[1])
	}

	// Next sync does NOT re-deliver already dispatched commands
	syncResp2, err := nodeSvc.HandleAgentSync(ctx, node1.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("HandleAgentSync #2 failed: %v", err)
	}
	if len(syncResp2.Commands) != 0 {
		t.Fatalf("expected 0 commands on second sync while dispatched, got %+v", syncResp2.Commands)
	}

	// Status snapshot shows dispatched, and cross-node query is rejected with ErrNotFound
	snapDispatched, err := nodeSvc.GetNodeCommandStatus(ctx, node1.ID, resp1.CommandID)
	if err != nil || snapDispatched.Status != domain.NodeCommandStatusDispatched {
		t.Fatalf("expected dispatched snapshot, got %+v err=%v", snapDispatched, err)
	}
	if _, err := nodeSvc.GetNodeCommandStatus(ctx, node2.ID, resp1.CommandID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-node GetNodeCommandStatus, got %v", err)
	}

	// 5. Cross-node ReportAgentCommandResult is rejected with ErrNotFound
	if err := nodeSvc.ReportAgentCommandResult(ctx, node2.ID, &domain.AgentCommandResult{
		ID:      resp1.CommandID,
		Type:    domain.NodeCommandTypeLogTail,
		Status:  domain.NodeCommandStatusSucceeded,
		Service: "xray",
		Lines:   []string{"spoof"},
	}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-node ReportAgentCommandResult, got %v", err)
	}

	// Owning node reports succeeded result -> updates snapshot and populates 30s logCache
	if err := nodeSvc.ReportAgentCommandResult(ctx, node1.ID, &domain.AgentCommandResult{
		ID:              resp1.CommandID,
		Type:            domain.NodeCommandTypeLogTail,
		Status:          domain.NodeCommandStatusSucceeded,
		Service:         "xray",
		Lines:           []string{"line-1", "line-2", "line-3"},
		CollectedAtUnix: 1732018802,
	}); err != nil {
		t.Fatalf("ReportAgentCommandResult failed: %v", err)
	}

	// Duplicate report on terminal command is idempotent no-op
	if err := nodeSvc.ReportAgentCommandResult(ctx, node1.ID, &domain.AgentCommandResult{
		ID:     resp1.CommandID,
		Type:   domain.NodeCommandTypeLogTail,
		Status: domain.NodeCommandStatusFailed,
		Error:  "late duplicate",
	}); err != nil {
		t.Fatalf("idempotent duplicate ReportAgentCommandResult failed: %v", err)
	}

	snapDone, err := nodeSvc.GetNodeCommandStatus(ctx, node1.ID, resp1.CommandID)
	if err != nil {
		t.Fatalf("GetNodeCommandStatus after report failed: %v", err)
	}
	expectedCollectedAt := time.Unix(1732018802, 0).UTC().Format(time.RFC3339)
	if snapDone.Status != domain.NodeCommandStatusSucceeded || snapDone.LogResult == nil ||
		len(snapDone.LogResult.Lines) != 3 || snapDone.LogResult.CollectedAt != expectedCollectedAt {
		t.Fatalf("unexpected succeeded log snapshot: %+v", snapDone)
	}

	// 6. Subsequent RequestNodeLogs within 30s hits cache without queuing another command
	cachedResp, err := nodeSvc.RequestNodeLogs(ctx, node1.ID, "xray", 2, false)
	if err != nil {
		t.Fatalf("cached RequestNodeLogs failed: %v", err)
	}
	if !cachedResp.Cached || cachedResp.Pending || len(cachedResp.Lines) != 2 || cachedResp.Lines[0] != "line-2" {
		t.Fatalf("expected cached last 2 lines [line-2 line-3], got %+v", cachedResp)
	}
	afterCacheSync, _ := nodeSvc.HandleAgentSync(ctx, node1.ID, &domain.AgentSyncRequest{})
	if len(afterCacheSync.Commands) != 0 {
		t.Fatalf("cache hit must not queue a command, got %+v", afterCacheSync.Commands)
	}

	// 7. TTL expiration: advance clock > 180s -> pending xray-agent command expires; advance > 180s again -> pruned
	now = now.Add(181 * time.Second)
	snapExpired, err := nodeSvc.GetNodeCommandStatus(ctx, node1.ID, respAgentSvc.CommandID)
	if err != nil {
		t.Fatalf("expected expired snapshot still queryable during result retention, got err=%v", err)
	}
	if snapExpired.Status != domain.NodeCommandStatusExpired || snapExpired.Error == "" {
		t.Fatalf("expected status=expired with error, got %+v", snapExpired)
	}
	// First completed command was already terminal at t=0, so at t=181s (> 180s) it is pruned
	if _, err := nodeSvc.GetNodeCommandStatus(ctx, node1.ID, resp1.CommandID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected completed command pruned after result TTL, got err=%v", err)
	}

	// 8. DeleteNode purges node's in-memory commands and logCache
	freshCmd, err := nodeSvc.RequestNodeLogs(ctx, node1.ID, "xray", 50, true)
	if err != nil {
		t.Fatalf("fresh RequestNodeLogs failed: %v", err)
	}
	if err := nodeSvc.DeleteNode(ctx, node1.ID); err != nil {
		t.Fatalf("DeleteNode failed: %v", err)
	}
	if _, err := nodeSvc.GetNodeCommandStatus(ctx, node1.ID, freshCmd.CommandID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after DeleteNode memory purge, got %v", err)
	}
}

func TestNodeDomain_RefreshSyncStatus_ThreeStates(t *testing.T) {
	cases := []struct {
		name     string
		node     domain.Node
		expected string
		want     string
	}{
		{
			name:     "error takes precedence over matching hashes",
			node:     domain.Node{LastConfigHash: "abc", LastSyncError: "xray reload failed"},
			expected: "abc",
			want:     domain.NodeSyncStatusError,
		},
		{
			name:     "whitespace error does not count as error",
			node:     domain.Node{LastConfigHash: "abc", LastSyncError: "   "},
			expected: "abc",
			want:     domain.NodeSyncStatusSynced,
		},
		{
			name:     "matching non-empty hashes is synced",
			node:     domain.Node{LastConfigHash: "hash-1"},
			expected: "hash-1",
			want:     domain.NodeSyncStatusSynced,
		},
		{
			name:     "both empty is pending",
			node:     domain.Node{},
			expected: "",
			want:     domain.NodeSyncStatusPending,
		},
		{
			name:     "mismatched hashes is pending",
			node:     domain.Node{LastConfigHash: "hash-old"},
			expected: "hash-new",
			want:     domain.NodeSyncStatusPending,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			n := tc.node
			n.RefreshSyncStatus(tc.expected)
			if n.ExpectedConfigHash != tc.expected {
				t.Fatalf("expected ExpectedConfigHash=%q, got %q", tc.expected, n.ExpectedConfigHash)
			}
			if n.ConfigSyncStatus != tc.want {
				t.Fatalf("expected ConfigSyncStatus=%q, got %q", tc.want, n.ConfigSyncStatus)
			}
		})
	}

	// Nil receiver safety
	var nilNode *domain.Node
	nilNode.RefreshSyncStatus("abc")
}

func TestNodeService_SyncStatusPopulation_AndCompilerFallback(t *testing.T) {
	nodeSvc, _, _, nodeRepo, inboundRepo, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Sync Status Node",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// Initially never synced -> pending with non-empty expectedConfigHash
	got, err := nodeSvc.GetNode(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetNode failed: %v", err)
	}
	if got.ExpectedConfigHash == "" || got.ConfigSyncStatus != domain.NodeSyncStatusPending {
		t.Fatalf("expected non-empty expectedConfigHash and pending status, got hash=%q status=%q",
			got.ExpectedConfigHash, got.ConfigSyncStatus)
	}

	// Agent sync reports matching ConfigHash -> synced
	syncResp, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("HandleAgentSync initial failed: %v", err)
	}
	if _, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		ConfigHash: syncResp.ConfigHash,
		UsersHash:  syncResp.UsersHash,
	}); err != nil {
		t.Fatalf("HandleAgentSync ack failed: %v", err)
	}

	list, err := nodeSvc.ListNodes(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListNodes failed: %v", err)
	}
	if list[0].ConfigSyncStatus != domain.NodeSyncStatusSynced || list[0].ExpectedConfigHash != syncResp.ConfigHash {
		t.Fatalf("expected synced after hash match, got hash=%q status=%q",
			list[0].ExpectedConfigHash, list[0].ConfigSyncStatus)
	}

	// Mutate node inbound & invalidate -> pending again with new expectedConfigHash
	if err := inboundRepo.Create(ctx, &domain.Inbound{
		NodeID:       created.ID,
		Tag:          "edge-vless",
		Port:         443,
		Protocol:     "vless",
		Enabled:      true,
		SettingsJSON: `{"decryption":"none"}`,
	}); err != nil {
		t.Fatalf("Create inbound failed: %v", err)
	}
	nodeSvc.InvalidateNode(created.ID)

	afterChange, err := nodeSvc.GetNode(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetNode after inbound change failed: %v", err)
	}
	if afterChange.ExpectedConfigHash == "" || afterChange.ExpectedConfigHash == syncResp.ConfigHash {
		t.Fatalf("expected updated expectedConfigHash, got %q", afterChange.ExpectedConfigHash)
	}
	if afterChange.ConfigSyncStatus != domain.NodeSyncStatusPending {
		t.Fatalf("expected pending after config change, got %q", afterChange.ConfigSyncStatus)
	}

	// Agent reports sync error -> error
	if _, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		ConfigHash: afterChange.ExpectedConfigHash,
		UsersHash:  syncResp.UsersHash,
		LastError:  "xray validate failed",
	}); err != nil {
		t.Fatalf("HandleAgentSync error report failed: %v", err)
	}
	afterErr, _ := nodeSvc.GetNode(ctx, created.ID)
	if afterErr.ConfigSyncStatus != domain.NodeSyncStatusError {
		t.Fatalf("expected error status, got %q", afterErr.ConfigSyncStatus)
	}

	// Degraded snapshot build (e.g. corrupt outbounds_json on one node, or nil compiler) must not fail ListNodes/GetNode
	corrupt, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Corrupt Node",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode corrupt failed: %v", err)
	}
	if err := nodeRepo.UpdateNodeConfig(ctx, corrupt.ID, "{bad-json", "", ""); err != nil {
		t.Fatalf("UpdateNodeConfig failed: %v", err)
	}
	nodeSvc.InvalidateNode(corrupt.ID)

	listWithCorrupt, err := nodeSvc.ListNodes(ctx)
	if err != nil || len(listWithCorrupt) != 2 {
		t.Fatalf("ListNodes must not fail when one node snapshot fails: len=%d err=%v", len(listWithCorrupt), err)
	}
	if listWithCorrupt[1].ExpectedConfigHash != "" || listWithCorrupt[1].ConfigSyncStatus != domain.NodeSyncStatusPending {
		t.Fatalf("expected graceful empty hash + pending fallback, got hash=%q status=%q",
			listWithCorrupt[1].ExpectedConfigHash, listWithCorrupt[1].ConfigSyncStatus)
	}

	nilCompilerSvc := service.NewNodeService(nodeRepo, inboundRepo, nil, nil)
	nilList, err := nilCompilerSvc.ListNodes(ctx)
	if err != nil || len(nilList) != 2 {
		t.Fatalf("ListNodes with nil compiler failed: %v", err)
	}
	if nilList[0].ExpectedConfigHash != "" || nilList[0].ConfigSyncStatus != domain.NodeSyncStatusError {
		t.Fatalf("expected empty expectedConfigHash and preserved error status with nil compiler, got %+v", nilList[0])
	}
}

func TestNodeService_RemoteGeoUpdate_AsyncCommandDedupSyncFallbackAndExpiration(t *testing.T) {
	nodeSvc, _, _, _, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	now := time.Date(2026, 11, 19, 13, 0, 0, 0, time.UTC)
	nodeSvc.WithNowFunc(func() time.Time { return now })

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Geo Node",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// 1. Input & existence checks
	if _, err := nodeSvc.RequestNodeGeoUpdate(ctx, 0); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for nodeId=0, got %v", err)
	}
	if _, err := nodeSvc.RequestNodeGeoUpdate(ctx, 99999); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing node, got %v", err)
	}

	// 2. Concurrent callers deduplicate onto the same queued commandId immediately
	r1, err := nodeSvc.RequestNodeGeoUpdate(ctx, created.ID)
	if err != nil {
		t.Fatalf("RequestNodeGeoUpdate #1 failed: %v", err)
	}
	r2, err := nodeSvc.RequestNodeGeoUpdate(ctx, created.ID)
	if err != nil {
		t.Fatalf("RequestNodeGeoUpdate #2 failed: %v", err)
	}
	if !r1.Pending || r1.CommandID == "" || r1.Status != domain.NodeCommandStatusQueued {
		t.Fatalf("unexpected geo enqueue #1: %+v", r1)
	}
	if r2.CommandID != r1.CommandID {
		t.Fatalf("expected deduplicated commandId %q, got %q", r1.CommandID, r2.CommandID)
	}

	// 3. Agent picks up command via HandleAgentSync and reports result via Sync fallback CommandResults
	syncResp, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("HandleAgentSync #1 failed: %v", err)
	}
	if len(syncResp.Commands) != 1 || syncResp.Commands[0].ID != r1.CommandID || syncResp.Commands[0].Type != domain.NodeCommandTypeGeoDataUpdate {
		t.Fatalf("expected geodata_update command, got %+v", syncResp.Commands)
	}

	// Request while dispatched still reuses same commandId with status="dispatched"
	r3, err := nodeSvc.RequestNodeGeoUpdate(ctx, created.ID)
	if err != nil {
		t.Fatalf("RequestNodeGeoUpdate while dispatched failed: %v", err)
	}
	if r3.CommandID != r1.CommandID || r3.Status != domain.NodeCommandStatusDispatched {
		t.Fatalf("expected reused dispatched commandId %q, got %+v", r1.CommandID, r3)
	}

	// Fallback result via HandleAgentSync.CommandResults completes the command
	ackResp, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		ConfigHash: syncResp.ConfigHash,
		UsersHash:  syncResp.UsersHash,
		CommandResults: []domain.AgentCommandResult{
			{
				ID:            r1.CommandID,
				Type:          domain.NodeCommandTypeGeoDataUpdate,
				Status:        domain.NodeCommandStatusSucceeded,
				GeoIPSize:     10485760,
				GeoSiteSize:   5242880,
				DurationMs:    3240,
				UpdatedAtUnix: 1732020004,
			},
		},
	})
	if err != nil {
		t.Fatalf("fallback CommandResults HandleAgentSync failed: %v", err)
	}
	if len(ackResp.Commands) != 0 {
		t.Fatalf("expected 0 commands after completion, got %+v", ackResp.Commands)
	}

	snap, err := nodeSvc.GetNodeCommandStatus(ctx, created.ID, r1.CommandID)
	if err != nil {
		t.Fatalf("GetNodeCommandStatus failed: %v", err)
	}
	expectedUpdatedAt := time.Unix(1732020004, 0).UTC().Format(time.RFC3339)
	if snap.Status != domain.NodeCommandStatusSucceeded || snap.GeoResult == nil ||
		snap.GeoResult.GeoIPSize != 10485760 || snap.GeoResult.GeoSiteSize != 5242880 ||
		snap.GeoResult.DurationMs != 3240 || snap.GeoResult.UpdatedAt != expectedUpdatedAt {
		t.Fatalf("unexpected geo command snapshot: %+v", snap)
	}

	// 4. After completion, new geo update creates a fresh commandId; if agent never picks it up > 180s -> expires
	r4, err := nodeSvc.RequestNodeGeoUpdate(ctx, created.ID)
	if err != nil {
		t.Fatalf("RequestNodeGeoUpdate #4 failed: %v", err)
	}
	if r4.CommandID == r1.CommandID {
		t.Fatalf("expected new commandId after prior completion")
	}
	now = now.Add(181 * time.Second)
	expiredSnap, err := nodeSvc.GetNodeCommandStatus(ctx, created.ID, r4.CommandID)
	if err != nil {
		t.Fatalf("GetNodeCommandStatus expired failed: %v", err)
	}
	if expiredSnap.Status != domain.NodeCommandStatusExpired {
		t.Fatalf("expected status=expired, got %+v", expiredSnap)
	}
}

func TestNodeService_Snapshot_IncludesRemoteSubRouteRulesWithoutRoutingSave(t *testing.T) {
	nodeSvc, configSvc, _, nodeRepo, _, _ := setupNodeServiceTestEnv(t)
	configSvc.WithNodeRepo(nodeRepo)
	ctx := context.Background()

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "JP SubRoute",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	// Add a remote outbound target for the SubRoute without ever calling SaveRoutingConfigByNode.
	if err := configSvc.SaveOutboundByNode(ctx, created.ID, domain.Outbound{
		Tag:      "warp-out",
		Protocol: "freedom",
	}); err != nil {
		t.Fatalf("SaveOutboundByNode failed: %v", err)
	}

	// Create a remote inbound carrying an enabled SubRoute.
	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   created.ID,
		Tag:      "jp-vless",
		Port:     18443,
		Protocol: "vless",
		Enabled:  true,
		SubRoutesJson: `[
			{"id":"sr-1","name":"JP Warp","routeId":101,"outboundTag":"warp-out","enabled":true,"allowedUsers":["alice@example.com"]}
		]`,
	}); err != nil {
		t.Fatalf("CreateInbound failed: %v", err)
	}

	assertHasSubRouteRule := func(label string, rawJSON []byte) {
		t.Helper()
		var parsed struct {
			Routing struct {
				Rules []struct {
					InboundTag  []string `json:"inboundTag"`
					VlessRoute  string   `json:"vlessRoute"`
					OutboundTag string   `json:"outboundTag"`
					User        []string `json:"user"`
				} `json:"rules"`
			} `json:"routing"`
		}
		if err := json.Unmarshal(rawJSON, &parsed); err != nil {
			t.Fatalf("%s: unmarshal compiled config failed: %v", label, err)
		}
		for _, r := range parsed.Routing.Rules {
			if r.VlessRoute == "101" && r.OutboundTag == "warp-out" && len(r.InboundTag) == 1 && r.InboundTag[0] == "jp-vless" && len(r.User) == 1 && r.User[0] == "alice@example.com" {
				return
			}
		}
		t.Fatalf("%s: missing expected SubRoute vlessRoute=101 rule in compiled routing: %+v", label, parsed.Routing.Rules)
	}

	// 1. Agent snapshot from NodeService.HandleAgentSync
	syncResp, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("HandleAgentSync failed: %v", err)
	}
	assertHasSubRouteRule("NodeService.HandleAgentSync snapshot", []byte(syncResp.ConfigJSON))

	// 2. ConfigView preview from ConfigService.GetNodeCompiledConfigRaw
	previewRaw, err := configSvc.GetNodeCompiledConfigRaw(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetNodeCompiledConfigRaw failed: %v", err)
	}
	assertHasSubRouteRule("ConfigService.GetNodeCompiledConfigRaw", previewRaw)

	// 3. RoutingView UI from ConfigService.GetRoutingConfigByNode
	uiRouting, err := configSvc.GetRoutingConfigByNode(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetRoutingConfigByNode failed: %v", err)
	}
	foundUI := false
	for _, r := range uiRouting.Rules {
		if r.VlessRoute == "101" && r.OutboundTag == "warp-out" {
			foundUI = true
			break
		}
	}
	if !foundUI {
		t.Fatalf("GetRoutingConfigByNode missing SubRoute rule vlessRoute=101: %+v", uiRouting.Rules)
	}
}

func TestNodeService_RenderInstallScript_EnvFileAndInterval(t *testing.T) {
	nodeSvc, _, _, _, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Secure Node",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	script, err := nodeSvc.RenderInstallScript(ctx, created.ID, "https://panel.example.test")
	if err != nil {
		t.Fatalf("RenderInstallScript failed: %v", err)
	}

	for _, mustHave := range []string{
		"id -u",
		"sudo bash",
		"uname -m",
		"x86_64|amd64",
		"aarch64|arm64",
		"xray binary not found",
		"AGENT_BIN_URL",
		"https://github.com/coding-leaf/xray-panel/releases/latest/download/xray-agent-linux-${ARCH}",
		"curl -fsSL",
		"wget -qO",
		`install -m 0755 "$TMP_BIN" /usr/local/bin/xray-agent`,
		"/etc/xray-agent/agent.env",
		"0600",
		"EnvironmentFile=/etc/xray-agent/agent.env",
		"MASTER_URL=",
		"AGENT_TOKEN=",
		"--interval 60s",
		"127.0.0.1:8080",
		"XRAY_AGENT_ENV_EOF",
		"XRAY_AGENT_SERVICE_EOF",
	} {
		if !strings.Contains(script, mustHave) {
			t.Errorf("install script missing %q:\n%s", mustHave, script)
		}
	}

	if strings.Contains(script, "<<EOF") {
		t.Fatalf("install script must not use bare <<EOF heredoc delimiter:\n%s", script)
	}

	if strings.Contains(script, created.Token) {
		t.Fatalf("install script leaked plaintext node token")
	}

	for _, line := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "ExecStart=") {
			if strings.Contains(trimmed, "--token") {
				t.Errorf("ExecStart must not pass plaintext --token CLI arg: %s", trimmed)
			}
			if !strings.Contains(trimmed, "--interval 60s") {
				t.Errorf("ExecStart must use --interval 60s: %s", trimmed)
			}
		}
	}
}

func TestNodeService_RenderInstallScript_VerifySmokeAndRollback(t *testing.T) {
	nodeSvc, _, _, _, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Verify Node",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	script, err := nodeSvc.RenderInstallScript(ctx, created.ID, "https://panel.example.test")
	if err != nil {
		t.Fatalf("RenderInstallScript failed: %v", err)
	}

	if strings.Contains(script, "\r") {
		t.Fatalf("rendered install script must use pure LF line endings (found CR)")
	}

	for _, mustHave := range []string{
		`NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"`,
		"AGENT_BIN_SHA256",
		"AGENT_CHECKSUMS_URL",
		"checksums-sha256.txt",
		"sha256sum",
		"shasum -a 256",
		"openssl dgst -sha256",
		"od -An -tx1 -N20",
		"7f454c46",
		"3e00",
		"b700",
		`--version >/dev/null 2>&1`,
		`--help >/dev/null 2>&1`,
		"BACKUP_BIN",
		"systemctl is-active --quiet xray-agent.service",
		"systemctl restart xray-agent.service",
	} {
		if !strings.Contains(script, mustHave) {
			t.Errorf("rendered install script missing %q", mustHave)
		}
	}

	idxVerify := strings.Index(script, "7f454c46")
	idxSmoke := strings.Index(script, "--version >/dev/null 2>&1")
	idxStop := strings.Index(script, "systemctl stop xray-agent")
	if idxVerify < 0 || idxSmoke < 0 || idxStop < 0 {
		t.Fatalf("missing expected phase markers: verify=%d smoke=%d stop=%d", idxVerify, idxSmoke, idxStop)
	}
	if idxVerify > idxStop || idxSmoke > idxStop {
		t.Fatalf("ELF verification (%d) and smoke test (%d) must run BEFORE systemctl stop (%d)", idxVerify, idxSmoke, idxStop)
	}
}

func TestNodeService_WriteEndpoints_PopulateSyncStatus(t *testing.T) {
	nodeSvc, _, _, _, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	// 1. CreateNode must populate ExpectedConfigHash and ConfigSyncStatus
	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Write Sync Node",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	if created.ExpectedConfigHash == "" || created.ConfigSyncStatus != domain.NodeSyncStatusPending {
		t.Fatalf("CreateNode missing sync status: hash=%q status=%q", created.ExpectedConfigHash, created.ConfigSyncStatus)
	}

	// Sync agent so node becomes "synced"
	syncResp, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("initial sync failed: %v", err)
	}
	if _, err := nodeSvc.HandleAgentSync(ctx, created.ID, &domain.AgentSyncRequest{
		ConfigHash: syncResp.ConfigHash,
		UsersHash:  syncResp.UsersHash,
	}); err != nil {
		t.Fatalf("ack sync failed: %v", err)
	}

	// 2. UpdateNode must populate ExpectedConfigHash and ConfigSyncStatus
	newName := "Write Sync Node Renamed"
	updated, err := nodeSvc.UpdateNode(ctx, created.ID, domain.UpdateNodeDTO{Name: &newName})
	if err != nil {
		t.Fatalf("UpdateNode failed: %v", err)
	}
	if updated.ExpectedConfigHash != syncResp.ConfigHash || updated.ConfigSyncStatus != domain.NodeSyncStatusSynced {
		t.Fatalf("UpdateNode missing sync status: hash=%q status=%q", updated.ExpectedConfigHash, updated.ConfigSyncStatus)
	}

	// 3. SetNodeDesiredState must populate ExpectedConfigHash and ConfigSyncStatus
	drained, err := nodeSvc.SetNodeDesiredState(ctx, created.ID, domain.NodeStateDraining)
	if err != nil {
		t.Fatalf("SetNodeDesiredState failed: %v", err)
	}
	if drained.ExpectedConfigHash != syncResp.ConfigHash || drained.ConfigSyncStatus != domain.NodeSyncStatusSynced {
		t.Fatalf("SetNodeDesiredState missing sync status: hash=%q status=%q", drained.ExpectedConfigHash, drained.ConfigSyncStatus)
	}

	// 4. ResetNodeCycleTraffic must populate ExpectedConfigHash and ConfigSyncStatus
	reset, err := nodeSvc.ResetNodeCycleTraffic(ctx, created.ID)
	if err != nil {
		t.Fatalf("ResetNodeCycleTraffic failed: %v", err)
	}
	if reset.ExpectedConfigHash != syncResp.ConfigHash || reset.ConfigSyncStatus != domain.NodeSyncStatusSynced {
		t.Fatalf("ResetNodeCycleTraffic missing sync status: hash=%q status=%q", reset.ExpectedConfigHash, reset.ConfigSyncStatus)
	}
}

func TestNodeService_HandleAgentSync_DiskConfigHashDelivery(t *testing.T) {
	nodeSvc, configSvc, userSvc, _, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	node, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "DiskHash Node",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   node.ID,
		Tag:      "edge-vless",
		Protocol: "vless",
		Port:     443,
		Listen:   "0.0.0.0",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("CreateInbound failed: %v", err)
	}
	if _, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "alice@example.com",
		InboundTags: []string{"edge-vless"},
	}); err != nil {
		t.Fatalf("CreateUser alice failed: %v", err)
	}

	// 1. Initial sync returns full ConfigJSON.
	resp1, err := nodeSvc.HandleAgentSync(ctx, node.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("initial HandleAgentSync failed: %v", err)
	}
	if resp1.ConfigJSON == "" {
		t.Fatalf("expected non-empty ConfigJSON on initial sync")
	}
	sum1 := sha256.Sum256([]byte(resp1.ConfigJSON))
	diskHash1 := hex.EncodeToString(sum1[:])

	// 2. Matching ConfigHash, UsersHash, and DiskConfigHash -> short-circuit omits ConfigJSON.
	resp2, err := nodeSvc.HandleAgentSync(ctx, node.ID, &domain.AgentSyncRequest{
		ConfigHash:     resp1.ConfigHash,
		UsersHash:      resp1.UsersHash,
		DiskConfigHash: diskHash1,
	})
	if err != nil {
		t.Fatalf("steady HandleAgentSync failed: %v", err)
	}
	if !resp2.ConfigUnchanged || !resp2.UsersUnchanged || resp2.ConfigJSON != "" {
		t.Fatalf("expected steady short-circuit without ConfigJSON, got unchanged=%v/%v configLen=%d", resp2.ConfigUnchanged, resp2.UsersUnchanged, len(resp2.ConfigJSON))
	}

	// 3. Disk tampering/drift even when ConfigHash and UsersHash match -> ConfigUnchanged=true, ConfigJSON delivered!
	respDrift, err := nodeSvc.HandleAgentSync(ctx, node.ID, &domain.AgentSyncRequest{
		ConfigHash:     resp1.ConfigHash,
		UsersHash:      resp1.UsersHash,
		DiskConfigHash: "tampered-disk-hash",
	})
	if err != nil {
		t.Fatalf("drift HandleAgentSync failed: %v", err)
	}
	if !respDrift.ConfigUnchanged || !respDrift.UsersUnchanged {
		t.Fatalf("expected ConfigUnchanged=true UsersUnchanged=true on disk-only drift, got %v/%v", respDrift.ConfigUnchanged, respDrift.UsersUnchanged)
	}
	if respDrift.ConfigJSON != resp1.ConfigJSON {
		t.Fatalf("expected Master to deliver authoritative ConfigJSON when DiskConfigHash mismatches")
	}

	// 4. User mutation: new Agent with old DiskConfigHash gets ConfigUnchanged=true, UsersUnchanged=false, AND updated ConfigJSON.
	if _, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "bob@example.com",
		InboundTags: []string{"edge-vless"},
	}); err != nil {
		t.Fatalf("CreateUser bob failed: %v", err)
	}
	respUserNewAgent, err := nodeSvc.HandleAgentSync(ctx, node.ID, &domain.AgentSyncRequest{
		ConfigHash:     resp1.ConfigHash,
		UsersHash:      resp1.UsersHash,
		DiskConfigHash: diskHash1,
	})
	if err != nil {
		t.Fatalf("user mutation new-agent sync failed: %v", err)
	}
	if !respUserNewAgent.ConfigUnchanged || respUserNewAgent.UsersUnchanged {
		t.Fatalf("expected ConfigUnchanged=true UsersUnchanged=false, got %v/%v", respUserNewAgent.ConfigUnchanged, respUserNewAgent.UsersUnchanged)
	}
	if respUserNewAgent.ConfigJSON == "" || !strings.Contains(respUserNewAgent.ConfigJSON, "bob@example.com") {
		t.Fatalf("expected updated ConfigJSON containing bob@example.com for new agent, got %q", respUserNewAgent.ConfigJSON)
	}

	// 5. Legacy Agent compatibility: omits DiskConfigHash ("") -> Master omits ConfigJSON when ConfigUnchanged=true.
	respLegacyAgent, err := nodeSvc.HandleAgentSync(ctx, node.ID, &domain.AgentSyncRequest{
		ConfigHash: resp1.ConfigHash,
		UsersHash:  resp1.UsersHash,
	})
	if err != nil {
		t.Fatalf("user mutation legacy-agent sync failed: %v", err)
	}
	if !respLegacyAgent.ConfigUnchanged || respLegacyAgent.UsersUnchanged {
		t.Fatalf("expected ConfigUnchanged=true UsersUnchanged=false for legacy agent, got %v/%v", respLegacyAgent.ConfigUnchanged, respLegacyAgent.UsersUnchanged)
	}
	if respLegacyAgent.ConfigJSON != "" {
		t.Fatalf("expected empty ConfigJSON for legacy agent omitting DiskConfigHash, got len=%d", len(respLegacyAgent.ConfigJSON))
	}
}

func TestNodeService_DualLayerSubExposure_SQLiteAndRelayIsolation(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "dual_layer_exposure.db")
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
	settingRepo := repository.NewSettingRepository(db)

	compiler := xray.NewXrayCompiler(8080)
	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler)
	configPath := filepath.Join(t.TempDir(), "xray_config.json")
	configMgr := xray.NewConfigManager(configPath, "")
	configSvc := service.NewConfigService(configMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeCacheInvalidator(nodeSvc)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc).
		WithNodeCacheInvalidator(nodeSvc)
	subSvc := service.NewSubService(userRepo, inboundRepo, settingRepo).WithNodeRepo(nodeRepo)

	ctx := context.Background()
	if err := settingRepo.Set(ctx, "sub_show_info_nodes", "false"); err != nil {
		t.Fatalf("Set sub_show_info_nodes failed: %v", err)
	}
	if err := settingRepo.Set(ctx, "sub_domain", "master.example.com"); err != nil {
		t.Fatalf("Set sub_domain failed: %v", err)
	}

	// 1. Create a relay-only remote node (DirectSubEnabled = &false) + a direct remote node (DirectSubEnabled = nil -> &true)
	falseVal := false
	relayNode, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:             "gcp-relay-exit",
		Host:             "127.0.0.10",
		Region:           "SG",
		DirectSubEnabled: &falseVal,
	})
	if err != nil {
		t.Fatalf("CreateNode relayNode failed: %v", err)
	}
	if relayNode.DirectSubEnabled == nil || *relayNode.DirectSubEnabled || relayNode.IsDirectSubEnabled() {
		t.Fatalf("expected relayNode DirectSubEnabled=false, got ptr=%v", relayNode.DirectSubEnabled)
	}

	directNode, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:   "jp-direct-01",
		Host:   "127.0.0.11",
		Region: "JP",
	})
	if err != nil {
		t.Fatalf("CreateNode directNode failed: %v", err)
	}
	if directNode.DirectSubEnabled == nil || !*directNode.DirectSubEnabled {
		t.Fatalf("expected directNode DirectSubEnabled=true by default, got ptr=%v", directNode.DirectSubEnabled)
	}

	// Inject Master local outbound pointing to relayNode (127.0.0.10:20443) so extractStaticRelayClients activates
	nodeSvc.WithLocalOutboundsProvider(func(context.Context) ([]domain.Outbound, error) {
		return []domain.Outbound{
			{
				Tag:          "to-gcp-sg",
				Protocol:     "vless",
				SettingsJSON: `{"vnext":[{"address":"127.0.0.10","port":20443,"users":[{"id":"99999999-9999-4999-8999-999999999999","flow":""}]}]}`,
			},
		}, nil
	})

	// 2. Create inbounds:
	// - master-public: NodeID=0, SubExposed=true (default)
	// - master-internal: NodeID=0, SubExposed=&false
	// - gcp-relay-in: NodeID=relayNode.ID, SubExposed=true (blocked by node DirectSubEnabled=false)
	// - jp-hidden-in: NodeID=directNode.ID, SubExposed=&false (blocked by inbound SubExposed=false)
	// - jp-public-in: NodeID=directNode.ID, SubExposed=true
	inboundsToCreate := []*domain.Inbound{
		{
			NodeID:         0,
			Tag:            "master-public",
			Remark:         "主控入口",
			Port:           443,
			Protocol:       "vless",
			Enabled:        true,
			StreamSettings: `{"network":"tcp","security":"none"}`,
		},
		{
			NodeID:         0,
			Tag:            "master-internal",
			Remark:         "主控内部",
			Port:           1443,
			Protocol:       "vless",
			Enabled:        true,
			SubExposed:     &falseVal,
			StreamSettings: `{"network":"tcp","security":"none"}`,
		},
		{
			NodeID:         relayNode.ID,
			Tag:            "gcp-relay-in",
			Remark:         "GCP落地",
			Port:           20443,
			Protocol:       "vless",
			Enabled:        true,
			StreamSettings: `{"network":"tcp","security":"none"}`,
		},
		{
			NodeID:         directNode.ID,
			Tag:            "jp-hidden-in",
			Remark:         "日本隐藏",
			Port:           21443,
			Protocol:       "vless",
			Enabled:        true,
			SubExposed:     &falseVal,
			StreamSettings: `{"network":"tcp","security":"none"}`,
		},
		{
			NodeID:         directNode.ID,
			Tag:            "jp-public-in",
			Remark:         "日本直连",
			Port:           22443,
			Protocol:       "vless",
			Enabled:        true,
			StreamSettings: `{"network":"tcp","security":"none"}`,
		},
	}
	for _, ib := range inboundsToCreate {
		if err := configSvc.CreateInbound(ctx, ib); err != nil {
			t.Fatalf("CreateInbound %s failed: %v", ib.Tag, err)
		}
	}

	// Verify SQLite round-trip via ListInbounds & GetNode
	listedNodes, err := nodeSvc.ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes failed: %v", err)
	}
	for _, n := range listedNodes {
		if n.ID == relayNode.ID && (n.DirectSubEnabled == nil || *n.DirectSubEnabled) {
			t.Fatalf("SQLite round-trip lost relayNode DirectSubEnabled=false: %+v", n)
		}
		if n.ID == directNode.ID && (n.DirectSubEnabled == nil || !*n.DirectSubEnabled) {
			t.Fatalf("SQLite round-trip lost directNode DirectSubEnabled=true: %+v", n)
		}
	}
	listedInbounds, err := configSvc.ListInbounds(ctx)
	if err != nil {
		t.Fatalf("ListInbounds failed: %v", err)
	}
	for _, ib := range listedInbounds {
		if (ib.Tag == "master-internal" || ib.Tag == "jp-hidden-in") && (ib.SubExposed == nil || *ib.SubExposed) {
			t.Fatalf("SQLite round-trip lost SubExposed=false for %s", ib.Tag)
		}
	}

	// 3. Create user authorized on ALL tags (simulating legacy/accidental authorization)
	user, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "sub-isolation@example.com",
		InboundTags: []string{"master-public", "master-internal", "gcp-relay-in", "jp-hidden-in", "jp-public-in"},
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// 4. Verify /sub formats (raw, clash, sing-box) ONLY expose master-public & jp-public-in
	for _, format := range []string{"raw", "clash", "sing-box"} {
		_, exported, err := subSvc.ExportUserSubscription(ctx, user.SubToken, "", "master.example.com", format)
		if err != nil {
			t.Fatalf("ExportUserSubscription(%s) failed: %v", format, err)
		}
		if !strings.Contains(exported, "主控入口") && !strings.Contains(exported, protocol.EscapeRemark("主控入口")) {
			t.Errorf("format %s missing master-public: %s", format, exported)
		}
		if !strings.Contains(exported, "日本直连") && !strings.Contains(exported, protocol.EscapeRemark("日本直连")) {
			t.Errorf("format %s missing jp-public-in: %s", format, exported)
		}
		for _, forbidden := range []string{"主控内部", protocol.EscapeRemark("主控内部"), "GCP落地", protocol.EscapeRemark("GCP落地"), "日本隐藏", protocol.EscapeRemark("日本隐藏")} {
			if strings.Contains(exported, forbidden) {
				t.Errorf("format %s leaked hidden/relay inbound %q: %s", format, forbidden, exported)
			}
		}
	}

	// 5. Verify GetUserShareInfo ONLY exposes master-public & jp-public-in
	shareResp, err := subSvc.GetUserShareInfo(ctx, user.ID, "https://master.example.com")
	if err != nil {
		t.Fatalf("GetUserShareInfo failed: %v", err)
	}
	if len(shareResp.Nodes) != 2 {
		t.Fatalf("expected exactly 2 share nodes, got %d: %+v", len(shareResp.Nodes), shareResp.Nodes)
	}
	if shareResp.Nodes[0].Tag != "master-public" || shareResp.Nodes[1].Tag != "jp-public-in" {
		t.Fatalf("unexpected share nodes: %+v", shareResp.Nodes)
	}

	// 6. Verify relayNode (DirectSubEnabled=false) STILL compiles its inbound and receives extractStaticRelayClients!
	syncResp, err := nodeSvc.HandleAgentSync(ctx, relayNode.ID, &domain.AgentSyncRequest{
		DiskConfigHash: "missing",
	})
	if err != nil {
		t.Fatalf("HandleAgentSync for relayNode failed: %v", err)
	}
	if !strings.Contains(syncResp.ConfigJSON, `"tag": "gcp-relay-in"`) {
		t.Fatalf("expected relayNode compiled ConfigJSON to contain gcp-relay-in, got:\n%s", syncResp.ConfigJSON)
	}
	if !strings.Contains(syncResp.ConfigJSON, "relay-auto:to-gcp-sg@internal") {
		t.Fatalf("expected relayNode compiled ConfigJSON to contain static relay client relay-auto:to-gcp-sg@internal, got:\n%s", syncResp.ConfigJSON)
	}

	// Also verify directNode's SubExposed=false inbound is STILL compiled for Xray listening
	directSyncResp, err := nodeSvc.HandleAgentSync(ctx, directNode.ID, &domain.AgentSyncRequest{
		DiskConfigHash: "missing",
	})
	if err != nil {
		t.Fatalf("HandleAgentSync for directNode failed: %v", err)
	}
	if !strings.Contains(directSyncResp.ConfigJSON, `"tag": "jp-hidden-in"`) {
		t.Fatalf("expected directNode compiled ConfigJSON to still listen on SubExposed=false inbound jp-hidden-in")
	}

	// 7. Verify UpdateNode toggling DirectSubEnabled false -> true restores exposure
	trueVal := true
	if _, err := nodeSvc.UpdateNode(ctx, relayNode.ID, domain.UpdateNodeDTO{DirectSubEnabled: &trueVal}); err != nil {
		t.Fatalf("UpdateNode DirectSubEnabled=true failed: %v", err)
	}
	shareAfterToggle, err := subSvc.GetUserShareInfo(ctx, user.ID, "https://master.example.com")
	if err != nil {
		t.Fatalf("GetUserShareInfo after toggle failed: %v", err)
	}
	if len(shareAfterToggle.Nodes) != 3 {
		t.Fatalf("expected 3 share nodes after enabling DirectSubEnabled on relayNode, got %d: %+v", len(shareAfterToggle.Nodes), shareAfterToggle.Nodes)
	}
}

type spyNodeRepository struct {
	domain.NodeRepository
	listAllCalls        atomic.Int64
	getByTokenHashCalls atomic.Int64
	countInboundsCalls  atomic.Int64
}

func (s *spyNodeRepository) ListAll(ctx context.Context) ([]domain.Node, error) {
	s.listAllCalls.Add(1)
	return s.NodeRepository.ListAll(ctx)
}

func (s *spyNodeRepository) GetByTokenHash(ctx context.Context, tokenHash string) (*domain.Node, error) {
	s.getByTokenHashCalls.Add(1)
	return s.NodeRepository.GetByTokenHash(ctx, tokenHash)
}

func (s *spyNodeRepository) CountInbounds(ctx context.Context, nodeID uint) (int64, error) {
	s.countInboundsCalls.Add(1)
	return s.NodeRepository.CountInbounds(ctx, nodeID)
}

func TestNodeService_AuthenticateAgent_SnapshotCacheAndInvalidation(t *testing.T) {
	_, _, _, baseNodeRepo, inboundRepo, userRepo := setupNodeServiceTestEnv(t)
	spyRepo := &spyNodeRepository{NodeRepository: baseNodeRepo}
	compiler := xray.NewXrayCompiler(8080)

	var clockMu sync.Mutex
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	nodeSvc := service.NewNodeService(spyRepo, inboundRepo, userRepo, compiler).WithNowFunc(func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return now
	})
	ctx := context.Background()

	// Empty / whitespace tokens must fail closed with 0 DB calls even on cold cache.
	if _, err := nodeSvc.AuthenticateAgent(ctx, "   "); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for empty token, got %v", err)
	}
	if spyRepo.listAllCalls.Load() != 0 || spyRepo.getByTokenHashCalls.Load() != 0 {
		t.Fatalf("expected 0 DB calls on empty token, got listAll=%d getByTokenHash=%d", spyRepo.listAllCalls.Load(), spyRepo.getByTokenHashCalls.Load())
	}

	// Create initial node and reset counters.
	created1, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Cache-Node-1",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	spyRepo.listAllCalls.Store(0)
	spyRepo.getByTokenHashCalls.Store(0)

	// 1. First authentication loads snapshot once via ListAll (never GetByTokenHash).
	authed, err := nodeSvc.AuthenticateAgent(ctx, created1.Token)
	if err != nil || authed == nil || authed.ID != created1.ID {
		t.Fatalf("expected AuthenticateAgent to succeed for node 1, got node=%+v err=%v", authed, err)
	}
	if spyRepo.listAllCalls.Load() != 1 || spyRepo.getByTokenHashCalls.Load() != 0 {
		t.Fatalf("expected 1 ListAll and 0 GetByTokenHash after warmup, got listAll=%d getByTokenHash=%d", spyRepo.listAllCalls.Load(), spyRepo.getByTokenHashCalls.Load())
	}

	// 2. Flood 100 distinct forged random tokens + 40 valid calls concurrently -> 0 extra DB calls!
	var wg sync.WaitGroup
	errCh := make(chan error, 140)
	for i := 0; i < 100; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := nodeSvc.AuthenticateAgent(ctx, fmt.Sprintf("forged-random-token-%04d", i)); !errors.Is(err, domain.ErrUnauthorized) {
				errCh <- fmt.Errorf("forged token %d expected ErrUnauthorized, got %v", i, err)
			}
		}()
	}
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := nodeSvc.AuthenticateAgent(ctx, created1.Token)
			if err != nil || n == nil || n.ID != created1.ID {
				errCh <- fmt.Errorf("valid token expected node %d, got node=%+v err=%v", created1.ID, n, err)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatal(e)
	}
	if spyRepo.listAllCalls.Load() != 1 || spyRepo.getByTokenHashCalls.Load() != 0 {
		t.Fatalf("expected 0 DB calls during forged token flood, got listAll=%d getByTokenHash=%d", spyRepo.listAllCalls.Load(), spyRepo.getByTokenHashCalls.Load())
	}

	// 3. CreateNode immediately invalidates cache.
	created2, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Cache-Node-2",
		Host: "127.0.0.1",
	})
	if err != nil {
		t.Fatalf("CreateNode 2 failed: %v", err)
	}
	authed2, err := nodeSvc.AuthenticateAgent(ctx, created2.Token)
	if err != nil || authed2 == nil || authed2.ID != created2.ID {
		t.Fatalf("expected newly created node 2 to authenticate immediately, got node=%+v err=%v", authed2, err)
	}
	if spyRepo.listAllCalls.Load() != 2 {
		t.Fatalf("expected ListAll count 2 after CreateNode invalidation, got %d", spyRepo.listAllCalls.Load())
	}

	// 4. UpdateNode (disable / enable) immediately invalidates cache.
	disabled := false
	if _, err := nodeSvc.UpdateNode(ctx, created1.ID, domain.UpdateNodeDTO{Enabled: &disabled}); err != nil {
		t.Fatalf("UpdateNode disable failed: %v", err)
	}
	if _, err := nodeSvc.AuthenticateAgent(ctx, created1.Token); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden immediately after disabling node 1, got %v", err)
	}
	enabled := true
	if _, err := nodeSvc.UpdateNode(ctx, created1.ID, domain.UpdateNodeDTO{Enabled: &enabled}); err != nil {
		t.Fatalf("UpdateNode enable failed: %v", err)
	}
	if n, err := nodeSvc.AuthenticateAgent(ctx, created1.Token); err != nil || n == nil || n.ID != created1.ID {
		t.Fatalf("expected node 1 re-enabled immediately, got node=%+v err=%v", n, err)
	}

	// 5. RotateToken immediately invalidates cache.
	rotated, err := nodeSvc.RotateToken(ctx, created1.ID)
	if err != nil {
		t.Fatalf("RotateToken failed: %v", err)
	}
	if _, err := nodeSvc.AuthenticateAgent(ctx, created1.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected old token rejected immediately after RotateToken, got %v", err)
	}
	if n, err := nodeSvc.AuthenticateAgent(ctx, rotated.Token); err != nil || n == nil || n.ID != created1.ID {
		t.Fatalf("expected rotated token accepted immediately, got node=%+v err=%v", n, err)
	}

	// 6. DeleteNode immediately invalidates cache.
	if err := nodeSvc.DeleteNode(ctx, created2.ID); err != nil {
		t.Fatalf("DeleteNode failed: %v", err)
	}
	if _, err := nodeSvc.AuthenticateAgent(ctx, created2.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected deleted node token rejected immediately, got %v", err)
	}

	// 7. TTL expiration refreshes cache after 30s.
	beforeTTLCalls := spyRepo.listAllCalls.Load()
	clockMu.Lock()
	now = now.Add(31 * time.Second)
	clockMu.Unlock()
	if n, err := nodeSvc.AuthenticateAgent(ctx, rotated.Token); err != nil || n == nil || n.ID != created1.ID {
		t.Fatalf("expected node 1 to authenticate after TTL refresh, got node=%+v err=%v", n, err)
	}
	if spyRepo.listAllCalls.Load() != beforeTTLCalls+1 {
		t.Fatalf("expected 1 ListAll refresh after TTL expiry, got before=%d after=%d", beforeTTLCalls, spyRepo.listAllCalls.Load())
	}
	if spyRepo.getByTokenHashCalls.Load() != 0 {
		t.Fatalf("expected 0 GetByTokenHash calls throughout test, got %d", spyRepo.getByTokenHashCalls.Load())
	}
}

func TestNodeService_SummaryFlagsAndInboundCounts(t *testing.T) {
	_, _, _, baseNodeRepo, inboundRepo, userRepo := setupNodeServiceTestEnv(t)
	spyRepo := &spyNodeRepository{NodeRepository: baseNodeRepo}
	compiler := xray.NewXrayCompiler(8080)
	nodeSvc := service.NewNodeService(spyRepo, inboundRepo, userRepo, compiler)
	ctx := context.Background()

	// Verify PopulateConfigFlags edge cases directly
	n := &domain.Node{OutboundsJSON: " [] ", RoutingJSON: "{}", DNSJSON: " null "}
	n.PopulateConfigFlags()
	if n.HasCustomOutbounds || n.HasCustomRouting || n.HasCustomDNS {
		t.Fatalf("expected empty/placeholder JSON blobs to yield false flags, got %+v", n)
	}

	nodeA, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Node-A", Host: "127.0.0.1"})
	if err != nil {
		t.Fatalf("CreateNode A failed: %v", err)
	}
	nodeB, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Node-B", Host: "127.0.0.2"})
	if err != nil {
		t.Fatalf("CreateNode B failed: %v", err)
	}

	if err := baseNodeRepo.UpdateNodeConfig(
		ctx,
		nodeA.ID,
		`[{"tag":"direct","protocol":"freedom"}]`,
		`{"domainStrategy":"AsIs","rules":[]}`,
		`{"servers":["1.1.1.1"]}`,
	); err != nil {
		t.Fatalf("UpdateNodeConfig A failed: %v", err)
	}
	if err := baseNodeRepo.UpdateNodeConfig(ctx, nodeB.ID, "[]", "{}", "null"); err != nil {
		t.Fatalf("UpdateNodeConfig B failed: %v", err)
	}

	for i, tag := range []string{"a-in-1", "a-in-2"} {
		if err := inboundRepo.Create(ctx, &domain.Inbound{
			NodeID:   nodeA.ID,
			Tag:      tag,
			Port:     21000 + i,
			Protocol: "vless",
			Enabled:  true,
		}); err != nil {
			t.Fatalf("create inbound %s failed: %v", tag, err)
		}
	}

	// Cold ListNodes + warm ListNodes must populate InboundCount & flags without N+1 CountInbounds calls
	for pass := 0; pass < 2; pass++ {
		list, err := nodeSvc.ListNodes(ctx)
		if err != nil {
			t.Fatalf("ListNodes pass %d failed: %v", pass, err)
		}
		if len(list) != 2 {
			t.Fatalf("expected 2 nodes, got %d", len(list))
		}
		byID := map[uint]domain.Node{list[0].ID: list[0], list[1].ID: list[1]}
		gotA := byID[nodeA.ID]
		gotB := byID[nodeB.ID]
		if gotA.InboundCount != 2 || !gotA.HasCustomOutbounds || !gotA.HasCustomRouting || !gotA.HasCustomDNS {
			t.Fatalf("pass %d: unexpected Node-A summary: count=%d flags=(%v,%v,%v)",
				pass, gotA.InboundCount, gotA.HasCustomOutbounds, gotA.HasCustomRouting, gotA.HasCustomDNS)
		}
		if gotB.InboundCount != 0 || gotB.HasCustomOutbounds || gotB.HasCustomRouting || gotB.HasCustomDNS {
			t.Fatalf("pass %d: unexpected Node-B summary: count=%d flags=(%v,%v,%v)",
				pass, gotB.InboundCount, gotB.HasCustomOutbounds, gotB.HasCustomRouting, gotB.HasCustomDNS)
		}
	}
	if spyRepo.countInboundsCalls.Load() != 0 {
		t.Fatalf("expected ListNodes not to issue N+1 CountInbounds queries, got %d", spyRepo.countInboundsCalls.Load())
	}

	// GetNode must also populate InboundCount and config flags
	gotA, err := nodeSvc.GetNode(ctx, nodeA.ID)
	if err != nil {
		t.Fatalf("GetNode A failed: %v", err)
	}
	if gotA.InboundCount != 2 || !gotA.HasCustomOutbounds || !gotA.HasCustomRouting || !gotA.HasCustomDNS {
		t.Fatalf("unexpected GetNode A summary: count=%d flags=(%v,%v,%v)",
			gotA.InboundCount, gotA.HasCustomOutbounds, gotA.HasCustomRouting, gotA.HasCustomDNS)
	}
	gotB, err := nodeSvc.GetNode(ctx, nodeB.ID)
	if err != nil {
		t.Fatalf("GetNode B failed: %v", err)
	}
	if gotB.InboundCount != 0 || gotB.HasCustomOutbounds || gotB.HasCustomRouting || gotB.HasCustomDNS {
		t.Fatalf("unexpected GetNode B summary: count=%d flags=(%v,%v,%v)",
			gotB.InboundCount, gotB.HasCustomOutbounds, gotB.HasCustomRouting, gotB.HasCustomDNS)
	}
}

func TestNodeService_GetNodeDependencies_And_DeleteWithAction(t *testing.T) {
	nodeSvc, _, _, nodeRepo, inboundRepo, userRepo := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	nodeSvc.WithLocalOutboundsProvider(func(context.Context) ([]domain.Outbound, error) {
		return []domain.Outbound{
			{Tag: "direct", Protocol: "freedom", SettingsJSON: `{}`},
			{
				Tag:          "relay-vless",
				Protocol:     "vless",
				SettingsJSON: `{"vnext":[{"address":"203.0.113.10","port":443,"users":[{"id":"u1","flow":""}]}]}`,
			},
			{
				Tag:          "relay-trojan",
				Protocol:     "trojan",
				SettingsJSON: `{"servers":[{"address":"[203.0.113.10]","port":8443,"password":"p1"}]}`,
			},
			{
				Tag:          "relay-ss",
				Protocol:     "shadowsocks",
				SettingsJSON: `{"servers":[{"address":"203.0.113.10","port":9000,"password":"p2"}]}`,
			},
			{
				Tag:          "other-relay",
				Protocol:     "vless",
				SettingsJSON: `{"vnext":[{"address":"198.51.100.99","port":443,"users":[{"id":"u2"}]}]}`,
			},
		}, nil
	})

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "JP-Relay-Exit",
		Host: "203.0.113.10",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	emptyNode, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Empty-Node",
		Host: "198.51.100.1",
	})
	if err != nil {
		t.Fatalf("CreateNode empty failed: %v", err)
	}

	if err := nodeRepo.UpdateNodeConfig(
		ctx,
		created.ID,
		`[{"tag":"warp","protocol":"socks"}]`,
		`{}`,
		`{"servers":["8.8.8.8"]}`,
	); err != nil {
		t.Fatalf("UpdateNodeConfig failed: %v", err)
	}

	falseVal := false
	trueVal := true
	if err := inboundRepo.Create(ctx, &domain.Inbound{
		NodeID:     created.ID,
		Tag:        "jp",
		Remark:     "Tokyo Direct",
		Port:       443,
		Protocol:   "vless",
		Enabled:    true,
		SubExposed: &trueVal,
	}); err != nil {
		t.Fatalf("create jp inbound failed: %v", err)
	}
	if err := inboundRepo.Create(ctx, &domain.Inbound{
		NodeID:     created.ID,
		Tag:        "jp-relay",
		Remark:     "Tokyo Relay Only",
		Port:       8443,
		Protocol:   "trojan",
		Enabled:    true,
		SubExposed: &falseVal,
	}); err != nil {
		t.Fatalf("create jp-relay inbound failed: %v", err)
	}
	if err := inboundRepo.Create(ctx, &domain.Inbound{
		NodeID:   0,
		Tag:      "jp-2",
		Port:     10443,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("create master jp-2 inbound failed: %v", err)
	}
	if err := userRepo.Create(ctx, &domain.User{
		UUID:        "22222222-2222-2222-2222-222222222201",
		Email:       "dep-user@example.test",
		SubToken:    "sub-dep-user",
		InboundTag:  "jp",
		InboundTags: "jp,jp-2",
		Enabled:     true,
	}); err != nil {
		t.Fatalf("create user failed: %v", err)
	}

	// 1. Dependencies on busy node
	deps, err := nodeSvc.GetNodeDependencies(ctx, created.ID)
	if err != nil {
		t.Fatalf("GetNodeDependencies failed: %v", err)
	}
	if deps.NodeID != created.ID || deps.NodeName != "JP-Relay-Exit" || deps.CanDelete {
		t.Fatalf("unexpected dependency header: %+v", deps)
	}
	if !deps.HasCustomOutbounds || deps.HasCustomRouting || !deps.HasCustomDNS {
		t.Fatalf("unexpected custom flags: out=%v routing=%v dns=%v",
			deps.HasCustomOutbounds, deps.HasCustomRouting, deps.HasCustomDNS)
	}
	if len(deps.BoundInbounds) != 2 || deps.BoundInbounds[0].Tag != "jp" || !deps.BoundInbounds[0].SubExposed ||
		deps.BoundInbounds[1].Tag != "jp-relay" || deps.BoundInbounds[1].SubExposed {
		t.Fatalf("unexpected boundInbounds: %+v", deps.BoundInbounds)
	}
	if len(deps.ReferencingOutbounds) != 3 ||
		deps.ReferencingOutbounds[0].Tag != "relay-ss" ||
		deps.ReferencingOutbounds[1].Tag != "relay-trojan" ||
		deps.ReferencingOutbounds[2].Tag != "relay-vless" {
		t.Fatalf("unexpected referencingOutbounds: %+v", deps.ReferencingOutbounds)
	}

	// 2. Dependencies on empty node must serialize slices as [] (never null)
	emptyDeps, err := nodeSvc.GetNodeDependencies(ctx, emptyNode.ID)
	if err != nil {
		t.Fatalf("GetNodeDependencies empty failed: %v", err)
	}
	if !emptyDeps.CanDelete {
		t.Fatalf("expected CanDelete=true on empty node")
	}
	rawJSON, err := json.Marshal(emptyDeps)
	if err != nil {
		t.Fatalf("marshal emptyDeps failed: %v", err)
	}
	if !strings.Contains(string(rawJSON), `"boundInbounds":[]`) ||
		!strings.Contains(string(rawJSON), `"referencingOutbounds":[]`) {
		t.Fatalf("expected non-null empty arrays in JSON, got %s", string(rawJSON))
	}

	// 3. Missing node returns ErrNotFound
	if _, err := nodeSvc.GetNodeDependencies(ctx, 999999); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing node dependencies, got %v", err)
	}

	// 4. Invalid delete action returns ErrInvalidInput
	if _, err := nodeSvc.DeleteNodeWithAction(ctx, created.ID, "rebind"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for unsupported action, got %v", err)
	}

	// 5. Default delete (action=="") rejects with ErrNodeHasInbounds and includes conflict tags
	if _, err := nodeSvc.DeleteNodeWithAction(ctx, created.ID, ""); !errors.Is(err, domain.ErrNodeHasInbounds) ||
		!strings.Contains(err.Error(), "jp") || !strings.Contains(err.Error(), "jp-relay") {
		t.Fatalf("expected ErrNodeHasInbounds mentioning jp & jp-relay, got %v", err)
	}

	// 6. Warm agent auth cache, then cascade delete must invalidate auth cache and clean user tags
	if _, err := nodeSvc.AuthenticateAgent(ctx, created.Token); err != nil {
		t.Fatalf("AuthenticateAgent before cascade delete failed: %v", err)
	}
	deletedTags, err := nodeSvc.DeleteNodeWithAction(ctx, created.ID, "cascade")
	if err != nil {
		t.Fatalf("DeleteNodeWithAction cascade failed: %v", err)
	}
	if len(deletedTags) != 2 || deletedTags[0] != "jp" || deletedTags[1] != "jp-relay" {
		t.Fatalf("expected deletedTags=[jp jp-relay], got %v", deletedTags)
	}
	if _, err := nodeSvc.AuthenticateAgent(ctx, created.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expected auth cache invalidated immediately after cascade delete, got %v", err)
	}
	uAfter, err := userRepo.GetByEmail(ctx, "dep-user@example.test")
	if err != nil {
		t.Fatalf("GetByEmail after cascade failed: %v", err)
	}
	if uAfter.InboundTags != "jp-2" || uAfter.InboundTag != "jp-2" {
		t.Fatalf("expected user tags cleaned to jp-2, got inbound_tags=%q inbound_tag=%q", uAfter.InboundTags, uAfter.InboundTag)
	}
}

func TestNodeService_CrossNodeStaticRelay_RemoteToRemote_ExternalHost_NoCollision_AndCacheRefresh(t *testing.T) {
	nodeSvc, configSvc, _, nodeRepo, inboundRepo, _ := setupNodeServiceTestEnv(t)
	configSvc.WithNodeRepo(nodeRepo).WithNodeCacheInvalidator(nodeSvc)
	nodeSvc.WithLocalOutboundsProvider(configSvc.ListOutbounds)
	ctx := context.Background()

	nodeA, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Entry-A", Host: "127.0.0.11"})
	if err != nil {
		t.Fatalf("CreateNode A failed: %v", err)
	}
	nodeB, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Exit-B", Host: "127.0.0.12"})
	if err != nil {
		t.Fatalf("CreateNode B failed: %v", err)
	}
	nodeC, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Entry-C", Host: "127.0.0.13"})
	if err != nil {
		t.Fatalf("CreateNode C failed: %v", err)
	}

	falseVal := false
	if err := inboundRepo.Create(ctx, &domain.Inbound{
		NodeID:       nodeB.ID,
		Tag:          "exit-vless",
		Port:         20443,
		ExternalPort: 443,
		ExternalHost: "relay-exit.example.test",
		Protocol:     "vless",
		SettingsJSON: `{"clients":[],"decryption":"none"}`,
		Enabled:      true,
		SubExposed:   &falseVal,
	}); err != nil {
		t.Fatalf("create exit-vless failed: %v", err)
	}
	if err := inboundRepo.Create(ctx, &domain.Inbound{
		NodeID:       nodeB.ID,
		Tag:          "exit-trojan",
		Port:         28443,
		ExternalHost: "[2001:db8::12]",
		Protocol:     "trojan",
		SettingsJSON: `{"clients":[]}`,
		Enabled:      true,
		SubExposed:   &falseVal,
	}); err != nil {
		t.Fatalf("create exit-trojan failed: %v", err)
	}

	// Baseline sync on Exit-B (no relay outbounds yet)
	sync0, err := nodeSvc.HandleAgentSync(ctx, nodeB.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("baseline HandleAgentSync failed: %v", err)
	}
	hash0 := sync0.ConfigHash
	if strings.Contains(sync0.ConfigJSON, "relay-auto:") {
		t.Fatalf("expected no relay-auto clients in baseline config, got: %s", sync0.ConfigJSON)
	}

	// 1. Master outbound "to-exit" -> Exit-B Host:ExternalPort (443)
	masterUUID := "11111111-1111-1111-1111-111111111111"
	if err := configSvc.SaveOutboundByNode(ctx, 0, domain.Outbound{
		Tag:          "to-exit",
		Protocol:     "vless",
		SettingsJSON: fmt.Sprintf(`{"vnext":[{"address":"127.0.0.12","port":443,"users":[{"id":"%s","encryption":"none","flow":"none"}]}]}`, masterUUID),
	}); err != nil {
		t.Fatalf("SaveOutboundByNode master failed: %v", err)
	}

	// 2. Remote A outbound with SAME tag "to-exit" -> Exit-B inbound ExternalHost (case-insensitive)
	remoteAUUID := "22222222-2222-2222-2222-222222222222"
	if err := configSvc.SaveOutboundByNode(ctx, nodeA.ID, domain.Outbound{
		Tag:          "to-exit",
		Protocol:     "vless",
		SettingsJSON: fmt.Sprintf(`{"vnext":[{"address":"RELAY-EXIT.EXAMPLE.TEST","port":20443,"users":[{"id":"%s","encryption":"none","flow":"xtls-rprx-vision"}]}]}`, remoteAUUID),
	}); err != nil {
		t.Fatalf("SaveOutboundByNode nodeA failed: %v", err)
	}

	// 3. Self-loop outbound on Exit-B pointing to itself -> MUST be ignored
	selfUUID := "33333333-3333-3333-3333-333333333333"
	if err := configSvc.SaveOutboundByNode(ctx, nodeB.ID, domain.Outbound{
		Tag:          "self-loop",
		Protocol:     "vless",
		SettingsJSON: fmt.Sprintf(`{"vnext":[{"address":"127.0.0.12","port":20443,"users":[{"id":"%s","encryption":"none"}]}]}`, selfUUID),
	}); err != nil {
		t.Fatalf("SaveOutboundByNode nodeB self-loop failed: %v", err)
	}

	// 4. Remote C outbound with SAME tag "to-exit" -> Exit-B trojan IPv6 ExternalHost
	remoteCPass := "remote-c-trojan-secret"
	if err := configSvc.SaveOutboundByNode(ctx, nodeC.ID, domain.Outbound{
		Tag:          "to-exit",
		Protocol:     "trojan",
		SettingsJSON: fmt.Sprintf(`{"servers":[{"address":"2001:db8::12","port":28443,"password":"%s"}]}`, remoteCPass),
	}); err != nil {
		t.Fatalf("SaveOutboundByNode nodeC failed: %v", err)
	}

	// 5. Exit-B sync must immediately observe refreshed ConfigHash and receive all 3 non-colliding static clients (no self-loop)
	sync1, err := nodeSvc.HandleAgentSync(ctx, nodeB.ID, &domain.AgentSyncRequest{ConfigHash: hash0})
	if err != nil {
		t.Fatalf("HandleAgentSync after remote outbound mutations failed: %v", err)
	}
	if sync1.ConfigUnchanged || sync1.ConfigHash == hash0 {
		t.Fatalf("expected Exit-B ConfigHash to refresh after remote outbound save, hash0=%s hash1=%s", hash0, sync1.ConfigHash)
	}

	var compiled struct {
		Inbounds []struct {
			Tag      string `json:"tag"`
			Settings struct {
				Clients []map[string]interface{} `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal([]byte(sync1.ConfigJSON), &compiled); err != nil {
		t.Fatalf("unmarshal Exit-B compiled config failed: %v", err)
	}
	clientsByInbound := make(map[string]map[string]map[string]interface{})
	for _, inb := range compiled.Inbounds {
		m := make(map[string]map[string]interface{})
		for _, cl := range inb.Settings.Clients {
			if email, ok := cl["email"].(string); ok {
				m[email] = cl
			}
		}
		clientsByInbound[inb.Tag] = m
	}

	vlessClients := clientsByInbound["exit-vless"]
	masterEmail := "relay-auto:to-exit@internal"
	nodeAEmail := fmt.Sprintf("relay-auto:n%d:to-exit@internal", nodeA.ID)
	if cl := vlessClients[masterEmail]; cl == nil || cl["id"] != masterUUID || cl["flow"] != nil && cl["flow"] != "" {
		t.Fatalf("unexpected Master static relay client in exit-vless: %+v", vlessClients)
	}
	if cl := vlessClients[nodeAEmail]; cl == nil || cl["id"] != remoteAUUID || cl["flow"] != "xtls-rprx-vision" {
		t.Fatalf("unexpected Remote-A static relay client in exit-vless: %+v", vlessClients)
	}
	if len(vlessClients) != 2 {
		t.Fatalf("expected exactly 2 static relay clients (no self-loop) in exit-vless, got %d: %+v", len(vlessClients), vlessClients)
	}

	trojanClients := clientsByInbound["exit-trojan"]
	nodeCEmail := fmt.Sprintf("relay-auto:n%d:to-exit@internal", nodeC.ID)
	if cl := trojanClients[nodeCEmail]; cl == nil || cl["password"] != remoteCPass {
		t.Fatalf("unexpected Remote-C trojan static relay client: %+v", trojanClients)
	}

	// 6. ConfigService preview (GetNodeCompiledConfigRaw) and ListNodes expected hash must match Agent sync
	previewRaw, err := configSvc.GetNodeCompiledConfigRaw(ctx, nodeB.ID)
	if err != nil {
		t.Fatalf("GetNodeCompiledConfigRaw failed: %v", err)
	}
	previewStr := string(previewRaw)
	if !strings.Contains(previewStr, masterEmail) || !strings.Contains(previewStr, nodeAEmail) || !strings.Contains(previewStr, nodeCEmail) {
		t.Fatalf("GetNodeCompiledConfigRaw missing expected cross-node static relay clients: %s", previewStr)
	}
	selfLoopEmail := fmt.Sprintf("relay-auto:n%d:self-loop@internal", nodeB.ID)
	if strings.Contains(previewStr, selfLoopEmail) {
		t.Fatalf("GetNodeCompiledConfigRaw leaked self-loop static client %s: %s", selfLoopEmail, previewStr)
	}

	// Report sync1.ConfigHash and verify ListNodes computes identical hash (synced)
	if _, err := nodeSvc.HandleAgentSync(ctx, nodeB.ID, &domain.AgentSyncRequest{ConfigHash: sync1.ConfigHash}); err != nil {
		t.Fatalf("second sync failed: %v", err)
	}
	nodeSvc.InvalidateAll()
	nodes, err := nodeSvc.ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes failed: %v", err)
	}
	var foundB *domain.Node
	for i := range nodes {
		if nodes[i].ID == nodeB.ID {
			foundB = &nodes[i]
			break
		}
	}
	if foundB == nil || foundB.ConfigSyncStatus != domain.NodeSyncStatusSynced || foundB.ExpectedConfigHash != sync1.ConfigHash {
		t.Fatalf("expected ListNodes to compute matching structural hash (synced) for Exit-B, got %+v", foundB)
	}

	// 7. Deleting Remote-A's outbound must invalidate Exit-B cache and remove nodeA's static credential
	if err := configSvc.DeleteOutboundByNode(ctx, nodeA.ID, "to-exit"); err != nil {
		t.Fatalf("DeleteOutboundByNode nodeA failed: %v", err)
	}
	sync2, err := nodeSvc.HandleAgentSync(ctx, nodeB.ID, &domain.AgentSyncRequest{ConfigHash: sync1.ConfigHash})
	if err != nil {
		t.Fatalf("HandleAgentSync after nodeA delete failed: %v", err)
	}
	if sync2.ConfigUnchanged || sync2.ConfigHash == sync1.ConfigHash {
		t.Fatalf("expected Exit-B ConfigHash to change after nodeA outbound deletion")
	}
	if strings.Contains(sync2.ConfigJSON, nodeAEmail) {
		t.Fatalf("expected deleted nodeA static relay client %s to be removed, got: %s", nodeAEmail, sync2.ConfigJSON)
	}
	if !strings.Contains(sync2.ConfigJSON, masterEmail) {
		t.Fatalf("expected Master static relay client %s to remain intact, got: %s", masterEmail, sync2.ConfigJSON)
	}
}

func TestNodeService_GetNodeDependencies_RemoteAndExternalHostReferences(t *testing.T) {
	nodeSvc, configSvc, _, nodeRepo, inboundRepo, _ := setupNodeServiceTestEnv(t)
	configSvc.WithNodeRepo(nodeRepo).WithNodeCacheInvalidator(nodeSvc)
	ctx := context.Background()

	nodeSvc.WithLocalOutboundsProvider(func(context.Context) ([]domain.Outbound, error) {
		return []domain.Outbound{
			{
				Tag:          "shared-tag",
				Protocol:     "vless",
				SettingsJSON: `{"vnext":[{"address":"127.0.0.22","port":443,"users":[{"id":"u-master"}]}]}`,
			},
		}, nil
	})

	nodeA, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Entry-A", Host: "127.0.0.21"})
	if err != nil {
		t.Fatalf("CreateNode A failed: %v", err)
	}
	nodeB, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Exit-B", Host: "127.0.0.22"})
	if err != nil {
		t.Fatalf("CreateNode B failed: %v", err)
	}

	if err := inboundRepo.Create(ctx, &domain.Inbound{
		NodeID:       nodeB.ID,
		Tag:          "b-vless",
		Port:         20443,
		ExternalPort: 443,
		ExternalHost: "cdn-b.example.test",
		Protocol:     "vless",
		Enabled:      true,
	}); err != nil {
		t.Fatalf("create b-vless failed: %v", err)
	}

	// Remote A references Exit-B both via nodeB.Host (same tag "shared-tag" as Master) and via inbound ExternalHost
	if err := nodeRepo.UpdateNodeConfig(
		ctx,
		nodeA.ID,
		`[
			{"tag":"shared-tag","protocol":"vless","settingsJson":"{\"vnext\":[{\"address\":\"127.0.0.22\",\"port\":443,\"users\":[{\"id\":\"u-a1\"}]}]}"},
			{"tag":"a-to-b-cdn","protocol":"trojan","settingsJson":"{\"servers\":[{\"address\":\"CDN-B.EXAMPLE.TEST\",\"port\":8443,\"password\":\"p-a2\"}]}"}
		]`,
		"",
		"",
	); err != nil {
		t.Fatalf("UpdateNodeConfig nodeA failed: %v", err)
	}
	// Exit-B self-reference must be ignored
	if err := nodeRepo.UpdateNodeConfig(
		ctx,
		nodeB.ID,
		`[{"tag":"self-ref","protocol":"vless","settingsJson":"{\"vnext\":[{\"address\":\"127.0.0.22\",\"port\":443,\"users\":[{\"id\":\"u-self\"}]}]}"}]`,
		"",
		"",
	); err != nil {
		t.Fatalf("UpdateNodeConfig nodeB failed: %v", err)
	}

	deps, err := nodeSvc.GetNodeDependencies(ctx, nodeB.ID)
	if err != nil {
		t.Fatalf("GetNodeDependencies failed: %v", err)
	}
	if len(deps.ReferencingOutbounds) != 3 {
		t.Fatalf("expected 3 referencing outbounds (1 Master + 2 Entry-A, excluding self), got %d: %+v", len(deps.ReferencingOutbounds), deps.ReferencingOutbounds)
	}

	// Sorted by SourceNodeID asc, then Tag asc
	r0 := deps.ReferencingOutbounds[0]
	if r0.SourceNodeID != 0 || r0.SourceNodeName != "本机 Master" || r0.Tag != "shared-tag" || r0.TargetAddress != "127.0.0.22" {
		t.Fatalf("unexpected ref[0]: %+v", r0)
	}
	r1 := deps.ReferencingOutbounds[1]
	if r1.SourceNodeID != nodeA.ID || r1.SourceNodeName != "Entry-A" || r1.Tag != "a-to-b-cdn" || !strings.EqualFold(r1.TargetAddress, "cdn-b.example.test") {
		t.Fatalf("unexpected ref[1]: %+v", r1)
	}
	r2 := deps.ReferencingOutbounds[2]
	if r2.SourceNodeID != nodeA.ID || r2.SourceNodeName != "Entry-A" || r2.Tag != "shared-tag" || r2.TargetAddress != "127.0.0.22" {
		t.Fatalf("unexpected ref[2]: %+v", r2)
	}

	rawJSON, err := json.Marshal(deps)
	if err != nil {
		t.Fatalf("marshal deps failed: %v", err)
	}
	if !strings.Contains(string(rawJSON), `"sourceNodeId":0`) || !strings.Contains(string(rawJSON), `"sourceNodeName":"本机 Master"`) || !strings.Contains(string(rawJSON), `"sourceNodeName":"Entry-A"`) {
		t.Fatalf("expected sourceNodeId & sourceNodeName in JSON, got %s", string(rawJSON))
	}
}

type stubServiceRTTProber struct {
	results []agent.OutboundProbeResult
}

func (s *stubServiceRTTProber) ProbeTargets(ctx context.Context, targets []agent.OutboundProbeTarget) []agent.OutboundProbeResult {
	if s.results != nil {
		return s.results
	}
	out := make([]agent.OutboundProbeResult, 0, len(targets))
	for _, t := range targets {
		out = append(out, agent.OutboundProbeResult{
			Tag:      t.Tag,
			Protocol: t.Protocol,
			Address:  t.Address,
			Port:     t.Port,
			Security: t.Security,
			OK:       true,
			TCPRttMs: 18,
			TLSRttMs: 36,
			ProbedAt: time.Now().UTC().Format(time.RFC3339),
		})
	}
	return out
}

func TestNodeService_AgentUpgradeAndOutboundRTTLifecycle(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "node_ota_rtt.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	rawDB, _ := db.DB()
	t.Cleanup(func() { _ = rawDB.Close() })

	nodeRepo := repository.NewNodeRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	userRepo := repository.NewUserRepository(db)
	compiler := xray.NewXrayCompiler(8080)

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler).
		WithRTTProber(&stubServiceRTTProber{}).
		WithLocalOutboundsProvider(func(context.Context) ([]domain.Outbound, error) {
			return []domain.Outbound{
				{Tag: "direct", Protocol: "freedom"},
				{
					Tag:            "master-relay-jp",
					Protocol:       "vless",
					SettingsJSON:   `{"vnext":[{"address":"203.0.113.20","port":443,"users":[{"id":"u1"}]}]}`,
					StreamSettings: `{"security":"reality","realitySettings":{"serverName":"cdn.example.com"}}`,
				},
			}, nil
		})

	created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Edge-JP",
		Host: "203.0.113.50",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}
	nodeID := created.Node.ID

	// 1. AgentUpgrade input validation
	if _, err := nodeSvc.TriggerAgentUpgrade(ctx, 0, domain.AgentUpgradeRequest{}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for nodeID=0, got %v", err)
	}
	if _, err := nodeSvc.TriggerAgentUpgrade(ctx, nodeID, domain.AgentUpgradeRequest{DownloadURL: "http://insecure.example.com/bin"}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for non-https downloadUrl, got %v", err)
	}
	if _, err := nodeSvc.TriggerAgentUpgrade(ctx, nodeID, domain.AgentUpgradeRequest{ExpectedSHA256: "not-hex"}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad sha256, got %v", err)
	}

	// 2. Valid AgentUpgrade enqueues and deduplicates, dispatches on sync, records terminal result
	up1, err := nodeSvc.TriggerAgentUpgrade(ctx, nodeID, domain.AgentUpgradeRequest{})
	if err != nil || up1.CommandID == "" || up1.Status != domain.NodeCommandStatusQueued {
		t.Fatalf("unexpected TriggerAgentUpgrade #1: %+v err=%v", up1, err)
	}
	up2, err := nodeSvc.TriggerAgentUpgrade(ctx, nodeID, domain.AgentUpgradeRequest{})
	if err != nil || up2.CommandID != up1.CommandID {
		t.Fatalf("expected deduped agent_upgrade command %s, got %+v err=%v", up1.CommandID, up2, err)
	}

	syncResp, err := nodeSvc.HandleAgentSync(ctx, nodeID, &domain.AgentSyncRequest{})
	if err != nil || len(syncResp.Commands) != 1 || syncResp.Commands[0].Type != domain.NodeCommandTypeAgentUpgrade {
		t.Fatalf("expected agent_upgrade dispatched on sync, got cmds=%+v err=%v", syncResp.Commands, err)
	}

	sha := strings.Repeat("c", 64)
	if err := nodeSvc.ReportAgentCommandResult(ctx, nodeID, &domain.AgentCommandResult{
		ID:               up1.CommandID,
		Type:             domain.NodeCommandTypeAgentUpgrade,
		Status:           domain.NodeCommandStatusSucceeded,
		PreviousVersion:  "v2.10.0",
		NewVersion:       "v2.11.0",
		AppliedSHA256:    sha,
		RestartScheduled: true,
	}); err != nil {
		t.Fatalf("ReportAgentCommandResult(OTA) failed: %v", err)
	}

	cmdSnap, err := nodeSvc.GetNodeCommandStatus(ctx, nodeID, up1.CommandID)
	if err != nil || cmdSnap.NewVersion != "v2.11.0" || cmdSnap.AppliedSHA256 != sha || !cmdSnap.RestartScheduled {
		t.Fatalf("unexpected OTA command snapshot: %+v err=%v", cmdSnap, err)
	}

	// 3. Master (nodeID==0) synchronous probe & cache read
	masterProbe, err := nodeSvc.TriggerNodeOutboundProbe(ctx, 0)
	if err != nil || masterProbe.Pending || len(masterProbe.Results) != 1 || masterProbe.Results[0].Tag != "master-relay-jp" {
		t.Fatalf("unexpected Master sync probe: %+v err=%v", masterProbe, err)
	}
	masterCached, err := nodeSvc.GetNodeOutboundRTT(ctx, 0)
	if err != nil || !masterCached.Cached || len(masterCached.Results) != 1 {
		t.Fatalf("expected Master cached RTT, got %+v err=%v", masterCached, err)
	}

	// 4. Remote node with 0 proxy outbounds returns empty non-pending immediately
	emptyRemote, err := nodeSvc.TriggerNodeOutboundProbe(ctx, nodeID)
	if err != nil || emptyRemote.Pending || emptyRemote.Results == nil || len(emptyRemote.Results) != 0 {
		t.Fatalf("expected immediate empty non-pending RTT for node without proxy outbounds, got %+v err=%v", emptyRemote, err)
	}

	// 5. Remote node with proxy outbound enqueues probe_rtt, dispatches targets, caches result, clears on delete
	if err := nodeRepo.UpdateNodeConfig(
		ctx,
		nodeID,
		`[{"tag":"direct","protocol":"freedom"},{"tag":"hop-sg","protocol":"trojan","settingsJson":"{\"servers\":[{\"address\":\"198.51.100.88\",\"port\":8443,\"password\":\"pw\"}]}","streamSettings":"{\"security\":\"tls\",\"tlsSettings\":{\"serverName\":\"sg.example.com\"}}"}]`,
		"",
		"",
	); err != nil {
		t.Fatalf("UpdateNodeConfig failed: %v", err)
	}

	remoteTrig, err := nodeSvc.TriggerNodeOutboundProbe(ctx, nodeID)
	if err != nil || !remoteTrig.Pending || remoteTrig.CommandID == "" {
		t.Fatalf("expected pending probe_rtt command, got %+v err=%v", remoteTrig, err)
	}
	syncRTT, err := nodeSvc.HandleAgentSync(ctx, nodeID, &domain.AgentSyncRequest{})
	if err != nil || len(syncRTT.Commands) != 1 || syncRTT.Commands[0].Type != domain.NodeCommandTypeProbeRTT || len(syncRTT.Commands[0].ProbeTargets) != 1 {
		t.Fatalf("expected probe_rtt dispatched with 1 target, got %+v err=%v", syncRTT.Commands, err)
	}
	if err := nodeSvc.ReportAgentCommandResult(ctx, nodeID, &domain.AgentCommandResult{
		ID:     remoteTrig.CommandID,
		Type:   domain.NodeCommandTypeProbeRTT,
		Status: domain.NodeCommandStatusSucceeded,
		ProbeResults: []domain.OutboundProbeResult{
			{Tag: "hop-sg", Protocol: "trojan", Address: "198.51.100.88", Port: 8443, Security: "tls", OK: true, TCPRttMs: 41, TLSRttMs: 88, ProbedAt: time.Now().UTC().Format(time.RFC3339)},
		},
	}); err != nil {
		t.Fatalf("ReportAgentCommandResult(probe_rtt) failed: %v", err)
	}

	remoteCached, err := nodeSvc.GetNodeOutboundRTT(ctx, nodeID)
	if err != nil || !remoteCached.Cached || remoteCached.Pending || len(remoteCached.Results) != 1 || remoteCached.Results[0].TCPRttMs != 41 {
		t.Fatalf("expected cached remote RTT result, got %+v err=%v", remoteCached, err)
	}

	// Delete node -> rttCache must be purged (and GetNodeOutboundRTT returns ErrNotFound)
	if err := nodeSvc.DeleteNode(ctx, nodeID); err != nil {
		t.Fatalf("DeleteNode failed: %v", err)
	}
	if _, err := nodeSvc.GetNodeOutboundRTT(ctx, nodeID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after node delete, got %v", err)
	}
}

func TestNodeService_FlatOutbounds_DependenciesAndProbeTargets(t *testing.T) {
	nodeSvc, _, _, _, _, _ := setupNodeServiceTestEnv(t)
	ctx := context.Background()

	const canarySecret = "canary-super-secret-password-98765"
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
	})

	outbounds := []domain.Outbound{
		{Tag: "direct", Protocol: "freedom", SettingsJSON: `{}`},
		{Tag: "block", Protocol: "blackhole", SettingsJSON: `{}`},
		{Tag: "dns-out", Protocol: "dns", SettingsJSON: `{"address":"203.0.113.30","port":53}`},
		{Tag: "wg-array", Protocol: "wireguard", SettingsJSON: `{"address":["172.16.0.2/32","fd00::2/128"],"peers":[{"endpoint":"203.0.113.30:51820"}]}`},
		{Tag: "wg-str", Protocol: "wireguard", SettingsJSON: `{"address":"203.0.113.30","port":51820}`},
		{
			Tag:            "flat-vless",
			Protocol:       "vless",
			SettingsJSON:   `{"address":"203.0.113.30","port":443,"id":"11111111-1111-1111-1111-111111111111","flow":"xtls-rprx-vision","vnext":[{"address":"203.0.113.30","port":9999,"users":[{"id":"stale-id"}]}]}`,
			StreamSettings: `{"security":"reality","realitySettings":{"serverName":"vless.example.test"}}`,
		},
		{
			Tag:          "flat-vmess",
			Protocol:     "vmess",
			SettingsJSON: `{"address":"203.0.113.30","port":10086,"id":"22222222-2222-2222-2222-222222222222"}`,
		},
		{
			Tag:            "flat-trojan",
			Protocol:       "trojan",
			SettingsJSON:   `{"address":"[203.0.113.30]","port":8443,"password":"pw-trojan"}`,
			StreamSettings: `{"security":"tls","tlsSettings":{"serverName":"trojan.example.test"}}`,
		},
		{
			Tag:          "flat-ss",
			Protocol:     "shadowsocks",
			SettingsJSON: `{"address":"203.0.113.30","port":9000,"password":"pw-ss"}`,
		},
		{
			Tag:          "flat-socks",
			Protocol:     "socks",
			SettingsJSON: `{"address":"203.0.113.30","port":"1080","password":"pw-socks"}`,
		},
		{
			Tag:          "flat-http",
			Protocol:     "http",
			SettingsJSON: `{"address":"203.0.113.30","port":8080,"password":"pw-http"}`,
		},
		{
			Tag:          "legacy-vnext-case",
			Protocol:     "vmess",
			SettingsJSON: `{"Vnext":[{"address":"203.0.113.30","port":10087,"users":[{"id":"33333333-3333-3333-3333-333333333333"}]}]}`,
		},
		{
			Tag:          "legacy-servers-case",
			Protocol:     "http",
			SettingsJSON: `{"Servers":[{"address":"203.0.113.30","port":8081,"password":"pw-http-legacy"}]}`,
		},
		{
			Tag:          "custom-proto",
			Protocol:     "hysteria2",
			SettingsJSON: `{"address":"203.0.113.30","port":7000}`,
		},
		{
			Tag:          "bad-port-type",
			Protocol:     "vless",
			SettingsJSON: `{"address":"203.0.113.30","port":"not-a-number","id":"44444444-4444-4444-4444-444444444444"}`,
		},
		{
			Tag:          "bad-address-type",
			Protocol:     "vless",
			SettingsJSON: `{"address":["203.0.113.30"],"port":443}`,
		},
		{
			Tag:          "malformed-json",
			Protocol:     "trojan",
			SettingsJSON: `{"address":"203.0.113.30","password":"` + canarySecret + `"`,
		},
		{
			Tag:          "non-object-json",
			Protocol:     "vless",
			SettingsJSON: `["203.0.113.30"]`,
		},
	}

	nodeSvc.WithLocalOutboundsProvider(func(context.Context) ([]domain.Outbound, error) {
		return outbounds, nil
	})
	targetNode, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name: "Flat-Target",
		Host: "203.0.113.30",
	})
	if err != nil {
		t.Fatalf("CreateNode failed: %v", err)
	}

	deps, err := nodeSvc.GetNodeDependencies(ctx, targetNode.ID)
	if err != nil {
		t.Fatalf("GetNodeDependencies failed: %v", err)
	}

	// Expected referencing outbounds sorted by Tag asc (includes dns-out/wg-str/bad-port-type; excludes wg-array, stale vnext port 9999, malformed/non-object/bad-address-type)
	wantDeps := []struct {
		tag   string
		proto string
		addr  string
		port  int
	}{
		{tag: "bad-port-type", proto: "vless", addr: "203.0.113.30", port: 0},
		{tag: "custom-proto", proto: "hysteria2", addr: "203.0.113.30", port: 7000},
		{tag: "dns-out", proto: "dns", addr: "203.0.113.30", port: 53},
		{tag: "flat-http", proto: "http", addr: "203.0.113.30", port: 8080},
		{tag: "flat-socks", proto: "socks", addr: "203.0.113.30", port: 1080},
		{tag: "flat-ss", proto: "shadowsocks", addr: "203.0.113.30", port: 9000},
		{tag: "flat-trojan", proto: "trojan", addr: "203.0.113.30", port: 8443},
		{tag: "flat-vless", proto: "vless", addr: "203.0.113.30", port: 443},
		{tag: "flat-vmess", proto: "vmess", addr: "203.0.113.30", port: 10086},
		{tag: "legacy-servers-case", proto: "http", addr: "203.0.113.30", port: 8081},
		{tag: "legacy-vnext-case", proto: "vmess", addr: "203.0.113.30", port: 10087},
		{tag: "wg-str", proto: "wireguard", addr: "203.0.113.30", port: 51820},
	}
	if len(deps.ReferencingOutbounds) != len(wantDeps) {
		t.Fatalf("expected %d referencingOutbounds, got %d: %+v", len(wantDeps), len(deps.ReferencingOutbounds), deps.ReferencingOutbounds)
	}
	for i, want := range wantDeps {
		got := deps.ReferencingOutbounds[i]
		if got.Tag != want.tag || got.Protocol != want.proto || got.TargetAddress != want.addr || got.TargetPort != want.port {
			t.Fatalf("dep[%d]: want %+v, got %+v", i, want, got)
		}
	}

	// Probe targets skip freedom, blackhole, dns, wireguard (both wg-array and wg-str), bad-port-type (port 0), malformed JSON
	targets := service.ExtractOutboundProbeTargets(outbounds)
	wantTargets := []struct {
		tag        string
		proto      string
		addr       string
		port       int
		security   string
		serverName string
	}{
		{tag: "custom-proto", proto: "hysteria2", addr: "203.0.113.30", port: 7000, security: "none"},
		{tag: "flat-http", proto: "http", addr: "203.0.113.30", port: 8080, security: "none"},
		{tag: "flat-socks", proto: "socks", addr: "203.0.113.30", port: 1080, security: "none"},
		{tag: "flat-ss", proto: "shadowsocks", addr: "203.0.113.30", port: 9000, security: "none"},
		{tag: "flat-trojan", proto: "trojan", addr: "203.0.113.30", port: 8443, security: "tls", serverName: "trojan.example.test"},
		{tag: "flat-vless", proto: "vless", addr: "203.0.113.30", port: 443, security: "reality", serverName: "vless.example.test"},
		{tag: "flat-vmess", proto: "vmess", addr: "203.0.113.30", port: 10086, security: "none"},
		{tag: "legacy-servers-case", proto: "http", addr: "203.0.113.30", port: 8081, security: "none"},
		{tag: "legacy-vnext-case", proto: "vmess", addr: "203.0.113.30", port: 10087, security: "none"},
	}
	if len(targets) != len(wantTargets) {
		t.Fatalf("expected %d probe targets, got %d: %+v", len(wantTargets), len(targets), targets)
	}
	for i, want := range wantTargets {
		got := targets[i]
		if got.Tag != want.tag || got.Protocol != want.proto || got.Address != want.addr || got.Port != want.port || got.Security != want.security || got.ServerName != want.serverName {
			t.Fatalf("target[%d]: want %+v, got %+v", i, want, got)
		}
	}

	logged := logBuf.String()
	if !strings.Contains(logged, "malformed-json") || !strings.Contains(logged, "non-object-json") {
		t.Fatalf("expected slog.Warn entries for malformed-json and non-object-json, got: %s", logged)
	}
	if strings.Contains(logged, canarySecret) || strings.Contains(logged, "203.0.113.30") {
		t.Fatalf("slog.Warn leaked secret or IP address: %s", logged)
	}
}

func TestNodeService_FlatOutbounds_CrossNodeStaticRelayInjection(t *testing.T) {
	nodeSvc, configSvc, _, nodeRepo, inboundRepo, _ := setupNodeServiceTestEnv(t)
	configSvc.WithNodeRepo(nodeRepo).WithNodeCacheInvalidator(nodeSvc)
	ctx := context.Background()

	nodeA, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Flat-Entry-A", Host: "127.0.0.41"})
	if err != nil {
		t.Fatalf("CreateNode A failed: %v", err)
	}
	nodeB, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Flat-Exit-B", Host: "127.0.0.42"})
	if err != nil {
		t.Fatalf("CreateNode B failed: %v", err)
	}

	falseVal := false
	for _, inb := range []*domain.Inbound{
		{NodeID: nodeB.ID, Tag: "b-vless", Port: 20443, Protocol: "vless", SettingsJSON: `{"clients":[],"decryption":"none"}`, Enabled: true, SubExposed: &falseVal},
		{NodeID: nodeB.ID, Tag: "b-vmess", Port: 20086, Protocol: "vmess", SettingsJSON: `{"clients":[]}`, Enabled: true, SubExposed: &falseVal},
		{NodeID: nodeB.ID, Tag: "b-trojan", Port: 28443, Protocol: "trojan", SettingsJSON: `{"clients":[]}`, Enabled: true, SubExposed: &falseVal},
		{NodeID: nodeB.ID, Tag: "b-ss", Port: 29000, Protocol: "shadowsocks", SettingsJSON: `{"clients":[]}`, Enabled: true, SubExposed: &falseVal},
	} {
		if err := inboundRepo.Create(ctx, inb); err != nil {
			t.Fatalf("create inbound %s failed: %v", inb.Tag, err)
		}
	}

	// Master outbounds provided directly so we can include malformed/non-int port cases alongside flat & legacy configs.
	nodeSvc.WithLocalOutboundsProvider(func(context.Context) ([]domain.Outbound, error) {
		return []domain.Outbound{
			{
				Tag:          "flat-vless-vision",
				Protocol:     "vless",
				SettingsJSON: `{"address":"127.0.0.42","port":20443,"id":"aaaaaaaa-1111-1111-1111-111111111111","flow":"xtls-rprx-vision","vnext":[{"address":"127.0.0.42","port":20443,"users":[{"id":"stale-must-not-use","flow":""}]}]}`,
			},
			{
				Tag:          "flat-vless-none",
				Protocol:     "vless",
				SettingsJSON: `{"address":"127.0.0.42","port":20443,"id":"bbbbbbbb-1111-1111-1111-111111111111","flow":"NONE"}`,
			},
			{
				Tag:          "flat-vless-empty",
				Protocol:     "vless",
				SettingsJSON: `{"address":"127.0.0.42","port":20443,"id":"cccccccc-1111-1111-1111-111111111111"}`,
			},
			{
				Tag:          "legacy-vless-topflow-inherit",
				Protocol:     "vless",
				SettingsJSON: `{"flow":"xtls-rprx-vision","vnext":[{"address":"127.0.0.42","port":20443,"users":[{"id":"dddddddd-1111-1111-1111-111111111111","flow":""}]}]}`,
			},
			{
				Tag:          "legacy-vless-topflow-user-none",
				Protocol:     "vless",
				SettingsJSON: `{"flow":"xtls-rprx-vision","vnext":[{"address":"127.0.0.42","port":20443,"users":[{"id":"eeeeeeee-1111-1111-1111-111111111111","flow":"none"}]}]}`,
			},
			{
				Tag:          "flat-vless-bad-port",
				Protocol:     "vless",
				SettingsJSON: `{"address":"127.0.0.42","port":"bad","id":"ffffffff-1111-1111-1111-111111111111"}`,
			},
			{
				Tag:          "bad-json-outbound",
				Protocol:     "vless",
				SettingsJSON: `{broken`,
			},
		}, nil
	})

	// Remote nodeA outbounds: flat vmess, flat trojan, flat shadowsocks (must NOT inject), case-insensitive Vnext & Servers.
	remoteOutbounds := []domain.Outbound{
		{
			Tag:          "flat-vmess",
			Protocol:     "vmess",
			SettingsJSON: `{"address":"127.0.0.42","port":20086,"id":"11111111-2222-3333-4444-555555555555"}`,
		},
		{
			Tag:          "flat-trojan",
			Protocol:     "trojan",
			SettingsJSON: `{"address":"127.0.0.42","port":28443,"password":"flat-trojan-pw"}`,
		},
		{
			Tag:          "flat-ss",
			Protocol:     "shadowsocks",
			SettingsJSON: `{"address":"127.0.0.42","port":29000,"password":"flat-ss-pw"}`,
		},
		{
			Tag:          "legacy-vnext-upper",
			Protocol:     "vless",
			SettingsJSON: `{"Vnext":[{"address":"127.0.0.42","port":20443,"users":[{"id":"99999999-2222-3333-4444-555555555555"}]}]}`,
		},
		{
			Tag:          "legacy-servers-upper",
			Protocol:     "trojan",
			SettingsJSON: `{"Servers":[{"address":"127.0.0.42","port":28443,"password":"upper-trojan-pw"}]}`,
		},
	}
	encodedRemote, err := json.Marshal(remoteOutbounds)
	if err != nil {
		t.Fatalf("marshal remote outbounds failed: %v", err)
	}
	if err := nodeRepo.UpdateNodeConfig(ctx, nodeA.ID, string(encodedRemote), "", ""); err != nil {
		t.Fatalf("UpdateNodeConfig nodeA failed: %v", err)
	}

	syncResp, err := nodeSvc.HandleAgentSync(ctx, nodeB.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("HandleAgentSync nodeB failed: %v", err)
	}

	var compiled struct {
		Inbounds []struct {
			Tag      string `json:"tag"`
			Settings struct {
				Clients []map[string]interface{} `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal([]byte(syncResp.ConfigJSON), &compiled); err != nil {
		t.Fatalf("unmarshal compiled config failed: %v", err)
	}
	clientsByTag := make(map[string]map[string]map[string]interface{})
	for _, inb := range compiled.Inbounds {
		m := make(map[string]map[string]interface{})
		for _, cl := range inb.Settings.Clients {
			if email, ok := cl["email"].(string); ok {
				m[email] = cl
			}
		}
		clientsByTag[inb.Tag] = m
	}

	// Verify b-vless exact client set and flow preservation
	vlessMap := clientsByTag["b-vless"]
	upperVlessEmail := fmt.Sprintf("relay-auto:n%d:legacy-vnext-upper@internal", nodeA.ID)
	wantVless := map[string]struct {
		id   string
		flow string
	}{
		"relay-auto:flat-vless-vision@internal":              {id: "aaaaaaaa-1111-1111-1111-111111111111", flow: "xtls-rprx-vision"},
		"relay-auto:flat-vless-none@internal":                {id: "bbbbbbbb-1111-1111-1111-111111111111", flow: ""},
		"relay-auto:flat-vless-empty@internal":               {id: "cccccccc-1111-1111-1111-111111111111", flow: ""},
		"relay-auto:legacy-vless-topflow-inherit@internal":   {id: "dddddddd-1111-1111-1111-111111111111", flow: "xtls-rprx-vision"},
		"relay-auto:legacy-vless-topflow-user-none@internal": {id: "eeeeeeee-1111-1111-1111-111111111111", flow: ""},
		upperVlessEmail: {id: "99999999-2222-3333-4444-555555555555", flow: ""},
	}
	if len(vlessMap) != len(wantVless) {
		t.Fatalf("expected %d vless static clients, got %d: %+v", len(wantVless), len(vlessMap), vlessMap)
	}
	for email, want := range wantVless {
		cl := vlessMap[email]
		if cl == nil {
			t.Fatalf("missing vless static client %s", email)
		}
		if cl["id"] != want.id {
			t.Fatalf("%s: want id=%q, got %v", email, want.id, cl["id"])
		}
		gotFlow, hasFlow := cl["flow"].(string)
		if want.flow == "" && hasFlow && gotFlow != "" {
			t.Fatalf("%s: expected empty/omitted flow, got %q", email, gotFlow)
		}
		if want.flow != "" && gotFlow != want.flow {
			t.Fatalf("%s: want flow=%q, got %q", email, want.flow, gotFlow)
		}
	}

	// Verify b-vmess
	vmessMap := clientsByTag["b-vmess"]
	vmessEmail := fmt.Sprintf("relay-auto:n%d:flat-vmess@internal", nodeA.ID)
	if len(vmessMap) != 1 || vmessMap[vmessEmail]["id"] != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("unexpected vmess static clients: %+v", vmessMap)
	}

	// Verify b-trojan (flat + case-insensitive Servers)
	trojanMap := clientsByTag["b-trojan"]
	trojanFlatEmail := fmt.Sprintf("relay-auto:n%d:flat-trojan@internal", nodeA.ID)
	trojanUpperEmail := fmt.Sprintf("relay-auto:n%d:legacy-servers-upper@internal", nodeA.ID)
	if len(trojanMap) != 2 ||
		trojanMap[trojanFlatEmail]["password"] != "flat-trojan-pw" ||
		trojanMap[trojanUpperEmail]["password"] != "upper-trojan-pw" {
		t.Fatalf("unexpected trojan static clients: %+v", trojanMap)
	}

	// Verify b-ss has NO injected static relay clients
	if ssMap := clientsByTag["b-ss"]; len(ssMap) != 0 {
		t.Fatalf("expected 0 shadowsocks static relay clients, got %+v", ssMap)
	}
}
