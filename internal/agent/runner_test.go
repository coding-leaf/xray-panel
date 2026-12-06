package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeTrafficCollector struct {
	mu      sync.Mutex
	batches []*TrafficBatch
	idx     int
}

func (f *fakeTrafficCollector) CollectTrafficStats(_ context.Context) (*TrafficBatch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.idx >= len(f.batches) {
		return nil, nil
	}
	b := f.batches[f.idx]
	f.idx++
	return b, nil
}

func TestRunner_EndToEndSpoolRetryDiffSyncAndCircuitBreaker(t *testing.T) {
	var mu sync.Mutex
	var step int
	var receivedRequests []SyncRequest
	failNextHTTP := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		mu.Lock()
		defer mu.Unlock()
		receivedRequests = append(receivedRequests, req)
		if failNextHTTP {
			failNextHTTP = false
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("temporary error"))
			return
		}
		if req.HostMetrics == nil && req.TrafficBatch == nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 20,
				ConfigUnchanged: true,
				UsersUnchanged:  true,
			})
			return
		}

		step++
		w.Header().Set("Content-Type", "application/json")
		var resp SyncResponse
		switch step {
		case 1:
			// Initial full config + initial user.
			resp = SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 20,
				ConfigHash:      "cfg-v1",
				UsersHash:       "usr-v1",
				ConfigUnchanged: false,
				UsersUnchanged:  false,
				ConfigJSON:      `{"inbounds":[{"tag":"vless-1"}]}`,
				Users: []RemoteUser{
					{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
				},
			}
		case 2:
			// Users changed only -> differential gRPC update without config reload.
			resp = SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 20,
				ConfigHash:      "cfg-v1",
				UsersHash:       "usr-v2",
				ConfigUnchanged: true,
				UsersUnchanged:  false,
				Users: []RemoteUser{
					{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
					{InboundTag: "vless-1", Protocol: "vless", Email: "bob@example.com", UUID: "u2"},
				},
			}
		case 3:
			// Circuit breaker triggered.
			resp = SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateCircuitBroken,
				SyncIntervalSec: 20,
				ConfigUnchanged: true,
				UsersUnchanged:  true,
			}
		default:
			// Recovered back to active.
			resp = SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 20,
				ConfigHash:      "cfg-v1",
				UsersHash:       "usr-v2",
				ConfigUnchanged: false,
				UsersUnchanged:  false,
				ConfigJSON:      `{"inbounds":[{"tag":"vless-1"}]}`,
				Users: []RemoteUser{
					{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
					{InboundTag: "vless-1", Protocol: "vless", Email: "bob@example.com", UUID: "u2"},
				},
			}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	spoolDir := filepath.Join(dir, "spool")

	client, err := NewClient(srv.URL, "test-token", srv.Client())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	spool, err := NewSpool(spoolDir)
	if err != nil {
		t.Fatalf("NewSpool: %v", err)
	}
	cmdRunner := &fakeCommandRunner{}
	prober := &fakeHealthProber{}
	cfgMgr, err := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    cfgPath,
		ProbeTimeout:  200 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, cmdRunner, prober)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	userCtrl := &fakeUserController{}
	userSync, err := NewUserSyncer(userCtrl)
	if err != nil {
		t.Fatalf("NewUserSyncer: %v", err)
	}
	traffic := &fakeTrafficCollector{
		batches: []*TrafficBatch{
			{
				BatchID: "batch-1",
				Users:   []UserTrafficDelta{{Email: "alice@example.com", UpBytes: 100, DownBytes: 200}},
			},
		},
	}

	runner, err := NewRunner(RunnerConfig{AgentVersion: "0.1.0", Interval: 50 * time.Millisecond}, client, spool, cfgMgr, userSync, traffic, NewMetricsCollector())
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	// Simulate HTTP 500 on first attempt: batch-1 must remain in spool.
	mu.Lock()
	failNextHTTP = true
	mu.Unlock()
	if err := runner.SyncOnce(context.Background()); err == nil {
		t.Fatalf("expected error on HTTP 500")
	}
	spooled, err := spool.Load()
	if err != nil || spooled == nil || spooled.BatchID != "batch-1" {
		t.Fatalf("expected batch-1 retained in spool, got %+v err=%v", spooled, err)
	}

	// Retry succeeds (step 1): batch-1 must be retransmitted and then acked/deleted; config-v1 applied.
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 1 SyncOnce failed: %v", err)
	}
	spooled, _ = spool.Load()
	if spooled != nil {
		t.Fatalf("expected spool cleared after 200 OK")
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("expected config.json written: %v", err)
	}

	// Step 2: differential user add (bob@example.com) without config reload.
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 2 SyncOnce failed: %v", err)
	}
	if len(userCtrl.added) != 1 || userCtrl.added[0].Email != "bob@example.com" {
		t.Fatalf("expected 1 differential AddUser for bob, got %+v", userCtrl.added)
	}

	// Step 3: circuit_broken -> silence config applied.
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 3 SyncOnce failed: %v", err)
	}
	rawCfg, _ := os.ReadFile(cfgPath)
	if string(rawCfg) == `{"inbounds":[{"tag":"vless-1"}]}` {
		t.Fatalf("expected silence config to replace business inbounds")
	}

	// Step 4: active again -> business config restored because circuit_broken cleared configHash.
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 4 SyncOnce failed: %v", err)
	}
	rawCfg, _ = os.ReadFile(cfgPath)
	if string(rawCfg) != `{"inbounds":[{"tag":"vless-1"}]}` {
		t.Fatalf("expected business config restored, got %s", string(rawCfg))
	}

	// Verify batch-1 was sent in both the failed attempt and the successful retry.
	mu.Lock()
	defer mu.Unlock()
	if len(receivedRequests) < 2 || receivedRequests[1].TrafficBatch == nil || receivedRequests[1].TrafficBatch.BatchID != "batch-1" {
		t.Fatalf("expected batch-1 retransmitted on retry")
	}
}

func TestRunner_GracefulShutdown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			SyncIntervalSec: 1,
			ConfigUnchanged: true,
			UsersUnchanged:  true,
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	client, _ := NewClient(srv.URL, "tok", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{ConfigPath: filepath.Join(dir, "config.json")}, &fakeCommandRunner{}, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(&fakeUserController{})
	runner, _ := NewRunner(RunnerConfig{Interval: 20 * time.Millisecond}, client, spool, cfgMgr, userSync, nil, NewMetricsCollector())

	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- runner.Run(ctx)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected clean exit, got %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("runner did not exit on ctx cancel")
	}
}

