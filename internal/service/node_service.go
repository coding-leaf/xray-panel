package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
	"golang.org/x/sync/singleflight"

	"panel/internal/domain"
)

const (
	defaultNodeSyncIntervalSec  = 60
	defaultRemoteLogCacheTTL    = 30 * time.Second
	defaultNodeCommandTTL       = 180 * time.Second
	defaultNodeCommandResultTTL = 180 * time.Second
	authCacheTTL                = 30 * time.Second
	defaultSnapshotBuildTimeout = 30 * time.Second
)

// NodeStateChangeCallback is invoked when a node automatically changes or recovers its desired state.
type NodeStateChangeCallback func(ctx context.Context, node *domain.Node, oldState, newState, reason string)

// NodeCacheInvalidator invalidates cached compiled node configuration and user snapshots.
type NodeCacheInvalidator interface {
	InvalidateNode(nodeID uint)
	InvalidateAll()
	InvalidateUsers()
}

// RemoteNodeCompiler compiles remote node Xray configurations and user sync payloads.
type RemoteNodeCompiler interface {
	CompileRemoteNodeFullToJSON(
		inbounds []domain.Inbound,
		outbounds []domain.Outbound,
		routing *domain.RoutingConfig,
		dns *domain.DNSConfig,
		users []domain.User,
		staticClients []domain.StaticInboundClient,
	) ([]byte, error)
	BuildRemoteNodeUsers(inbounds []domain.Inbound, users []domain.User) ([]domain.AgentSyncUser, error)
}

type cachedNodeSnapshot struct {
	ConfigHash     string
	FullConfigHash string
	UsersHash      string
	ConfigJSON     string
	Users          []domain.AgentSyncUser
}

type cachedRemoteLog struct {
	Service         string
	Lines           []string
	RequestedLines  int
	Error           string
	CollectedAtUnix int64
	CachedAt        time.Time
}

// RemoteNodeLogsResponse represents the HTTP/service response payload for remote on-demand logs.
type RemoteNodeLogsResponse struct {
	NodeID      uint     `json:"nodeId"`
	Service     string   `json:"service"`
	Lines       []string `json:"lines"`
	Cached      bool     `json:"cached"`
	Pending     bool     `json:"pending"`
	CommandID   string   `json:"commandId,omitempty"`
	Status      string   `json:"status,omitempty"`
	CollectedAt string   `json:"collectedAt,omitempty"`
	Error       string   `json:"error,omitempty"`
}

// RemoteGeoUpdateResponse represents the HTTP/service response payload for remote on-demand GeoData updates.
type RemoteGeoUpdateResponse struct {
	NodeID      uint   `json:"nodeId"`
	Pending     bool   `json:"pending"`
	CommandID   string `json:"commandId,omitempty"`
	Status      string `json:"status,omitempty"`
	GeoIPSize   int64  `json:"geoipSize,omitempty"`
	GeoSiteSize int64  `json:"geositeSize,omitempty"`
	DurationMs  int64  `json:"durationMs,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
	Error       string `json:"error,omitempty"`
}

// NodeLogCommandResult holds the completed log payload of an async log_tail command.
type NodeLogCommandResult struct {
	Service     string   `json:"service"`
	Lines       []string `json:"lines"`
	CollectedAt string   `json:"collectedAt,omitempty"`
}

// NodeGeoCommandResult holds the completed update metadata of an async geodata_update command.
type NodeGeoCommandResult struct {
	GeoIPSize   int64  `json:"geoipSize"`
	GeoSiteSize int64  `json:"geositeSize"`
	DurationMs  int64  `json:"durationMs"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

// NodeCommandSnapshot is the read-only HTTP/service view of an asynchronous node command.
type NodeCommandSnapshot struct {
	ID        string                `json:"id"`
	NodeID    uint                  `json:"nodeId"`
	Type      string                `json:"type"`
	Status    string                `json:"status"`
	CreatedAt time.Time             `json:"createdAt"`
	UpdatedAt time.Time             `json:"updatedAt"`
	Error     string                `json:"error,omitempty"`
	LogResult *NodeLogCommandResult `json:"logResult,omitempty"`
	GeoResult *NodeGeoCommandResult `json:"geoResult,omitempty"`
}

type nodeCommandRecord struct {
	Seq       uint64
	ID        string
	NodeID    uint
	Command   domain.AgentCommand
	Status    string
	CreatedAt time.Time
	UpdatedAt time.Time
	Error     string
	LogResult *NodeLogCommandResult
	GeoResult *NodeGeoCommandResult
}

// NodeService manages remote direct-connect nodes, tokens, sync snapshots, and traffic ingestion.
type NodeService struct {
	nodeRepo               domain.NodeRepository
	inboundRepo            domain.InboundRepository
	userRepo               domain.UserRepository
	compiler               RemoteNodeCompiler
	stateNotifier          NodeStateChangeCallback
	localOutboundsProvider func(context.Context) ([]domain.Outbound, error)
	syncIntervalSec        int
	commandTTL             time.Duration
	commandResultTTL       time.Duration
	nowFn                  func() time.Time

	mu               sync.RWMutex
	snapshots        map[uint]*cachedNodeSnapshot
	structuralHashes map[uint]string
	globalEpoch      uint64
	structuralEpoch  uint64
	nodeEpochs       map[uint]uint64
	cmdSeq           uint64
	commands         map[string]*nodeCommandRecord
	activeCmdByKey   map[string]string
	logCache         map[string]*cachedRemoteLog

	// Singleflight groups are strictly accessed outside mu (never hold mu across Do/DoChan).
	snapshotFlight singleflight.Group
	hashFlight     singleflight.Group

	// Dedicated leaf lock for agent token snapshot cache (never nested with mu or ConfigService.mu).
	authCacheMu    sync.RWMutex
	authCache      map[string]domain.Node
	authCacheAt    time.Time
	authCacheDirty bool
	authNowFn      func() time.Time
}

func NewNodeService(
	nodeRepo domain.NodeRepository,
	inboundRepo domain.InboundRepository,
	userRepo domain.UserRepository,
	compiler RemoteNodeCompiler,
) *NodeService {
	return &NodeService{
		nodeRepo:         nodeRepo,
		inboundRepo:      inboundRepo,
		userRepo:         userRepo,
		compiler:         compiler,
		syncIntervalSec:  defaultNodeSyncIntervalSec,
		commandTTL:       defaultNodeCommandTTL,
		commandResultTTL: defaultNodeCommandResultTTL,
		nowFn:            time.Now,
		snapshots:        make(map[uint]*cachedNodeSnapshot),
		structuralHashes: make(map[uint]string),
		nodeEpochs:       make(map[uint]uint64),
		commands:         make(map[string]*nodeCommandRecord),
		activeCmdByKey:   make(map[string]string),
		logCache:         make(map[string]*cachedRemoteLog),
	}
}

// WithStateChangeNotifier injects a callback invoked on automatic node quota state transitions.
func (s *NodeService) WithStateChangeNotifier(fn NodeStateChangeCallback) *NodeService {
	s.stateNotifier = fn
	return s
}

// WithLocalOutboundsProvider injects a provider returning Master local outbounds for static relay credential injection.
func (s *NodeService) WithLocalOutboundsProvider(fn func(context.Context) ([]domain.Outbound, error)) *NodeService {
	s.localOutboundsProvider = fn
	return s
}

// WithNowFunc overrides the clock source used by command TTL and log cache logic (primarily for deterministic tests).
func (s *NodeService) WithNowFunc(fn func() time.Time) *NodeService {
	if fn != nil {
		s.mu.Lock()
		s.nowFn = fn
		s.mu.Unlock()

		s.authCacheMu.Lock()
		s.authNowFn = fn
		s.authCacheMu.Unlock()
	}
	return s
}

// WithCommandTTL overrides command execution and terminal result retention TTLs (primarily for tests).
func (s *NodeService) WithCommandTTL(commandTTL, resultTTL time.Duration) *NodeService {
	s.mu.Lock()
	if commandTTL > 0 {
		s.commandTTL = commandTTL
	}
	if resultTTL > 0 {
		s.commandResultTTL = resultTTL
	}
	s.mu.Unlock()
	return s
}

func (s *NodeService) nowLocked() time.Time {
	if s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

// HashNodeToken returns the lowercase SHA-256 hex digest of a plaintext node token.
func HashNodeToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

func generateNodeToken() (plain, hash, prefix string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", "", fmt.Errorf("generate node token failed: %w", err)
	}
	plain = hex.EncodeToString(buf)
	hash = HashNodeToken(plain)
	prefix = plain[:8]
	return plain, hash, prefix, nil
}

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *NodeService) InvalidateNode(nodeID uint) {
	if s == nil || nodeID == 0 {
		return
	}
	s.mu.Lock()
	s.nodeEpochs[nodeID]++
	delete(s.snapshots, nodeID)
	delete(s.structuralHashes, nodeID)
	s.mu.Unlock()
}

func (s *NodeService) InvalidateAll() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.globalEpoch++
	s.structuralEpoch++
	clear(s.snapshots)
	clear(s.structuralHashes)
	s.mu.Unlock()
}

func (s *NodeService) InvalidateUsers() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.globalEpoch++
	clear(s.snapshots)
	s.mu.Unlock()
}

func (s *NodeService) resolveExpectedConfigHash(ctx context.Context, nodeID uint) string {
	if s.compiler == nil {
		return ""
	}
	hash, err := s.getOrBuildStructuralHash(ctx, nodeID)
	if err != nil {
		slog.Warn("Failed to resolve expected config hash for node",
			slog.Uint64("node_id", uint64(nodeID)),
			slog.String("error", err.Error()),
		)
		return ""
	}
	return hash
}

