package agent

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"panel/internal/pkg/safego"
)

const (
	defaultSyncInterval      = 60 * time.Second
	maxPendingCommandResults = 32
)

// RunnerConfig configures the Agent sync loop.
type RunnerConfig struct {
	AgentVersion string
	Interval     time.Duration
}

// Runner orchestrates periodic Master heartbeats, traffic spooling, config reloads,
// and differential gRPC user updates.
type Runner struct {
	client       *Client
	spool        *Spool
	cfgMgr       *ConfigManager
	userSync     *UserSyncer
	traffic      TrafficCollector
	onlineIPs    OnlineIPCollector
	metrics      *MetricsCollector
	quotaStore   *QuotaStore
	syncState    *SyncStateStore
	uptimeProv   SysUptimeProvider
	logCollector       LogCollector
	geoUpdater         GeoDataUpdater
	selfUpdater        AgentSelfUpdater
	rttProber          OutboundRTTProber
	onRestartScheduled func()

	mu              sync.Mutex
	agentVersion    string
	xrayVersion     string
	interval        time.Duration
	configHash      string
	usersHash       string
	fullConfigHash  string
	desiredUsers    []RemoteUser
	hasDesiredUsers bool
	lastXrayUptime  uint32
	lastError       string
	circuitBroken   bool

	cmdMu          sync.Mutex
	inFlightByID   map[string]bool
	inFlightByType map[string]bool
	pendingResults []CommandResult
	cmdWG          sync.WaitGroup
}

// NewRunner constructs a Runner with all required collaborators.
func NewRunner(
	cfg RunnerConfig,
	client *Client,
	spool *Spool,
	cfgMgr *ConfigManager,
	userSync *UserSyncer,
	traffic TrafficCollector,
	metrics *MetricsCollector,
) (*Runner, error) {
	if client == nil {
		return nil, errors.New("agent client is required")
	}
	if spool == nil {
		return nil, errors.New("agent spool is required")
	}
	if cfgMgr == nil {
		return nil, errors.New("config manager is required")
	}
	if userSync == nil {
		return nil, errors.New("user syncer is required")
	}
	if metrics == nil {
		metrics = NewMetricsCollector()
	}
	interval := cfg.Interval
	if interval <= 0 {
		interval = defaultSyncInterval
	}

	var syncState *SyncStateStore
	if spool.dir != "" {
		if st, stErr := NewSyncStateStore(spool.dir); stErr == nil {
			syncState = st
		}
	}

	var uptimeProv SysUptimeProvider
	if up, ok := traffic.(SysUptimeProvider); ok {
		uptimeProv = up
	} else if up, ok := userSync.ctrl.(SysUptimeProvider); ok {
		uptimeProv = up
	}

	var onlineIPs OnlineIPCollector
	if oc, ok := traffic.(OnlineIPCollector); ok {
		onlineIPs = oc
	} else if oc, ok := userSync.ctrl.(OnlineIPCollector); ok {
		onlineIPs = oc
	}

	r := &Runner{
		client:         client,
		spool:          spool,
		cfgMgr:         cfgMgr,
		userSync:       userSync,
		traffic:        traffic,
		onlineIPs:      onlineIPs,
		metrics:        metrics,
		syncState:      syncState,
		uptimeProv:     uptimeProv,
		agentVersion:   cfg.AgentVersion,
		interval:       interval,
		inFlightByID:   make(map[string]bool),
		inFlightByType: make(map[string]bool),
	}
	r.restoreStartupState()
	return r, nil
}

// WithQuotaStore attaches an optional local QuotaStore for autonomous offline circuit breaking.
func (r *Runner) WithQuotaStore(store *QuotaStore) *Runner {
	r.mu.Lock()
	r.quotaStore = store
	r.mu.Unlock()
	r.restoreStartupState()
	return r
}

// WithSyncStateStore attaches an explicit SyncStateStore for persistent restart-safe state recovery.
func (r *Runner) WithSyncStateStore(store *SyncStateStore) *Runner {
	r.mu.Lock()
	r.syncState = store
	r.mu.Unlock()
	r.restoreStartupState()
	return r
}

// WithUptimeProvider attaches an explicit SysUptimeProvider for Xray restart detection.
func (r *Runner) WithUptimeProvider(prov SysUptimeProvider) *Runner {
	r.mu.Lock()
	r.uptimeProv = prov
	r.mu.Unlock()
	return r
}

