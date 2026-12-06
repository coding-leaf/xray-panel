package cron

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"panel/internal/app"
	"panel/internal/domain"
	"panel/internal/pkg/safego"
	"panel/internal/service"
)

var _ app.Service = (*TrafficSyncJob)(nil)

// XrayTrafficManager 定义定时任务所需的最小 Xray 交互接口 (遵循 ISP 接口隔离原则)
type XrayTrafficManager interface {
	QueryTrafficStats(ctx context.Context, reset bool) ([]domain.TrafficStat, error)
	RemoveUser(ctx context.Context, inboundTag string, email string) error
}

// NodeQuotaCron 定义定时任务所需的节点月度配额重置接口
type NodeQuotaCron interface {
	CheckAndResetMonthlyTraffic(ctx context.Context) error
}

// IPLimitEvaluator 定义定时任务所需的在线 IP 聚合与 IPLimit 巡检接口
type IPLimitEvaluator interface {
	Evaluate(ctx context.Context) error
}

const (
	trafficLogRetentionDays       = 180
	nodeTrafficBatchRetentionDays = 7
)

type TrafficSyncJob struct {
	xrayManager            XrayTrafficManager
	userRepo               domain.UserRepository
	inboundRepo            domain.InboundRepository
	trafficLogRepo         domain.TrafficLogRepository
	nodeBatchRepo          domain.NodeRepository
	alertSvc               *service.AlertService
	userSvc                *service.UserService
	nodeSvc                NodeQuotaCron
	ipLimitSvc             IPLimitEvaluator
	ipLimitInterval        time.Duration
	ticketRepo             domain.TicketRepository
	interval               time.Duration
	pruneMu                sync.Mutex
	lastPruneDate          string
	lastNodeBatchPruneDate string
}

func NewTrafficSyncJob(
	xrayManager XrayTrafficManager,
	userRepo domain.UserRepository,
	inboundRepo domain.InboundRepository,
	trafficLogRepo domain.TrafficLogRepository,
	alertSvc *service.AlertService,
	userSvc *service.UserService,
	ticketRepo domain.TicketRepository,
	interval time.Duration,
) *TrafficSyncJob {
	if interval < 3*time.Second {
		interval = 5 * time.Second
	}
	return &TrafficSyncJob{
		xrayManager:    xrayManager,
		userRepo:       userRepo,
		inboundRepo:    inboundRepo,
		trafficLogRepo: trafficLogRepo,
		alertSvc:       alertSvc,
		userSvc:        userSvc,
		nodeSvc:         nil,
		ipLimitInterval: 15 * time.Second,
		ticketRepo:      ticketRepo,
		interval:       interval,
	}
}

// WithNodeQuotaCron 注入节点月度重置服务（保持原构造签名向后兼容）
func (j *TrafficSyncJob) WithNodeQuotaCron(nodeSvc NodeQuotaCron) *TrafficSyncJob {
	j.nodeSvc = nodeSvc
	return j
}

// WithNodeBatchRepo 注入节点仓储，用于独立于 xrayManager 的每日定时清理过期流量批次去重记录
func (j *TrafficSyncJob) WithNodeBatchRepo(repo domain.NodeRepository) *TrafficSyncJob {
	j.nodeBatchRepo = repo
	return j
}

// WithIPLimitEvaluator 注入并发 IP 限制巡检器（独立于 xrayManager，纯控制面同样生效）
func (j *TrafficSyncJob) WithIPLimitEvaluator(eval IPLimitEvaluator, interval ...time.Duration) *TrafficSyncJob {
	j.ipLimitSvc = eval
	if len(interval) > 0 && interval[0] > 0 {
		j.ipLimitInterval = interval[0]
	}
	return j
}