func (s *NodeService) ListNodes(ctx context.Context) ([]domain.Node, error) {
	s.mu.RLock()
	preloadStructEpoch := s.structuralEpoch
	var preloadNodeEpochs map[uint]uint64
	if len(s.nodeEpochs) > 0 {
		preloadNodeEpochs = make(map[uint]uint64, len(s.nodeEpochs))
		for k, v := range s.nodeEpochs {
			preloadNodeEpochs[k] = v
		}
	}
	s.mu.RUnlock()

	nodes, err := s.nodeRepo.ListAll(ctx)
	if err != nil {
		return nil, err
	}

	hashes := make([]string, len(nodes))
	var missed []int
	if s.compiler != nil && len(nodes) > 0 {
		s.mu.RLock()
		for i := range nodes {
			nodeID := nodes[i].ID
			if h, ok := s.structuralHashes[nodeID]; ok {
				hashes[i] = h
				continue
			}
			if snap, ok := s.snapshots[nodeID]; ok && snap != nil && snap.ConfigHash != "" {
				hashes[i] = snap.ConfigHash
				continue
			}
			missed = append(missed, i)
		}
		s.mu.RUnlock()
	}

	var inboundsByNode map[uint][]domain.Inbound
	var inboundsErr error
	if len(nodes) > 0 && s.inboundRepo != nil {
		allInbounds, err := s.inboundRepo.ListAll(ctx)
		if err != nil {
			inboundsErr = err
			slog.Warn("Failed to preload inbounds for node list",
				slog.String("error", err.Error()),
			)
		} else {
			inboundsByNode = make(map[uint][]domain.Inbound, len(nodes))
			for _, inb := range allInbounds {
				if inb.NodeID != 0 {
					inboundsByNode[inb.NodeID] = append(inboundsByNode[inb.NodeID], inb)
				}
			}
		}
	}

	if len(missed) > 0 {
		var localOutbounds []domain.Outbound
		var localOutboundsErr error
		if s.localOutboundsProvider != nil {
			localOutbounds, localOutboundsErr = s.localOutboundsProvider(ctx)
			if errors.Is(localOutboundsErr, domain.ErrNotFound) {
				localOutboundsErr = nil
				localOutbounds = nil
			}
		}
		if localOutboundsErr != nil {
			slog.Warn("Failed to preload local outbounds for node list",
				slog.String("error", localOutboundsErr.Error()),
			)
		} else if inboundsErr == nil {
			relaySources := collectAllRelayOutboundSources(localOutbounds, nodes)
			var g errgroup.Group
			g.SetLimit(max(1, min(runtime.GOMAXPROCS(0), 8)))
			for _, idx := range missed {
				idx := idx
				g.Go(func() error {
					node := &nodes[idx]
					h, err := s.getOrBuildStructuralHashWithInputs(
						ctx,
						node,
						inboundsByNode[node.ID],
						relaySources,
						preloadStructEpoch,
						preloadNodeEpochs[node.ID],
					)
					if err != nil {
						slog.Warn("Failed to resolve expected config hash for node",
							slog.Uint64("node_id", uint64(node.ID)),
							slog.String("error", err.Error()),
						)
						return nil
					}
					hashes[idx] = h
					return nil
				})
			}
			_ = g.Wait()
		}
	}

	now := time.Now()
	for i := range nodes {
		nodes[i].RefreshOnline(now)
		nodes[i].RefreshSyncStatus(hashes[i])
		nodes[i].PopulateConfigFlags()
		if inboundsByNode != nil {
			nodes[i].InboundCount = len(inboundsByNode[nodes[i].ID])
		}
	}
	return nodes, nil
}

func (s *NodeService) GetNode(ctx context.Context, id uint) (*domain.Node, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	node.RefreshOnline(time.Now())
	node.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, node.ID))
	node.PopulateConfigFlags()
	if s.inboundRepo != nil {
		count, err := s.nodeRepo.CountInbounds(ctx, node.ID)
		if err != nil {
			slog.Warn("Failed to count inbounds for node",
				slog.Uint64("node_id", uint64(node.ID)),
				slog.String("error", err.Error()),
			)
		} else {
			node.InboundCount = int(count)
		}
	}
	return node, nil
}

func validateNodeQuotaFields(node *domain.Node) error {
	if node.TrafficLimitBytes < 0 {
		return fmt.Errorf("%w: trafficLimitBytes must be >= 0", domain.ErrInvalidInput)
	}
	if node.BillingResetDay < 0 || node.BillingResetDay > 31 {
		return fmt.Errorf("%w: billingResetDay must be between 0 and 31", domain.ErrInvalidInput)
	}
	mode := strings.TrimSpace(node.TrafficCountMode)
	if mode == "" {
		mode = domain.TrafficCountModeBoth
	}
	if !domain.IsValidTrafficCountMode(mode) {
		return fmt.Errorf("%w: unsupported trafficCountMode %q", domain.ErrInvalidInput, node.TrafficCountMode)
	}
	node.TrafficCountMode = mode

	if math.IsNaN(node.TrafficMultiplier) || math.IsInf(node.TrafficMultiplier, 0) || node.TrafficMultiplier <= 0 {
		return fmt.Errorf("%w: trafficMultiplier must be > 0", domain.ErrInvalidInput)
	}
	if node.WarnThresholdPct <= 0 || node.DrainThresholdPct <= 0 || node.BreakThresholdPct <= 0 ||
		node.WarnThresholdPct > node.DrainThresholdPct ||
		node.DrainThresholdPct > node.BreakThresholdPct ||
		node.BreakThresholdPct > 100 {
		return fmt.Errorf("%w: thresholds must satisfy 0 < warn <= drain <= break <= 100", domain.ErrInvalidInput)
	}
	return nil
}

func (s *NodeService) CreateNode(ctx context.Context, dto domain.CreateNodeDTO) (*domain.CreateNodeResponse, error) {
	name := strings.TrimSpace(dto.Name)
	host := strings.TrimSpace(dto.Host)
	if name == "" || host == "" {
		return nil, fmt.Errorf("%w: name and host are required", domain.ErrInvalidInput)
	}

	desiredState := strings.TrimSpace(dto.DesiredState)
	if desiredState == "" {
		desiredState = domain.NodeStateActive
	}
	if !domain.IsValidNodeState(desiredState) {
		return nil, fmt.Errorf("%w: unsupported desiredState %q", domain.ErrInvalidInput, desiredState)
	}

	enabled := true
	if dto.Enabled != nil {
		enabled = *dto.Enabled
	}
	directSubEnabled := true
	if dto.DirectSubEnabled != nil {
		directSubEnabled = *dto.DirectSubEnabled
	}

	var limitBytes int64
	if dto.TrafficLimitBytes != nil {
		limitBytes = *dto.TrafficLimitBytes
	}
	var resetDay int
	if dto.BillingResetDay != nil {
		resetDay = *dto.BillingResetDay
	}
	countMode := strings.TrimSpace(dto.TrafficCountMode)
	if countMode == "" {
		countMode = domain.TrafficCountModeBoth
	}
	multiplier := 1.0
	if dto.TrafficMultiplier != nil {
		multiplier = *dto.TrafficMultiplier
	}
	warnPct := domain.DefaultWarnThresholdPct
	if dto.WarnThresholdPct != nil {
		warnPct = *dto.WarnThresholdPct
	}
	drainPct := domain.DefaultDrainThresholdPct
	if dto.DrainThresholdPct != nil {
		drainPct = *dto.DrainThresholdPct
	}
	breakPct := domain.DefaultBreakThresholdPct
	if dto.BreakThresholdPct != nil {
		breakPct = *dto.BreakThresholdPct
	}

	plain, hash, prefix, err := generateNodeToken()
	if err != nil {
		return nil, err
	}

	now := time.Now()
	node := &domain.Node{
		Name:              name,
		Host:              host,
		Region:            strings.TrimSpace(dto.Region),
		TokenHash:         hash,
		TokenPrefix:       prefix,
		Enabled:           enabled,
		DirectSubEnabled:  &directSubEnabled,
		DesiredState:      desiredState,
		Remark:            strings.TrimSpace(dto.Remark),
		TrafficLimitBytes: limitBytes,
		BillingResetDay:   resetDay,
		TrafficCountMode:  countMode,
		TrafficMultiplier: multiplier,
		WarnThresholdPct:  warnPct,
		DrainThresholdPct: drainPct,
		BreakThresholdPct: breakPct,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := validateNodeQuotaFields(node); err != nil {
		return nil, err
	}

	if err := s.nodeRepo.Create(ctx, node); err != nil {
		return nil, fmt.Errorf("create node failed: %w", err)
	}
	s.invalidateAuthCache()
	node.RefreshComputed(now)
	node.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, node.ID))

	return &domain.CreateNodeResponse{
		Node:  *node,
		Token: plain,
	}, nil
}

func (s *NodeService) UpdateNode(ctx context.Context, id uint, dto domain.UpdateNodeDTO) (*domain.Node, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	// Normalize legacy zero values before applying partial quota updates.
	node.TrafficCountMode = node.EffectiveTrafficCountMode()
	node.TrafficMultiplier = node.EffectiveMultiplier()
	node.WarnThresholdPct, node.DrainThresholdPct, node.BreakThresholdPct = node.EffectiveThresholds()

	if dto.Name != nil {
		name := strings.TrimSpace(*dto.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: name cannot be empty", domain.ErrInvalidInput)
		}
		node.Name = name
	}
	prevHost := node.Host
	if dto.Host != nil {
		host := strings.TrimSpace(*dto.Host)
		if host == "" {
			return nil, fmt.Errorf("%w: host cannot be empty", domain.ErrInvalidInput)
		}
		node.Host = host
	}
	if dto.Region != nil {
		node.Region = strings.TrimSpace(*dto.Region)
	}
	if dto.Enabled != nil {
		node.Enabled = *dto.Enabled
	}
	if dto.DirectSubEnabled != nil {
		v := *dto.DirectSubEnabled
		node.DirectSubEnabled = &v
	} else if node.DirectSubEnabled == nil {
		v := true
		node.DirectSubEnabled = &v
	}
	if dto.DesiredState != nil {
		state := strings.TrimSpace(*dto.DesiredState)
		if !domain.IsValidNodeState(state) {
			return nil, fmt.Errorf("%w: unsupported desiredState %q", domain.ErrInvalidInput, state)
		}
		if state != node.DesiredState {
			node.DesiredState = state
			if state == domain.NodeStateActive {
				node.AutoStateReason = ""
			} else {
				node.AutoStateReason = domain.AutoReasonManual
			}
		}
	}
	if dto.Remark != nil {
		node.Remark = strings.TrimSpace(*dto.Remark)
	}
	if dto.TrafficLimitBytes != nil {
		node.TrafficLimitBytes = *dto.TrafficLimitBytes
	}
	if dto.BillingResetDay != nil {
		node.BillingResetDay = *dto.BillingResetDay
	}
	if dto.TrafficCountMode != nil {
		mode := strings.TrimSpace(*dto.TrafficCountMode)
		if mode == "" {
			return nil, fmt.Errorf("%w: trafficCountMode cannot be empty", domain.ErrInvalidInput)
		}
		node.TrafficCountMode = mode
	}
	if dto.TrafficMultiplier != nil {
		node.TrafficMultiplier = *dto.TrafficMultiplier
	}
	if dto.WarnThresholdPct != nil {
		node.WarnThresholdPct = *dto.WarnThresholdPct
	}
	if dto.DrainThresholdPct != nil {
		node.DrainThresholdPct = *dto.DrainThresholdPct
	}
	if dto.BreakThresholdPct != nil {
		node.BreakThresholdPct = *dto.BreakThresholdPct
	}

	if err := validateNodeQuotaFields(node); err != nil {
		return nil, err
	}
	node.UpdatedAt = time.Now()

	if err := s.nodeRepo.Update(ctx, node); err != nil {
		return nil, fmt.Errorf("update node failed: %w", err)
	}
	s.invalidateAuthCache()
	if !strings.EqualFold(strings.TrimSpace(prevHost), strings.TrimSpace(node.Host)) {
		s.InvalidateNode(id)
	}

	node.RefreshComputed(time.Now())
	node.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, node.ID))
	return node, nil
}

