package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type recordedCall struct {
	name string
	args []string
}

type fakeCommandRunner struct {
	mu    sync.Mutex
	calls []recordedCall
	fn    func(ctx context.Context, name string, args ...string) ([]byte, error)
}

func (f *fakeCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	f.calls = append(f.calls, recordedCall{name: name, args: append([]string(nil), args...)})
	f.mu.Unlock()
	if f.fn != nil {
		return f.fn(ctx, name, args...)
	}
	return []byte("ok"), nil
}

type fakeHealthProber struct {
	mu    sync.Mutex
	calls int
	fn    func(ctx context.Context, attempt int) error
}

func (p *fakeHealthProber) Probe(ctx context.Context) error {
	p.mu.Lock()
	p.calls++
	attempt := p.calls
	p.mu.Unlock()
	if p.fn != nil {
		return p.fn(ctx, attempt)
	}
	return nil
}

func TestConfigManager_ApplySuccess(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"old":true}`), 0o600); err != nil {
		t.Fatalf("seed old config: %v", err)
	}

	runner := &fakeCommandRunner{}
	prober := &fakeHealthProber{
		fn: func(ctx context.Context, attempt int) error {
			if attempt < 2 {
				return errors.New("starting up")
			}
			return nil
		},
	}

	mgr, err := NewConfigManager(ConfigManagerConfig{
		XrayBin:       "xray",
		ConfigPath:    cfgPath,
		ServiceName:   "xray",
		ProbeTimeout:  500 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, runner, prober)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}

	if err := mgr.Apply(context.Background(), `{"new":true}`); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}

	got, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if string(got) != `{"new":true}` {
		t.Fatalf("unexpected config content: %s", string(got))
	}

	bak, err := os.ReadFile(cfgPath + ".bak")
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if string(bak) != `{"old":true}` {
		t.Fatalf("unexpected backup content: %s", string(bak))
	}
}

func TestConfigManager_XrayTestFailureDoesNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"old":true}`), 0o600); err != nil {
		t.Fatalf("seed old config: %v", err)
	}

	var testedPath string
	runner := &fakeCommandRunner{
		fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			if len(args) >= 4 && args[0] == "run" && args[1] == "-test" && args[2] == "-c" {
				testedPath = args[3]
			}
			return []byte("invalid inbound config"), errors.New("exit status 23")
		},
	}
	prober := &fakeHealthProber{}

	mgr, err := NewConfigManager(ConfigManagerConfig{
		ConfigPath: cfgPath,
	}, runner, prober)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}

	err = mgr.Apply(context.Background(), `{"broken":true}`)
	if err == nil {
		t.Fatalf("expected Apply to fail on xray run -test")
	}
	if filepath.Ext(testedPath) != ".json" {
		t.Fatalf("expected temp config path passed to xray -test to end with .json, got %q", testedPath)
	}

	got, _ := os.ReadFile(cfgPath)
	if string(got) != `{"old":true}` {
		t.Fatalf("expected original config preserved, got %s", string(got))
	}
	if _, statErr := os.Stat(testedPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected temp config cleaned up, stat err: %v", statErr)
	}
	if prober.calls != 0 {
		t.Fatalf("expected prober not called on test failure")
	}
}

func TestConfigManager_ProbeFailureRollsBackToBak(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	if err := os.WriteFile(cfgPath, []byte(`{"good":true}`), 0o600); err != nil {
		t.Fatalf("seed good config: %v", err)
	}

	runner := &fakeCommandRunner{}
	prober := &fakeHealthProber{
		fn: func(ctx context.Context, attempt int) error {
			return errors.New("connection refused")
		},
	}

	mgr, err := NewConfigManager(ConfigManagerConfig{
		ConfigPath:    cfgPath,
		ProbeTimeout:  80 * time.Millisecond,
		ProbeInterval: 10 * time.Millisecond,
	}, runner, prober)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}

	err = mgr.Apply(context.Background(), `{"bad_runtime":true}`)
	if err == nil || !strings.Contains(err.Error(), "probe failed") {
		t.Fatalf("expected probe failure error, got: %v", err)
	}

	got, _ := os.ReadFile(cfgPath)
	if string(got) != `{"good":true}` {
		t.Fatalf("expected rollback to good config, got %s", string(got))
	}

	// Verify reload was called twice: once for apply, once for rollback.
	reloadCount := 0
	for _, c := range runner.calls {
		if c.name == "systemctl" {
			reloadCount++
		}
	}
	if reloadCount != 2 {
		t.Fatalf("expected 2 systemctl reload calls (apply + rollback), got %d", reloadCount)
	}
}