func (j *TrafficSyncJob) Start(ctx context.Context) error {
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()

	alertTicker := time.NewTicker(5 * time.Minute)
	ticketCleanTicker := time.NewTicker(1 * time.Minute)
	ipLimitInterval := j.ipLimitInterval
	if ipLimitInterval <= 0 {
		ipLimitInterval = 15 * time.Second
	}
	ipLimitTicker := time.NewTicker(ipLimitInterval)

	slog.Info("Traffic sync job started", slog.Duration("interval", j.interval))

	var wg sync.WaitGroup
	alertSem := make(chan struct{}, 1)

	// 1. 独立外部告警与周期维护协程：执行月度流量重置、节点批次表清理、IP 限流巡检与异步有界 Telegram 告警（不依赖 xrayManager）
	wg.Add(1)
	safego.Go("traffic-sync-maintenance", func() {
		defer wg.Done()
		defer alertTicker.Stop()
		defer ticketCleanTicker.Stop()
		defer ipLimitTicker.Stop()

		func() {
			defer safego.Recover("traffic-sync-startup-prune", nil)
			startupPruneCtx, startupPruneCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			j.pruneOldNodeTrafficBatchesIfNeeded(startupPruneCtx, time.Now())
			startupPruneCancel()
		}()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ipLimitTicker.C:
				func() {
					defer safego.Recover("traffic-sync-ip-limit", nil)
					if j.ipLimitSvc != nil {
						ipCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
						if err := j.ipLimitSvc.Evaluate(ipCtx); err != nil && ctx.Err() == nil {
							slog.Warn("Failed to evaluate user IP limit policy", slog.String("error", err.Error()))
						}
						cancel()
					}
				}()
			case <-ticketCleanTicker.C:
				func() {
					defer safego.Recover("traffic-sync-ticket-clean", nil)
					if j.ticketRepo != nil {
						if err := j.ticketRepo.CleanExpired(ctx); err != nil {
							slog.Warn("Failed to clean expired tickets", slog.String("error", err.Error()))
						}
					}
				}()
			case <-alertTicker.C:
				func() {
					defer safego.Recover("traffic-sync-alert-tick", nil)
					j.pruneOldNodeTrafficBatchesIfNeeded(ctx, time.Now())
					if j.userSvc != nil {
						if err := j.userSvc.CheckAndResetMonthlyTraffic(ctx); err != nil {
							slog.Warn("Failed to check and reset monthly traffic", slog.String("error", err.Error()))
						}
					}
					if j.nodeSvc != nil {
						if err := j.nodeSvc.CheckAndResetMonthlyTraffic(ctx); err != nil {
							slog.Warn("Failed to check and reset node monthly traffic", slog.String("error", err.Error()))
						}
					}
					if j.alertSvc != nil {
						select {
						case alertSem <- struct{}{}:
							wg.Add(1)
							safego.Go("traffic-sync-alert-check", func() {
								defer wg.Done()
								defer func() { <-alertSem }()

								alertCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
								defer cancel()
								if err := j.alertSvc.CheckTrafficQuotas(alertCtx); err != nil {
									slog.Warn("Failed to check traffic quotas", slog.String("error", err.Error()))
								}
								if err := j.alertSvc.CheckNodeQuotas(alertCtx); err != nil {
									slog.Warn("Failed to check node quotas", slog.String("error", err.Error()))
								}
								if err := j.alertSvc.CheckSystemLoad(alertCtx); err != nil {
									slog.Warn("Failed to check system load", slog.String("error", err.Error()))
								}
								if err := j.alertSvc.CheckCertificates(alertCtx); err != nil {
									slog.Warn("Failed to check certificates", slog.String("error", err.Error()))
								}
							})
						default:
							slog.Warn("Skipping overlapping periodic alert check while previous run is still active")
						}
					}
				}()
			}
		}
	})

	// 2. 核心流量监控采集循环：基于 time.Ticker 循环采集，收到 ctx.Done() 后执行最后一次数据刷盘
	for {
		select {
		case <-ctx.Done():
			slog.Info("Traffic sync job received stop signal, executing final data flush...")
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			j.syncOnce(flushCtx)
			cancel()

			wg.Wait()
			slog.Info("Traffic sync job stopped gracefully")
			return nil
		case <-ticker.C:
			j.syncOnce(ctx)
		}
	}
}