// SetNodeDesiredState manually updates a node's desired state and records reason as "manual".
func (s *NodeService) SetNodeDesiredState(ctx context.Context, id uint, desiredState string) (*domain.Node, error) {
	state := strings.TrimSpace(desiredState)
	if !domain.IsValidNodeState(state) {
		return nil, fmt.Errorf("%w: unsupported desiredState %q", domain.ErrInvalidInput, state)
	}

	if err := s.nodeRepo.UpdateAutoState(ctx, id, state, domain.AutoReasonManual); err != nil {
		return nil, err
	}

	updated, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	updated.RefreshComputed(time.Now())
	updated.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, updated.ID))
	return updated, nil
}

// ResetNodeCycleTraffic zeros a node's cycle counters and restores active state if auto-degraded.
func (s *NodeService) ResetNodeCycleTraffic(ctx context.Context, id uint) (*domain.Node, error) {
	if s.nodeRepo == nil {
		return nil, fmt.Errorf("node repository is not configured")
	}
	if err := s.nodeRepo.ResetCycleTraffic(ctx, id, 0, true); err != nil {
		return nil, err
	}
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	node.RefreshComputed(time.Now())
	node.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, node.ID))
	return node, nil
}

// CheckAndResetMonthlyTraffic checks all nodes against their billing reset day and resets cycle counters when due.
func (s *NodeService) CheckAndResetMonthlyTraffic(ctx context.Context) error {
	return s.CheckAndResetMonthlyTrafficAt(ctx, time.Now())
}

// CheckAndResetMonthlyTrafficAt executes monthly billing cycle resets relative to the provided timestamp.
func (s *NodeService) CheckAndResetMonthlyTrafficAt(ctx context.Context, now time.Time) error {
	if s.nodeRepo == nil {
		return nil
	}

	today := now.Day()
	currentYearMonth := now.Year()*100 + int(now.Month())
	lastDayOfMonth := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()

	nodes, err := s.nodeRepo.ListAll(ctx)
	if err != nil {
		return err
	}

	var errs []error
	for _, n := range nodes {
		if n.BillingResetDay <= 0 {
			continue
		}
		effectiveResetDay := n.BillingResetDay
		if effectiveResetDay > lastDayOfMonth {
			effectiveResetDay = lastDayOfMonth
		}
		if today >= effectiveResetDay && n.LastResetMonth != currentYearMonth {
			oldState := n.DesiredState
			wasAutoDegraded := domain.IsAutoQuotaStateReason(n.AutoStateReason) && oldState != domain.NodeStateActive
			if err := s.nodeRepo.ResetCycleTraffic(ctx, n.ID, currentYearMonth, true); err != nil {
				errs = append(errs, fmt.Errorf("reset node %d cycle traffic failed: %w", n.ID, err))
				continue
			}
			if wasAutoDegraded {
				updated, getErr := s.nodeRepo.GetByID(ctx, n.ID)
				if getErr == nil && updated != nil {
					updated.RefreshComputed(now)
					s.notifyStateChange(ctx, updated, oldState, updated.DesiredState, "monthly_reset_recovered")
				}
			}
		}
	}
	return errors.Join(errs...)
}

func (s *NodeService) notifyStateChange(ctx context.Context, node *domain.Node, oldState, newState, reason string) {
	if s.stateNotifier == nil || node == nil {
		return
	}
	s.stateNotifier(ctx, node, oldState, newState, reason)
}

// GetNodeDependencies inspects bound inbounds, Master & remote relay outbounds targeting node.Host or inbound ExternalHost, and node custom config flags.
func (s *NodeService) GetNodeDependencies(ctx context.Context, id uint) (*domain.NodeDependencies, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	node.PopulateConfigFlags()

	boundInbounds := make([]domain.NodeBoundInboundSummary, 0)
	targetHosts := make(map[string]struct{})
	if h := normalizeHostForMatch(node.Host); h != "" {
		targetHosts[strings.ToLower(h)] = struct{}{}
	}
	if s.inboundRepo != nil {
		inbounds, err := s.inboundRepo.FindByNodeID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("list bound inbounds failed: %w", err)
		}
		for _, inb := range inbounds {
			if eh := normalizeHostForMatch(inb.ExternalHost); eh != "" {
				targetHosts[strings.ToLower(eh)] = struct{}{}
			}
			boundInbounds = append(boundInbounds, domain.NodeBoundInboundSummary{
				ID:         inb.ID,
				Tag:        inb.Tag,
				Remark:     inb.Remark,
				Protocol:   inb.Protocol,
				Port:       inb.Port,
				Enabled:    inb.Enabled,
				SubExposed: inb.IsSubExposed(),
			})
		}
	}

	referencingOutbounds := make([]domain.NodeReferencingOutboundSummary, 0)
	if len(targetHosts) > 0 {
		var localOutbounds []domain.Outbound
		if s.localOutboundsProvider != nil {
			localOutbounds, err = s.localOutboundsProvider(ctx)
			if err != nil {
				if !errors.Is(err, domain.ErrNotFound) {
					slog.Warn("Failed to load local outbounds for node dependencies",
						slog.Uint64("node_id", uint64(id)),
						slog.String("error", err.Error()),
					)
				}
				localOutbounds = nil
			}
		}
		allNodes, err := s.nodeRepo.ListAll(ctx)
		if err != nil {
			return nil, fmt.Errorf("list nodes for dependencies failed: %w", err)
		}
		sources := collectAllRelayOutboundSources(localOutbounds, allNodes)
		seen := make(map[string]struct{})
		for _, src := range sources {
			if src.SourceNodeID == id {
				continue
			}
			for _, ep := range extractOutboundTargetEndpoints(src.Outbound) {
				if _, matched := targetHosts[strings.ToLower(ep.Address)]; !matched {
					continue
				}
				key := fmt.Sprintf("%d|%s|%s|%d", src.SourceNodeID, src.Outbound.Tag, strings.ToLower(ep.Address), ep.Port)
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				referencingOutbounds = append(referencingOutbounds, domain.NodeReferencingOutboundSummary{
					SourceNodeID:   src.SourceNodeID,
					SourceNodeName: src.SourceNodeName,
					Tag:            src.Outbound.Tag,
					Protocol:       ep.Protocol,
					TargetAddress:  ep.Address,
					TargetPort:     ep.Port,
				})
			}
		}
		if len(referencingOutbounds) > 1 {
			sort.Slice(referencingOutbounds, func(i, j int) bool {
				if referencingOutbounds[i].SourceNodeID != referencingOutbounds[j].SourceNodeID {
					return referencingOutbounds[i].SourceNodeID < referencingOutbounds[j].SourceNodeID
				}
				if referencingOutbounds[i].Tag != referencingOutbounds[j].Tag {
					return referencingOutbounds[i].Tag < referencingOutbounds[j].Tag
				}
				return referencingOutbounds[i].TargetPort < referencingOutbounds[j].TargetPort
			})
		}
	}

	return &domain.NodeDependencies{
		NodeID:               node.ID,
		NodeName:             node.Name,
		CanDelete:            len(boundInbounds) == 0,
		BoundInbounds:        boundInbounds,
		ReferencingOutbounds: referencingOutbounds,
		HasCustomOutbounds:   node.HasCustomOutbounds,
		HasCustomRouting:     node.HasCustomRouting,
		HasCustomDNS:         node.HasCustomDNS,
	}, nil
}

func (s *NodeService) DeleteNode(ctx context.Context, id uint) error {
	_, err := s.DeleteNodeWithAction(ctx, id, "")
	return err
}

// DeleteNodeWithAction deletes a managed node. When action is empty it rejects deletion with ErrNodeHasInbounds (409)
// if bound inbounds exist; when action == "cascade" it atomically removes bound inbounds and user tag references.
func (s *NodeService) DeleteNodeWithAction(ctx context.Context, id uint, action string) ([]string, error) {
	act := strings.TrimSpace(action)
	switch act {
	case "":
		if _, err := s.nodeRepo.GetByID(ctx, id); err != nil {
			return nil, err
		}
		count, err := s.nodeRepo.CountInbounds(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("count bound inbounds failed: %w", err)
		}
		if count > 0 {
			if s.inboundRepo != nil {
				if inbounds, inbErr := s.inboundRepo.FindByNodeID(ctx, id); inbErr == nil && len(inbounds) > 0 {
					tags := make([]string, 0, len(inbounds))
					for _, inb := range inbounds {
						if tag := strings.TrimSpace(inb.Tag); tag != "" {
							tags = append(tags, tag)
						}
					}
					if len(tags) > 0 {
						return nil, fmt.Errorf("%w: node %d still has %d bound inbound(s): [%s]", domain.ErrNodeHasInbounds, id, count, strings.Join(tags, ", "))
					}
				}
			}
			return nil, fmt.Errorf("%w: node %d still has %d bound inbound(s)", domain.ErrNodeHasInbounds, id, count)
		}

		if err := s.nodeRepo.Delete(ctx, id); err != nil {
			return nil, err
		}
		s.invalidateAuthCache()
		s.purgeNodeMemoryState(id)
		s.InvalidateAll()
		return []string{}, nil

	case "cascade":
		if _, err := s.nodeRepo.GetByID(ctx, id); err != nil {
			return nil, err
		}
		deletedTags, err := s.nodeRepo.DeleteCascade(ctx, id)
		if err != nil {
			return nil, err
		}
		if deletedTags == nil {
			deletedTags = []string{}
		}
		s.invalidateAuthCache()
		s.purgeNodeMemoryState(id)
		s.InvalidateAll()
		if len(deletedTags) > 0 {
			s.InvalidateUsers()
		}
		return deletedTags, nil

	default:
		return nil, fmt.Errorf("%w: unsupported delete action %q", domain.ErrInvalidInput, act)
	}
}

func (s *NodeService) RotateToken(ctx context.Context, id uint) (*domain.RotateTokenResponse, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	plain, hash, prefix, err := generateNodeToken()
	if err != nil {
		return nil, err
	}

	node.TokenHash = hash
	node.TokenPrefix = prefix
	node.UpdatedAt = time.Now()
	if err := s.nodeRepo.Update(ctx, node); err != nil {
		return nil, fmt.Errorf("rotate node token failed: %w", err)
	}
	s.invalidateAuthCache()

	return &domain.RotateTokenResponse{
		NodeID:      node.ID,
		TokenPrefix: prefix,
		Token:       plain,
	}, nil
}

func (s *NodeService) authNowLocked() time.Time {
	if s.authNowFn != nil {
		return s.authNowFn()
	}
	return time.Now()
}

