package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"panel/internal/domain"
	"panel/internal/protocol"
)

type ServiceSupervisor interface {
	Reload(ctx context.Context) error
	Restart(ctx context.Context) error
	GetStatus(ctx context.Context) (domain.ServiceStatus, error)
}

type ConfigStorage interface {
	ReadRawConfig() ([]byte, error)
	WriteConfig(ctx context.Context, rawJSON []byte) error
	ValidateConfig(ctx context.Context, rawJSON []byte) error
}

type ConfigCompiler interface {
	CompileToJSON(inbounds []domain.Inbound, outbounds []domain.Outbound, routing *domain.RoutingConfig, dns *domain.DNSConfig, users []domain.User) ([]byte, error)
	CompileRemoteNodeFullToJSON(
		inbounds []domain.Inbound,
		outbounds []domain.Outbound,
		routing *domain.RoutingConfig,
		dns *domain.DNSConfig,
		users []domain.User,
		staticClients []domain.StaticInboundClient,
	) ([]byte, error)
}

const defaultInboundProbeCacheTTL = 2 * time.Second

type inboundProbeCacheEntry struct {
	latencyMs int64
	isAlive   bool
	expiresAt time.Time
}

type ConfigService struct {
	mu            sync.RWMutex
	configMgr     ConfigStorage
	supervisor    ServiceSupervisor
	inboundRepo   domain.InboundRepository
	userRepo      domain.UserRepository
	snapshotRepo  domain.ConfigSnapshotRepository
	compiler      ConfigCompiler
	nodeRepo      domain.NodeRepository
	nodeCacheInv  NodeCacheInvalidator
	probeCacheMu  sync.RWMutex
	probeCacheTTL time.Duration
	probeCache    map[string]inboundProbeCacheEntry
	probeEpoch    uint64
}

func NewConfigService(
	configMgr ConfigStorage,
	supervisor ServiceSupervisor,
	inboundRepo domain.InboundRepository,
	userRepo domain.UserRepository,
	snapshotRepo domain.ConfigSnapshotRepository,
	compiler ...ConfigCompiler,
) *ConfigService {
	var c ConfigCompiler
	if len(compiler) > 0 && compiler[0] != nil {
		c = compiler[0]
	}
	return &ConfigService{
		configMgr:     configMgr,
		supervisor:    supervisor,
		inboundRepo:   inboundRepo,
		userRepo:      userRepo,
		snapshotRepo:  snapshotRepo,
		compiler:      c,
		probeCacheTTL: defaultInboundProbeCacheTTL,
	}
}

// SetProbeCacheTTL configures the TTL for local TCP inbound port probes (<=0 disables caching).
func (s *ConfigService) SetProbeCacheTTL(ttl time.Duration) {
	s.probeCacheMu.Lock()
	s.probeCacheTTL = ttl
	s.probeCache = nil
	s.probeEpoch++
	s.probeCacheMu.Unlock()
}

// InvalidateProbeCache clears cached local inbound port probe snapshots.
func (s *ConfigService) InvalidateProbeCache() {
	s.probeCacheMu.Lock()
	s.probeCache = nil
	s.probeEpoch++
	s.probeCacheMu.Unlock()
}

// WithNodeCacheInvalidator 链式注入节点同步缓存失效器
func (s *ConfigService) WithNodeCacheInvalidator(inv NodeCacheInvalidator) *ConfigService {
	s.nodeCacheInv = inv
	return s
}

// WithNodeRepo 链式注入 NodeRepository，用于校验远端入站归属节点是否存在
func (s *ConfigService) WithNodeRepo(repo domain.NodeRepository) *ConfigService {
	s.nodeRepo = repo
	return s
}

func filterLocalInbounds(inbounds []domain.Inbound) []domain.Inbound {
	local := make([]domain.Inbound, 0, len(inbounds))
	for _, ib := range inbounds {
		if ib.NodeID == 0 {
			local = append(local, ib)
		}
	}
	return local
}

func (s *ConfigService) invalidateNodeCache(nodeID uint) {
	if s.nodeCacheInv != nil && nodeID != 0 {
		s.nodeCacheInv.InvalidateNode(nodeID)
	}
}

func (s *ConfigService) invalidateAllNodeCaches() {
	if s.nodeCacheInv != nil {
		s.nodeCacheInv.InvalidateAll()
	}
}

func (s *ConfigService) recordSnapshotWithRaw(ctx context.Context, remark string, oldRaw []byte) {
	if s.snapshotRepo == nil || len(oldRaw) == 0 {
		return
	}
	if saveErr := s.snapshotRepo.Save(ctx, &domain.ConfigSnapshot{
		RawConfig: string(oldRaw),
		Remark:    remark,
		CreatedAt: time.Now(),
	}); saveErr != nil {
		slog.Warn("Failed to save config snapshot before write", slog.String("error", saveErr.Error()))
	}
}

func (s *ConfigService) recordSnapshotBeforeWrite(ctx context.Context, remark string) {
	if s.snapshotRepo == nil || s.configMgr == nil {
		return
	}
	oldRaw, err := s.configMgr.ReadRawConfig()
	if err == nil && len(oldRaw) > 0 {
		s.recordSnapshotWithRaw(ctx, remark, oldRaw)
	}
}

func (s *ConfigService) ListSnapshots(ctx context.Context, limit int) ([]domain.ConfigSnapshot, error) {
	if s.snapshotRepo == nil {
		return []domain.ConfigSnapshot{}, nil
	}
	return s.snapshotRepo.List(ctx, limit)
}

func (s *ConfigService) RollbackSnapshot(ctx context.Context, id uint) error {
	if s.snapshotRepo == nil {
		return fmt.Errorf("snapshot repository not configured")
	}
	snapshot, err := s.snapshotRepo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("snapshot not found: %w", err)
	}

	return s.SaveAndApplyRawConfig(ctx, []byte(snapshot.RawConfig))
}