func (j *TrafficSyncJob) syncOnce(ctx context.Context) {
	defer safego.Recover("traffic-sync-once", nil)
	if j.xrayManager == nil {
		return
	}

	// 查询增量统计数据并重置计数
	stats, err := j.xrayManager.QueryTrafficStats(ctx, true)
	if err != nil {
		slog.Warn("Failed to query Xray traffic stats", slog.String("error", err.Error()))
		return
	}

	today := time.Now().Format("2006-01-02")
	sec := int64(j.interval.Seconds())
	if sec <= 0 {
		sec = 15
	}
	nowMs := time.Now().UnixMilli()

	// 临时聚合本次轮询的速率
	userDeltaUp := make(map[string]int64)
	userDeltaDown := make(map[string]int64)

	// 确保重置 Xray 统计后，数据的写入持久化不受父级 ctx 取消影响，使用独立的超时保护以杜绝数据丢失
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	type trafficDelta struct {
		up   int64
		down int64
	}
	userDeltas := make(map[string]*trafficDelta)
	inboundDeltas := make(map[string]*trafficDelta)

	for _, s := range stats {
		if s.Value <= 0 {
			continue
		}

		if s.Type == domain.TrafficStatTypeUser {
			// 若该用户在最近 6 秒内刚被执行重置，跳过本轮增量累加（过滤重置前的在途残留增量）
			if domain.IsUserRecentlyReset(s.Tag, 6000) {
				continue
			}

			d, ok := userDeltas[s.Tag]
			if !ok {
				d = &trafficDelta{}
				userDeltas[s.Tag] = d
			}
			if s.IsUplink {
				d.up += s.Value
				userDeltaUp[s.Tag] += s.Value
			} else {
				d.down += s.Value
				userDeltaDown[s.Tag] += s.Value
			}
		} else if s.Type == domain.TrafficStatTypeInbound {
			d, ok := inboundDeltas[s.Tag]
			if !ok {
				d = &trafficDelta{}
				inboundDeltas[s.Tag] = d
			}
			if s.IsUplink {
				d.up += s.Value
			} else {
				d.down += s.Value
			}
		}
	}

	// 1. 持久化流量增量：优先使用单一原子事务批量落盘，消除多句独立写入的 fsync 延迟与锁竞争
	batchRepo, hasBatch := j.userRepo.(domain.TrafficBatchRepository)
	if hasBatch {
		uDeltas := make([]domain.UserTrafficDelta, 0, len(userDeltas))
		for email, d := range userDeltas {
			if d.up > 0 || d.down > 0 {
				uDeltas = append(uDeltas, domain.UserTrafficDelta{
					Email: email,
					Up:    d.up,
					Down:  d.down,
				})
			}
		}

		inDeltas := make([]domain.InboundTrafficDelta, 0, len(inboundDeltas))
		for tag, d := range inboundDeltas {
			if d.up > 0 || d.down > 0 {
				inDeltas = append(inDeltas, domain.InboundTrafficDelta{
					Tag:  tag,
					Up:   d.up,
					Down: d.down,
				})
			}
		}

		if len(uDeltas) > 0 || len(inDeltas) > 0 {
			updatedUsers, err := batchRepo.BatchSyncTraffic(writeCtx, uDeltas, inDeltas, today)
			if err != nil {
				slog.Error("Failed to batch sync traffic in single transaction", slog.String("error", err.Error()))
			} else {
				// 检查用户是否处于非活跃状态（禁用、过期或超额），非活跃则立即从 Xray 所有节点剔除
				for _, user := range updatedUsers {
					j.removeInactiveUserFromXray(writeCtx, &user)
				}
			}
		}
	} else {
		// 回退兼容：逐条单句更新 (保证 mock 仓储测试与非批量实现的兼容)
		for email, d := range userDeltas {
			if d.up <= 0 && d.down <= 0 {
				continue
			}

			if j.userRepo != nil {
				if err := j.userRepo.AddTraffic(writeCtx, email, d.up, d.down); err != nil {
					slog.Error("Failed to add user traffic", slog.String("email", email), slog.String("error", err.Error()))
				}
				user, err := j.userRepo.GetByEmail(writeCtx, email)
				if err != nil {
					slog.Warn("Failed to load user after traffic sync", slog.String("email", email), slog.String("error", err.Error()))
				} else if user != nil {
					if j.trafficLogRepo != nil {
						if err := j.trafficLogRepo.RecordTraffic(writeCtx, user.ID, email, d.up, d.down, today); err != nil {
							slog.Warn("Failed to record daily traffic log", slog.String("email", email), slog.String("error", err.Error()))
						}
					}

					// 检查用户是否处于非活跃状态（禁用、过期或超额），非活跃则立即从 Xray 所有节点剔除
					j.removeInactiveUserFromXray(writeCtx, user)
				}
			}
		}

		// 统一持久化入站流量增量
		for tag, d := range inboundDeltas {
			if d.up <= 0 && d.down <= 0 {
				continue
			}
			if j.inboundRepo != nil {
				if err := j.inboundRepo.AddTraffic(writeCtx, tag, d.up, d.down); err != nil {
					slog.Error("Failed to add inbound traffic", slog.String("tag", tag), slog.String("error", err.Error()))
				}
			}
		}
	}

	// 更新速度追踪器：单次原子批量更新，消除逐用户抢占写锁的颠簸
	speedUpdates := make([]domain.UserTrafficDeltaUpdate, 0, len(userDeltaUp)+len(userDeltaDown))
	seenEmails := make(map[string]struct{}, len(userDeltaUp)+len(userDeltaDown))
	for email, up := range userDeltaUp {
		seenEmails[email] = struct{}{}
		speedUpdates = append(speedUpdates, domain.UserTrafficDeltaUpdate{
			Email: email,
			Up:    up,
			Down:  userDeltaDown[email],
		})
	}
	for email, down := range userDeltaDown {
		if _, ok := seenEmails[email]; !ok {
			speedUpdates = append(speedUpdates, domain.UserTrafficDeltaUpdate{
				Email: email,
				Up:    0,
				Down:  down,
			})
		}
	}
	domain.BatchUpdateUserRuntimeSpeeds(speedUpdates, sec, nowMs)

	j.pruneOldTrafficLogsIfNeeded(writeCtx, today)
}