func TestRunner_AutonomousOfflineCircuitBreakerAndRecovery(t *testing.T) {
	var mu sync.Mutex
	failHTTP := false
	var step int
	businessCfg := `{"inbounds":[{"tag":"vless-1"}]}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if failHTTP {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		step++
		w.Header().Set("Content-Type", "application/json")
		var resp SyncResponse
		switch step {
		case 1:
			resp = SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 20,
				ConfigHash:      "cfg-v1",
				UsersHash:       "usr-v1",
				ConfigJSON:      businessCfg,
				QuotaPolicy: &QuotaPolicy{
					TrafficLimitBytes: 1000,
					BreakThresholdPct: 95,
					CountMode:         TrafficCountModeBoth,
					Multiplier:        1.0,
					CycleUsedBytes:    900,
					CycleMonth:        202611,
				},
			}
		default:
			resp = SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 20,
				ConfigHash:      "cfg-v1",
				UsersHash:       "usr-v1",
				ConfigJSON:      businessCfg,
				QuotaPolicy: &QuotaPolicy{
					TrafficLimitBytes: 0,
					BreakThresholdPct: 95,
					CountMode:         TrafficCountModeBoth,
					Multiplier:        1.0,
					CycleUsedBytes:    0,
					CycleMonth:        202611,
				},
			}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	spoolDir := filepath.Join(dir, "spool")

	client, err := NewClient(srv.URL, "test-token", srv.Client())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	spool, err := NewSpool(spoolDir)
	if err != nil {
		t.Fatalf("NewSpool: %v", err)
	}
	quotaStore, err := NewQuotaStore(spoolDir)
	if err != nil {
		t.Fatalf("NewQuotaStore: %v", err)
	}
	cfgMgr, err := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    cfgPath,
		ProbeTimeout:  200 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	userSync, err := NewUserSyncer(&fakeUserController{})
	if err != nil {
		t.Fatalf("NewUserSyncer: %v", err)
	}
	traffic := &fakeTrafficCollector{
		batches: []*TrafficBatch{
			nil, // Step 1 (online init): no traffic yet.
			{
				BatchID: "batch-offline-1",
				Inbounds: []InboundTrafficDelta{
					{Tag: "vless-1", UpBytes: 20, DownBytes: 20},
				},
			},
		},
	}

	runner, err := NewRunner(
		RunnerConfig{AgentVersion: "0.1.0", Interval: 50 * time.Millisecond},
		client,
		spool,
		cfgMgr,
		userSync,
		traffic,
		NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithQuotaStore(quotaStore)

	// Step 1: Online sync persists quotaPolicy and applies business config.
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 1 SyncOnce: %v", err)
	}
	st := quotaStore.State()
	if st.Policy.TrafficLimitBytes != 1000 || st.Policy.CycleUsedBytes != 900 || st.LocalPendingUsedBytes != 0 {
		t.Fatalf("unexpected initial quota state: %+v", st)
	}

	// Step 2: Master fails -> fresh Xray batch (40 bytes) recorded (900+40=940 < 950).
	mu.Lock()
	failHTTP = true
	mu.Unlock()
	if err := runner.SyncOnce(context.Background()); err == nil {
		t.Fatalf("expected error on Master 500")
	}
	st = quotaStore.State()
	if st.LocalPendingUsedBytes != 40 || st.LocalCircuitBroken {
		t.Fatalf("expected pending=40 and not broken yet, got %+v", st)
	}

	// Step 3: Master fails again while batch-offline-1 is still spooled -> must NOT double-count pending batch.
	if err := runner.SyncOnce(context.Background()); err == nil {
		t.Fatalf("expected error on second Master 500")
	}
	st = quotaStore.State()
	if st.LocalPendingUsedBytes != 40 || st.LocalCircuitBroken {
		t.Fatalf("expected pending still 40 (no double count), got %+v", st)
	}

	// Step 4: Offline NIC delta (10 up + 5 down = 15) pushes total to 955 >= 950 -> autonomous circuit breaker!
	runner.handleOfflineQuota(context.Background(), HostMetrics{NicUpDelta: 10, NicDownDelta: 5}, nil)
	st = quotaStore.State()
	if st.LocalPendingUsedBytes != 55 || !st.LocalCircuitBroken {
		t.Fatalf("expected pending=55 and LocalCircuitBroken=true, got %+v", st)
	}
	rawCfg, _ := os.ReadFile(cfgPath)
	if string(rawCfg) == businessCfg {
		t.Fatalf("expected silence config applied by autonomous circuit breaker")
	}

	// Step 5: Master recovers and sends active + unlimited quotaPolicy -> clears broken state and restores business config.
	mu.Lock()
	failHTTP = false
	mu.Unlock()
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("recovery SyncOnce: %v", err)
	}
	st = quotaStore.State()
	if st.LocalPendingUsedBytes != 0 || st.LocalCircuitBroken || st.Policy.TrafficLimitBytes != 0 {
		t.Fatalf("expected quota state reset on recovery, got %+v", st)
	}
	rawCfg, _ = os.ReadFile(cfgPath)
	if string(rawCfg) != businessCfg {
		t.Fatalf("expected business config restored after recovery, got %s", string(rawCfg))
	}
}

type fakeLogCollector struct {
	mu    sync.Mutex
	lines []string
	err   error
	calls []struct {
		service string
		lines   int
	}
}

func (f *fakeLogCollector) Collect(_ context.Context, service string, lines int) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, struct {
		service string
		lines   int
	}{service: service, lines: lines})
	if f.err != nil {
		return nil, f.err
	}
	return f.lines, nil
}

func TestRunner_OnDemandLogCollectionAndImmediateCommandResult(t *testing.T) {
	var mu sync.Mutex
	var syncReqs []SyncRequest
	var cmdResults []CommandResult
	var nextCommands []Command

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/agent/commands/") && strings.HasSuffix(r.URL.Path, "/result") {
			var res CommandResult
			if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			cmdResults = append(cmdResults, res)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
			return
		}

		var req SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		syncReqs = append(syncReqs, req)
		cmds := nextCommands
		nextCommands = nil
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			SyncIntervalSec: 20,
			ConfigHash:      "cfg-v1",
			UsersHash:       "usr-v1",
			ConfigUnchanged: true,
			UsersUnchanged:  true,
			Commands:        cmds,
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	client, err := NewClient(srv.URL, "test-token", srv.Client())
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	spool, err := NewSpool(filepath.Join(dir, "spool"))
	if err != nil {
		t.Fatalf("NewSpool: %v", err)
	}
	cfgMgr, err := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    filepath.Join(dir, "config.json"),
		ProbeTimeout:  200 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}
	userSync, err := NewUserSyncer(&fakeUserController{})
	if err != nil {
		t.Fatalf("NewUserSyncer: %v", err)
	}
	traffic := &fakeTrafficCollector{
		batches: []*TrafficBatch{
			{BatchID: "b-1", Inbounds: []InboundTrafficDelta{{Tag: "vless-1", UpBytes: 10, DownBytes: 20}}},
			{BatchID: "b-2", Inbounds: []InboundTrafficDelta{{Tag: "vless-1", UpBytes: 30, DownBytes: 40}}},
		},
	}

	collector := &fakeLogCollector{
		lines: []string{"Nov 19 20:50:01 xray started", "Nov 19 20:50:02 connection accepted"},
	}

	runner, err := NewRunner(
		RunnerConfig{AgentVersion: "1.2.3", Interval: 20 * time.Second},
		client,
		spool,
		cfgMgr,
		userSync,
		traffic,
		NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithLogCollector(collector)

	// 1. Normal sync without Commands -> only 1 HTTP sync, no command result POSTs.
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #1: %v", err)
	}
	runner.WaitCommands()
	mu.Lock()
	if len(syncReqs) != 1 || len(cmdResults) != 0 {
		t.Fatalf("expected 1 sync and 0 command results, got syncs=%d results=%d", len(syncReqs), len(cmdResults))
	}
	if syncReqs[0].HostMetrics == nil || syncReqs[0].TrafficBatch == nil {
		t.Fatalf("expected HostMetrics and TrafficBatch on normal sync")
	}
	syncReqs = nil
	nextCommands = []Command{{
		ID:      "cmd-log-1",
		Type:    CommandTypeLogTail,
		Service: "xray",
		Lines:   50,
	}}
	mu.Unlock()

	// 2. Sync with log_tail command -> executes asynchronously and POSTs /api/agent/commands/cmd-log-1/result.
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #2: %v", err)
	}
	runner.WaitCommands()

	mu.Lock()
	if len(syncReqs) != 1 || len(cmdResults) != 1 {
		t.Fatalf("expected 1 sync and 1 command result POST, got syncs=%d results=%d", len(syncReqs), len(cmdResults))
	}
	normalReq := syncReqs[0]
	res1 := cmdResults[0]
	syncReqs = nil
	cmdResults = nil
	mu.Unlock()

	if normalReq.TrafficBatch == nil || normalReq.TrafficBatch.BatchID != "b-2" {
		t.Fatalf("expected normal sync to carry b-2, got %+v", normalReq.TrafficBatch)
	}
	if res1.ID != "cmd-log-1" || res1.Type != CommandTypeLogTail || res1.Status != CommandStatusSucceeded || res1.Service != "xray" || res1.Error != "" {
		t.Fatalf("unexpected log command result metadata: %+v", res1)
	}
	if len(res1.Lines) != 2 || res1.CollectedAtUnix <= 0 {
		t.Fatalf("unexpected log command result payload: %+v", res1)
	}

	// 3. Collection error -> reports Status=failed with Error populated.
	collector.mu.Lock()
	collector.err = errors.New("journalctl permission denied")
	collector.mu.Unlock()

	mu.Lock()
	nextCommands = []Command{{
		ID:      "cmd-log-2",
		Type:    CommandTypeLogTail,
		Service: "xray-agent",
		Lines:   100,
	}}
	mu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #3: %v", err)
	}
	runner.WaitCommands()

	mu.Lock()
	if len(cmdResults) != 1 {
		t.Fatalf("expected 1 error command result POST, got %d", len(cmdResults))
	}
	errRes := cmdResults[0]
	mu.Unlock()

	if errRes.ID != "cmd-log-2" || errRes.Status != CommandStatusFailed || errRes.Error != "journalctl permission denied" {
		t.Fatalf("expected failed command result with error, got %+v", errRes)
	}
}

type fakeGeoDataUpdater struct {
	mu          sync.Mutex
	calls       int
	geoipSize   int64
	geositeSize int64
	err         error
	startedCh   chan struct{}
	releaseCh   chan struct{}
}

func (f *fakeGeoDataUpdater) Update(ctx context.Context) (int64, int64, error) {
	f.mu.Lock()
	f.calls++
	started := f.startedCh
	release := f.releaseCh
	f.mu.Unlock()

	if started != nil {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	if release != nil {
		select {
		case <-release:
		case <-ctx.Done():
			return 0, 0, ctx.Err()
		}
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	return f.geoipSize, f.geositeSize, f.err
}

func TestRunner_ImmediateLightweightAckOnConfigAndUsersApply(t *testing.T) {
	var mu sync.Mutex
	var requests []SyncRequest
	var nextResp SyncResponse

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, req)
		var resp SyncResponse
		if req.HostMetrics == nil && req.TrafficBatch == nil {
			// Lightweight ack -> Master replies unchanged so no recursive ack is triggered.
			resp = SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 20,
				ConfigHash:      req.ConfigHash,
				UsersHash:       req.UsersHash,
				ConfigUnchanged: true,
				UsersUnchanged:  true,
			}
		} else {
			resp = nextResp
		}
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	dir := t.TempDir()
	client, _ := NewClient(srv.URL, "test-token", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    filepath.Join(dir, "config.json"),
		ProbeTimeout:  200 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(&fakeUserController{})

	runner, err := NewRunner(
		RunnerConfig{AgentVersion: "1.2.3", Interval: 20 * time.Second},
		client,
		spool,
		cfgMgr,
		userSync,
		nil,
		NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	// 1. ConfigJSON + Users applied -> sends normal sync + 1 immediate lightweight ack.
	mu.Lock()
	nextResp = SyncResponse{
		OK:              true,
		DesiredState:    DesiredStateActive,
		SyncIntervalSec: 20,
		ConfigHash:      "cfg-v1",
		UsersHash:       "usr-v1",
		ConfigUnchanged: false,
		UsersUnchanged:  false,
		ConfigJSON:      `{"inbounds":[{"tag":"vless-1"}]}`,
		Users:           []RemoteUser{{InboundTag: "vless-1", Protocol: "vless", Email: "a@example.com", UUID: "u1"}},
	}
	mu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce config apply: %v", err)
	}

	mu.Lock()
	if len(requests) != 2 {
		t.Fatalf("expected 2 requests (sync + lightweight ack), got %d", len(requests))
	}
	cfgAck := requests[1]
	requests = nil
	mu.Unlock()

	if cfgAck.HostMetrics != nil || cfgAck.TrafficBatch != nil {
		t.Fatalf("expected nil HostMetrics and TrafficBatch on config ack, got metrics=%v batch=%v", cfgAck.HostMetrics, cfgAck.TrafficBatch)
	}
	if cfgAck.ConfigHash != "cfg-v1" || cfgAck.UsersHash != "usr-v1" || cfgAck.LastError != "" {
		t.Fatalf("unexpected config ack hashes/error: %+v", cfgAck)
	}

	// 2. Differential Users update only -> sends normal sync + 1 immediate lightweight ack.
	mu.Lock()
	nextResp = SyncResponse{
		OK:              true,
		DesiredState:    DesiredStateActive,
		SyncIntervalSec: 20,
		ConfigHash:      "cfg-v1",
		UsersHash:       "usr-v2",
		ConfigUnchanged: true,
		UsersUnchanged:  false,
		Users: []RemoteUser{
			{InboundTag: "vless-1", Protocol: "vless", Email: "a@example.com", UUID: "u1"},
			{InboundTag: "vless-1", Protocol: "vless", Email: "b@example.com", UUID: "u2"},
		},
	}
	mu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce users diff: %v", err)
	}

	mu.Lock()
	if len(requests) != 2 {
		t.Fatalf("expected 2 requests (sync + lightweight ack) on users diff, got %d", len(requests))
	}
	usrAck := requests[1]
	mu.Unlock()

	if usrAck.HostMetrics != nil || usrAck.TrafficBatch != nil {
		t.Fatalf("expected nil HostMetrics and TrafficBatch on users ack, got metrics=%v batch=%v", usrAck.HostMetrics, usrAck.TrafficBatch)
	}
	if usrAck.ConfigHash != "cfg-v1" || usrAck.UsersHash != "usr-v2" || usrAck.LastError != "" {
		t.Fatalf("unexpected users ack hashes/error: %+v", usrAck)
	}
}

func TestRunner_OnDemandGeoDataUpdate_NonBlockingFallbackAndCancel(t *testing.T) {
	var mu sync.Mutex
	var syncReqs []SyncRequest
	var cmdResults []CommandResult
	var nextCommands []Command
	failImmediateReport := false

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/agent/commands/") && strings.HasSuffix(r.URL.Path, "/result") {
			mu.Lock()
			shouldFail := failImmediateReport
			mu.Unlock()
			if shouldFail {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"temporary master outage"}`))
				return
			}
			var res CommandResult
			if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			cmdResults = append(cmdResults, res)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
			return
		}

		var req SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		syncReqs = append(syncReqs, req)
		cmds := nextCommands
		nextCommands = nil
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			SyncIntervalSec: 20,
			ConfigHash:      "cfg-v1",
			UsersHash:       "usr-v1",
			ConfigUnchanged: true,
			UsersUnchanged:  true,
			Commands:        cmds,
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	client, _ := NewClient(srv.URL, "test-token", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    filepath.Join(dir, "config.json"),
		ProbeTimeout:  200 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(&fakeUserController{})

	startedCh := make(chan struct{}, 2)
	releaseCh := make(chan struct{})
	updater := &fakeGeoDataUpdater{
		geoipSize:   10485760,
		geositeSize: 5242880,
		startedCh:   startedCh,
		releaseCh:   releaseCh,
	}

	runner, err := NewRunner(
		RunnerConfig{AgentVersion: "1.2.3", Interval: 20 * time.Second},
		client,
		spool,
		cfgMgr,
		userSync,
		nil,
		NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithGeoDataUpdater(updater)

	// 1. Slow GeoData update MUST NOT block SyncOnce or subsequent heartbeats!
	mu.Lock()
	nextCommands = []Command{{ID: "cmd-geo-1", Type: CommandTypeGeoDataUpdate}}
	mu.Unlock()

	start := time.Now()
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #1: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatalf("SyncOnce #1 blocked on slow GeoData update (%v)", elapsed)
	}

	// Wait until background GeoData goroutine is actively blocked inside Update()
	select {
	case <-startedCh:
	case <-time.After(time.Second):
		t.Fatal("expected background GeoData updater to start")
	}

	// Execute another SyncOnce heartbeat while GeoData download is still blocked
	hbStart := time.Now()
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #2 during slow GeoData failed: %v", err)
	}
	if elapsed := time.Since(hbStart); elapsed > 500*time.Millisecond {
		t.Fatalf("heartbeat SyncOnce #2 blocked during GeoData update (%v)", elapsed)
	}

	// Release slow GeoData update and wait for immediate POST /api/agent/commands/cmd-geo-1/result
	close(releaseCh)
	runner.WaitCommands()

	mu.Lock()
	if len(cmdResults) != 1 {
		t.Fatalf("expected 1 immediate geo command result POST, got %d", len(cmdResults))
	}
	geoRes := cmdResults[0]
	cmdResults = nil
	syncReqs = nil
	mu.Unlock()

	if geoRes.ID != "cmd-geo-1" || geoRes.Status != CommandStatusSucceeded ||
		geoRes.GeoIPSize != 10485760 || geoRes.GeoSiteSize != 5242880 || geoRes.UpdatedAtUnix <= 0 {
		t.Fatalf("unexpected geo command result: %+v", geoRes)
	}

	// 2. When immediate POST /api/agent/commands/:id/result fails, result falls back to next SyncOnce.CommandResults
	updater.mu.Lock()
	updater.releaseCh = nil
	updater.startedCh = nil
	updater.geoipSize = 0
	updater.geositeSize = 0
	updater.err = errors.New("reload/probe failed; rolled back")
	updater.mu.Unlock()

	mu.Lock()
	failImmediateReport = true
	nextCommands = []Command{{ID: "cmd-geo-2", Type: CommandTypeGeoDataUpdate}}
	mu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #3: %v", err)
	}
	runner.WaitCommands()

	// Next SyncOnce must carry cmd-geo-2 in CommandResults
	mu.Lock()
	syncReqs = nil
	mu.Unlock()
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #4 (fallback upload): %v", err)
	}
	mu.Lock()
	if len(syncReqs) != 1 || len(syncReqs[0].CommandResults) != 1 {
		t.Fatalf("expected 1 fallback CommandResult in SyncOnce #4, got %+v", syncReqs)
	}
	fallbackRes := syncReqs[0].CommandResults[0]
	syncReqs = nil
	mu.Unlock()
	if fallbackRes.ID != "cmd-geo-2" || fallbackRes.Status != CommandStatusFailed || fallbackRes.Error != "reload/probe failed; rolled back" {
		t.Fatalf("unexpected fallback CommandResult: %+v", fallbackRes)
	}

	// Subsequent SyncOnce after ack must NOT resend cmd-geo-2
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #5: %v", err)
	}
	mu.Lock()
	if len(syncReqs) != 1 || len(syncReqs[0].CommandResults) != 0 {
		t.Fatalf("expected 0 CommandResults after ack, got %+v", syncReqs)
	}
	mu.Unlock()

	// 3. Run(ctx) cancellation cleanly aborts in-flight command goroutine without hanging/leaking
	cancelStarted := make(chan struct{}, 1)
	neverRelease := make(chan struct{})
	updater.mu.Lock()
	updater.startedCh = cancelStarted
	updater.releaseCh = neverRelease
	updater.err = nil
	updater.mu.Unlock()

	mu.Lock()
	failImmediateReport = false
	nextCommands = []Command{{ID: "cmd-geo-cancel", Type: CommandTypeGeoDataUpdate}}
	mu.Unlock()

	runCtx, runCancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() {
		runDone <- runner.Run(runCtx)
	}()

	select {
	case <-cancelStarted:
	case <-time.After(time.Second):
		t.Fatal("expected cmd-geo-cancel to start during Run")
	}

	runCancel()
	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("Run returned unexpected error on cancel: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not exit cleanly after ctx cancel (possible goroutine leak)")
	}
}