func TestConfigManager_ApplyCircuitBreaker(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")

	runner := &fakeCommandRunner{}
	prober := &fakeHealthProber{}
	mgr, err := NewConfigManager(ConfigManagerConfig{
		ConfigPath: cfgPath,
		GRPCAddr:   "127.0.0.1:8080",
	}, runner, prober)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}

	if err := mgr.ApplyCircuitBreaker(context.Background()); err != nil {
		t.Fatalf("ApplyCircuitBreaker failed: %v", err)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read silence config: %v", err)
	}
	var parsed struct {
		Inbounds []struct {
			Tag      string         `json:"tag"`
			Settings map[string]any `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal silence config: %v", err)
	}
	if len(parsed.Inbounds) != 1 || parsed.Inbounds[0].Tag != "api" {
		t.Fatalf("expected only api inbound in circuit-breaker config, got %+v", parsed.Inbounds)
	}
	if parsed.Inbounds[0].Settings["rewriteAddress"] != "127.0.0.1" {
		t.Fatalf("expected rewriteAddress=127.0.0.1, got %+v", parsed.Inbounds[0].Settings)
	}
	if _, hasAddr := parsed.Inbounds[0].Settings["address"]; hasAddr {
		t.Fatalf("did not expect legacy address key in circuit-breaker api inbound: %+v", parsed.Inbounds[0].Settings)
	}
}

func TestConfigManager_ReloadAndProbe(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")

	t.Run("success", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		prober := &fakeHealthProber{}
		mgr, err := NewConfigManager(ConfigManagerConfig{
			ConfigPath:    cfgPath,
			ProbeTimeout:  200 * time.Millisecond,
			ProbeInterval: 10 * time.Millisecond,
		}, runner, prober)
		if err != nil {
			t.Fatalf("NewConfigManager: %v", err)
		}

		if err := mgr.ReloadAndProbe(context.Background()); err != nil {
			t.Fatalf("ReloadAndProbe failed: %v", err)
		}
		if len(runner.calls) != 1 || runner.calls[0].name != "systemctl" {
			t.Fatalf("expected 1 systemctl reload call, got %+v", runner.calls)
		}
		if prober.calls != 1 {
			t.Fatalf("expected 1 probe call, got %d", prober.calls)
		}
	})

	t.Run("reload failure skips probe", func(t *testing.T) {
		runner := &fakeCommandRunner{
			fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
				return []byte("systemd error"), errors.New("exit status 1")
			},
		}
		prober := &fakeHealthProber{}
		mgr, err := NewConfigManager(ConfigManagerConfig{
			ConfigPath:    cfgPath,
			ProbeTimeout:  100 * time.Millisecond,
			ProbeInterval: 10 * time.Millisecond,
		}, runner, prober)
		if err != nil {
			t.Fatalf("NewConfigManager: %v", err)
		}

		err = mgr.ReloadAndProbe(context.Background())
		if err == nil || !strings.Contains(err.Error(), "reload xray failed") {
			t.Fatalf("expected reload failure, got: %v", err)
		}
		if prober.calls != 0 {
			t.Fatalf("expected 0 probe calls on reload failure, got %d", prober.calls)
		}
	})

	t.Run("probe failure returns error", func(t *testing.T) {
		runner := &fakeCommandRunner{}
		prober := &fakeHealthProber{
			fn: func(ctx context.Context, attempt int) error {
				return errors.New("grpc unavailable")
			},
		}
		mgr, err := NewConfigManager(ConfigManagerConfig{
			ConfigPath:    cfgPath,
			ProbeTimeout:  60 * time.Millisecond,
			ProbeInterval: 10 * time.Millisecond,
		}, runner, prober)
		if err != nil {
			t.Fatalf("NewConfigManager: %v", err)
		}

		err = mgr.ReloadAndProbe(context.Background())
		if err == nil || !strings.Contains(err.Error(), "probe failed") {
			t.Fatalf("expected probe failure, got: %v", err)
		}
	})
}

func TestConfigManager_Persist_HashAndInspect(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")

	runner := &fakeCommandRunner{}
	prober := &fakeHealthProber{}
	mgr, err := NewConfigManager(ConfigManagerConfig{
		XrayBin:    "xray",
		ConfigPath: cfgPath,
	}, runner, prober)
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}

	// Missing config.json -> HashCurrentConfig returns "missing".
	h, err := mgr.HashCurrentConfig()
	if err != nil || h != "missing" {
		t.Fatalf("expected hash='missing' err=nil, got hash=%q err=%v", h, err)
	}

	// Persist valid config -> runs xray -test, writes config.json, 0 systemctl reloads, 0 probes.
	cfgV1 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"alice@example.com"},{"id":"r1","email":"relay-auto:to-us@internal"}]}},{"tag":"trojan-1","protocol":"trojan","settings":{"clients":[{"password":"p1","email":"trojan-1@trojan.local"}]}}]}`
	if err := mgr.Persist(context.Background(), cfgV1); err != nil {
		t.Fatalf("Persist v1 failed: %v", err)
	}

	for _, c := range runner.calls {
		if c.name == "systemctl" {
			t.Fatalf("Persist must NOT invoke systemctl reload, got call: %+v", c)
		}
	}
	if prober.calls != 0 {
		t.Fatalf("Persist must NOT call prober, got %d", prober.calls)
	}
	got, _ := os.ReadFile(cfgPath)
	if string(got) != cfgV1 {
		t.Fatalf("unexpected persisted config: %s", string(got))
	}

	h1, err := mgr.HashCurrentConfig()
	if err != nil || h1 == "" || h1 == "missing" {
		t.Fatalf("unexpected hash after Persist: %q err=%v", h1, err)
	}

	inbounds, err := mgr.InspectConfigInbounds()
	if err != nil {
		t.Fatalf("InspectConfigInbounds failed: %v", err)
	}
	if len(inbounds) != 3 {
		t.Fatalf("expected 3 inbounds, got %+v", inbounds)
	}
	if len(inbounds[1].StaticEmails) != 1 || inbounds[1].StaticEmails[0] != "relay-auto:to-us@internal" {
		t.Fatalf("expected relay static email in vless-1, got %+v", inbounds[1])
	}
	if len(inbounds[2].StaticEmails) != 1 || inbounds[2].StaticEmails[0] != "trojan-1@trojan.local" {
		t.Fatalf("expected trojan static email in trojan-1, got %+v", inbounds[2])
	}

	// If xray -test fails during Persist, original config.json must stay untouched.
	runner.fn = func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("bad config"), errors.New("exit status 23")
	}
	if err := mgr.Persist(context.Background(), `{"broken":true}`); err == nil {
		t.Fatalf("expected Persist to fail when xray -test fails")
	}
	gotAfterFail, _ := os.ReadFile(cfgPath)
	if string(gotAfterFail) != cfgV1 {
		t.Fatalf("expected config.json preserved on Persist failure, got %s", string(gotAfterFail))
	}
}