func (j *TrafficSyncJob) removeInactiveUserFromXray(ctx context.Context, user *domain.User) {
	if user == nil || user.IsActive() || j.xrayManager == nil {
		return
	}
	for _, t := range user.GetInboundTagList() {
		if err := j.xrayManager.RemoveUser(ctx, t, user.Email); err != nil {
			if service.IsXrayIgnorableRemoveError(err) {
				slog.Debug("Inactive user already absent from Xray inbound",
					slog.String("inbound", t),
					slog.String("email", user.Email),
					slog.String("error", err.Error()),
				)
				continue
			}
			slog.Warn("Failed to remove inactive user from Xray",
				slog.String("inbound", t),
				slog.String("email", user.Email),
				slog.String("error", err.Error()),
			)
		}
	}
}

func (j *TrafficSyncJob) pruneOldTrafficLogsIfNeeded(ctx context.Context, today string) {
	if j.trafficLogRepo == nil {
		return
	}
	j.pruneMu.Lock()
	defer j.pruneMu.Unlock()
	if j.lastPruneDate == today {
		return
	}
	cutoffDate := time.Now().AddDate(0, 0, -trafficLogRetentionDays).Format("2006-01-02")
	if err := j.trafficLogRepo.PruneBefore(ctx, cutoffDate); err != nil {
		slog.Warn("Failed to prune expired traffic logs", slog.String("cutoff", cutoffDate), slog.Any("error", err))
		return
	}
	j.lastPruneDate = today
}

func (j *TrafficSyncJob) pruneOldNodeTrafficBatchesIfNeeded(ctx context.Context, now time.Time) {
	if j.nodeBatchRepo == nil {
		return
	}
	today := now.Format("2006-01-02")
	j.pruneMu.Lock()
	defer j.pruneMu.Unlock()
	if j.lastNodeBatchPruneDate == today {
		return
	}
	cutoff := now.AddDate(0, 0, -nodeTrafficBatchRetentionDays)
	if err := j.nodeBatchRepo.PruneBatchesBefore(ctx, cutoff); err != nil {
		slog.Warn("Failed to prune expired node traffic batches", slog.Time("cutoff", cutoff), slog.Any("error", err))
		return
	}
	j.lastNodeBatchPruneDate = today
}