func (s *NodeService) invalidateAuthCache() {
	s.authCacheMu.Lock()
	s.authCacheDirty = true
	s.authCacheMu.Unlock()
}

func (s *NodeService) AuthenticateAgent(ctx context.Context, plainToken string) (*domain.Node, error) {
	token := strings.TrimSpace(plainToken)
	if token == "" {
		return nil, domain.ErrUnauthorized
	}

	hash := HashNodeToken(token)

	s.authCacheMu.RLock()
	if !s.authCacheDirty && s.authCache != nil && s.authNowLocked().Sub(s.authCacheAt) < authCacheTTL {
		node, ok := s.authCache[hash]
		s.authCacheMu.RUnlock()
		if !ok {
			return nil, domain.ErrUnauthorized
		}
		if !node.Enabled {
			return nil, domain.ErrForbidden
		}
		nodeCopy := node
		return &nodeCopy, nil
	}
	s.authCacheMu.RUnlock()

	s.authCacheMu.Lock()
	if !s.authCacheDirty && s.authCache != nil && s.authNowLocked().Sub(s.authCacheAt) < authCacheTTL {
		node, ok := s.authCache[hash]
		s.authCacheMu.Unlock()
		if !ok {
			return nil, domain.ErrUnauthorized
		}
		if !node.Enabled {
			return nil, domain.ErrForbidden
		}
		nodeCopy := node
		return &nodeCopy, nil
	}

	if s.nodeRepo == nil {
		s.authCacheMu.Unlock()
		return nil, fmt.Errorf("node repository is not configured")
	}

	nodes, err := s.nodeRepo.ListAll(ctx)
	if err != nil {
		s.authCacheMu.Unlock()
		return nil, err
	}

	fresh := make(map[string]domain.Node, len(nodes))
	for _, n := range nodes {
		if n.TokenHash == "" {
			continue
		}
		fresh[n.TokenHash] = n
	}
	s.authCache = fresh
	s.authCacheAt = s.authNowLocked()
	s.authCacheDirty = false

	node, ok := s.authCache[hash]
	s.authCacheMu.Unlock()
	if !ok {
		return nil, domain.ErrUnauthorized
	}
	if !node.Enabled {
		return nil, domain.ErrForbidden
	}
	nodeCopy := node
	return &nodeCopy, nil
}

func sanitizeMasterURL(rawURL string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "https://YOUR_PANEL_DOMAIN", nil
	}
	if strings.ContainsAny(trimmed, "\r\n'\"\\`$;|&<>") {
		return "", fmt.Errorf("%w: invalid masterUrl characters", domain.ErrInvalidInput)
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("%w: masterUrl must be a valid http/https URL", domain.ErrInvalidInput)
	}
	return strings.TrimRight(parsed.String(), "/"), nil
}

// RenderInstallScript renders a systemd deployment template without embedding plaintext tokens or hardcoded hosts.
func (s *NodeService) RenderInstallScript(ctx context.Context, id uint, masterURL string) (string, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return "", err
	}
	safeURL, err := sanitizeMasterURL(masterURL)
	if err != nil {
		return "", err
	}

	header := fmt.Sprintf(`#!/usr/bin/env bash
set -euo pipefail

if [ "$(id -u)" -ne 0 ]; then
  echo "Error: please run this script as root (e.g. sudo bash ...)." >&2
  exit 1
fi

# Node: %s (ID: %d, TokenPrefix: %s)
# Note: Compiled remote Xray configs bind the local gRPC API on 127.0.0.1:8080 (matching xray-agent default --xray-grpc).
MASTER_URL="%s"
`, strings.ReplaceAll(node.Name, "\n", " "), node.ID, node.TokenPrefix, safeURL)

	script := header + `NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"

if [ "$NODE_TOKEN" = "<YOUR_NODE_TOKEN>" ]; then
  echo "Error: set NODE_TOKEN to the one-time token issued for this node." >&2
  exit 1
fi

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "Error: unsupported CPU architecture: ${ARCH_RAW} (supported: amd64, arm64)" >&2
    exit 1
    ;;
esac

if ! command -v xray >/dev/null 2>&1 && [ ! -x /usr/local/bin/xray ]; then
  echo "[WARN] xray binary not found in PATH or /usr/local/bin/xray. Please install Xray-core before expecting proxy traffic." >&2
fi

BIN_PATH="/usr/local/bin/xray-agent"
DEFAULT_ASSET_NAME="xray-agent-linux-${ARCH}"
DEFAULT_AGENT_BIN_URL="https://github.com/coding-leaf/xray-panel/releases/latest/download/xray-agent-linux-${ARCH}"
AGENT_BIN_URL="${AGENT_BIN_URL:-${DEFAULT_AGENT_BIN_URL}}"
AGENT_BIN_SHA256="${AGENT_BIN_SHA256:-}"
AGENT_CHECKSUMS_URL="${AGENT_CHECKSUMS_URL:-}"

URL_NO_QUERY="${AGENT_BIN_URL%%\?*}"
URL_NO_QUERY="${URL_NO_QUERY%%#*}"
URL_BASENAME="${URL_NO_QUERY##*/}"
ASSET_NAME="${URL_BASENAME:-${DEFAULT_ASSET_NAME}}"

TMP_BIN="$(mktemp /tmp/xray-agent.XXXXXX)"
TMP_SUMS="$(mktemp /tmp/xray-agent-sums.XXXXXX)"
BACKUP_BIN=""
cleanup() {
  rm -f "$TMP_BIN" "$TMP_SUMS"
  if [ -n "$BACKUP_BIN" ]; then
    rm -f "$BACKUP_BIN"
  fi
}
trap cleanup EXIT

download_file() {
  local url="$1"
  local dest="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 --connect-timeout 15 "$url" -o "$dest"
  elif command -v wget >/dev/null 2>&1; then
    wget -qO "$dest" "$url"
  else
    return 127
  fi
}

compute_sha256() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$file" | awk '{print tolower($1)}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$file" | awk '{print tolower($1)}'
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 "$file" | awk '{print tolower($NF)}'
  else
    return 1
  fi
}

extract_checksum_from_file() {
  local sums_file="$1"
  local target_name="$2"
  awk -v a="$target_name" '
    { sub(/\r$/, "") }
    length($1) == 64 && $1 ~ /^[0-9A-Fa-f]+$/ && ($2 == a || $2 == ("*" a) || $2 == ("./" a)) {
      print tolower($1)
      exit
    }
  ' "$sums_file"
}

verify_sha256_match() {
  local file="$1"
  local expected="$2"
  local actual
  if ! actual="$(compute_sha256 "$file")" || [ -z "$actual" ]; then
    echo "Error: no SHA-256 tool (sha256sum / shasum / openssl) available to verify binary." >&2
    return 1
  fi
  if [ "$actual" != "$expected" ]; then
    echo "Error: SHA-256 checksum mismatch (expected=${expected}, actual=${actual})." >&2
    return 1
  fi
}

verify_elf64_arch() {
  local file="$1"
  local arch="$2"
  local expected_machine=""
  case "$arch" in
    amd64) expected_machine="3e00" ;;
    arm64) expected_machine="b700" ;;
    *) return 1 ;;
  esac
  if ! command -v od >/dev/null 2>&1; then
    echo "Error: od command not found; cannot verify ELF64 header." >&2
    return 1
  fi
  local hdr
  if ! hdr="$(od -An -tx1 -N20 "$file" | tr -d ' \t\r\n' | tr '[:upper:]' '[:lower:]')"; then
    echo "Error: failed to read ELF header from downloaded binary." >&2
    return 1
  fi
  if [ "${#hdr}" -lt 40 ]; then
    echo "Error: downloaded file is too small to be a valid ELF64 binary." >&2
    return 1
  fi
  if [ "${hdr:0:8}" != "7f454c46" ]; then
    echo "Error: downloaded file is not a valid ELF binary (magic=${hdr:0:8})." >&2
    return 1
  fi
  if [ "${hdr:8:2}" != "02" ]; then
    echo "Error: downloaded file is not a 64-bit ELF64 binary (ei_class=${hdr:8:2})." >&2
    return 1
  fi
  if [ "${hdr:36:4}" != "$expected_machine" ]; then
    echo "Error: downloaded binary architecture mismatch (expected e_machine=${expected_machine} for ${arch}, got ${hdr:36:4})." >&2
    return 1
  fi
}

rollback_agent() {
  if [ -n "$BACKUP_BIN" ] && [ -f "$BACKUP_BIN" ]; then
    echo "[WARN] Rolling back ${BIN_PATH} from backup ..." >&2
    if install -m 0755 "$BACKUP_BIN" "$BIN_PATH"; then
      systemctl restart xray-agent.service >/dev/null 2>&1 || systemctl restart xray-agent >/dev/null 2>&1 || true
    else
      echo "Error: failed to restore backup binary to ${BIN_PATH}." >&2
    fi
  fi
}

if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
  echo "Error: neither curl nor wget is installed." >&2
  exit 1
fi

echo "Downloading xray-agent (${ARCH}) from ${AGENT_BIN_URL} ..."
download_file "$AGENT_BIN_URL" "$TMP_BIN"

if [ ! -s "$TMP_BIN" ]; then
  echo "Error: downloaded xray-agent binary is empty." >&2
  exit 1
fi

AGENT_BIN_SHA256="$(printf '%s' "$AGENT_BIN_SHA256" | tr '[:upper:]' '[:lower:]')"
if [ -n "$AGENT_BIN_SHA256" ]; then
  if [[ ! "$AGENT_BIN_SHA256" =~ ^[0-9a-f]{64}$ ]]; then
    echo "Error: AGENT_BIN_SHA256 must be a 64-character hex SHA-256 digest." >&2
    exit 1
  fi
  verify_sha256_match "$TMP_BIN" "$AGENT_BIN_SHA256"
  echo "SHA-256 checksum verified (AGENT_BIN_SHA256)."
elif [ "$AGENT_BIN_URL" = "$DEFAULT_AGENT_BIN_URL" ] || [ -n "$AGENT_CHECKSUMS_URL" ]; then
  CHECKSUMS_URL="${AGENT_CHECKSUMS_URL:-${URL_NO_QUERY%/*}/checksums-sha256.txt}"
  if ! download_file "$CHECKSUMS_URL" "$TMP_SUMS" || [ ! -s "$TMP_SUMS" ]; then
    echo "Error: failed to download checksums file from ${CHECKSUMS_URL} (fail-closed)." >&2
    exit 1
  fi
  EXPECTED_SHA256="$(extract_checksum_from_file "$TMP_SUMS" "$ASSET_NAME")"
  if [ -z "$EXPECTED_SHA256" ] && [ "$ASSET_NAME" != "$DEFAULT_ASSET_NAME" ]; then
    EXPECTED_SHA256="$(extract_checksum_from_file "$TMP_SUMS" "$DEFAULT_ASSET_NAME")"
  fi
  if [ -z "$EXPECTED_SHA256" ]; then
    echo "Error: no SHA-256 entry found for ${ASSET_NAME} in ${CHECKSUMS_URL} (fail-closed)." >&2
    exit 1
  fi
  verify_sha256_match "$TMP_BIN" "$EXPECTED_SHA256"
  echo "SHA-256 checksum verified (${CHECKSUMS_URL})."
else
  SIBLING_CHECKSUMS_URL="${URL_NO_QUERY%/*}/checksums-sha256.txt"
  if download_file "$SIBLING_CHECKSUMS_URL" "$TMP_SUMS" 2>/dev/null && [ -s "$TMP_SUMS" ]; then
    EXPECTED_SHA256="$(extract_checksum_from_file "$TMP_SUMS" "$ASSET_NAME")"
    if [ -z "$EXPECTED_SHA256" ] && [ "$ASSET_NAME" != "$DEFAULT_ASSET_NAME" ]; then
      EXPECTED_SHA256="$(extract_checksum_from_file "$TMP_SUMS" "$DEFAULT_ASSET_NAME")"
    fi
    if [ -n "$EXPECTED_SHA256" ]; then
      verify_sha256_match "$TMP_BIN" "$EXPECTED_SHA256"
      echo "SHA-256 checksum verified (${SIBLING_CHECKSUMS_URL})."
    else
      echo "[WARN] No matching entry for ${ASSET_NAME} in ${SIBLING_CHECKSUMS_URL}; skipping SHA-256 verification for custom AGENT_BIN_URL. Set AGENT_BIN_SHA256 for strict verification." >&2
    fi
  else
    echo "[WARN] Sibling checksums-sha256.txt unavailable at ${SIBLING_CHECKSUMS_URL}; skipping SHA-256 verification for custom AGENT_BIN_URL. Set AGENT_BIN_SHA256 for strict verification." >&2
  fi
fi

verify_elf64_arch "$TMP_BIN" "$ARCH"
chmod 0755 "$TMP_BIN"
if ! "$TMP_BIN" --version >/dev/null 2>&1 && ! "$TMP_BIN" --help >/dev/null 2>&1; then
  echo "Error: downloaded xray-agent binary failed pre-stop smoke test (--version / --help)." >&2
  exit 1
fi

if [ -f "$BIN_PATH" ]; then
  BACKUP_BIN="$(mktemp /tmp/xray-agent-backup.XXXXXX)"
  cp -p "$BIN_PATH" "$BACKUP_BIN"
fi

if systemctl is-active --quiet xray-agent 2>/dev/null; then
  systemctl stop xray-agent
fi
if ! install -m 0755 "$TMP_BIN" /usr/local/bin/xray-agent; then
  echo "Error: failed to install new xray-agent binary." >&2
  rollback_agent
  exit 1
fi

install -d -m 0750 /etc/xray-agent /var/lib/xray-agent
(
  umask 077
  cat >/etc/xray-agent/agent.env <<XRAY_AGENT_ENV_EOF
MASTER_URL=${MASTER_URL}
AGENT_TOKEN=${NODE_TOKEN}
XRAY_AGENT_ENV_EOF
)
chmod 0600 /etc/xray-agent/agent.env

cat >/etc/systemd/system/xray-agent.service <<XRAY_AGENT_SERVICE_EOF
[Unit]
Description=Xray Panel Thin Agent
After=network-online.target xray.service
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=/etc/xray-agent/agent.env
ExecStart=/usr/local/bin/xray-agent --spool-dir /var/lib/xray-agent --interval 60s
Restart=always
RestartSec=5s

[Install]
WantedBy=multi-user.target
XRAY_AGENT_SERVICE_EOF

chmod 0644 /etc/systemd/system/xray-agent.service
systemctl daemon-reload
systemctl enable xray-agent.service
if ! systemctl restart xray-agent.service; then
  rollback_agent
  echo "Error: failed to restart xray-agent.service." >&2
  exit 1
fi
sleep 1
if ! systemctl is-active --quiet xray-agent.service; then
  rollback_agent
  echo "Error: xray-agent.service is not active after restart; rolled back." >&2
  exit 1
fi
`

	return script, nil
}

