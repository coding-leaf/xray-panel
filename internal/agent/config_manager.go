package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"panel/internal/pkg/fileperm"
)

// CommandRunner abstracts OS command execution for testability across Windows and Linux.
type CommandRunner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// HealthProber checks whether the local Xray gRPC endpoint is responsive after a reload.
type HealthProber interface {
	Probe(ctx context.Context) error
}

// OSCommandRunner executes real OS commands via os/exec.
type OSCommandRunner struct{}

// Run executes name with args and returns combined stdout/stderr output.
func (OSCommandRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	return cmd.CombinedOutput()
}

// ConfigManagerConfig configures ConfigManager behavior.
type ConfigManagerConfig struct {
	XrayBin       string
	ConfigPath    string
	ServiceName   string
	GRPCAddr      string
	ProbeTimeout  time.Duration
	ProbeInterval time.Duration
	ReloadCmd     []string
}

type configFileCache struct {
	valid    bool
	modTime  time.Time
	size     int64
	hash     string
	hasMeta  bool
	inbounds []ConfigInboundMeta
}

// ConfigManager safely validates, swaps, reloads, probes, and rolls back Xray config files.
type ConfigManager struct {
	mu     sync.Mutex
	cfg    ConfigManagerConfig
	runner CommandRunner
	prober HealthProber
	statFn func(string) (os.FileInfo, error)
	readFn func(string) ([]byte, error)
	cache  configFileCache
}

// NewConfigManager constructs a ConfigManager with sensible defaults.
func NewConfigManager(cfg ConfigManagerConfig, runner CommandRunner, prober HealthProber) (*ConfigManager, error) {
	if strings.TrimSpace(cfg.ConfigPath) == "" {
		return nil, errors.New("xray config path is required")
	}
	if strings.TrimSpace(cfg.XrayBin) == "" {
		cfg.XrayBin = "xray"
	}
	if strings.TrimSpace(cfg.ServiceName) == "" {
		cfg.ServiceName = "xray"
	}
	if strings.TrimSpace(cfg.GRPCAddr) == "" {
		cfg.GRPCAddr = "127.0.0.1:8080"
	}
	if cfg.ProbeTimeout <= 0 {
		cfg.ProbeTimeout = 3 * time.Second
	}
	if cfg.ProbeInterval <= 0 {
		cfg.ProbeInterval = 200 * time.Millisecond
	}
	if runner == nil {
		runner = OSCommandRunner{}
	}
	return &ConfigManager{
		cfg:    cfg,
		runner: runner,
		prober: prober,
		statFn: os.Stat,
		readFn: os.ReadFile,
	}, nil
}