func TestConfigManager_FilePermissions(t *testing.T) {
	t.Run("Apply and Persist tighten tmp, bak, and config.json", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, "config.json")
		bakPath := cfgPath + ".bak"
		if err := os.WriteFile(cfgPath, []byte(`{"old":true}`), 0o644); err != nil {
			t.Fatalf("seed config: %v", err)
		}
		if err := os.WriteFile(bakPath, []byte(`{"older":true}`), 0o644); err != nil {
			t.Fatalf("seed bak: %v", err)
		}

		var tmpChecked bool
		var tmpMode os.FileMode
		runner := &fakeCommandRunner{
			fn: func(ctx context.Context, name string, args ...string) ([]byte, error) {
				if len(args) >= 4 && args[0] == "run" && args[1] == "-test" && args[2] == "-c" {
					info, err := os.Stat(args[3])
					if err != nil {
						return nil, err
					}
					tmpChecked = true
					tmpMode = info.Mode().Perm()
				}
				return []byte("ok"), nil
			},
		}

		mgr, err := NewConfigManager(ConfigManagerConfig{
			XrayBin:    "xray",
			ConfigPath: cfgPath,
		}, runner, &fakeHealthProber{})
		if err != nil {
			t.Fatalf("NewConfigManager: %v", err)
		}

		if err := mgr.Apply(context.Background(), `{"new":true}`); err != nil {
			t.Fatalf("Apply failed: %v", err)
		}
		if !tmpChecked {
			t.Fatal("expected xray run -test to inspect temp file")
		}
		if runtime.GOOS != "windows" {
			if tmpMode != 0o600 {
				t.Fatalf("expected pre-validation tmpPath mode 0600, got %#o", tmpMode)
			}
			bakInfo, err := os.Stat(bakPath)
			if err != nil {
				t.Fatalf("stat bak: %v", err)
			}
			if bakInfo.Mode().Perm() != 0o600 {
				t.Fatalf("expected .bak mode 0600, got %#o", bakInfo.Mode().Perm())
			}
			cfgInfo, err := os.Stat(cfgPath)
			if err != nil {
				t.Fatalf("stat config: %v", err)
			}
			if cfgInfo.Mode().Perm()&0o007 != 0 {
				t.Fatalf("expected config.json to have no world permissions, got %#o", cfgInfo.Mode().Perm())
			}
		}

		// Persist path also writes 0600 tmpPath and least-privilege config.json.
		tmpChecked = false
		if err := mgr.Persist(context.Background(), `{"persisted":true}`); err != nil {
			t.Fatalf("Persist failed: %v", err)
		}
		if !tmpChecked {
			t.Fatal("expected xray run -test during Persist")
		}
		if runtime.GOOS != "windows" {
			if tmpMode != 0o600 {
				t.Fatalf("expected Persist tmpPath mode 0600, got %#o", tmpMode)
			}
			cfgInfo, err := os.Stat(cfgPath)
			if err != nil {
				t.Fatalf("stat config after Persist: %v", err)
			}
			if cfgInfo.Mode().Perm()&0o007 != 0 {
				t.Fatalf("expected config.json after Persist to have no world permissions, got %#o", cfgInfo.Mode().Perm())
			}
		}
	})

	t.Run("rollbackLocked restores config.json with least-privilege permissions", func(t *testing.T) {
		dir := t.TempDir()
		cfgPath := filepath.Join(dir, "config.json")
		if err := os.WriteFile(cfgPath, []byte(`{"good":true}`), 0o600); err != nil {
			t.Fatalf("seed config: %v", err)
		}

		prober := &fakeHealthProber{
			fn: func(context.Context, int) error {
				return errors.New("probe failed")
			},
		}
		mgr, err := NewConfigManager(ConfigManagerConfig{
			ConfigPath:    cfgPath,
			ProbeTimeout:  50 * time.Millisecond,
			ProbeInterval: 10 * time.Millisecond,
		}, &fakeCommandRunner{}, prober)
		if err != nil {
			t.Fatalf("NewConfigManager: %v", err)
		}

		if err := mgr.Apply(context.Background(), `{"bad":true}`); err == nil {
			t.Fatal("expected Apply to fail probe and rollback")
		}
		if runtime.GOOS != "windows" {
			cfgInfo, err := os.Stat(cfgPath)
			if err != nil {
				t.Fatalf("stat rolled-back config: %v", err)
			}
			if cfgInfo.Mode().Perm()&0o007 != 0 {
				t.Fatalf("expected rolled-back config.json to have no world permissions, got %#o", cfgInfo.Mode().Perm())
			}
		}
	})
}