func TestRunner_FailRepro_HotUpdatePersistsDiskConfig(t *testing.T) {
	cfgV1 := `{"inbounds":[{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"}]}}]}`
	cfgV2 := `{"inbounds":[{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"},{"id":"u2","email":"bob@example.com"}]}}]}`

	var mu sync.Mutex
	step := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if req.HostMetrics == nil && req.TrafficBatch == nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 60,
				ConfigHash:      "cfg-v1",
				UsersHash:       req.UsersHash,
				ConfigUnchanged: true,
				UsersUnchanged:  true,
			})
			return
		}

		mu.Lock()
		step++
		curStep := step
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch curStep {
		case 1:
			_ = json.NewEncoder(w).Encode(SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 60,
				ConfigHash:      "cfg-v1",
				UsersHash:       "usr-v1",
				ConfigUnchanged: false,
				UsersUnchanged:  false,
				ConfigJSON:      cfgV1,
				Users:           []RemoteUser{{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"}},
			})
		default:
			_ = json.NewEncoder(w).Encode(SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 60,
				ConfigHash:      "cfg-v1",
				UsersHash:       "usr-v2",
				ConfigUnchanged: true,
				UsersUnchanged:  false,
				ConfigJSON:      cfgV2,
				Users: []RemoteUser{
					{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
					{InboundTag: "vless-1", Protocol: "vless", Email: "bob@example.com", UUID: "u2"},
				},
			})
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	client, _ := NewClient(srv.URL, "tok", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cmdRunner := &fakeCommandRunner{}
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    cfgPath,
		ProbeTimeout:  200 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, cmdRunner, &fakeHealthProber{})
	userCtrl := &fakeUserController{}
	userSync, _ := NewUserSyncer(userCtrl)

	runner, err := NewRunner(RunnerConfig{AgentVersion: "0.1.0"}, client, spool, cfgMgr, userSync, nil, NewMetricsCollector())
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 1 SyncOnce failed: %v", err)
	}
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 2 SyncOnce failed: %v", err)
	}

	reloadCount := 0
	for _, c := range cmdRunner.calls {
		if c.name == "systemctl" {
			reloadCount++
		}
	}
	if reloadCount != 1 {
		t.Fatalf("expected exactly 1 reload (zero reloads on user-only update), got %d", reloadCount)
	}

	diskBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read disk config.json: %v", err)
	}
	if string(diskBytes) != cfgV2 {
		t.Fatalf("disk config.json did not persist hot-updated users; got %s, want %s", string(diskBytes), cfgV2)
	}
}