func (s *ConfigService) compileAndWriteLocked(
	ctx context.Context,
	inbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
	remark string,
	reload bool,
) error {
	return s.compileAndWriteWithRawLocked(ctx, inbounds, outbounds, routing, dns, users, remark, reload, nil, false)
}

func (s *ConfigService) compileAndWriteWithRawLocked(
	ctx context.Context,
	inbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
	remark string,
	reload bool,
	oldRaw []byte,
	hasOldRaw bool,
) error {
	if s.compiler == nil {
		return fmt.Errorf("compiler not configured")
	}
	jsonBytes, err := s.compiler.CompileToJSON(inbounds, outbounds, routing, dns, users)
	if err != nil {
		return fmt.Errorf("compile config failed: %w", err)
	}

	if hasOldRaw {
		s.recordSnapshotWithRaw(ctx, remark, oldRaw)
	} else {
		s.recordSnapshotBeforeWrite(ctx, remark)
	}
	if s.configMgr != nil {
		if err := s.configMgr.WriteConfig(ctx, jsonBytes); err != nil {
			return err
		}
	}
	if reload && s.supervisor != nil {
		err := s.supervisor.Reload(ctx)
		s.InvalidateProbeCache()
		return err
	}
	s.InvalidateProbeCache()
	return nil
}

// recompileLocalConfigLocked loads local Master entities and current disk sections,
// applies an optional section patch, compiles JSON, persists it, and optionally reloads supervisor.
func (s *ConfigService) recompileLocalConfigLocked(
	ctx context.Context,
	remark string,
	reload bool,
	patch func(
		inbounds []domain.Inbound,
		outbounds *[]domain.Outbound,
		routing **domain.RoutingConfig,
		dns **domain.DNSConfig,
		sectionsErr error,
	),
) error {
	return s.recompileLocalConfigWithHookLocked(ctx, remark, reload, nil, patch)
}

func (s *ConfigService) recompileLocalConfigWithHookLocked(
	ctx context.Context,
	remark string,
	reload bool,
	preNormalizeRouting func(*domain.RoutingConfig),
	patch func(
		inbounds []domain.Inbound,
		outbounds *[]domain.Outbound,
		routing **domain.RoutingConfig,
		dns **domain.DNSConfig,
		sectionsErr error,
	),
) error {
	var inbounds []domain.Inbound
	if s.inboundRepo != nil {
		allInbounds, err := s.inboundRepo.ListAll(ctx)
		if err != nil {
			return fmt.Errorf("read inbounds failed, abort saving to protect config: %w", err)
		}
		inbounds = filterLocalInbounds(allInbounds)
	}

	var (
		outbounds []domain.Outbound
		routing   *domain.RoutingConfig
		dns       *domain.DNSConfig
		oldRaw    []byte
	)
	sections, sectionsErr := s.readParsedSectionsWithHookLocked(ctx, inbounds, true, preNormalizeRouting)
	if sectionsErr != nil {
		if !errors.Is(sectionsErr, domain.ErrNotFound) {
			return fmt.Errorf("read config sections failed, abort saving to protect config: %w", sectionsErr)
		}
	} else {
		outbounds = sections.outbounds
		routing = sections.routing
		dns = sections.dns
		oldRaw = sections.rawBytes
	}

	if patch != nil {
		patch(inbounds, &outbounds, &routing, &dns, sectionsErr)
	}

	var users []domain.User
	if s.userRepo != nil {
		var err error
		users, err = s.userRepo.ListAll(ctx)
		if err != nil {
			return fmt.Errorf("read users failed, abort saving to protect config: %w", err)
		}
	}

	return s.compileAndWriteWithRawLocked(ctx, inbounds, outbounds, routing, dns, users, remark, reload, oldRaw, true)
}

// SaveConfigQuietly 核心强类型编译管道：读取所有领域实体 ➔ 编译为合规 JSON ➔ 校验写入 ➔ 静默持久化 (不平滑重载 supervisor)
func (s *ConfigService) SaveConfigQuietly(ctx context.Context, remark string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveConfigQuietlyLocked(ctx, remark)
}

func (s *ConfigService) saveConfigQuietlyLocked(ctx context.Context, remark string) error {
	return s.recompileLocalConfigLocked(ctx, remark, false, func(inbounds []domain.Inbound, _ *[]domain.Outbound, routing **domain.RoutingConfig, _ **domain.DNSConfig, sectionsErr error) {
		if sectionsErr != nil {
			r := &domain.RoutingConfig{DomainStrategy: "IPIfNonMatch"}
			ensureSubRouteRules(r, inbounds)
			*routing = r
		}
	})
}

// RecompileAndApply 核心强类型编译管道：读取所有领域实体 ➔ 编译为合规 JSON ➔ 校验写入 ➔ 平滑重载
func (s *ConfigService) RecompileAndApply(ctx context.Context, remark string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recompileAndApplyLocked(ctx, remark)
}

func (s *ConfigService) recompileAndApplyLocked(ctx context.Context, remark string) error {
	if err := s.saveConfigQuietlyLocked(ctx, remark); err != nil {
		return err
	}

	if s.supervisor != nil {
		err := s.supervisor.Reload(ctx)
		s.InvalidateProbeCache()
		return err
	}
	s.InvalidateProbeCache()
	return nil
}

func (s *ConfigService) RestartService(ctx context.Context) error {
	err := s.supervisor.Restart(ctx)
	s.InvalidateProbeCache()
	return err
}

func (s *ConfigService) GenerateRealityKeyPair() (*protocol.RealityKeyPair, error) {
	return protocol.GenerateRealityKeyPair()
}