func TestConfigManager_StatCacheHitAndInvalidation(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfgV1 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless","settings":{"clients":[{"id":"u1","email":"relay-auto:to-us@internal"}]}}]}`
	cfgV2 := `{"inbounds":[{"tag":"api","protocol":"dokodemo-door"},{"tag":"vless-1","protocol":"vless"},{"tag":"trojan-1","protocol":"trojan"}]}`

	if err := os.WriteFile(cfgPath, []byte(cfgV1), 0o600); err != nil {
		t.Fatalf("write cfgV1: %v", err)
	}

	mgr, err := NewConfigManager(ConfigManagerConfig{
		XrayBin:    "xray",
		ConfigPath: cfgPath,
	}, &fakeCommandRunner{}, &fakeHealthProber{})
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}

	readCount := 0
	mgr.readFn = func(p string) ([]byte, error) {
		readCount++
		return os.ReadFile(p)
	}

	h1, err := mgr.HashCurrentConfig()
	if err != nil || h1 == "" || h1 == "missing" {
		t.Fatalf("first HashCurrentConfig failed: h=%q err=%v", h1, err)
	}
	inb1, err := mgr.InspectConfigInbounds()
	if err != nil || len(inb1) != 2 {
		t.Fatalf("first InspectConfigInbounds failed: inb=%+v err=%v", inb1, err)
	}
	readsAfterWarmup := readCount

	// Repeated steady-state calls must hit (ModTime, Size) cache with 0 extra reads.
	for i := 0; i < 5; i++ {
		h, err := mgr.HashCurrentConfig()
		if err != nil || h != h1 {
			t.Fatalf("cached HashCurrentConfig mismatch: got=%q want=%q err=%v", h, h1, err)
		}
		inb, err := mgr.InspectConfigInbounds()
		if err != nil || len(inb) != 2 || len(inb[1].StaticEmails) != 1 {
			t.Fatalf("cached InspectConfigInbounds mismatch: %+v err=%v", inb, err)
		}
		// Mutating returned slice must not corrupt cache.
		inb[1].StaticEmails[0] = "tampered"
	}
	if readCount != readsAfterWarmup {
		t.Fatalf("expected 0 extra os.ReadFile calls on cache hit, got %d -> %d", readsAfterWarmup, readCount)
	}

	// External modification (different size + mtime) must invalidate cache.
	if err := os.WriteFile(cfgPath, []byte(cfgV2), 0o600); err != nil {
		t.Fatalf("write cfgV2: %v", err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(cfgPath, future, future)

	h2, err := mgr.HashCurrentConfig()
	if err != nil || h2 == h1 {
		t.Fatalf("expected invalidated hash after file modification: h1=%q h2=%q err=%v", h1, h2, err)
	}
	inb2, err := mgr.InspectConfigInbounds()
	if err != nil || len(inb2) != 3 {
		t.Fatalf("expected 3 inbounds after file modification, got %+v err=%v", inb2, err)
	}
	if readCount <= readsAfterWarmup {
		t.Fatalf("expected cache invalidation to re-read file")
	}

	// Missing file clears cache and returns "missing".
	if err := os.Remove(cfgPath); err != nil {
		t.Fatalf("remove cfgPath: %v", err)
	}
	hMissing, err := mgr.HashCurrentConfig()
	if err != nil || hMissing != "missing" {
		t.Fatalf("expected missing hash after remove, got %q err=%v", hMissing, err)
	}
}

func TestConfigManager_InspectConfigInbounds_ClientsPrecedenceAndUsersFallback(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	mgr, err := NewConfigManager(ConfigManagerConfig{ConfigPath: cfgPath}, &fakeCommandRunner{}, &fakeHealthProber{})
	if err != nil {
		t.Fatalf("NewConfigManager: %v", err)
	}

	raw := `{"inbounds":[
		{"tag":"clients-wins","protocol":"vless","settings":{"clients":[],"users":[{"email":"relay-auto:stale@internal"}]}},
		{"tag":"users-fallback","protocol":"vless","settings":{"users":[{"email":"relay-auto:a@internal"},{"email":"relay-auto:a@internal"},{"email":"normal@example.com"}]}},
		{"tag":"clients-nonempty","protocol":"trojan","settings":{"clients":[{"email":"relay-auto:c@internal"}],"users":[{"email":"relay-auto:ignored@internal"}]}}
	]}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	metas, err := mgr.InspectConfigInbounds()
	if err != nil {
		t.Fatalf("InspectConfigInbounds failed: %v", err)
	}
	if len(metas) != 3 {
		t.Fatalf("expected 3 inbounds, got %+v", metas)
	}
	if len(metas[0].StaticEmails) != 0 {
		t.Fatalf("empty non-nil clients must shield stale users, got %+v", metas[0].StaticEmails)
	}
	if len(metas[1].StaticEmails) != 1 || metas[1].StaticEmails[0] != "relay-auto:a@internal" {
		t.Fatalf("expected deduplicated users fallback, got %+v", metas[1].StaticEmails)
	}
	if len(metas[2].StaticEmails) != 1 || metas[2].StaticEmails[0] != "relay-auto:c@internal" {
		t.Fatalf("expected clients precedence over users, got %+v", metas[2].StaticEmails)
	}
}
