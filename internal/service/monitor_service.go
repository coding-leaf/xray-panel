package service

import (
	"context"
	"fmt"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"panel/internal/domain"
)

type DashboardData struct {
	Metrics     *domain.SystemMetrics `json:"metrics"`
	Service     domain.ServiceStatus  `json:"service"`
	UserCount   int                   `json:"userCount"`
	ActiveUsers int                   `json:"activeUsers"`
	Inbounds    []domain.Inbound      `json:"inbounds"`
	TotalUp     int64                 `json:"totalUp"`
	TotalDown   int64                 `json:"totalDown"`
}

// XrayStatusProvider 定义监控服务所需的最小 Xray 状态查询接口 (遵循 ISP 接口隔离原则)
type XrayStatusProvider interface {
	GetServiceStatus(ctx context.Context) (domain.ServiceStatus, error)
	GetVersion(ctx context.Context) (string, error)
}

type MonitorService struct {
	monitor     domain.HostMonitor
	xrayStatus  XrayStatusProvider
	userRepo    domain.UserRepository
	inboundRepo domain.InboundRepository

	cacheMu        sync.RWMutex
	cachedData     *DashboardData
	cacheExpiresAt time.Time
	cacheTTL       time.Duration
	cacheEpoch     uint64
	sf             singleflight.Group
}

func NewMonitorService(
	monitor domain.HostMonitor,
	xrayStatus XrayStatusProvider,
	userRepo domain.UserRepository,
	inboundRepo domain.InboundRepository,
) *MonitorService {
	return &MonitorService{
		monitor:     monitor,
		xrayStatus:  xrayStatus,
		userRepo:    userRepo,
		inboundRepo: inboundRepo,
		cacheTTL:    2 * time.Second,
	}
}

// InvalidateCache 主动失效当前 Dashboard 快照缓存
func (s *MonitorService) InvalidateCache() {
	s.cacheMu.Lock()
	s.cacheEpoch++
	s.cachedData = nil
	s.cacheExpiresAt = time.Time{}
	s.cacheMu.Unlock()
	s.sf.Forget("dashboard")
}

// SetCacheTTL 自定义 Dashboard 快照缓存有效时长 (默认 2 秒)
func (s *MonitorService) SetCacheTTL(ttl time.Duration) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	s.cacheTTL = ttl
}

func (s *MonitorService) GetDashboardData(ctx context.Context) (*DashboardData, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	now := time.Now()

	// 1. 快速读锁检查缓存
	s.cacheMu.RLock()
	if s.cachedData != nil && now.Before(s.cacheExpiresAt) {
		res := *s.cachedData
		s.cacheMu.RUnlock()
		return &res, nil
	}
	s.cacheMu.RUnlock()

	// 2. 锁外 singleflight 聚合防惊群，临界区仅读写指针与过期时间
	ch := s.sf.DoChan("dashboard", func() (interface{}, error) {
		s.cacheMu.RLock()
		nowCheck := time.Now()
		if s.cachedData != nil && nowCheck.Before(s.cacheExpiresAt) {
			res := *s.cachedData
			s.cacheMu.RUnlock()
			return &res, nil
		}
		startEpoch := s.cacheEpoch
		s.cacheMu.RUnlock()

		loadCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()

		metrics, err := s.monitor.GetSystemMetrics(loadCtx)
		if err != nil {
			metrics = &domain.SystemMetrics{}
		}

		serviceStatus, _ := s.xrayStatus.GetServiceStatus(loadCtx)
		xrayVer, _ := s.xrayStatus.GetVersion(loadCtx)
		metrics.XrayRunning = serviceStatus.Active
		metrics.XrayVersion = xrayVer

		var userCount, activeCount int
		if qRepo, ok := s.userRepo.(domain.UserQueryRepository); ok {
			stats, err := qRepo.GetDashboardStats(loadCtx, nowCheck.UnixMilli())
			if err != nil {
				return nil, fmt.Errorf("query user stats for dashboard failed: %w", err)
			}
			userCount = int(stats.TotalUsers)
			activeCount = int(stats.ActiveUsers)
		} else {
			users, err := s.userRepo.ListAll(loadCtx)
			if err != nil {
				return nil, fmt.Errorf("list users for dashboard failed: %w", err)
			}
			userCount = len(users)
			for _, u := range users {
				if u.IsActive() {
					activeCount++
				}
			}
		}

		inbounds, err := s.inboundRepo.ListAll(loadCtx)
		if err != nil {
			return nil, fmt.Errorf("list inbounds for dashboard failed: %w", err)
		}

		var totalUp, totalDown int64
		if iqRepo, ok := s.inboundRepo.(domain.InboundQueryRepository); ok {
			summary, sumErr := iqRepo.GetDashboardTrafficSummary(loadCtx)
			if sumErr != nil {
				return nil, fmt.Errorf("query inbound traffic summary for dashboard failed: %w", sumErr)
			}
			totalUp = summary.TotalUp
			totalDown = summary.TotalDown
		} else {
			for _, in := range inbounds {
				if in.Tag == "api" {
					continue
				}
				totalUp += in.UpBytes
				totalDown += in.DownBytes
			}
		}

		data := &DashboardData{
			Metrics:     metrics,
			Service:     serviceStatus,
			UserCount:   userCount,
			ActiveUsers: activeCount,
			Inbounds:    inbounds,
			TotalUp:     totalUp,
			TotalDown:   totalDown,
		}

		s.cacheMu.Lock()
		if s.cacheEpoch == startEpoch {
			ttl := s.cacheTTL
			if ttl <= 0 {
				ttl = 2 * time.Second
			}
			s.cachedData = data
			s.cacheExpiresAt = time.Now().Add(ttl)
		}
		s.cacheMu.Unlock()

		ret := *data
		return &ret, nil
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		data, ok := res.Val.(*DashboardData)
		if !ok || data == nil {
			return nil, fmt.Errorf("invalid dashboard snapshot type")
		}
		ret := *data
		return &ret, nil
	}
}

func (s *MonitorService) GetServiceStatus(ctx context.Context) (domain.ServiceStatus, string, error) {
	serviceStatus, err := s.xrayStatus.GetServiceStatus(ctx)
	xrayVer, _ := s.xrayStatus.GetVersion(ctx)
	return serviceStatus, xrayVer, err
}