type statefulRuntimeCtrl struct {
	mu           sync.Mutex
	uptime       uint32
	usersByTag   map[string]map[string]RemoteUser
	missingTags  map[string]bool
	addCalls     int
	removeCalls  int
}

func newStatefulRuntimeCtrl() *statefulRuntimeCtrl {
	return &statefulRuntimeCtrl{
		uptime:      100,
		usersByTag:  make(map[string]map[string]RemoteUser),
		missingTags: make(map[string]bool),
	}
}

func (s *statefulRuntimeCtrl) GetSysUptime(_ context.Context) (uint32, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.uptime, nil
}

func (s *statefulRuntimeCtrl) GetInboundUsers(_ context.Context, inboundTag string) ([]RemoteUser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.missingTags[inboundTag] {
		return nil, errors.New("rpc error: code = Unknown desc = app/proxyman/command: handler not found: " + inboundTag)
	}
	m := s.usersByTag[inboundTag]
	out := make([]RemoteUser, 0, len(m))
	for _, u := range m {
		out = append(out, u)
	}
	return out, nil
}

func (s *statefulRuntimeCtrl) AddUser(_ context.Context, user RemoteUser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.missingTags[user.InboundTag] {
		return errors.New("rpc error: code = Unknown desc = app/proxyman/command: handler not found: " + user.InboundTag)
	}
	if s.usersByTag[user.InboundTag] == nil {
		s.usersByTag[user.InboundTag] = make(map[string]RemoteUser)
	}
	s.usersByTag[user.InboundTag][user.Email] = user
	s.addCalls++
	return nil
}

func (s *statefulRuntimeCtrl) RemoveUser(_ context.Context, inboundTag, email string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.usersByTag[inboundTag] != nil {
		delete(s.usersByTag[inboundTag], email)
	}
	s.removeCalls++
	return nil
}