// HandleAgentSync processes agent heartbeat metrics, idempotent traffic batches, and hash-short-circuited sync payloads.
func (s *NodeService) HandleAgentSync(ctx context.Context, nodeID uint, req *domain.AgentSyncRequest) (*domain.AgentSyncResponse, error) {
	if req == nil {
		req = &domain.AgentSyncRequest{}
	}

	node, err := s.nodeRepo.GetByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if !node.Enabled {
		return nil, domain.ErrForbidden
	}

	if req.TrafficBatch != nil && strings.TrimSpace(req.TrafficBatch.BatchID) != "" {
		date := time.Now().Format("2006-01-02")
		applied, affectedUsers, err := s.nodeRepo.ApplyNodeTrafficBatch(ctx, nodeID, req.TrafficBatch, date)
		if err != nil {
			return nil, fmt.Errorf("apply node traffic batch failed: %w", err)
		}
		if applied {
			for _, u := range affectedUsers {
				if !u.IsActive() {
					// A user crossed quota on this batch; invalidate user snapshots immediately so this response drops them
					// without wiping cached structural hashes.
					s.InvalidateUsers()
					break
				}
			}
		}
	}

	now := time.Now()
	if err := s.nodeRepo.UpdateHeartbeat(ctx, nodeID, req, now); err != nil {
		return nil, fmt.Errorf("update node heartbeat failed: %w", err)
	}
	if strings.TrimSpace(req.LastError) != "" {
		slog.Warn("Remote node agent reported sync error",
			slog.Uint64("node_id", uint64(nodeID)),
			slog.String("last_error", req.LastError),
		)
	}
	for i := range req.CommandResults {
		res := req.CommandResults[i]
		if reportErr := s.ReportAgentCommandResult(ctx, nodeID, &res); reportErr != nil && !errors.Is(reportErr, domain.ErrNotFound) {
			slog.Warn("Failed to record agent fallback command result",
				slog.Uint64("node_id", uint64(nodeID)),
				slog.String("command_id", res.ID),
				slog.String("error", reportErr.Error()),
			)
		}
	}

	// Re-read latest node after batch & heartbeat increments so quota evaluation sees updated cycle counters.
	latestNode, err := s.nodeRepo.GetByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	latestNode.RefreshComputed(now)

	oldState := latestNode.DesiredState
	if oldState == "" {
		oldState = domain.NodeStateActive
	}
	desiredState := oldState
	usedBytes := latestNode.CycleUsedBytes
	_, drainPct, breakPct := latestNode.EffectiveThresholds()

	if latestNode.TrafficLimitBytes > 0 && latestNode.AutoStateReason != domain.AutoReasonManual {
		switch {
		case domain.ReachedQuotaThreshold(usedBytes, latestNode.TrafficLimitBytes, breakPct):
			if oldState != domain.NodeStateCircuitBroken {
				if err := s.nodeRepo.UpdateAutoState(ctx, nodeID, domain.NodeStateCircuitBroken, domain.AutoReasonBreakQuota); err != nil {
					return nil, fmt.Errorf("update node auto break state failed: %w", err)
				}
				desiredState = domain.NodeStateCircuitBroken
				latestNode.DesiredState = desiredState
				latestNode.AutoStateReason = domain.AutoReasonBreakQuota
				s.notifyStateChange(ctx, latestNode, oldState, desiredState, domain.AutoReasonBreakQuota)
			}
		case domain.ReachedQuotaThreshold(usedBytes, latestNode.TrafficLimitBytes, drainPct):
			if oldState == domain.NodeStateActive {
				if err := s.nodeRepo.UpdateAutoState(ctx, nodeID, domain.NodeStateDraining, domain.AutoReasonDrainQuota); err != nil {
					return nil, fmt.Errorf("update node auto drain state failed: %w", err)
				}
				desiredState = domain.NodeStateDraining
				latestNode.DesiredState = desiredState
				latestNode.AutoStateReason = domain.AutoReasonDrainQuota
				s.notifyStateChange(ctx, latestNode, oldState, desiredState, domain.AutoReasonDrainQuota)
			}
		}
	}

	snap, err := s.getOrBuildSnapshot(ctx, nodeID)
	if err != nil {
		return nil, err
	}

	configUnchanged := req.ConfigHash != "" && req.ConfigHash == snap.ConfigHash
	usersUnchanged := req.UsersHash != "" && req.UsersHash == snap.UsersHash
	diskConfigStale := req.DiskConfigHash != "" && req.DiskConfigHash != snap.FullConfigHash

	cycleMonth := latestNode.LastResetMonth
	if cycleMonth <= 0 {
		cycleMonth = now.Year()*100 + int(now.Month())
	}

	resp := &domain.AgentSyncResponse{
		OK:              true,
		DesiredState:    desiredState,
		SyncIntervalSec: s.syncIntervalSec,
		ConfigHash:      snap.ConfigHash,
		UsersHash:       snap.UsersHash,
		ConfigUnchanged: configUnchanged,
		UsersUnchanged:  usersUnchanged,
		QuotaPolicy: &domain.AgentQuotaPolicy{
			TrafficLimitBytes: latestNode.TrafficLimitBytes,
			BreakThresholdPct: breakPct,
			CountMode:         latestNode.EffectiveTrafficCountMode(),
			Multiplier:        latestNode.EffectiveMultiplier(),
			CycleUsedBytes:    usedBytes,
			CycleMonth:        cycleMonth,
		},
	}
	if !configUnchanged || diskConfigStale {
		resp.ConfigJSON = snap.ConfigJSON
	}
	if !usersUnchanged {
		resp.Users = snap.Users
	}
	s.mu.Lock()
	resp.Commands = s.popPendingCommandsLocked(nodeID, s.nowLocked())
	s.mu.Unlock()

	return resp, nil
}

func detachedFlightContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(ctx), defaultSnapshotBuildTimeout)
}

func waitSingleflight[T any](ctx context.Context, ch <-chan singleflight.Result) (T, error) {
	var zero T
	if ctx == nil {
		res := <-ch
		if res.Err != nil {
			return zero, res.Err
		}
		val, ok := res.Val.(T)
		if !ok {
			return zero, fmt.Errorf("unexpected singleflight result type %T", res.Val)
		}
		return val, nil
	}
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return zero, res.Err
		}
		val, ok := res.Val.(T)
		if !ok {
			return zero, fmt.Errorf("unexpected singleflight result type %T", res.Val)
		}
		return val, nil
	}
}

