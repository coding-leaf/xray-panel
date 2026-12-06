package service

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"panel/internal/domain"
	"panel/internal/pkg/logger"
	"panel/internal/pkg/safego"
)

// RealityMonitorService handles periodic and on-demand health inspections for Reality disguise domains.
type RealityMonitorService struct {
	inboundRepo  domain.InboundRepository
	prober       domain.RealityProber
	alertService *AlertService
	mu           sync.RWMutex
	cachedStatus domain.RealitySummaryStatus
}

// NewRealityMonitorService creates a new RealityMonitorService.
func NewRealityMonitorService(
	inboundRepo domain.InboundRepository,
	prober domain.RealityProber,
	alertService *AlertService,
) *RealityMonitorService {
	return &RealityMonitorService{
		inboundRepo:  inboundRepo,
		prober:       prober,
		alertService: alertService,
		cachedStatus: domain.RealitySummaryStatus{
			Items: []domain.RealityCheckItem{},
		},
	}
}

// GetStatus returns the cached Reality check summary in sub-millisecond read lock time.
func (s *RealityMonitorService) GetStatus() domain.RealitySummaryStatus {
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := s.cachedStatus
	if res.Items != nil {
		items := make([]domain.RealityCheckItem, len(res.Items))
		copy(items, res.Items)
		res.Items = items
	} else {
		res.Items = []domain.RealityCheckItem{}
	}
	return res
}

type realityTask struct {
	inboundID  uint
	inboundTag string
	dest       string
	port       int
	serverName string
}

// CheckAll inspects all Reality inbound configurations, probes destinations with limited concurrency,
// updates the in-memory cache, and dispatches alerts for abnormal items.
func (s *RealityMonitorService) CheckAll(ctx context.Context) (domain.RealitySummaryStatus, error) {
	if s.inboundRepo == nil {
		return s.GetStatus(), nil
	}

	inbounds, err := s.inboundRepo.ListAll(ctx)
	if err != nil {
		return s.GetStatus(), fmt.Errorf("list all inbounds failed: %w", err)
	}

	// 1. 纯解析提取所有待探测的 Reality 任务
	var tasks []realityTask
	for _, in := range inbounds {
		dest, port, serverNames, isReality := domain.ExtractRealityTargets(&in)
		if !isReality || dest == "" || len(serverNames) == 0 {
			continue
		}
		for _, sn := range serverNames {
			tasks = append(tasks, realityTask{
				inboundID:  in.ID,
				inboundTag: in.Tag,
				dest:       dest,
				port:       port,
				serverName: sn,
			})
		}
	}

	now := time.Now()
	if len(tasks) == 0 {
		emptySummary := domain.RealitySummaryStatus{
			TotalChecked: 0,
			TotalCount:   0,
			OkCount:      0,
			WarningCount: 0,
			ErrorCount:   0,
			Items:        []domain.RealityCheckItem{},
			LastCheckAt:  now,
			CheckedAt:    now,
		}
		s.mu.Lock()
		s.cachedStatus = emptySummary
		s.mu.Unlock()
		return emptySummary, nil
	}

	// 2. 固定并发 Worker 池 (最大 5 并发，避免按任务数全量 spawn goroutine)
	const maxConcurrency = 5
	results := make([]domain.RealityCheckItem, len(tasks))
	workers := maxConcurrency
	if len(tasks) < workers {
		workers = len(tasks)
	}

	var nextIdx atomic.Int64
	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		safego.Go("reality-probe-worker", func() {
			defer wg.Done()
			for {
				idx := int(nextIdx.Add(1) - 1)
				if idx >= len(tasks) {
					return
				}
				task := tasks[idx]
				if err := ctx.Err(); err != nil {
					results[idx] = domain.BuildRealityCheckItem(
						task.inboundID,
						task.inboundTag,
						task.dest,
						task.port,
						task.serverName,
						domain.RealityStatusError,
						domain.ErrTypeTCPUnreachable,
						fmt.Sprintf("探测因上下文取消终止: %v", err),
						0,
						"",
						nil,
						false,
						0,
						now,
					)
					continue
				}

				var probeRes *domain.RealityProbeResult
				var probeErr error
				if s.prober != nil {
					probeRes, probeErr = s.prober.Probe(ctx, task.dest, task.port, task.serverName)
				}
				if probeRes == nil {
					probeRes = &domain.RealityProbeResult{
						TCPError: probeErr,
						Headers:  make(http.Header),
					}
				} else if probeRes.TCPError == nil && probeErr != nil {
					probeRes.TCPError = probeErr
				}

				status, errType, details := domain.EvaluateRealityProbeInput(domain.RealityProbeInput{
					TCPError:      probeRes.TCPError,
					TLSVersion:    probeRes.TLSVersion,
					CurveID:       probeRes.CurveID,
					ALPN:          probeRes.ALPN,
					Cert:          probeRes.Cert,
					CertVerifyErr: probeRes.CertVerifyErr,
					StatusCode:    probeRes.StatusCode,
					Location:      probeRes.Location,
					Headers:       probeRes.Headers,
					Dest:          task.dest,
					ServerName:    task.serverName,
				}, now)

				isCDN := errType == domain.ErrTypeCDNDetected
				item := domain.BuildRealityCheckItem(
					task.inboundID,
					task.inboundTag,
					task.dest,
					task.port,
					task.serverName,
					status,
					errType,
					details,
					probeRes.TLSVersion,
					probeRes.ALPN,
					probeRes.Cert,
					isCDN,
					probeRes.LatencyMs,
					now,
				)

				if (item.Status == domain.RealityStatusWarning || item.Status == domain.RealityStatusError) && s.alertService != nil {
					if err := s.alertService.NotifyRealityAbnormal(ctx, item); err != nil {
						logger.FromContext(ctx).Warn("Notify reality abnormal failed",
							slog.String("inbound", item.InboundTag),
							slog.String("server_name", item.ServerName),
							slog.String("error", err.Error()),
						)
					}
				}

				results[idx] = item
			}
		})
	}

	wg.Wait()

	// 3. 统计结果聚合
	var okCount, warningCount, errorCount int
	for _, it := range results {
		switch it.Status {
		case domain.RealityStatusOk:
			okCount++
		case domain.RealityStatusWarning:
			warningCount++
		case domain.RealityStatusError:
			errorCount++
		}
	}

	summary := domain.RealitySummaryStatus{
		TotalChecked: len(results),
		TotalCount:   len(results),
		OkCount:      okCount,
		WarningCount: warningCount,
		ErrorCount:   errorCount,
		Items:        results,
		LastCheckAt:  now,
		CheckedAt:    now,
	}

	s.mu.Lock()
	s.cachedStatus = summary
	s.mu.Unlock()

	return summary, nil
}