func (s *statefulRuntimeCtrl) seedFromDiskConfig(cfgJSON string) {
	var doc struct {
		Inbounds []struct {
			Tag      string `json:"tag"`
			Protocol string `json:"protocol"`
			Settings struct {
				Clients []struct {
					ID       string `json:"id"`
					Password string `json:"password"`
					Flow     string `json:"flow"`
					Email    string `json:"email"`
				} `json:"clients"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal([]byte(cfgJSON), &doc); err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.usersByTag = make(map[string]map[string]RemoteUser)
	for _, ib := range doc.Inbounds {
		if ib.Tag == "" || ib.Tag == "api" {
			continue
		}
		m := make(map[string]RemoteUser)
		for _, cl := range ib.Settings.Clients {
			uid := cl.ID
			if uid == "" {
				uid = cl.Password
			}
			m[cl.Email] = RemoteUser{
				InboundTag: ib.Tag,
				Protocol:   ib.Protocol,
				Email:      cl.Email,
				UUID:       uid,
				Flow:       cl.Flow,
			}
		}
		s.usersByTag[ib.Tag] = m
	}
}

func sha256HexForTest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestRunner_XrayRestartSelfHealing_And_AgentRestartZeroReload(t *testing.T) {
	cfgV1 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"},{"id":"relay-1","email":"relay-auto:to-us@internal"}]}}]}`
	cfgV2 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"},{"id":"u2","email":"bob@example.com"},{"id":"relay-1","email":"relay-auto:to-us@internal"}]}}]}`

	var masterMu sync.Mutex
	curConfigHash := "cfg-v1"
	curUsersHash := "usr-v1"
	curConfigJSON := cfgV1
	curFullHash := sha256HexForTest(cfgV1)
	curUsers := []RemoteUser{
		{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		masterMu.Lock()
		defer masterMu.Unlock()

		configUnchanged := req.ConfigHash != "" && req.ConfigHash == curConfigHash
		usersUnchanged := req.UsersHash != "" && req.UsersHash == curUsersHash
		diskStale := req.DiskConfigHash != "" && req.DiskConfigHash != curFullHash

		resp := SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			SyncIntervalSec: 60,
			ConfigHash:      curConfigHash,
			UsersHash:       curUsersHash,
			ConfigUnchanged: configUnchanged,
			UsersUnchanged:  usersUnchanged,
		}
		if !configUnchanged || diskStale {
			resp.ConfigJSON = curConfigJSON
		}
		if !usersUnchanged {
			resp.Users = curUsers
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	spoolDir := filepath.Join(dir, "spool")

	ctrl := newStatefulRuntimeCtrl()
	cmdRunner := &fakeCommandRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name == "systemctl" {
				raw, err := os.ReadFile(cfgPath)
				if err == nil {
					ctrl.seedFromDiskConfig(string(raw))
				}
			}
			return []byte("ok"), nil
		},
	}

	client, _ := NewClient(srv.URL, "tok", srv.Client())
	spool, _ := NewSpool(spoolDir)
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    cfgPath,
		ProbeTimeout:  200 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, cmdRunner, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(ctrl)

	runner, err := NewRunner(RunnerConfig{AgentVersion: "1.0.0"}, client, spool, cfgMgr, userSync, nil, NewMetricsCollector())
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	// 1. Initial sync -> Apply (reload #1).
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 1 SyncOnce: %v", err)
	}

	// 2. User added on Master -> ConfigUnchanged=true, Persist writes cfgV2 (0 reloads!), gRPC adds bob.
	masterMu.Lock()
	curUsersHash = "usr-v2"
	curConfigJSON = cfgV2
	curFullHash = sha256HexForTest(cfgV2)
	curUsers = []RemoteUser{
		{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
		{InboundTag: "vless-1", Protocol: "vless", Email: "bob@example.com", UUID: "u2"},
	}
	masterMu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 2 SyncOnce: %v", err)
	}

	// 3. Simulate external Xray restart that wipes bob (loaded stale runtime) + injects a zombie + drops uptime!
	ctrl.mu.Lock()
	ctrl.uptime = 2 // dropped from 100 -> 2
	delete(ctrl.usersByTag["vless-1"], "bob@example.com")
	ctrl.usersByTag["vless-1"]["zombie@example.com"] = RemoteUser{
		InboundTag: "vless-1", Protocol: "vless", Email: "zombie@example.com", UUID: "uz",
	}
	ctrl.mu.Unlock()

	// Also tamper disk config.json back to cfgV1 to test simultaneous disk + runtime healing!
	if err := os.WriteFile(cfgPath, []byte(cfgV1), 0o644); err != nil {
		t.Fatalf("tamper disk config: %v", err)
	}

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 3 self-heal SyncOnce: %v", err)
	}

	// Verify disk healed to cfgV2 AND runtime healed (bob restored, zombie removed, relay-auto preserved).
	diskAfterHeal, _ := os.ReadFile(cfgPath)
	if string(diskAfterHeal) != cfgV2 {
		t.Fatalf("expected disk healed to cfgV2, got %s", string(diskAfterHeal))
	}
	ctrl.mu.Lock()
	_, hasAlice := ctrl.usersByTag["vless-1"]["alice@example.com"]
	_, hasBob := ctrl.usersByTag["vless-1"]["bob@example.com"]
	_, hasZombie := ctrl.usersByTag["vless-1"]["zombie@example.com"]
	_, hasRelay := ctrl.usersByTag["vless-1"]["relay-auto:to-us@internal"]
	ctrl.mu.Unlock()
	if !hasAlice || !hasBob || hasZombie || !hasRelay {
		t.Fatalf("unexpected runtime users after self-heal: alice=%v bob=%v zombie=%v relay=%v", hasAlice, hasBob, hasZombie, hasRelay)
	}

	// 4. Simulate xray-agent process restart (brand-new UserSyncer and Runner on same spoolDir & cfgPath).
	userSync2, _ := NewUserSyncer(ctrl)
	runner2, err := NewRunner(RunnerConfig{AgentVersion: "1.0.0"}, client, spool, cfgMgr, userSync2, nil, NewMetricsCollector())
	if err != nil {
		t.Fatalf("NewRunner #2: %v", err)
	}
	if err := runner2.SyncOnce(context.Background()); err != nil {
		t.Fatalf("runner2 SyncOnce: %v", err)
	}

	reloadCount := 0
	for _, c := range cmdRunner.calls {
		if c.name == "systemctl" {
			reloadCount++
		}
	}
	if reloadCount != 1 {
		t.Fatalf("expected exactly 1 systemctl reload total across initial Apply, hot-update, self-heal, and agent restart; got %d", reloadCount)
	}
}

func TestRunner_PersistTestFailure_DoesNotAdvanceUsersHash(t *testing.T) {
	cfgV1 := `{"inbounds":[{"tag":"vless-1","protocol":"vless"}]}`
	cfgV2 := `{"inbounds":[{"tag":"vless-1","protocol":"vless","bad":true}]}`

	var mu sync.Mutex
	var reqs []SyncRequest
	step := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		reqs = append(reqs, req)
		if req.HostMetrics == nil && req.TrafficBatch == nil {
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(SyncResponse{OK: true, DesiredState: DesiredStateActive, ConfigHash: "cfg-v1", UsersHash: req.UsersHash, ConfigUnchanged: true, UsersUnchanged: true})
			return
		}
		step++
		s := step
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		if s == 1 {
			_ = json.NewEncoder(w).Encode(SyncResponse{
				OK: true, DesiredState: DesiredStateActive,
				ConfigHash: "cfg-v1", UsersHash: "usr-v1",
				ConfigJSON: cfgV1,
			})
			return
		}
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK: true, DesiredState: DesiredStateActive,
			ConfigHash: "cfg-v1", UsersHash: "usr-v2",
			ConfigUnchanged: true, UsersUnchanged: false,
			ConfigJSON: cfgV2,
			Users:      []RemoteUser{{InboundTag: "vless-1", Protocol: "vless", Email: "bob@example.com", UUID: "u2"}},
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	failTest := false
	cmdRunner := &fakeCommandRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if failTest && name == "xray" && len(args) >= 2 && args[1] == "-test" {
				return []byte("invalid json"), errors.New("exit status 23")
			}
			return []byte("ok"), nil
		},
	}

	client, _ := NewClient(srv.URL, "tok", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{ConfigPath: cfgPath}, cmdRunner, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(&fakeUserController{})
	runner, _ := NewRunner(RunnerConfig{}, client, spool, cfgMgr, userSync, nil, NewMetricsCollector())

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 1 SyncOnce: %v", err)
	}

	failTest = true
	if err := runner.SyncOnce(context.Background()); err == nil {
		t.Fatalf("expected step 2 SyncOnce to fail when xray -test fails during Persist")
	}

	// Verify disk config stayed cfgV1 and next SyncOnce still reports old usersHash ("usr-v1") + non-empty lastError.
	gotDisk, _ := os.ReadFile(cfgPath)
	if string(gotDisk) != cfgV1 {
		t.Fatalf("expected cfgV1 preserved on disk, got %s", string(gotDisk))
	}

	failTest = false
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 3 SyncOnce after test recovery: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	lastBeforeRecovery := reqs[len(reqs)-2]
	if lastBeforeRecovery.UsersHash != "usr-v1" {
		t.Fatalf("expected usersHash to remain usr-v1 after Persist failure, got %q", lastBeforeRecovery.UsersHash)
	}
	if lastBeforeRecovery.LastError == "" {
		t.Fatalf("expected non-empty LastError after Persist failure")
	}
}