func prepareNodeCompileInputs(
	node *domain.Node,
	nodeInbounds []domain.Inbound,
	relaySources []RelayOutboundSource,
) ([]domain.Outbound, *domain.RoutingConfig, *domain.DNSConfig, []domain.StaticInboundClient, error) {
	outbounds, err := parseNodeOutbounds(node.OutboundsJSON, false)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("parse node %d outbounds failed: %w", node.ID, err)
	}
	rawRouting, err := parseNodeRouting(node.RoutingJSON)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("parse node %d routing failed: %w", node.ID, err)
	}
	routing, err := normalizeNodeRouting(rawRouting, nodeInbounds)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("normalize node %d routing failed: %w", node.ID, err)
	}
	dns, err := parseNodeDNS(node.DNSJSON)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("parse node %d dns failed: %w", node.ID, err)
	}
	var staticClients []domain.StaticInboundClient
	if len(relaySources) > 0 {
		staticClients = extractStaticRelayClientsFromSources(node, nodeInbounds, relaySources)
	}
	return outbounds, routing, dns, staticClients, nil
}

func (s *NodeService) loadNodeAndRelaySources(ctx context.Context, nodeID uint, needRelaySources bool) (*domain.Node, []RelayOutboundSource, error) {
	if !needRelaySources {
		node, err := s.nodeRepo.GetByID(ctx, nodeID)
		if err != nil {
			return nil, nil, fmt.Errorf("load node %d failed: %w", nodeID, err)
		}
		return node, nil, nil
	}

	allNodes, err := s.nodeRepo.ListAll(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load nodes for node %d failed: %w", nodeID, err)
	}
	var targetNode *domain.Node
	for i := range allNodes {
		if allNodes[i].ID == nodeID {
			n := allNodes[i]
			targetNode = &n
			break
		}
	}
	if targetNode == nil {
		return nil, nil, fmt.Errorf("load node %d failed: %w", nodeID, domain.ErrNotFound)
	}

	var localOutbounds []domain.Outbound
	if s.localOutboundsProvider != nil {
		localOutbounds, err = s.localOutboundsProvider(ctx)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, nil, fmt.Errorf("load local outbounds for node %d relay injection failed: %w", nodeID, err)
		}
		if errors.Is(err, domain.ErrNotFound) {
			localOutbounds = nil
		}
	}
	return targetNode, collectAllRelayOutboundSources(localOutbounds, allNodes), nil
}

func (s *NodeService) getOrBuildStructuralHashPreparsed(
	ctx context.Context,
	nodeID uint,
	startStructEpoch uint64,
	startNodeEpoch uint64,
	nodeInbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	staticClients []domain.StaticInboundClient,
) (string, error) {
	if s.compiler == nil {
		return "", fmt.Errorf("remote node compiler is not configured")
	}

	s.mu.RLock()
	if h, ok := s.structuralHashes[nodeID]; ok && s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
		s.mu.RUnlock()
		return h, nil
	}
	s.mu.RUnlock()

	flightKey := fmt.Sprintf("%d:%d:%d", nodeID, startStructEpoch, startNodeEpoch)
	ch := s.hashFlight.DoChan(flightKey, func() (any, error) {
		s.mu.RLock()
		if h, ok := s.structuralHashes[nodeID]; ok && s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.mu.RUnlock()
			return h, nil
		}
		s.mu.RUnlock()

		structuralBytes, err := s.compiler.CompileRemoteNodeFullToJSON(nodeInbounds, outbounds, routing, dns, nil, staticClients)
		if err != nil {
			return "", fmt.Errorf("compile structural config for node %d failed: %w", nodeID, err)
		}
		hash := sha256HexBytes(structuralBytes)

		s.mu.Lock()
		if s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.structuralHashes[nodeID] = hash
		}
		s.mu.Unlock()
		return hash, nil
	})
	return waitSingleflight[string](ctx, ch)
}

func (s *NodeService) getOrBuildStructuralHashWithInputs(
	ctx context.Context,
	node *domain.Node,
	nodeInbounds []domain.Inbound,
	relaySources []RelayOutboundSource,
	startStructEpoch uint64,
	startNodeEpoch uint64,
) (string, error) {
	if s.compiler == nil {
		return "", fmt.Errorf("remote node compiler is not configured")
	}
	if node == nil {
		return "", fmt.Errorf("node is nil")
	}

	s.mu.RLock()
	if h, ok := s.structuralHashes[node.ID]; ok && s.structuralEpoch == startStructEpoch && s.nodeEpochs[node.ID] == startNodeEpoch {
		s.mu.RUnlock()
		return h, nil
	}
	s.mu.RUnlock()

	outbounds, routing, dns, staticClients, err := prepareNodeCompileInputs(node, nodeInbounds, relaySources)
	if err != nil {
		return "", err
	}
	return s.getOrBuildStructuralHashPreparsed(
		ctx,
		node.ID,
		startStructEpoch,
		startNodeEpoch,
		nodeInbounds,
		outbounds,
		routing,
		dns,
		staticClients,
	)
}

func (s *NodeService) getOrBuildStructuralHash(ctx context.Context, nodeID uint) (string, error) {
	if s.compiler == nil {
		return "", fmt.Errorf("remote node compiler is not configured")
	}

	s.mu.RLock()
	if h, ok := s.structuralHashes[nodeID]; ok {
		s.mu.RUnlock()
		return h, nil
	}
	if snap, ok := s.snapshots[nodeID]; ok && snap != nil && snap.ConfigHash != "" {
		s.mu.RUnlock()
		return snap.ConfigHash, nil
	}
	startStructEpoch := s.structuralEpoch
	startNodeEpoch := s.nodeEpochs[nodeID]
	s.mu.RUnlock()

	flightKey := fmt.Sprintf("%d:%d:%d", nodeID, startStructEpoch, startNodeEpoch)
	ch := s.hashFlight.DoChan(flightKey, func() (any, error) {
		s.mu.RLock()
		if h, ok := s.structuralHashes[nodeID]; ok && s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.mu.RUnlock()
			return h, nil
		}
		s.mu.RUnlock()

		flightCtx, cancel := detachedFlightContext(ctx)
		defer cancel()

		var nodeInbounds []domain.Inbound
		var err error
		if s.inboundRepo != nil {
			nodeInbounds, err = s.inboundRepo.FindByNodeID(flightCtx, nodeID)
			if err != nil {
				return "", fmt.Errorf("load node %d inbounds failed: %w", nodeID, err)
			}
		}

		node, relaySources, err := s.loadNodeAndRelaySources(flightCtx, nodeID, len(nodeInbounds) > 0)
		if err != nil {
			return "", err
		}

		outbounds, routing, dns, staticClients, err := prepareNodeCompileInputs(node, nodeInbounds, relaySources)
		if err != nil {
			return "", err
		}

		structuralBytes, err := s.compiler.CompileRemoteNodeFullToJSON(nodeInbounds, outbounds, routing, dns, nil, staticClients)
		if err != nil {
			return "", fmt.Errorf("compile structural config for node %d failed: %w", nodeID, err)
		}
		hash := sha256HexBytes(structuralBytes)

		s.mu.Lock()
		if s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.structuralHashes[nodeID] = hash
		}
		s.mu.Unlock()
		return hash, nil
	})
	return waitSingleflight[string](ctx, ch)
}

func (s *NodeService) getOrBuildSnapshot(ctx context.Context, nodeID uint) (*cachedNodeSnapshot, error) {
	s.mu.RLock()
	if snap, ok := s.snapshots[nodeID]; ok {
		s.mu.RUnlock()
		return snap, nil
	}
	startGlobalEpoch := s.globalEpoch
	startStructEpoch := s.structuralEpoch
	startNodeEpoch := s.nodeEpochs[nodeID]
	s.mu.RUnlock()

	if s.compiler == nil {
		return nil, fmt.Errorf("remote node compiler is not configured")
	}

	flightKey := fmt.Sprintf("%d:%d:%d", nodeID, startGlobalEpoch, startNodeEpoch)
	ch := s.snapshotFlight.DoChan(flightKey, func() (any, error) {
		s.mu.RLock()
		if snap, ok := s.snapshots[nodeID]; ok && s.globalEpoch == startGlobalEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.mu.RUnlock()
			return snap, nil
		}
		s.mu.RUnlock()

		flightCtx, cancel := detachedFlightContext(ctx)
		defer cancel()

		var nodeInbounds []domain.Inbound
		var err error
		if s.inboundRepo != nil {
			nodeInbounds, err = s.inboundRepo.FindByNodeID(flightCtx, nodeID)
			if err != nil {
				return nil, fmt.Errorf("load node %d inbounds failed: %w", nodeID, err)
			}
		}

		var allUsers []domain.User
		if s.userRepo != nil {
			allUsers, err = s.userRepo.ListAll(flightCtx)
			if err != nil {
				return nil, fmt.Errorf("load users for node %d snapshot failed: %w", nodeID, err)
			}
		}

		node, relaySources, err := s.loadNodeAndRelaySources(flightCtx, nodeID, len(nodeInbounds) > 0)
		if err != nil {
			return nil, err
		}

		outbounds, routing, dns, staticClients, err := prepareNodeCompileInputs(node, nodeInbounds, relaySources)
		if err != nil {
			return nil, err
		}

		// ConfigHash covers structural node/inbound settings, custom node config, and static relay clients (excluding dynamic users)
		// so user mutations trigger gRPC AddUser/RemoveUser without restarting Xray.
		configHash, err := s.getOrBuildStructuralHashPreparsed(
			flightCtx,
			nodeID,
			startStructEpoch,
			startNodeEpoch,
			nodeInbounds,
			outbounds,
			routing,
			dns,
			staticClients,
		)
		if err != nil {
			return nil, err
		}

		fullConfigBytes, err := s.compiler.CompileRemoteNodeFullToJSON(nodeInbounds, outbounds, routing, dns, allUsers, staticClients)
		if err != nil {
			return nil, fmt.Errorf("compile full config for node %d failed: %w", nodeID, err)
		}
		syncUsers, err := s.compiler.BuildRemoteNodeUsers(nodeInbounds, allUsers)
		if err != nil {
			return nil, fmt.Errorf("build sync users for node %d failed: %w", nodeID, err)
		}
		usersBytes, err := json.Marshal(syncUsers)
		if err != nil {
			return nil, fmt.Errorf("marshal sync users for node %d failed: %w", nodeID, err)
		}

		snap := &cachedNodeSnapshot{
			ConfigHash:     configHash,
			FullConfigHash: sha256HexBytes(fullConfigBytes),
			UsersHash:      sha256HexBytes(usersBytes),
			ConfigJSON:     string(fullConfigBytes),
			Users:          syncUsers,
		}

		s.mu.Lock()
		if s.globalEpoch == startGlobalEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.snapshots[nodeID] = snap
		}
		if s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.structuralHashes[nodeID] = configHash
		}
		s.mu.Unlock()

		return snap, nil
	})

	return waitSingleflight[*cachedNodeSnapshot](ctx, ch)
}

func isValidRemoteLogService(service string) bool {
	return service == "xray" || service == "xray-agent"
}

func remoteLogCacheKey(nodeID uint, service string) string {
	return fmt.Sprintf("%d:%s", nodeID, service)
}

