package service

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"panel/internal/agent"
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

// NodeOnlineIPReporter ingests validated per-node user online IP snapshots and handles node removal.
type NodeOnlineIPReporter interface {
	ReportRemoteNodeOnlineIPs(nodeID uint, byEmail map[string][]string, ttl time.Duration)
	RemoveNodeOnlineIPs(nodeID uint)
}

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

type cachedOutboundRTT struct {
	Results  []domain.OutboundProbeResult
	ProbedAt time.Time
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
	ID               string                       `json:"id"`
	NodeID           uint                         `json:"nodeId"`
	Type             string                       `json:"type"`
	Status           string                       `json:"status"`
	CreatedAt        time.Time                    `json:"createdAt"`
	UpdatedAt        time.Time                    `json:"updatedAt"`
	Error            string                       `json:"error,omitempty"`
	LogResult        *NodeLogCommandResult        `json:"logResult,omitempty"`
	GeoResult        *NodeGeoCommandResult        `json:"geoResult,omitempty"`
	PreviousVersion  string                       `json:"previousVersion,omitempty"`
	NewVersion       string                       `json:"newVersion,omitempty"`
	AppliedSHA256    string                       `json:"appliedSha256,omitempty"`
	RestartScheduled bool                         `json:"restartScheduled,omitempty"`
	ProbeResults     []domain.OutboundProbeResult `json:"probeResults,omitempty"`
}

type nodeCommandRecord struct {
	Seq              uint64
	ID               string
	NodeID           uint
	Command          domain.AgentCommand
	Status           string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Error            string
	LogResult        *NodeLogCommandResult
	GeoResult        *NodeGeoCommandResult
	PreviousVersion  string
	NewVersion       string
	AppliedSHA256    string
	RestartScheduled bool
	ProbeResults     []domain.OutboundProbeResult
}

// NodeService manages remote direct-connect nodes, tokens, sync snapshots, and traffic ingestion.
type NodeService struct {
	nodeRepo               domain.NodeRepository
	inboundRepo            domain.InboundRepository
	userRepo               domain.UserRepository
	compiler               RemoteNodeCompiler
	stateNotifier          NodeStateChangeCallback
	onlineIPReporter       NodeOnlineIPReporter
	rttProber              agent.OutboundRTTProber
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
	rttCache         map[uint]*cachedOutboundRTT

	// Singleflight groups are strictly accessed outside mu (never hold mu across Do/DoChan).
	snapshotFlight singleflight.Group
	hashFlight     singleflight.Group

	// Dedicated leaf lock for agent token snapshot cache (never nested with mu or ConfigService.mu).
	authCacheMu    sync.RWMutex
	authCache      map[string]domain.Node
	authCacheAt    time.Time
	authCacheDirty bool
	authCacheEpoch uint64
	authNowFn      func() time.Time
	authFlight     singleflight.Group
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
		rttProber:        agent.NewRTTProber(),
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
		rttCache:         make(map[uint]*cachedOutboundRTT),
	}
}

// WithStateChangeNotifier injects a callback invoked on automatic node quota state transitions.
func (s *NodeService) WithStateChangeNotifier(fn NodeStateChangeCallback) *NodeService {
	s.stateNotifier = fn
	return s
}

// WithOnlineIPReporter injects a reporter receiving validated per-node user online IP snapshots.
func (s *NodeService) WithOnlineIPReporter(r NodeOnlineIPReporter) *NodeService {
	s.onlineIPReporter = r
	return s
}

// WithRTTProber overrides the Master-side OutboundRTTProber (primarily for deterministic testing).
func (s *NodeService) WithRTTProber(p agent.OutboundRTTProber) *NodeService {
	if p != nil {
		s.rttProber = p
	}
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