func TestRunner_MissingHandler_TriggersReloadAndRecovers(t *testing.T) {
	cfgV1 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"}]}}]}`
	cfgV2 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"},{"id":"u2","email":"bob@example.com"}]}}]}`

	ctrl := newStatefulRuntimeCtrl()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")

	cmdRunner := &fakeCommandRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name == "systemctl" {
				ctrl.mu.Lock()
				ctrl.missingTags = make(map[string]bool)
				ctrl.mu.Unlock()
				if raw, err := os.ReadFile(cfgPath); err == nil {
					ctrl.seedFromDiskConfig(string(raw))
				}
			}
			return []byte("ok"), nil
		},
	}

	step := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.HostMetrics == nil && req.TrafficBatch == nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(SyncResponse{OK: true, DesiredState: DesiredStateActive, ConfigHash: "cfg-v1", UsersHash: req.UsersHash, ConfigUnchanged: true, UsersUnchanged: true})
			return
		}
		step++
		w.Header().Set("Content-Type", "application/json")
		if step == 1 {
			_ = json.NewEncoder(w).Encode(SyncResponse{
				OK: true, DesiredState: DesiredStateActive,
				ConfigHash: "cfg-v1", UsersHash: "usr-v1",
				ConfigJSON: cfgV1,
				Users:      []RemoteUser{{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK: true, DesiredState: DesiredStateActive,
			ConfigHash: "cfg-v1", UsersHash: "usr-v2",
			ConfigUnchanged: true, UsersUnchanged: false,
			ConfigJSON: cfgV2,
			Users: []RemoteUser{
				{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
				{InboundTag: "vless-1", Protocol: "vless", Email: "bob@example.com", UUID: "u2"},
			},
		})
	}))
	defer srv.Close()

	client, _ := NewClient(srv.URL, "tok", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{ConfigPath: cfgPath, ProbeTimeout: 200 * time.Millisecond, ProbeInterval: 10 * time.Millisecond}, cmdRunner, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(ctrl)
	runner, _ := NewRunner(RunnerConfig{}, client, spool, cfgMgr, userSync, nil, NewMetricsCollector())

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 1 SyncOnce: %v", err)
	}

	// Simulate Xray missing inbound handler vless-1 (e.g. Xray booted on partial/silence config).
	ctrl.mu.Lock()
	ctrl.missingTags["vless-1"] = true
	ctrl.mu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("expected SyncOnce to recover from missing handler via ReloadAndProbe, got: %v", err)
	}

	reloadCount := 0
	for _, c := range cmdRunner.calls {
		if c.name == "systemctl" {
			reloadCount++
		}
	}
	if reloadCount != 2 {
		t.Fatalf("expected 2 reloads (initial Apply + missing-handler ReloadAndProbe), got %d", reloadCount)
	}
	ctrl.mu.Lock()
	_, hasBob := ctrl.usersByTag["vless-1"]["bob@example.com"]
	ctrl.mu.Unlock()
	if !hasBob {
		t.Fatalf("expected bob@example.com present after missing-handler recovery")
	}
}

func TestRunner_ZeroUsers_RestartPreservesEmptyDesiredUsers(t *testing.T) {
	cfgEmpty := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[]}}]}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		unchanged := req.ConfigHash == "cfg-v1" && req.UsersHash == "usr-empty"
		w.Header().Set("Content-Type", "application/json")
		resp := SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			ConfigHash:      "cfg-v1",
			UsersHash:       "usr-empty",
			ConfigUnchanged: req.ConfigHash == "cfg-v1",
			UsersUnchanged:  req.UsersHash == "usr-empty",
		}
		if !unchanged {
			resp.ConfigJSON = cfgEmpty
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	spoolDir := filepath.Join(dir, "spool")
	ctrl := newStatefulRuntimeCtrl()
	cmdRunner := &fakeCommandRunner{}
	client, _ := NewClient(srv.URL, "tok", srv.Client())
	spool, _ := NewSpool(spoolDir)
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{ConfigPath: cfgPath}, cmdRunner, &fakeHealthProber{})

	userSync1, _ := NewUserSyncer(ctrl)
	runner1, _ := NewRunner(RunnerConfig{}, client, spool, cfgMgr, userSync1, nil, NewMetricsCollector())
	if err := runner1.SyncOnce(context.Background()); err != nil {
		t.Fatalf("runner1 SyncOnce: %v", err)
	}

	// Simulate Xray somehow having a stray zombie user on restart, while Agent also restarts.
	ctrl.mu.Lock()
	ctrl.usersByTag["vless-1"] = map[string]RemoteUser{
		"zombie@example.com": {InboundTag: "vless-1", Protocol: "vless", Email: "zombie@example.com", UUID: "uz"},
	}
	ctrl.mu.Unlock()

	userSync2, _ := NewUserSyncer(ctrl)
	runner2, _ := NewRunner(RunnerConfig{}, client, spool, cfgMgr, userSync2, nil, NewMetricsCollector())
	if err := runner2.SyncOnce(context.Background()); err != nil {
		t.Fatalf("runner2 SyncOnce: %v", err)
	}

	ctrl.mu.Lock()
	remaining := len(ctrl.usersByTag["vless-1"])
	ctrl.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected 0-user desired state to purge zombie after agent restart, got %d remaining", remaining)
	}
}

