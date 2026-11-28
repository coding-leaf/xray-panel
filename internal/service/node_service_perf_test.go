package service_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	"panel/internal/adapter/xray"
	"panel/internal/domain"
	"panel/internal/service"
)

type countingRemoteCompiler struct {
	inner        *xray.XrayCompiler
	compileDelay time.Duration

	mu               sync.Mutex
	structuralByTag  map[string]int
	fullByTag        map[string]int
	structuralCalls  atomic.Int64
	fullCalls        atomic.Int64
	buildUsersCalls  atomic.Int64
	currentInFlight  atomic.Int64
	maxInFlight      atomic.Int64
}

func newCountingRemoteCompiler(delay time.Duration) *countingRemoteCompiler {
	return &countingRemoteCompiler{
		inner:           xray.NewXrayCompiler(8080),
		compileDelay:    delay,
		structuralByTag: make(map[string]int),
		fullByTag:       make(map[string]int),
	}
}

func (c *countingRemoteCompiler) Reset() {
	c.mu.Lock()
	c.structuralByTag = make(map[string]int)
	c.fullByTag = make(map[string]int)
	c.mu.Unlock()
	c.structuralCalls.Store(0)
	c.fullCalls.Store(0)
	c.buildUsersCalls.Store(0)
	c.currentInFlight.Store(0)
	c.maxInFlight.Store(0)
}

func (c *countingRemoteCompiler) recordConcurrency() func() {
	cur := c.currentInFlight.Add(1)
	for {
		prev := c.maxInFlight.Load()
		if cur <= prev || c.maxInFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	return func() {
		c.currentInFlight.Add(-1)
	}
}

func (c *countingRemoteCompiler) CompileToJSON(
	inbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
) ([]byte, error) {
	return c.inner.CompileToJSON(inbounds, outbounds, routing, dns, users)
}

func (c *countingRemoteCompiler) CompileRemoteNodeFullToJSON(
	inbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
	staticClients []domain.StaticInboundClient,
) ([]byte, error) {
	done := c.recordConcurrency()
	defer done()

	if c.compileDelay > 0 {
		time.Sleep(c.compileDelay)
	}

	tag := "<none>"
	if len(inbounds) > 0 {
		tag = inbounds[0].Tag
	}
	if users == nil {
		c.structuralCalls.Add(1)
		c.mu.Lock()
		c.structuralByTag[tag]++
		c.mu.Unlock()
	} else {
		c.fullCalls.Add(1)
		c.mu.Lock()
		c.fullByTag[tag]++
		c.mu.Unlock()
	}

	return c.inner.CompileRemoteNodeFullToJSON(inbounds, outbounds, routing, dns, users, staticClients)
}

func (c *countingRemoteCompiler) BuildRemoteNodeUsers(inbounds []domain.Inbound, users []domain.User) ([]domain.AgentSyncUser, error) {
	c.buildUsersCalls.Add(1)
	return c.inner.BuildRemoteNodeUsers(inbounds, users)
}

func (c *countingRemoteCompiler) StructuralCountForTag(tag string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.structuralByTag[tag]
}

func setupNodePerfTestEnv(t *testing.T, compileDelay time.Duration) (
	*service.NodeService,
	*service.ConfigService,
	*service.UserService,
	*repository.GORMNodeRepository,
	*countingRemoteCompiler,
	*atomic.Int64,
) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "node_perf_test.db")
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

	compiler := newCountingRemoteCompiler(compileDelay)
	var localOutboundsCalls atomic.Int64

	nodeSvc := service.NewNodeService(nodeRepo, inboundRepo, userRepo, compiler).
		WithLocalOutboundsProvider(func(ctx context.Context) ([]domain.Outbound, error) {
			localOutboundsCalls.Add(1)
			return []domain.Outbound{
				{Tag: "direct", Protocol: "freedom"},
			}, nil
		})

	configPath := filepath.Join(t.TempDir(), "xray_config.json")
	configMgr := xray.NewConfigManager(configPath, "")
	configSvc := service.NewConfigService(configMgr, nil, inboundRepo, userRepo, snapshotRepo, compiler).
		WithNodeRepo(nodeRepo).
		WithNodeCacheInvalidator(nodeSvc)
	userSvc := service.NewUserService(userRepo, inboundRepo, trafficLogRepo, nil, configSvc).
		WithNodeCacheInvalidator(nodeSvc)

	return nodeSvc, configSvc, userSvc, nodeRepo, compiler, &localOutboundsCalls
}