// Apply writes configJSON to a temp file, validates with `xray run -test`, backs up the existing config,
// atomically replaces it, reloads Xray, and probes gRPC within ProbeTimeout—rolling back on any failure.
func (m *ConfigManager) Apply(ctx context.Context, configJSON string) error {
	if strings.TrimSpace(configJSON) == "" {
		return errors.New("config json is empty")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	bakPath, hasBackup, err := m.validateAndWriteLocked(ctx, configJSON)
	if err != nil {
		return err
	}

	if err := m.reloadService(ctx); err != nil {
		if hasBackup {
			rbErr := m.rollbackLocked(ctx, bakPath)
			return fmt.Errorf("reload xray failed (%w); rollback: %v", err, rbErr)
		}
		return fmt.Errorf("reload xray failed: %w", err)
	}

	if err := m.waitForProbe(ctx); err != nil {
		if hasBackup {
			rbErr := m.rollbackLocked(ctx, bakPath)
			return fmt.Errorf("xray grpc probe failed (%w); rollback: %v", err, rbErr)
		}
		return fmt.Errorf("xray grpc probe failed: %w", err)
	}

	return nil
}

// Persist validates configJSON with `xray run -test`, backs up the existing config,
// and atomically replaces ConfigPath on disk without reloading or restarting Xray.
func (m *ConfigManager) Persist(ctx context.Context, configJSON string) error {
	if strings.TrimSpace(configJSON) == "" {
		return errors.New("config json is empty")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	_, _, err := m.validateAndWriteLocked(ctx, configJSON)
	return err
}

func (m *ConfigManager) validateAndWriteLocked(ctx context.Context, configJSON string) (string, bool, error) {
	if err := os.MkdirAll(filepath.Dir(m.cfg.ConfigPath), 0o755); err != nil {
		return "", false, fmt.Errorf("create xray config dir: %w", err)
	}

	tmpPath := tempConfigPath(m.cfg.ConfigPath)
	if err := writeFileAtomicSync(tmpPath, []byte(configJSON), 0o600); err != nil {
		return "", false, fmt.Errorf("write temp config: %w", err)
	}

	out, err := m.runner.Run(ctx, m.cfg.XrayBin, "run", "-test", "-c", tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return "", false, fmt.Errorf("xray config test failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	bakPath := m.cfg.ConfigPath + ".bak"
	hasBackup := false
	if existing, readErr := os.ReadFile(m.cfg.ConfigPath); readErr == nil {
		if writeErr := writeFileAtomicSync(bakPath, existing, 0o600); writeErr != nil {
			_ = os.Remove(tmpPath)
			return "", false, fmt.Errorf("backup existing config: %w", writeErr)
		}
		hasBackup = true
	} else if !errors.Is(readErr, os.ErrNotExist) {
		_ = os.Remove(tmpPath)
		return "", false, fmt.Errorf("read existing config for backup: %w", readErr)
	}

	target := fileperm.ResolveXrayConfigTarget(m.cfg.ConfigPath, m.cfg.ServiceName)
	if err := fileperm.ApplyOwnership(tmpPath, target); err != nil {
		_ = os.Remove(tmpPath)
		return "", false, fmt.Errorf("apply config permissions: %w", err)
	}

	if err := os.Rename(tmpPath, m.cfg.ConfigPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", false, fmt.Errorf("replace config file: %w", err)
	}
	m.cache = configFileCache{}

	return bakPath, hasBackup, nil
}

// HashCurrentConfig returns the lowercase SHA-256 hex digest of ConfigPath, or "missing" if it does not exist.
func (m *ConfigManager) HashCurrentConfig() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	info, err := m.statFn(m.cfg.ConfigPath)
	if err != nil {
		m.cache = configFileCache{}
		if errors.Is(err, os.ErrNotExist) {
			return "missing", nil
		}
		return "", fmt.Errorf("read current xray config: %w", err)
	}
	if m.cache.valid && m.cache.hash != "" && m.cache.size == info.Size() && m.cache.modTime.Equal(info.ModTime()) {
		return m.cache.hash, nil
	}

	data, err := m.readFn(m.cfg.ConfigPath)
	if err != nil {
		m.cache = configFileCache{}
		if errors.Is(err, os.ErrNotExist) {
			return "missing", nil
		}
		return "", fmt.Errorf("read current xray config: %w", err)
	}
	sum := sha256.Sum256(data)
	h := hex.EncodeToString(sum[:])
	m.cache = configFileCache{
		valid:   true,
		modTime: info.ModTime(),
		size:    info.Size(),
		hash:    h,
	}
	return h, nil
}

// ConfigInboundMeta describes an inbound parsed read-only from the current on-disk Xray config.json.
type ConfigInboundMeta struct {
	Tag          string
	Protocol     string
	StaticEmails []string
}

// InspectConfigInbounds reads ConfigPath and extracts inbound tags, protocols, and built-in static client emails.
func (m *ConfigManager) InspectConfigInbounds() ([]ConfigInboundMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	info, err := m.statFn(m.cfg.ConfigPath)
	if err != nil {
		m.cache = configFileCache{}
		return nil, fmt.Errorf("read xray config for inspection: %w", err)
	}
	if m.cache.valid && m.cache.hasMeta && m.cache.size == info.Size() && m.cache.modTime.Equal(info.ModTime()) {
		return cloneConfigInbounds(m.cache.inbounds), nil
	}

	data, err := m.readFn(m.cfg.ConfigPath)
	if err != nil {
		m.cache = configFileCache{}
		return nil, fmt.Errorf("read xray config for inspection: %w", err)
	}

	type inboundCredEntry struct {
		Email string `json:"email"`
	}
	var doc struct {
		Inbounds []struct {
			Tag      string `json:"tag"`
			Protocol string `json:"protocol"`
			Settings struct {
				Clients *[]inboundCredEntry `json:"clients"`
				Users   []inboundCredEntry  `json:"users"`
			} `json:"settings"`
		} `json:"inbounds"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse xray config for inspection: %w", err)
	}

	out := make([]ConfigInboundMeta, 0, len(doc.Inbounds))
	for _, inb := range doc.Inbounds {
		tag := strings.TrimSpace(inb.Tag)
		if tag == "" {
			continue
		}
		meta := ConfigInboundMeta{
			Tag:      tag,
			Protocol: strings.ToLower(strings.TrimSpace(inb.Protocol)),
		}
		// Match Xray-core runtime precedence: non-nil "clients" (incl. empty []) wins over "users".
		creds := inb.Settings.Users
		if inb.Settings.Clients != nil {
			creds = *inb.Settings.Clients
		}
		seen := make(map[string]struct{}, len(creds))
		for _, cl := range creds {
			email := strings.TrimSpace(cl.Email)
			if isBuiltinStaticClientEmail(email) {
				if _, dup := seen[email]; dup {
					continue
				}
				seen[email] = struct{}{}
				meta.StaticEmails = append(meta.StaticEmails, email)
			}
		}
		out = append(out, meta)
	}

	sum := sha256.Sum256(data)
	m.cache = configFileCache{
		valid:    true,
		modTime:  info.ModTime(),
		size:     info.Size(),
		hash:     hex.EncodeToString(sum[:]),
		hasMeta:  true,
		inbounds: out,
	}
	return cloneConfigInbounds(out), nil
}

func cloneConfigInbounds(in []ConfigInboundMeta) []ConfigInboundMeta {
	if in == nil {
		return nil
	}
	out := make([]ConfigInboundMeta, len(in))
	for i, item := range in {
		out[i] = ConfigInboundMeta{
			Tag:      item.Tag,
			Protocol: item.Protocol,
		}
		if item.StaticEmails != nil {
			emails := make([]string, len(item.StaticEmails))
			copy(emails, item.StaticEmails)
			out[i].StaticEmails = emails
		}
	}
	return out
}

func isBuiltinStaticClientEmail(email string) bool {
	return (strings.HasPrefix(email, "relay-auto:") && strings.HasSuffix(email, "@internal")) ||
		strings.HasSuffix(email, "@trojan.local")
}

// ApplyCircuitBreaker replaces the active config with a minimal silence config containing
// only the local gRPC API inbound and freedom outbound (no business inbounds).
func (m *ConfigManager) ApplyCircuitBreaker(ctx context.Context) error {
	silenceCfg, err := buildSilenceConfigJSON(m.cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("build circuit-breaker config: %w", err)
	}
	return m.Apply(ctx, silenceCfg)
}

// ReloadAndProbe safely reloads the Xray service and waits for the local gRPC endpoint to pass health probing.
func (m *ConfigManager) ReloadAndProbe(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.reloadService(ctx); err != nil {
		return fmt.Errorf("reload xray failed: %w", err)
	}
	if err := m.waitForProbe(ctx); err != nil {
		return fmt.Errorf("xray grpc probe failed: %w", err)
	}
	return nil
}

// DetectXrayVersion queries `xray version` and returns the version token (e.g. "25.1.1"), or "" on error.
func (m *ConfigManager) DetectXrayVersion(ctx context.Context) string {
	out, err := m.runner.Run(ctx, m.cfg.XrayBin, "version")
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	fields := strings.Fields(line)
	if len(fields) >= 2 && strings.EqualFold(fields[0], "Xray") {
		return fields[1]
	}
	return line
}

func (m *ConfigManager) reloadService(ctx context.Context) error {
	name, args := m.reloadCommand()
	out, err := m.runner.Run(ctx, name, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %w (%s)", name, strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (m *ConfigManager) reloadCommand() (string, []string) {
	if len(m.cfg.ReloadCmd) > 0 {
		return m.cfg.ReloadCmd[0], m.cfg.ReloadCmd[1:]
	}
	return "systemctl", []string{"reload-or-restart", m.cfg.ServiceName}
}

func (m *ConfigManager) waitForProbe(ctx context.Context) error {
	if m.prober == nil {
		return nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, m.cfg.ProbeTimeout)
	defer cancel()

	var lastErr error
	ticker := time.NewTicker(m.cfg.ProbeInterval)
	defer ticker.Stop()

	for {
		if err := m.prober.Probe(probeCtx); err == nil {
			return nil
		} else {
			lastErr = err
		}

		select {
		case <-probeCtx.Done():
			if lastErr != nil {
				return fmt.Errorf("%w (last probe: %v)", probeCtx.Err(), lastErr)
			}
			return probeCtx.Err()
		case <-ticker.C:
		}
	}
}

func (m *ConfigManager) rollbackLocked(ctx context.Context, bakPath string) error {
	rbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	bakData, err := os.ReadFile(bakPath)
	if err != nil {
		return fmt.Errorf("read backup %s: %w", bakPath, err)
	}
	target := fileperm.ResolveXrayConfigTarget(m.cfg.ConfigPath, m.cfg.ServiceName)
	if err := writeFileAtomicSync(m.cfg.ConfigPath, bakData, 0o600); err != nil {
		return fmt.Errorf("restore backup to %s: %w", m.cfg.ConfigPath, err)
	}
	m.cache = configFileCache{}
	if err := fileperm.ApplyOwnership(m.cfg.ConfigPath, target); err != nil {
		return fmt.Errorf("apply restored config permissions: %w", err)
	}
	if err := m.reloadService(rbCtx); err != nil {
		return fmt.Errorf("reload after restore: %w", err)
	}
	return nil
}

// tempConfigPath derives a sibling temporary path that preserves the .json extension
// so `xray run -test -c <path>` recognizes the JSON format reliably.
func tempConfigPath(configPath string) string {
	ext := filepath.Ext(configPath)
	if strings.EqualFold(ext, ".json") {
		return strings.TrimSuffix(configPath, ext) + ".tmp" + ext
	}
	return configPath + ".tmp.json"
}

func writeFileAtomicSync(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	return os.Chmod(path, perm)
}

func buildSilenceConfigJSON(grpcAddr string) (string, error) {
	host, portStr, err := net.SplitHostPort(grpcAddr)
	if err != nil {
		host = "127.0.0.1"
		portStr = "8080"
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		port = 8080
	}

	doc := map[string]any{
		"log": map[string]any{
			"loglevel": "warning",
		},
		"api": map[string]any{
			"tag":      "api",
			"services": []string{"HandlerService", "StatsService"},
		},
		"inbounds": []map[string]any{
			{
				"tag":      "api",
				"listen":   host,
				"port":     port,
				"protocol": "dokodemo-door",
				"settings": map[string]any{
					"rewriteAddress": host,
				},
			},
		},
		"outbounds": []map[string]any{
			{
				"tag":      "direct",
				"protocol": "freedom",
			},
		},
		"routing": map[string]any{
			"rules": []map[string]any{
				{
					"type":        "field",
					"inboundTag":  []string{"api"},
					"outboundTag": "api",
				},
			},
		},
	}

	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