func TestRunner_SteadyStateZeroDiskWritesAndAckThrottling(t *testing.T) {
	cfgV1 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"}]}}]}`
	cfgV2 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"},{"id":"u2","email":"bob@example.com"}]}}]}`

	var mu sync.Mutex
	curConfigHash := "cfg-v1"
	curUsersHash := "usr-v1"
	curConfigJSON := cfgV1
	curFullHash := sha256HexForTest(cfgV1)
	curUsers := []RemoteUser{
		{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
	}
	policy := QuotaPolicy{
		TrafficLimitBytes: 10000,
		BreakThresholdPct: 95,
		CountMode:         TrafficCountModeBoth,
		Multiplier:        1.0,
		CycleUsedBytes:    100,
		CycleMonth:        202612,
	}
	var allReqs []SyncRequest
	var ackCount int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		allReqs = append(allReqs, req)
		isAck := req.HostMetrics == nil && req.TrafficBatch == nil
		if isAck {
			ackCount++
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(SyncResponse{
				OK:              true,
				DesiredState:    DesiredStateActive,
				SyncIntervalSec: 60,
				ConfigHash:      curConfigHash,
				UsersHash:       curUsersHash,
				ConfigUnchanged: true,
				UsersUnchanged:  true,
			})
			return
		}

		configUnchanged := req.ConfigHash != "" && req.ConfigHash == curConfigHash
		usersUnchanged := req.UsersHash != "" && req.UsersHash == curUsersHash
		diskStale := req.DiskConfigHash != "" && req.DiskConfigHash != curFullHash

		resp := SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			SyncIntervalSec: 60,
			ConfigHash:      curConfigHash,
			UsersHash:       curUsersHash,
			ConfigUnchanged: configUnchanged,
			UsersUnchanged:  usersUnchanged,
			QuotaPolicy:     &policy,
		}
		if !configUnchanged || diskStale {
			resp.ConfigJSON = curConfigJSON
		}
		if !usersUnchanged {
			resp.Users = curUsers
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	spoolDir := filepath.Join(dir, "spool")
	ctrl := newStatefulRuntimeCtrl()
	cmdRunner := &fakeCommandRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if name == "systemctl" {
				if raw, err := os.ReadFile(cfgPath); err == nil {
					ctrl.seedFromDiskConfig(string(raw))
				}
			}
			return []byte("ok"), nil
		},
	}

	client, _ := NewClient(srv.URL, "tok", srv.Client())
	spool, _ := NewSpool(spoolDir)
	quotaStore, err := NewQuotaStore(spoolDir)
	if err != nil {
		t.Fatalf("NewQuotaStore: %v", err)
	}
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    cfgPath,
		ProbeTimeout:  200 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, cmdRunner, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(ctrl)

	runner, err := NewRunner(RunnerConfig{AgentVersion: "1.0.0"}, client, spool, cfgMgr, userSync, nil, NewMetricsCollector())
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithQuotaStore(quotaStore)

	// Step 1: Initial sync writes quota_state.json & sync_state.json and sends initial ACK.
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("step 1 SyncOnce: %v", err)
	}
	mu.Lock()
	if ackCount != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 ACK after initial config apply, got %d", ackCount)
	}
	mu.Unlock()

	quotaPath := filepath.Join(spoolDir, quotaStateFileName)
	syncPath := filepath.Join(spoolDir, syncStateFileName)
	past := time.Now().Add(-15 * time.Minute).Truncate(time.Second)
	if err := os.Chtimes(quotaPath, past, past); err != nil {
		t.Fatalf("Chtimes quota: %v", err)
	}
	if err := os.Chtimes(syncPath, past, past); err != nil {
		t.Fatalf("Chtimes sync: %v", err)
	}

	// Step 2: Steady state (no config/user/policy change) -> zero disk rewrites, zero ACKs.
	for i := 0; i < 3; i++ {
		if err := runner.SyncOnce(context.Background()); err != nil {
			t.Fatalf("steady SyncOnce #%d: %v", i, err)
		}
	}
	qInfo, _ := os.Stat(quotaPath)
	sInfo, _ := os.Stat(syncPath)
	if !qInfo.ModTime().Equal(past) {
		t.Fatalf("expected steady-state SyncOnce NOT to rewrite quota_state.json, modTime=%v want=%v", qInfo.ModTime(), past)
	}
	if !sInfo.ModTime().Equal(past) {
		t.Fatalf("expected steady-state SyncOnce NOT to rewrite sync_state.json, modTime=%v want=%v", sInfo.ModTime(), past)
	}
	mu.Lock()
	if ackCount != 1 {
		mu.Unlock()
		t.Fatalf("expected 0 extra ACKs in steady state (still 1), got %d", ackCount)
	}
	mu.Unlock()

	// Step 3: Pure local runtime drift (alice dropped from runtime; hashes & disk unchanged) ->
	// runtime repaired via gRPC, zero disk rewrites, and NO redundant ACK sent!
	ctrl.mu.Lock()
	delete(ctrl.usersByTag["vless-1"], "alice@example.com")
	ctrl.mu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("drift-repair SyncOnce: %v", err)
	}
	ctrl.mu.Lock()
	_, aliceRestored := ctrl.usersByTag["vless-1"]["alice@example.com"]
	ctrl.mu.Unlock()
	if !aliceRestored {
		t.Fatalf("expected pure drift repair to restore alice@example.com")
	}
	qInfo, _ = os.Stat(quotaPath)
	sInfo, _ = os.Stat(syncPath)
	if !qInfo.ModTime().Equal(past) || !sInfo.ModTime().Equal(past) {
		t.Fatalf("expected pure drift repair NOT to rewrite quota/sync state files")
	}
	mu.Lock()
	if ackCount != 1 {
		mu.Unlock()
		t.Fatalf("expected pure local drift repair to skip redundant ACK (still 1), got %d", ackCount)
	}
	mu.Unlock()

	// Step 4: New UsersHash + ConfigJSON persist -> MUST update sync_state.json and MUST send confirmation ACK!
	mu.Lock()
	curUsersHash = "usr-v2"
	curConfigJSON = cfgV2
	curFullHash = sha256HexForTest(cfgV2)
	curUsers = []RemoteUser{
		{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
		{InboundTag: "vless-1", Protocol: "vless", Email: "bob@example.com", UUID: "u2"},
	}
	mu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("user-update SyncOnce: %v", err)
	}
	sInfoAfter, _ := os.Stat(syncPath)
	if sInfoAfter.ModTime().Equal(past) {
		t.Fatalf("expected sync_state.json updated when UsersHash/FullConfigHash changed")
	}
	mu.Lock()
	if ackCount != 2 {
		mu.Unlock()
		t.Fatalf("expected confirmation ACK on new UsersHash/persisted config (want 2), got %d", ackCount)
	}
	lastAck := allReqs[len(allReqs)-1]
	if lastAck.UsersHash != "usr-v2" || lastAck.DiskConfigHash != curFullHash {
		mu.Unlock()
		t.Fatalf("unexpected confirmation ACK payload: %+v", lastAck)
	}
	mu.Unlock()
}

type fakeOnlineIPCollector struct {
	mu           sync.Mutex
	lastEmails   []string
	result       []UserOnlineIPs
	err          error
}

func (f *fakeOnlineIPCollector) CollectOnlineIPs(ctx context.Context, emails []string) ([]UserOnlineIPs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastEmails = append([]string(nil), emails...)
	return f.result, f.err
}

func TestRunner_ReportsOnlineUsersAndSkipsRelayAutoBestEffort(t *testing.T) {
	var mu sync.Mutex
	var captured []SyncRequest

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		captured = append(captured, req)
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			SyncIntervalSec: 30,
			ConfigHash:      "cfg-1",
			UsersHash:       "usr-1",
			ConfigUnchanged: true,
			UsersUnchanged:  false,
			Users: []RemoteUser{
				{InboundTag: "vless-1", Protocol: "vless", Email: "alice@example.com", UUID: "u1"},
				{InboundTag: "vless-1", Protocol: "vless", Email: "relay-auto:out1@internal", UUID: "u2"},
			},
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	client, _ := NewClient(srv.URL, "test-token", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    filepath.Join(dir, "config.json"),
		ProbeTimeout:  100 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(&fakeUserController{})

	collector := &fakeOnlineIPCollector{
		result: []UserOnlineIPs{
			{Email: "alice@example.com", IPs: []string{"198.51.100.1", "203.0.113.5"}},
		},
	}

	runner, err := NewRunner(
		RunnerConfig{AgentVersion: "1.0.0", Interval: 30 * time.Second},
		client,
		spool,
		cfgMgr,
		userSync,
		nil,
		NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithOnlineIPCollector(collector)

	// Sync #1 populates desiredUsers (includes alice and relay-auto)
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #1: %v", err)
	}

	// Sync #2 queries online IPs for alice only (skipping relay-auto:*) and reports in heartbeat
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #2: %v", err)
	}

	collector.mu.Lock()
	queried := append([]string(nil), collector.lastEmails...)
	collector.mu.Unlock()
	if len(queried) != 1 || queried[0] != "alice@example.com" {
		t.Fatalf("expected only alice@example.com queried (relay-auto skipped), got %v", queried)
	}

	mu.Lock()
	var foundOnline []UserOnlineIPs
	for _, req := range captured {
		if len(req.OnlineUsers) > 0 {
			foundOnline = req.OnlineUsers
		}
	}
	mu.Unlock()
	if len(foundOnline) != 1 || foundOnline[0].Email != "alice@example.com" || len(foundOnline[0].IPs) != 2 {
		t.Fatalf("expected OnlineUsers reported in heartbeat, got %+v", foundOnline)
	}

	// Sync #3: collector error must NOT block heartbeat!
	collector.mu.Lock()
	collector.result = nil
	collector.err = errors.New("xray grpc temporarily unreachable")
	collector.mu.Unlock()
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce #3 must succeed best-effort even when online IP collection fails: %v", err)
	}
}

type fakeSelfUpdater struct {
	outcome *UpgradeOutcome
	err     error
}

func (f *fakeSelfUpdater) Upgrade(ctx context.Context, params UpgradeParams) (*UpgradeOutcome, error) {
	return f.outcome, f.err
}

type fakeRTTProber struct {
	results []OutboundProbeResult
}

func (f *fakeRTTProber) ProbeTargets(ctx context.Context, targets []OutboundProbeTarget) []OutboundProbeResult {
	return f.results
}