func TestNodeService_ListNodes_UserInvalidationKeepsStructuralCacheWarm(t *testing.T) {
	nodeSvc, configSvc, userSvc, _, compiler, localOutCalls := setupNodePerfTestEnv(t, 0)
	ctx := context.Background()

	node1, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Node-1", Host: "127.0.0.1", Region: "JP"})
	if err != nil {
		t.Fatalf("CreateNode 1 failed: %v", err)
	}
	node2, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Node-2", Host: "127.0.0.2", Region: "SG"})
	if err != nil {
		t.Fatalf("CreateNode 2 failed: %v", err)
	}

	for i, nodeID := range []uint{node1.ID, node2.ID} {
		if err := configSvc.CreateInbound(ctx, &domain.Inbound{
			NodeID:   nodeID,
			Tag:      fmt.Sprintf("node-%d-vless", i+1),
			Port:     18001 + i,
			Protocol: "vless",
			Enabled:  true,
		}); err != nil {
			t.Fatalf("CreateInbound %d failed: %v", i+1, err)
		}
	}

	// Warm structural cache via ListNodes and full snapshot cache via HandleAgentSync.
	nodesBefore, err := nodeSvc.ListNodes(ctx)
	if err != nil {
		t.Fatalf("initial ListNodes failed: %v", err)
	}
	if len(nodesBefore) != 2 || nodesBefore[0].ExpectedConfigHash == "" || nodesBefore[1].ExpectedConfigHash == "" {
		t.Fatalf("expected non-empty ExpectedConfigHash for both nodes, got %+v", nodesBefore)
	}
	sync1Before, err := nodeSvc.HandleAgentSync(ctx, node1.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("initial HandleAgentSync failed: %v", err)
	}

	// 1. Direct InvalidateUsers() must keep structuralHashes warm while invalidating snapshots.
	compiler.Reset()
	localOutCalls.Store(0)
	nodeSvc.InvalidateUsers()

	nodesAfterDirect, err := nodeSvc.ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes after InvalidateUsers failed: %v", err)
	}
	if compiler.structuralCalls.Load() != 0 || compiler.fullCalls.Load() != 0 {
		t.Fatalf("expected 0 CompileRemoteNodeFullToJSON calls in ListNodes after InvalidateUsers, got structural=%d full=%d",
			compiler.structuralCalls.Load(), compiler.fullCalls.Load())
	}
	if localOutCalls.Load() != 0 {
		t.Fatalf("expected 0 localOutboundsProvider calls on warm ListNodes, got %d", localOutCalls.Load())
	}
	if nodesAfterDirect[0].ExpectedConfigHash != nodesBefore[0].ExpectedConfigHash ||
		nodesAfterDirect[1].ExpectedConfigHash != nodesBefore[1].ExpectedConfigHash {
		t.Fatalf("ExpectedConfigHash drifted after InvalidateUsers")
	}

	// HandleAgentSync after InvalidateUsers rebuilds full snapshot but reuses warm structuralHash (0 structural compiles).
	syncAfterDirect, err := nodeSvc.HandleAgentSync(ctx, node1.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("HandleAgentSync after InvalidateUsers failed: %v", err)
	}
	if syncAfterDirect.ConfigHash != sync1Before.ConfigHash {
		t.Fatalf("ConfigHash mismatch after InvalidateUsers: got %q want %q", syncAfterDirect.ConfigHash, sync1Before.ConfigHash)
	}
	if compiler.structuralCalls.Load() != 0 {
		t.Fatalf("expected HandleAgentSync to reuse cached structuralHash (0 structural compiles), got %d", compiler.structuralCalls.Load())
	}
	if compiler.fullCalls.Load() != 1 {
		t.Fatalf("expected HandleAgentSync to rebuild full snapshot once, got %d", compiler.fullCalls.Load())
	}

	// 2. UserService user write (CreateUser) must keep structural cache warm for ListNodes while updating HandleAgentSync UsersHash.
	compiler.Reset()
	localOutCalls.Store(0)
	createdUser, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "perf-user@example.com",
		InboundTags: []string{"node-1-vless", "node-2-vless"},
		TotalBytes:  1000,
	})
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	nodesAfterUserWrite, err := nodeSvc.ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes after CreateUser failed: %v", err)
	}
	if compiler.structuralCalls.Load() != 0 || compiler.fullCalls.Load() != 0 {
		t.Fatalf("expected 0 CompileRemoteNodeFullToJSON calls in ListNodes after CreateUser, got structural=%d full=%d",
			compiler.structuralCalls.Load(), compiler.fullCalls.Load())
	}
	if nodesAfterUserWrite[0].ExpectedConfigHash != nodesBefore[0].ExpectedConfigHash {
		t.Fatalf("ExpectedConfigHash changed on user-only CreateUser")
	}

	syncAfterUserWrite, err := nodeSvc.HandleAgentSync(ctx, node1.ID, &domain.AgentSyncRequest{
		ConfigHash: sync1Before.ConfigHash,
		UsersHash:  sync1Before.UsersHash,
	})
	if err != nil {
		t.Fatalf("HandleAgentSync after CreateUser failed: %v", err)
	}
	if syncAfterUserWrite.UsersUnchanged {
		t.Fatalf("expected UsersUnchanged=false after CreateUser")
	}
	if syncAfterUserWrite.UsersHash == sync1Before.UsersHash {
		t.Fatalf("expected fresh UsersHash after CreateUser, still %q", syncAfterUserWrite.UsersHash)
	}
	if len(syncAfterUserWrite.Users) != 1 || syncAfterUserWrite.Users[0].Email != createdUser.Email {
		t.Fatalf("expected created user in sync payload, got %+v", syncAfterUserWrite.Users)
	}
	if compiler.structuralCalls.Load() != 0 {
		t.Fatalf("expected 0 structural compiles when HandleAgentSync rebuilds after CreateUser, got %d", compiler.structuralCalls.Load())
	}

	// 3. HandleAgentSync traffic batch pushing user over quota must call InvalidateUsers() (not wipe structuralHashes).
	compiler.Reset()
	localOutCalls.Store(0)
	syncAfterQuota, err := nodeSvc.HandleAgentSync(ctx, node1.ID, &domain.AgentSyncRequest{
		ConfigHash: syncAfterUserWrite.ConfigHash,
		UsersHash:  syncAfterUserWrite.UsersHash,
		TrafficBatch: &domain.AgentTrafficBatch{
			BatchID: "quota-breach-batch-1",
			Users: []domain.AgentUserTrafficDelta{
				{Email: createdUser.Email, UpBytes: 800, DownBytes: 800},
			},
		},
	})
	if err != nil {
		t.Fatalf("HandleAgentSync quota breach failed: %v", err)
	}
	if syncAfterQuota.UsersUnchanged || len(syncAfterQuota.Users) != 0 {
		t.Fatalf("expected over-quota user to be dropped immediately, got unchanged=%v users=%+v",
			syncAfterQuota.UsersUnchanged, syncAfterQuota.Users)
	}

	compiler.Reset()
	localOutCalls.Store(0)
	if _, err := nodeSvc.ListNodes(ctx); err != nil {
		t.Fatalf("ListNodes after quota breach failed: %v", err)
	}
	if compiler.structuralCalls.Load() != 0 || compiler.fullCalls.Load() != 0 {
		t.Fatalf("expected 0 CompileRemoteNodeFullToJSON calls in ListNodes after quota breach, got structural=%d full=%d",
			compiler.structuralCalls.Load(), compiler.fullCalls.Load())
	}
}