// WithLogCollector attaches an optional LogCollector for on-demand remote log retrieval.
func (r *Runner) WithLogCollector(c LogCollector) *Runner {
	r.mu.Lock()
	r.logCollector = c
	r.mu.Unlock()
	return r
}

// WithGeoDataUpdater attaches an optional GeoDataUpdater for on-demand remote GeoData updates.
func (r *Runner) WithGeoDataUpdater(u GeoDataUpdater) *Runner {
	r.mu.Lock()
	r.geoUpdater = u
	r.mu.Unlock()
	return r
}

// WithOnlineIPCollector attaches an optional OnlineIPCollector for heartbeat online IP reporting.
func (r *Runner) WithOnlineIPCollector(c OnlineIPCollector) *Runner {
	r.mu.Lock()
	r.onlineIPs = c
	r.mu.Unlock()
	return r
}

// WithSelfUpdater attaches an AgentSelfUpdater for remote agent_upgrade OTA commands.
func (r *Runner) WithSelfUpdater(u AgentSelfUpdater) *Runner {
	r.mu.Lock()
	r.selfUpdater = u
	r.mu.Unlock()
	return r
}

// WithRTTProber attaches an OutboundRTTProber for remote probe_rtt commands.
func (r *Runner) WithRTTProber(p OutboundRTTProber) *Runner {
	r.mu.Lock()
	r.rttProber = p
	r.mu.Unlock()
	return r
}

// WithRestartHook attaches a callback invoked after delivering a successful agent_upgrade receipt.
func (r *Runner) WithRestartHook(fn func()) *Runner {
	r.mu.Lock()
	r.onRestartScheduled = fn
	r.mu.Unlock()
	return r
}

// WaitCommands blocks until all background asynchronous command goroutines have exited.
func (r *Runner) WaitCommands() {
	r.cmdWG.Wait()
}

// Run executes an immediate sync and then polls Master on the configured interval until ctx is cancelled.
func (r *Runner) Run(ctx context.Context) error {
	r.mu.Lock()
	r.xrayVersion = r.cfgMgr.DetectXrayVersion(ctx)
	curInterval := r.interval
	r.mu.Unlock()

	if err := safego.RunErr("agent.sync_tick", func() error {
		return r.SyncOnce(ctx)
	}); err != nil && ctx.Err() == nil {
		slog.Warn("Initial agent sync failed", slog.String("error", err.Error()))
	}

	ticker := time.NewTicker(curInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			r.cmdWG.Wait()
			return nil
		case <-ticker.C:
			if err := safego.RunErr("agent.sync_tick", func() error {
				return r.SyncOnce(ctx)
			}); err != nil && ctx.Err() == nil {
				slog.Warn("Agent sync cycle failed", slog.String("error", err.Error()))
			}
			r.mu.Lock()
			nextInterval := r.interval
			r.mu.Unlock()
			if nextInterval > 0 && nextInterval != curInterval {
				curInterval = nextInterval
				ticker.Reset(curInterval)
			}
		}
	}
}