func TestRunner_AgentUpgrade_ReportBeforeRestartAndProbeRTT(t *testing.T) {
	var (
		mu             sync.Mutex
		events         []string
		reportedResult []CommandResult
		nextCommands   []Command
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/agent/commands/") && strings.HasSuffix(r.URL.Path, "/result") {
			var res CommandResult
			if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			events = append(events, "reported:"+res.Type)
			reportedResult = append(reportedResult, res)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
			return
		}

		var req SyncRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		cmds := nextCommands
		nextCommands = nil
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			SyncIntervalSec: 30,
			ConfigHash:      "cfg-1",
			UsersHash:       "usr-1",
			ConfigUnchanged: true,
			UsersUnchanged:  true,
			Commands:        cmds,
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	client, _ := NewClient(srv.URL, "test-token", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    filepath.Join(dir, "config.json"),
		ProbeTimeout:  100 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(&fakeUserController{})

	runner, err := NewRunner(
		RunnerConfig{AgentVersion: "v2.10.0", Interval: 30 * time.Second},
		client,
		spool,
		cfgMgr,
		userSync,
		nil,
		NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	runner.WithSelfUpdater(&fakeSelfUpdater{
		outcome: &UpgradeOutcome{
			PreviousVersion:  "v2.10.0",
			NewVersion:       "v2.11.0",
			AppliedSHA256:    strings.Repeat("b", 64),
			RestartScheduled: true,
		},
	}).WithRTTProber(&fakeRTTProber{
		results: []OutboundProbeResult{
			{Tag: "relay-jp", Protocol: "vless", Address: "203.0.113.10", Port: 443, Security: "reality", OK: true, TCPRttMs: 25, TLSRttMs: 52},
		},
	}).WithRestartHook(func() {
		mu.Lock()
		events = append(events, "restart_triggered")
		mu.Unlock()
	})

	mu.Lock()
	nextCommands = []Command{
		{ID: "cmd-ota-1", Type: CommandTypeAgentUpgrade},
		{
			ID:   "cmd-rtt-1",
			Type: CommandTypeProbeRTT,
			ProbeTargets: []OutboundProbeTarget{
				{Tag: "relay-jp", Protocol: "vless", Address: "203.0.113.10", Port: 443, Security: "reality"},
			},
		},
	}
	mu.Unlock()

	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	runner.WaitCommands()

	mu.Lock()
	defer mu.Unlock()
	if len(reportedResult) != 2 {
		t.Fatalf("expected 2 command results reported, got %d: %+v", len(reportedResult), reportedResult)
	}

	// Verify report-before-restart ordering for agent_upgrade!
	otaIdx, restartIdx := -1, -1
	for i, ev := range events {
		if ev == "reported:"+CommandTypeAgentUpgrade {
			otaIdx = i
		}
		if ev == "restart_triggered" {
			restartIdx = i
		}
	}
	if otaIdx < 0 || restartIdx < 0 || restartIdx <= otaIdx {
		t.Fatalf("expected reported:agent_upgrade BEFORE restart_triggered, got events=%v", events)
	}

	var gotOTA, gotRTT *CommandResult
	for i := range reportedResult {
		switch reportedResult[i].Type {
		case CommandTypeAgentUpgrade:
			gotOTA = &reportedResult[i]
		case CommandTypeProbeRTT:
			gotRTT = &reportedResult[i]
		}
	}
	if gotOTA == nil || gotOTA.Status != CommandStatusSucceeded || gotOTA.NewVersion != "v2.11.0" || !gotOTA.RestartScheduled {
		t.Fatalf("unexpected OTA result: %+v", gotOTA)
	}
	if gotRTT == nil || gotRTT.Status != CommandStatusSucceeded || len(gotRTT.ProbeResults) != 1 || gotRTT.ProbeResults[0].TCPRttMs != 25 {
		t.Fatalf("unexpected RTT result: %+v", gotRTT)
	}
}

type panickingTrafficCollector struct {
	mu    sync.Mutex
	calls int
}

func (p *panickingTrafficCollector) CollectTrafficStats(_ context.Context) (*TrafficBatch, error) {
	p.mu.Lock()
	p.calls++
	n := p.calls
	p.mu.Unlock()
	if n == 1 {
		panic("simulated sync tick panic")
	}
	return nil, nil
}

func TestRunner_RunSurvivesSyncTickPanic(t *testing.T) {
	var (
		mu        sync.Mutex
		syncCount int
		gotSyncCh = make(chan struct{}, 1)
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		syncCount++
		count := syncCount
		mu.Unlock()
		if count >= 2 {
			select {
			case gotSyncCh <- struct{}{}:
			default:
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			ConfigUnchanged: true,
			UsersUnchanged:  true,
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	client, _ := NewClient(srv.URL, "test-token", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    filepath.Join(dir, "config.json"),
		ProbeTimeout:  100 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(&fakeUserController{})
	traffic := &panickingTrafficCollector{}

	runner, err := NewRunner(
		RunnerConfig{AgentVersion: "v2.11.1", Interval: 20 * time.Millisecond},
		client,
		spool,
		cfgMgr,
		userSync,
		traffic,
		NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	doneCh := make(chan error, 1)
	go func() {
		doneCh <- runner.Run(ctx)
	}()

	select {
	case <-gotSyncCh:
		cancel()
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("timed out waiting for runner to survive initial tick panic and complete subsequent sync ticks")
	}

	if err := <-doneCh; err != nil {
		t.Fatalf("expected Run to exit cleanly on context cancel, got %v", err)
	}

	traffic.mu.Lock()
	calls := traffic.calls
	traffic.mu.Unlock()
	if calls < 3 {
		t.Fatalf("expected at least 3 traffic collection attempts (1 panic + 2 healthy ticks), got %d", calls)
	}
}

type panickingLogCollector struct {
	mu    sync.Mutex
	calls int
}

func (p *panickingLogCollector) Collect(_ context.Context, _ string, _ int) ([]string, error) {
	p.mu.Lock()
	p.calls++
	n := p.calls
	p.mu.Unlock()
	if n == 1 {
		panic("boom in log_tail")
	}
	return []string{"recovered-log-line"}, nil
}

func TestRunner_AsyncCommandPanicReportsFailureAndUnblocksGuard(t *testing.T) {
	var (
		mu           sync.Mutex
		nextCommands []Command
		reported     []CommandResult
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/agent/commands/") && strings.HasSuffix(r.URL.Path, "/result") {
			var res CommandResult
			if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			mu.Lock()
			reported = append(reported, res)
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		mu.Lock()
		cmds := nextCommands
		nextCommands = nil
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SyncResponse{
			OK:              true,
			DesiredState:    DesiredStateActive,
			ConfigUnchanged: true,
			UsersUnchanged:  true,
			Commands:        cmds,
		})
	}))
	defer srv.Close()

	dir := t.TempDir()
	client, _ := NewClient(srv.URL, "test-token", srv.Client())
	spool, _ := NewSpool(filepath.Join(dir, "spool"))
	cfgMgr, _ := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    filepath.Join(dir, "config.json"),
		ProbeTimeout:  100 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	userSync, _ := NewUserSyncer(&fakeUserController{})

	runner, err := NewRunner(
		RunnerConfig{AgentVersion: "v2.11.1", Interval: 30 * time.Second},
		client,
		spool,
		cfgMgr,
		userSync,
		nil,
		NewMetricsCollector(),
	)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.WithLogCollector(&panickingLogCollector{})

	// First command panics -> must recover and report failed result back to Master.
	mu.Lock()
	nextCommands = []Command{
		{ID: "cmd-panic-1", Type: CommandTypeLogTail, Service: "xray", Lines: 20},
	}
	mu.Unlock()
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce 1: %v", err)
	}
	runner.WaitCommands()

	// Second command of same type/service must NOT be blocked by stale inFlightByType guard.
	mu.Lock()
	nextCommands = []Command{
		{ID: "cmd-recover-2", Type: CommandTypeLogTail, Service: "xray", Lines: 20},
	}
	mu.Unlock()
	if err := runner.SyncOnce(context.Background()); err != nil {
		t.Fatalf("SyncOnce 2: %v", err)
	}
	runner.WaitCommands()

	mu.Lock()
	defer mu.Unlock()
	if len(reported) != 2 {
		t.Fatalf("expected 2 reported command results, got %d: %+v", len(reported), reported)
	}
	if reported[0].ID != "cmd-panic-1" || reported[0].Status != CommandStatusFailed || !strings.Contains(reported[0].Error, "boom in log_tail") {
		t.Fatalf("expected first command to report panic failure, got %+v", reported[0])
	}
	if reported[1].ID != "cmd-recover-2" || reported[1].Status != CommandStatusSucceeded || len(reported[1].Lines) != 1 || reported[1].Lines[0] != "recovered-log-line" {
		t.Fatalf("expected second command to succeed after panic cleanup, got %+v", reported[1])
	}
}