func TestNodeService_ListNodes_EmailRenameCascadeInvalidatesAffectedRemoteNode(t *testing.T) {
	nodeSvc, configSvc, userSvc, _, compiler, _ := setupNodePerfTestEnv(t, 0)
	ctx := context.Background()

	nodeA, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Node-A", Host: "127.0.0.10", Region: "JP"})
	if err != nil {
		t.Fatalf("CreateNode A failed: %v", err)
	}
	nodeB, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{Name: "Node-B", Host: "127.0.0.11", Region: "SG"})
	if err != nil {
		t.Fatalf("CreateNode B failed: %v", err)
	}

	if err := configSvc.SaveOutboundByNode(ctx, nodeA.ID, domain.Outbound{
		Tag:      "warp-out",
		Protocol: "freedom",
	}); err != nil {
		t.Fatalf("SaveOutboundByNode failed: %v", err)
	}

	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   nodeA.ID,
		Tag:      "node-a-vless",
		Port:     18101,
		Protocol: "vless",
		Enabled:  true,
		SubRoutesJson: `[
			{"id":"sr-1","name":"JP Warp","routeId":101,"outboundTag":"warp-out","enabled":true,"allowedUsers":["alice@example.com"]}
		]`,
	}); err != nil {
		t.Fatalf("CreateInbound A failed: %v", err)
	}
	if err := configSvc.CreateInbound(ctx, &domain.Inbound{
		NodeID:   nodeB.ID,
		Tag:      "node-b-vless",
		Port:     18102,
		Protocol: "vless",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("CreateInbound B failed: %v", err)
	}

	alice, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "alice@example.com",
		InboundTags: []string{"node-a-vless", "node-b-vless"},
	})
	if err != nil {
		t.Fatalf("CreateUser alice failed: %v", err)
	}

	// Warm ListNodes for both nodes.
	nodesBefore, err := nodeSvc.ListNodes(ctx)
	if err != nil {
		t.Fatalf("initial ListNodes failed: %v", err)
	}
	hashByID := func(nodes []domain.Node) map[uint]string {
		out := make(map[uint]string, len(nodes))
		for _, n := range nodes {
			out[n.ID] = n.ExpectedConfigHash
		}
		return out
	}
	beforeHashes := hashByID(nodesBefore)
	if beforeHashes[nodeA.ID] == "" || beforeHashes[nodeB.ID] == "" {
		t.Fatalf("expected non-empty hashes before rename, got %+v", beforeHashes)
	}

	// Rename alice@example.com -> alice-renamed@example.com
	compiler.Reset()
	if _, err := userSvc.UpdateUser(ctx, alice.ID, domain.UpdateUserDTO{
		Email:       "alice-renamed@example.com",
		InboundTags: []string{"node-a-vless", "node-b-vless"},
	}); err != nil {
		t.Fatalf("UpdateUser email rename failed: %v", err)
	}

	nodesAfter, err := nodeSvc.ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes after rename failed: %v", err)
	}
	afterHashes := hashByID(nodesAfter)

	if afterHashes[nodeA.ID] == "" || afterHashes[nodeA.ID] == beforeHashes[nodeA.ID] {
		t.Fatalf("expected affected Node A ExpectedConfigHash to change after SubRoute email cascade, before=%q after=%q",
			beforeHashes[nodeA.ID], afterHashes[nodeA.ID])
	}
	if afterHashes[nodeB.ID] != beforeHashes[nodeB.ID] {
		t.Fatalf("expected unaffected Node B ExpectedConfigHash to remain unchanged, before=%q after=%q",
			beforeHashes[nodeB.ID], afterHashes[nodeB.ID])
	}
	if got := compiler.StructuralCountForTag("node-a-vless"); got != 1 {
		t.Fatalf("expected exactly 1 structural compile for affected Node A, got %d", got)
	}
	if got := compiler.StructuralCountForTag("node-b-vless"); got != 0 {
		t.Fatalf("expected 0 structural compiles for unaffected Node B, got %d", got)
	}

	// Confirm HandleAgentSync for Node A produces matching ConfigHash and updated SubRoute user rule.
	syncA, err := nodeSvc.HandleAgentSync(ctx, nodeA.ID, &domain.AgentSyncRequest{})
	if err != nil {
		t.Fatalf("HandleAgentSync Node A failed: %v", err)
	}
	if syncA.ConfigHash != afterHashes[nodeA.ID] {
		t.Fatalf("Node A sync ConfigHash %q != ListNodes ExpectedConfigHash %q", syncA.ConfigHash, afterHashes[nodeA.ID])
	}
	if !strings.Contains(syncA.ConfigJSON, `"alice-renamed@example.com"`) {
		t.Fatalf("expected renamed email in Node A compiled ConfigJSON: %s", syncA.ConfigJSON)
	}
}