func commandDedupKey(cmdType string, nodeID uint, service string) string {
	if cmdType == domain.NodeCommandTypeLogTail {
		return fmt.Sprintf("%s:%d:%s", cmdType, nodeID, service)
	}
	return fmt.Sprintf("%s:%d", cmdType, nodeID)
}

func isActiveCommandStatus(status string) bool {
	return status == domain.NodeCommandStatusQueued || status == domain.NodeCommandStatusDispatched
}

func isTerminalCommandStatus(status string) bool {
	return status == domain.NodeCommandStatusSucceeded ||
		status == domain.NodeCommandStatusFailed ||
		status == domain.NodeCommandStatusExpired
}

func nonNilLines(lines []string) []string {
	if lines == nil {
		return []string{}
	}
	out := make([]string, len(lines))
	copy(out, lines)
	return out
}

func tailLines(lines []string, maxLines int) []string {
	if len(lines) == 0 {
		return []string{}
	}
	if maxLines <= 0 || len(lines) <= maxLines {
		out := make([]string, len(lines))
		copy(out, lines)
		return out
	}
	out := make([]string, maxLines)
	copy(out, lines[len(lines)-maxLines:])
	return out
}

func formatUnixRFC3339(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

func generateCommandID(now time.Time) string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("cmd-%d", now.UnixNano())
	}
	return fmt.Sprintf("cmd-%d-%s", now.UnixNano(), hex.EncodeToString(buf))
}

func (s *NodeService) effectiveCommandTTLsLocked() (time.Duration, time.Duration) {
	cmdTTL := s.commandTTL
	if cmdTTL <= 0 {
		cmdTTL = defaultNodeCommandTTL
	}
	resTTL := s.commandResultTTL
	if resTTL <= 0 {
		resTTL = defaultNodeCommandResultTTL
	}
	return cmdTTL, resTTL
}

func (s *NodeService) pruneExpiredCommandsLocked(now time.Time) {
	cmdTTL, resTTL := s.effectiveCommandTTLsLocked()
	for id, rec := range s.commands {
		if rec == nil {
			delete(s.commands, id)
			continue
		}
		if isActiveCommandStatus(rec.Status) && now.Sub(rec.CreatedAt) > cmdTTL {
			rec.Status = domain.NodeCommandStatusExpired
			rec.UpdatedAt = now
			rec.Error = "command timed out waiting for agent"
			key := commandDedupKey(rec.Command.Type, rec.NodeID, rec.Command.Service)
			if s.activeCmdByKey[key] == id {
				delete(s.activeCmdByKey, key)
			}
		}
		if isTerminalCommandStatus(rec.Status) && now.Sub(rec.UpdatedAt) > resTTL {
			delete(s.commands, id)
		}
	}
	for key, id := range s.activeCmdByKey {
		rec, ok := s.commands[id]
		if !ok || rec == nil || !isActiveCommandStatus(rec.Status) {
			delete(s.activeCmdByKey, key)
		}
	}
}

func (s *NodeService) purgeNodeMemoryState(nodeID uint) {
	if s == nil || nodeID == 0 {
		return
	}
	logPrefix := fmt.Sprintf("%d:", nodeID)
	s.mu.Lock()
	s.nodeEpochs[nodeID]++
	delete(s.snapshots, nodeID)
	delete(s.structuralHashes, nodeID)
	for id, rec := range s.commands {
		if rec == nil || rec.NodeID == nodeID {
			delete(s.commands, id)
		}
	}
	for key, id := range s.activeCmdByKey {
		if _, exists := s.commands[id]; !exists {
			delete(s.activeCmdByKey, key)
		}
	}
	for cacheKey := range s.logCache {
		if strings.HasPrefix(cacheKey, logPrefix) {
			delete(s.logCache, cacheKey)
		}
	}
	s.mu.Unlock()
}