// SyncOnce executes a single heartbeat + traffic upload + state reconciliation cycle.
func (r *Runner) SyncOnce(ctx context.Context) error {
	pending, loadErr := r.spool.Load()
	if loadErr != nil {
		slog.Warn("Failed to load spooled traffic batch", slog.String("error", loadErr.Error()))
	}

	var freshTraffic *TrafficBatch
	if pending == nil && r.traffic != nil {
		collected, colErr := r.traffic.CollectTrafficStats(ctx)
		if colErr != nil {
			slog.Warn("Failed to collect xray traffic stats", slog.String("error", colErr.Error()))
		} else if collected != nil {
			if saveErr := r.spool.Save(collected); saveErr != nil {
				slog.Error("Failed to persist traffic batch to spool", slog.String("error", saveErr.Error()))
			}
			pending = collected
			freshTraffic = collected
		}
	}

	hostMetrics := r.metrics.Collect(ctx)
	sentResults := r.snapshotPendingResults()

	r.mu.Lock()
	broken := r.circuitBroken
	needXrayVer := r.xrayVersion == ""
	onlineCollector := r.onlineIPs
	candidateEmails := collectOnlineIPCandidateEmails(r.desiredUsers, pending)
	r.mu.Unlock()

	var onlineUsers []UserOnlineIPs
	if !broken && onlineCollector != nil && len(candidateEmails) > 0 {
		ipCtx, ipCancel := context.WithTimeout(ctx, 5*time.Second)
		collectedOnline, colErr := onlineCollector.CollectOnlineIPs(ipCtx, candidateEmails)
		ipCancel()
		if colErr != nil {
			slog.Warn("Failed to collect xray online user IPs (best-effort)", slog.String("error", colErr.Error()))
		}
		if len(collectedOnline) > 0 {
			onlineUsers = collectedOnline
		}
	}

	var detectedVer string
	if needXrayVer {
		detectedVer = r.cfgMgr.DetectXrayVersion(ctx)
	}

	diskConfigHash := ""
	if !broken {
		if h, hashErr := r.cfgMgr.HashCurrentConfig(); hashErr != nil {
			slog.Warn("Failed to hash current xray config", slog.String("error", hashErr.Error()))
		} else {
			diskConfigHash = h
		}
	}

	r.mu.Lock()
	if r.xrayVersion == "" && detectedVer != "" {
		r.xrayVersion = detectedVer
	}
	req := &SyncRequest{
		ConfigHash:     r.configHash,
		UsersHash:      r.usersHash,
		DiskConfigHash: diskConfigHash,
		AgentVersion:   r.agentVersion,
		XrayVersion:    r.xrayVersion,
		LastError:      r.lastError,
		HostMetrics:    &hostMetrics,
		TrafficBatch:   pending,
		CommandResults: sentResults,
		OnlineUsers:    onlineUsers,
	}
	r.mu.Unlock()

	resp, err := r.client.Sync(ctx, req)
	if err != nil {
		r.setLastError(err.Error())
		r.handleOfflineQuota(ctx, hostMetrics, freshTraffic)
		return err
	}

	if len(sentResults) > 0 {
		r.ackPendingResults(sentResults)
	}

	if pending != nil {
		if ackErr := r.spool.Ack(pending.BatchID); ackErr != nil {
			slog.Warn("Failed to ack spooled traffic batch", slog.String("batch_id", pending.BatchID), slog.String("error", ackErr.Error()))
		}
	}

	if resp.SyncIntervalSec > 0 {
		r.mu.Lock()
		r.interval = time.Duration(resp.SyncIntervalSec) * time.Second
		r.mu.Unlock()
	}

	r.syncQuotaStoreOnline(resp)

	applied, reconcileErr := r.reconcileSyncResponse(ctx, resp)
	if applied {
		r.sendConfigAck(ctx)
	}
	if len(resp.Commands) > 0 {
		r.spawnCommands(ctx, resp.Commands)
	}
	return reconcileErr
}

func (r *Runner) sendConfigAck(ctx context.Context) {
	r.mu.Lock()
	ackReq := &SyncRequest{
		ConfigHash:     r.configHash,
		UsersHash:      r.usersHash,
		DiskConfigHash: r.fullConfigHash,
		AgentVersion:   r.agentVersion,
		XrayVersion:    r.xrayVersion,
		LastError:      r.lastError,
		HostMetrics:    nil,
		TrafficBatch:   nil,
	}
	r.mu.Unlock()

	ackResp, err := r.client.Sync(ctx, ackReq)
	if err != nil {
		slog.Warn("Failed to send lightweight ack to master", slog.String("error", err.Error()))
		return
	}
	if ackResp != nil && len(ackResp.Commands) > 0 {
		r.spawnCommands(ctx, ackResp.Commands)
	}
}

func (r *Runner) setLastError(msg string) {
	r.mu.Lock()
	r.lastError = msg
	r.mu.Unlock()
}

func collectOnlineIPCandidateEmails(desiredUsers []RemoteUser, pending *TrafficBatch) []string {
	seen := make(map[string]struct{}, len(desiredUsers))
	emails := make([]string, 0, len(desiredUsers))
	add := func(raw string) {
		email := strings.TrimSpace(raw)
		if email == "" || strings.HasPrefix(email, "relay-auto:") {
			return
		}
		if _, ok := seen[email]; ok {
			return
		}
		seen[email] = struct{}{}
		emails = append(emails, email)
	}
	for _, u := range desiredUsers {
		add(u.Email)
	}
	if pending != nil {
		for _, u := range pending.Users {
			add(u.Email)
		}
	}
	return emails
}