func TestNodeService_ListNodes_ColdCacheSingleflightAndBoundedConcurrency(t *testing.T) {
	nodeSvc, configSvc, userSvc, nodeRepo, compiler, localOutCalls := setupNodePerfTestEnv(t, 25*time.Millisecond)
	ctx := context.Background()

	const healthyCount = 6
	healthyIDs := make([]uint, 0, healthyCount)
	for i := 0; i < healthyCount; i++ {
		created, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
			Name:   fmt.Sprintf("Node-%d", i+1),
			Host:   fmt.Sprintf("127.0.1.%d", i+1),
			Region: "JP",
		})
		if err != nil {
			t.Fatalf("CreateNode %d failed: %v", i+1, err)
		}
		healthyIDs = append(healthyIDs, created.ID)
		if err := configSvc.CreateInbound(ctx, &domain.Inbound{
			NodeID:   created.ID,
			Tag:      fmt.Sprintf("sf-node-%d-vless", i+1),
			Port:     18200 + i,
			Protocol: "vless",
			Enabled:  true,
		}); err != nil {
			t.Fatalf("CreateInbound %d failed: %v", i+1, err)
		}
	}

	// Create 1 node with corrupt OutboundsJSON to verify degraded fallback is preserved.
	corruptNode, err := nodeSvc.CreateNode(ctx, domain.CreateNodeDTO{
		Name:   "Corrupt-Node",
		Host:   "127.0.1.99",
		Region: "US",
	})
	if err != nil {
		t.Fatalf("CreateNode corrupt failed: %v", err)
	}
	if err := nodeRepo.UpdateNodeConfig(ctx, corruptNode.ID, "{bad-json", "", ""); err != nil {
		t.Fatalf("UpdateNodeConfig corrupt failed: %v", err)
	}

	if _, err := userSvc.CreateUser(ctx, service.CreateUserDTO{
		Email:       "herd-user@example.com",
		InboundTags: []string{"sf-node-1-vless", "sf-node-2-vless"},
	}); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	// Phase 1: Single cold-cache ListNodes call -> 1 localOutboundsProvider call, 1 structural compile per healthy node,
	// 0 full compiles, bounded concurrency, and degraded fallback on corrupt node.
	nodeSvc.InvalidateAll()
	compiler.Reset()
	localOutCalls.Store(0)

	nodesPhase1, err := nodeSvc.ListNodes(ctx)
	if err != nil {
		t.Fatalf("cold-cache ListNodes failed: %v", err)
	}
	if len(nodesPhase1) != healthyCount+1 {
		t.Fatalf("expected %d nodes, got %d", healthyCount+1, len(nodesPhase1))
	}
	if got := localOutCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 localOutboundsProvider call per cold ListNodes, got %d", got)
	}
	if got := compiler.structuralCalls.Load(); got != healthyCount {
		t.Fatalf("expected %d structural compiles on cold ListNodes, got %d", healthyCount, got)
	}
	if got := compiler.fullCalls.Load(); got != 0 {
		t.Fatalf("expected 0 full compiles during ListNodes, got %d", got)
	}
	maxAllowed := max(1, min(runtime.GOMAXPROCS(0), 8))
	if got := int(compiler.maxInFlight.Load()); got > maxAllowed {
		t.Fatalf("expected max concurrency <= %d, got %d", maxAllowed, got)
	}

	expectedHashByID := make(map[uint]string, healthyCount)
	for _, n := range nodesPhase1 {
		if n.ID == corruptNode.ID {
			if n.ExpectedConfigHash != "" {
				t.Fatalf("expected corrupt node degraded ExpectedConfigHash=\"\", got %q", n.ExpectedConfigHash)
			}
			if n.ConfigSyncStatus != domain.NodeSyncStatusPending {
				t.Fatalf("expected corrupt node degraded status=%q, got %q", domain.NodeSyncStatusPending, n.ConfigSyncStatus)
			}
			continue
		}
		if n.ExpectedConfigHash == "" {
			t.Fatalf("expected non-empty ExpectedConfigHash for healthy node %d", n.ID)
		}
		expectedHashByID[n.ID] = n.ExpectedConfigHash
	}

	// Phase 2: Thundering herd after InvalidateAll() — concurrent ListNodes + HandleAgentSync goroutines.
	nodeSvc.InvalidateAll()
	compiler.Reset()
	localOutCalls.Store(0)

	const listWorkers = 4
	const syncWorkersPerNode = 2
	start := make(chan struct{})
	var wg sync.WaitGroup
	errCh := make(chan error, listWorkers+healthyCount*syncWorkersPerNode)

	for w := 0; w < listWorkers; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			<-start
			nodes, err := nodeSvc.ListNodes(ctx)
			if err != nil {
				errCh <- fmt.Errorf("ListNodes worker %d failed: %w", workerID, err)
				return
			}
			for _, n := range nodes {
				if n.ID == corruptNode.ID {
					if n.ExpectedConfigHash != "" {
						errCh <- fmt.Errorf("worker %d corrupt node got hash %q", workerID, n.ExpectedConfigHash)
					}
					continue
				}
				if want := expectedHashByID[n.ID]; n.ExpectedConfigHash != want {
					errCh <- fmt.Errorf("worker %d node %d hash=%q want=%q", workerID, n.ID, n.ExpectedConfigHash, want)
				}
			}
		}(w)
	}

	for _, id := range healthyIDs {
		for sIdx := 0; sIdx < syncWorkersPerNode; sIdx++ {
			nodeID := id
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				resp, err := nodeSvc.HandleAgentSync(ctx, nodeID, &domain.AgentSyncRequest{})
				if err != nil {
					errCh <- fmt.Errorf("HandleAgentSync node %d failed: %w", nodeID, err)
					return
				}
				if want := expectedHashByID[nodeID]; resp.ConfigHash != want {
					errCh <- fmt.Errorf("HandleAgentSync node %d ConfigHash=%q want=%q", nodeID, resp.ConfigHash, want)
				}
				var parsed map[string]any
				if err := json.Unmarshal([]byte(resp.ConfigJSON), &parsed); err != nil {
					errCh <- fmt.Errorf("HandleAgentSync node %d invalid ConfigJSON: %w", nodeID, err)
				}
			}()
		}
	}

	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}

	if got := compiler.structuralCalls.Load(); got != healthyCount {
		t.Fatalf("thundering herd detected: expected exactly %d structural compiles (1 per healthy node), got %d",
			healthyCount, got)
	}
	if got := compiler.fullCalls.Load(); got != healthyCount {
		t.Fatalf("thundering herd detected: expected exactly %d full snapshot compiles (1 per healthy node), got %d",
			healthyCount, got)
	}
	for i := 0; i < healthyCount; i++ {
		tag := fmt.Sprintf("sf-node-%d-vless", i+1)
		if got := compiler.StructuralCountForTag(tag); got != 1 {
			t.Fatalf("expected 1 structural compile for %s, got %d", tag, got)
		}
	}

	// Phase 3: Canceled caller sharing a singleflight does not poison or fail concurrent healthy caller.
	nodeSvc.InvalidateNode(healthyIDs[0])
	cancelCtx, cancel := context.WithCancel(ctx)
	var cancelWg sync.WaitGroup
	cancelWg.Add(2)
	var healthyNode *domain.Node
	var healthyErr error
	go func() {
		defer cancelWg.Done()
		time.Sleep(5 * time.Millisecond)
		cancel()
	}()
	go func() {
		defer cancelWg.Done()
		_, _ = nodeSvc.GetNode(cancelCtx, healthyIDs[0])
	}()
	// Start healthy caller concurrently on the same flight.
	healthyNode, healthyErr = nodeSvc.GetNode(ctx, healthyIDs[0])
	cancelWg.Wait()
	if healthyErr != nil {
		t.Fatalf("healthy GetNode failed when peer canceled: %v", healthyErr)
	}
	if healthyNode.ExpectedConfigHash != expectedHashByID[healthyIDs[0]] {
		t.Fatalf("healthy GetNode hash=%q want=%q", healthyNode.ExpectedConfigHash, expectedHashByID[healthyIDs[0]])
	}
}