// RequestNodeLogs returns cached remote logs when valid, or enqueues/reuses an async log_tail command immediately.
func (s *NodeService) RequestNodeLogs(
	ctx context.Context,
	nodeID uint,
	svcName string,
	lines int,
	forceRefresh bool,
) (*RemoteNodeLogsResponse, error) {
	if nodeID == 0 {
		return nil, fmt.Errorf("%w: nodeId must be > 0", domain.ErrInvalidInput)
	}
	svc := strings.TrimSpace(svcName)
	if svc == "" {
		svc = "xray"
	}
	if !isValidRemoteLogService(svc) {
		return nil, fmt.Errorf("%w: unsupported log service %q (allowed: xray, xray-agent)", domain.ErrInvalidInput, svc)
	}
	if lines <= 0 {
		lines = 100
	}
	if lines > 1000 {
		lines = 1000
	}

	if _, err := s.nodeRepo.GetByID(ctx, nodeID); err != nil {
		return nil, err
	}

	cacheKey := remoteLogCacheKey(nodeID, svc)
	dedupKey := commandDedupKey(domain.NodeCommandTypeLogTail, nodeID, svc)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	if !forceRefresh {
		if cached, ok := s.logCache[cacheKey]; ok && now.Sub(cached.CachedAt) <= defaultRemoteLogCacheTTL && cached.RequestedLines >= lines {
			return &RemoteNodeLogsResponse{
				NodeID:      nodeID,
				Service:     svc,
				Lines:       tailLines(cached.Lines, lines),
				Cached:      true,
				Pending:     false,
				CollectedAt: formatUnixRFC3339(cached.CollectedAtUnix),
				Error:       cached.Error,
			}, nil
		}
	}

	if activeID, ok := s.activeCmdByKey[dedupKey]; ok {
		if rec, exists := s.commands[activeID]; exists && isActiveCommandStatus(rec.Status) {
			if rec.Status == domain.NodeCommandStatusQueued && rec.Command.Lines < lines {
				rec.Command.Lines = lines
				rec.UpdatedAt = now
			}
			return &RemoteNodeLogsResponse{
				NodeID:    nodeID,
				Service:   svc,
				Lines:     []string{},
				Cached:    false,
				Pending:   true,
				CommandID: rec.ID,
				Status:    rec.Status,
			}, nil
		}
	}

	s.cmdSeq++
	cmdID := generateCommandID(now)
	rec := &nodeCommandRecord{
		Seq:    s.cmdSeq,
		ID:     cmdID,
		NodeID: nodeID,
		Command: domain.AgentCommand{
			ID:      cmdID,
			Type:    domain.NodeCommandTypeLogTail,
			Service: svc,
			Lines:   lines,
		},
		Status:    domain.NodeCommandStatusQueued,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.commands[cmdID] = rec
	s.activeCmdByKey[dedupKey] = cmdID

	return &RemoteNodeLogsResponse{
		NodeID:    nodeID,
		Service:   svc,
		Lines:     []string{},
		Cached:    false,
		Pending:   true,
		CommandID: rec.ID,
		Status:    rec.Status,
	}, nil
}

// RequestNodeGeoUpdate enqueues or reuses an async geodata_update command for a remote node and returns immediately.
func (s *NodeService) RequestNodeGeoUpdate(ctx context.Context, nodeID uint) (*RemoteGeoUpdateResponse, error) {
	if nodeID == 0 {
		return nil, fmt.Errorf("%w: nodeId must be > 0", domain.ErrInvalidInput)
	}
	if _, err := s.nodeRepo.GetByID(ctx, nodeID); err != nil {
		return nil, err
	}

	dedupKey := commandDedupKey(domain.NodeCommandTypeGeoDataUpdate, nodeID, "")

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	if activeID, ok := s.activeCmdByKey[dedupKey]; ok {
		if rec, exists := s.commands[activeID]; exists && isActiveCommandStatus(rec.Status) {
			return &RemoteGeoUpdateResponse{
				NodeID:    nodeID,
				Pending:   true,
				CommandID: rec.ID,
				Status:    rec.Status,
			}, nil
		}
	}

	s.cmdSeq++
	cmdID := generateCommandID(now)
	rec := &nodeCommandRecord{
		Seq:    s.cmdSeq,
		ID:     cmdID,
		NodeID: nodeID,
		Command: domain.AgentCommand{
			ID:   cmdID,
			Type: domain.NodeCommandTypeGeoDataUpdate,
		},
		Status:    domain.NodeCommandStatusQueued,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.commands[cmdID] = rec
	s.activeCmdByKey[dedupKey] = cmdID

	return &RemoteGeoUpdateResponse{
		NodeID:    nodeID,
		Pending:   true,
		CommandID: rec.ID,
		Status:    rec.Status,
	}, nil
}

func (s *NodeService) popPendingCommandsLocked(nodeID uint, now time.Time) []domain.AgentCommand {
	s.pruneExpiredCommandsLocked(now)

	var pending []*nodeCommandRecord
	for _, rec := range s.commands {
		if rec != nil && rec.NodeID == nodeID && rec.Status == domain.NodeCommandStatusQueued {
			pending = append(pending, rec)
		}
	}
	if len(pending) == 0 {
		return nil
	}

	sort.Slice(pending, func(i, j int) bool {
		if pending[i].CreatedAt.Equal(pending[j].CreatedAt) {
			return pending[i].Seq < pending[j].Seq
		}
		return pending[i].CreatedAt.Before(pending[j].CreatedAt)
	})

	cmds := make([]domain.AgentCommand, 0, len(pending))
	for _, rec := range pending {
		rec.Status = domain.NodeCommandStatusDispatched
		rec.UpdatedAt = now
		cmds = append(cmds, rec.Command)
	}
	return cmds
}

// ReportAgentCommandResult records the terminal execution result reported by an authenticated node agent.
func (s *NodeService) ReportAgentCommandResult(_ context.Context, nodeID uint, res *domain.AgentCommandResult) error {
	if nodeID == 0 || res == nil || strings.TrimSpace(res.ID) == "" {
		return fmt.Errorf("%w: valid nodeId and command id are required", domain.ErrInvalidInput)
	}
	cmdID := strings.TrimSpace(res.ID)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	rec, ok := s.commands[cmdID]
	if !ok || rec == nil || rec.NodeID != nodeID {
		return domain.ErrNotFound
	}
	if isTerminalCommandStatus(rec.Status) {
		return nil
	}

	status := strings.TrimSpace(res.Status)
	if status != domain.NodeCommandStatusSucceeded && status != domain.NodeCommandStatusFailed {
		status = domain.NodeCommandStatusFailed
	}

	rec.Status = status
	rec.Error = res.Error
	rec.UpdatedAt = now

	dedupKey := commandDedupKey(rec.Command.Type, rec.NodeID, rec.Command.Service)
	if s.activeCmdByKey[dedupKey] == rec.ID {
		delete(s.activeCmdByKey, dedupKey)
	}

	if status == domain.NodeCommandStatusSucceeded {
		switch rec.Command.Type {
		case domain.NodeCommandTypeLogTail:
			svc := strings.TrimSpace(res.Service)
			if svc == "" {
				svc = rec.Command.Service
			}
			collectedAt := res.CollectedAtUnix
			if collectedAt <= 0 {
				collectedAt = now.Unix()
			}
			linesCopy := nonNilLines(res.Lines)
			rec.LogResult = &NodeLogCommandResult{
				Service:     svc,
				Lines:       linesCopy,
				CollectedAt: formatUnixRFC3339(collectedAt),
			}
			if isValidRemoteLogService(svc) {
				reqLines := rec.Command.Lines
				if reqLines <= 0 {
					reqLines = len(linesCopy)
				}
				s.logCache[remoteLogCacheKey(nodeID, svc)] = &cachedRemoteLog{
					Service:         svc,
					Lines:           nonNilLines(linesCopy),
					RequestedLines:  reqLines,
					Error:           "",
					CollectedAtUnix: collectedAt,
					CachedAt:        now,
				}
			}
		case domain.NodeCommandTypeGeoDataUpdate:
			updatedAt := res.UpdatedAtUnix
			if updatedAt <= 0 {
				updatedAt = now.Unix()
			}
			rec.GeoResult = &NodeGeoCommandResult{
				GeoIPSize:   res.GeoIPSize,
				GeoSiteSize: res.GeoSiteSize,
				DurationMs:  res.DurationMs,
				UpdatedAt:   formatUnixRFC3339(updatedAt),
			}
		}
	}

	return nil
}

// GetNodeCommandStatus returns a read-only snapshot of an async node command scoped strictly to nodeID.
func (s *NodeService) GetNodeCommandStatus(_ context.Context, nodeID uint, commandID string) (*NodeCommandSnapshot, error) {
	if nodeID == 0 || strings.TrimSpace(commandID) == "" {
		return nil, fmt.Errorf("%w: valid nodeId and commandId are required", domain.ErrInvalidInput)
	}
	cmdID := strings.TrimSpace(commandID)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneExpiredCommandsLocked(s.nowLocked())

	rec, ok := s.commands[cmdID]
	if !ok || rec == nil || rec.NodeID != nodeID {
		return nil, domain.ErrNotFound
	}

	snap := &NodeCommandSnapshot{
		ID:        rec.ID,
		NodeID:    rec.NodeID,
		Type:      rec.Command.Type,
		Status:    rec.Status,
		CreatedAt: rec.CreatedAt,
		UpdatedAt: rec.UpdatedAt,
		Error:     rec.Error,
	}
	if rec.LogResult != nil {
		snap.LogResult = &NodeLogCommandResult{
			Service:     rec.LogResult.Service,
			Lines:       nonNilLines(rec.LogResult.Lines),
			CollectedAt: rec.LogResult.CollectedAt,
		}
	}
	if rec.GeoResult != nil {
		geoCopy := *rec.GeoResult
		snap.GeoResult = &geoCopy
	}
	return snap, nil
}

func parseNodeOutbounds(raw string, withDefaults bool) ([]domain.Outbound, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if !withDefaults {
			return nil, nil
		}
		return []domain.Outbound{
			{Tag: "direct", Protocol: "freedom"},
			{Tag: "block", Protocol: "blackhole"},
		}, nil
	}
	var outbounds []domain.Outbound
	if err := json.Unmarshal([]byte(trimmed), &outbounds); err != nil {
		return nil, err
	}
	return outbounds, nil
}

func parseNodeRouting(raw string) (*domain.RoutingConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var cfg domain.RoutingConfig
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func parseNodeDNS(raw string) (*domain.DNSConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var cfg domain.DNSConfig
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func normalizeHostForMatch(host string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	return strings.TrimSpace(h)
}

type outboundTargetEndpoint struct {
	Protocol string
	Address  string
	Port     int
	CredID   string
	Flow     string
}

func extractOutboundTargetEndpoints(ob domain.Outbound) []outboundTargetEndpoint {
	proto := strings.ToLower(strings.TrimSpace(ob.Protocol))
	settingsStr := strings.TrimSpace(ob.SettingsJSON)
	if settingsStr == "" || settingsStr == "{}" || settingsStr == "null" {
		return nil
	}

	var settings struct {
		Address string `json:"address"`
		Port    int    `json:"port"`
		Vnext   []struct {
			Address string `json:"address"`
			Port    int    `json:"port"`
			Users   []struct {
				ID   string `json:"id"`
				Flow string `json:"flow"`
			} `json:"users"`
		} `json:"vnext"`
		Servers []struct {
			Address  string `json:"address"`
			Port     int    `json:"port"`
			Password string `json:"password"`
		} `json:"servers"`
	}
	if err := json.Unmarshal([]byte(settingsStr), &settings); err != nil {
		return nil
	}

	var endpoints []outboundTargetEndpoint
	switch proto {
	case "vless", "vmess":
		for _, v := range settings.Vnext {
			addr := normalizeHostForMatch(v.Address)
			if addr == "" {
				continue
			}
			var credID, flow string
			if len(v.Users) > 0 {
				credID = strings.TrimSpace(v.Users[0].ID)
				if proto == "vless" {
					flow = strings.TrimSpace(v.Users[0].Flow)
					if strings.EqualFold(flow, "none") {
						flow = ""
					}
				}
			}
			endpoints = append(endpoints, outboundTargetEndpoint{
				Protocol: proto,
				Address:  addr,
				Port:     v.Port,
				CredID:   credID,
				Flow:     flow,
			})
		}
	case "trojan", "shadowsocks", "socks", "http":
		for _, srv := range settings.Servers {
			addr := normalizeHostForMatch(srv.Address)
			if addr == "" {
				continue
			}
			endpoints = append(endpoints, outboundTargetEndpoint{
				Protocol: proto,
				Address:  addr,
				Port:     srv.Port,
				CredID:   strings.TrimSpace(srv.Password),
			})
		}
	default:
		if addr := normalizeHostForMatch(settings.Address); addr != "" {
			endpoints = append(endpoints, outboundTargetEndpoint{
				Protocol: proto,
				Address:  addr,
				Port:     settings.Port,
			})
		}
	}
	return endpoints
}

const localMasterNodeName = "本机 Master"

// RelayOutboundSource associates an outbound with its owning node (0 = local Master, >0 = remote managed node).
type RelayOutboundSource struct {
	SourceNodeID   uint
	SourceNodeName string
	Outbound       domain.Outbound
}

func collectAllRelayOutboundSources(localOutbounds []domain.Outbound, allNodes []domain.Node) []RelayOutboundSource {
	sources := make([]RelayOutboundSource, 0, len(localOutbounds))
	for _, ob := range localOutbounds {
		sources = append(sources, RelayOutboundSource{
			SourceNodeID:   0,
			SourceNodeName: localMasterNodeName,
			Outbound:       ob,
		})
	}
	for _, n := range allNodes {
		if strings.TrimSpace(n.OutboundsJSON) == "" {
			continue
		}
		obs, err := parseNodeOutbounds(n.OutboundsJSON, false)
		if err != nil {
			slog.Warn("Failed to parse remote node outbounds for relay source collection",
				slog.Uint64("source_node_id", uint64(n.ID)),
				slog.String("source_node_name", n.Name),
				slog.String("error", err.Error()),
			)
			continue
		}
		for _, ob := range obs {
			sources = append(sources, RelayOutboundSource{
				SourceNodeID:   n.ID,
				SourceNodeName: n.Name,
				Outbound:       ob,
			})
		}
	}
	return sources
}

// extractStaticRelayClients matches local Master VLESS/VMess/Trojan outbounds pointing to node.Host (or inbound ExternalHost)
// and a remote inbound's Port/ExternalPort, preserving each outbound's exact flow value without synthesizing vision flow.
func extractStaticRelayClients(node *domain.Node, nodeInbounds []domain.Inbound, localOutbounds []domain.Outbound) []domain.StaticInboundClient {
	if len(localOutbounds) == 0 {
		return nil
	}
	sources := make([]RelayOutboundSource, 0, len(localOutbounds))
	for _, ob := range localOutbounds {
		sources = append(sources, RelayOutboundSource{
			SourceNodeID:   0,
			SourceNodeName: localMasterNodeName,
			Outbound:       ob,
		})
	}
	return extractStaticRelayClientsFromSources(node, nodeInbounds, sources)
}

// extractStaticRelayClientsFromSources matches Master and remote VLESS/VMess/Trojan outbounds pointing to targetNode.Host
// or target inbound's ExternalHost and Port/ExternalPort, skipping self-loops and prefixing remote client emails by SourceNodeID.
func extractStaticRelayClientsFromSources(targetNode *domain.Node, targetInbounds []domain.Inbound, sources []RelayOutboundSource) []domain.StaticInboundClient {
	if targetNode == nil || len(targetInbounds) == 0 || len(sources) == 0 {
		return nil
	}
	nodeHost := normalizeHostForMatch(targetNode.Host)

	var result []domain.StaticInboundClient
	for _, src := range sources {
		if src.SourceNodeID > 0 && src.SourceNodeID == targetNode.ID {
			continue
		}
		ob := src.Outbound
		proto := strings.ToLower(strings.TrimSpace(ob.Protocol))
		if proto != "vless" && proto != "vmess" && proto != "trojan" {
			continue
		}
		endpoints := extractOutboundTargetEndpoints(ob)
		if len(endpoints) == 0 {
			continue
		}
		ep := endpoints[0]
		if ep.Address == "" || ep.Port <= 0 || ep.CredID == "" {
			continue
		}

		email := "relay-auto:" + ob.Tag + "@internal"
		if src.SourceNodeID > 0 {
			email = fmt.Sprintf("relay-auto:n%d:%s@internal", src.SourceNodeID, ob.Tag)
		}

		for _, inb := range targetInbounds {
			if !inb.Enabled || inb.Tag == "api" {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(inb.Protocol), proto) {
				continue
			}
			extHost := normalizeHostForMatch(inb.ExternalHost)
			hostMatched := (nodeHost != "" && strings.EqualFold(ep.Address, nodeHost)) ||
				(extHost != "" && strings.EqualFold(ep.Address, extHost))
			if !hostMatched {
				continue
			}
			if ep.Port != inb.Port && !(inb.ExternalPort > 0 && ep.Port == inb.ExternalPort) {
				continue
			}
			result = append(result, domain.StaticInboundClient{
				InboundTag: inb.Tag,
				Protocol:   proto,
				ID:         ep.CredID,
				Flow:       ep.Flow,
				Email:      email,
			})
		}
	}

	if len(result) > 1 {
		sort.Slice(result, func(i, j int) bool {
			if result[i].InboundTag != result[j].InboundTag {
				return result[i].InboundTag < result[j].InboundTag
			}
			if result[i].Email != result[j].Email {
				return result[i].Email < result[j].Email
			}
			return result[i].ID < result[j].ID
		})
	}
	return result
}
