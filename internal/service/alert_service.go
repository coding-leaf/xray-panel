package service

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"html"
	"log/slog"
	"os"
	"strings"
	"time"

	"panel/internal/domain"
	"panel/internal/pkg/cache"
	"panel/internal/pkg/logger"
)

type CertificateInspector interface {
	GetCertificatePaths() []string
}

type certInfo struct {
	DomainName string
	DaysLeft   int
	NotAfter   time.Time
	Path       string
}

type AlertService struct {
	notifier  domain.Notifier
	userRepo  domain.UserRepository
	nodeRepo  domain.NodeRepository
	monitor   domain.HostMonitor
	configMgr CertificateInspector
	cache     *cache.Cache[bool]
}

func NewAlertService(notifier domain.Notifier, userRepo domain.UserRepository, monitor domain.HostMonitor, configMgr CertificateInspector) *AlertService {
	return &AlertService{
		notifier:  notifier,
		userRepo:  userRepo,
		monitor:   monitor,
		configMgr: configMgr,
		cache:     cache.New[bool](24*time.Hour, 1*time.Hour),
	}
}

// WithNodeQuota injects the node repository for monthly quota warnings and depletion forecasting.
func (s *AlertService) WithNodeQuota(nodeRepo domain.NodeRepository) *AlertService {
	s.nodeRepo = nodeRepo
	return s
}

// sendDebouncedAlert suppresses duplicate notifications within cooldown using s.cache.
// It logs a warning when send fails and only records the cooldown key on success.
func (s *AlertService) sendDebouncedAlert(
	ctx context.Context,
	cacheKey string,
	cooldown time.Duration,
	send func() error,
	warnMsg string,
	attrs ...any,
) error {
	if _, found := s.cache.Get(cacheKey); found {
		return nil
	}
	if err := send(); err != nil {
		attrs = append(attrs, slog.String("error", err.Error()))
		logger.FromContext(ctx).Warn(warnMsg, attrs...)
		return err
	}
	s.cache.Set(cacheKey, true, cooldown)
	return nil
}

func (s *AlertService) CheckTrafficQuotas(ctx context.Context) error {
	var (
		users []domain.User
		err   error
	)
	if qRepo, ok := s.userRepo.(domain.UserQueryRepository); ok {
		users, err = qRepo.ListQuotaAlertCandidates(ctx)
	} else {
		users, err = s.userRepo.ListAll(ctx)
	}
	if err != nil {
		return err
	}

	for _, u := range users {
		if u.TotalBytes <= 0 || !u.Enabled {
			continue
		}
		used := u.UpBytes + u.DownBytes
		ratio := float64(used) / float64(u.TotalBytes)

		// 达到 80% 或 100% 触发告警
		if ratio >= 0.8 {
			alert := domain.TrafficAlert{
				Email:      u.Email,
				UsedBytes:  used,
				TotalBytes: u.TotalBytes,
				UsageRatio: ratio,
			}
			_ = s.sendDebouncedAlert(
				ctx,
				fmt.Sprintf("traffic_alert:%s", u.Email),
				24*time.Hour,
				func() error { return s.notifier.SendTrafficAlert(ctx, alert) },
				"Send traffic alert failed",
				slog.String("email", u.Email),
			)
		}
	}
	return nil
}

func (s *AlertService) CheckSystemLoad(ctx context.Context) error {
	metrics, err := s.monitor.GetSystemMetrics(ctx)
	if err != nil {
		return err
	}

	checks := []struct {
		triggered bool
		key       string
		metricLog string
		alert     domain.SystemAlert
	}{
		{
			triggered: metrics.CPUUsagePercent > 90.0,
			key:       "system_alert:cpu",
			metricLog: "cpu",
			alert: domain.SystemAlert{
				Metric:      "CPU 使用率",
				CurrentVal:  metrics.CPUUsagePercent,
				Threshold:   90.0,
				Description: "CPU 负载过高，可能存在异常进程消耗",
			},
		},
		{
			triggered: metrics.MemoryUsagePct > 90.0,
			key:       "system_alert:memory",
			metricLog: "memory",
			alert: domain.SystemAlert{
				Metric:      "内存占用率",
				CurrentVal:  metrics.MemoryUsagePct,
				Threshold:   90.0,
				Description: fmt.Sprintf("物理内存占用已达 %.1f%%", metrics.MemoryUsagePct),
			},
		},
		{
			triggered: metrics.DiskUsagePct > 85.0,
			key:       "system_alert:disk",
			metricLog: "disk",
			alert: domain.SystemAlert{
				Metric:      "磁盘占用率",
				CurrentVal:  metrics.DiskUsagePct,
				Threshold:   85.0,
				Description: "磁盘可用空间不足，请及时清理日志或扩容",
			},
		},
	}

	for _, chk := range checks {
		if !chk.triggered {
			continue
		}
		alert := chk.alert
		_ = s.sendDebouncedAlert(
			ctx,
			chk.key,
			1*time.Hour,
			func() error { return s.notifier.SendSystemAlert(ctx, alert) },
			"Send system alert failed",
			slog.String("metric", chk.metricLog),
		)
	}

	return nil
}

func (s *AlertService) CheckCertificates(ctx context.Context) error {
	if s.configMgr == nil {
		return nil
	}
	certPaths := s.configMgr.GetCertificatePaths()
	for _, p := range certPaths {
		info, err := parseCertFile(p)
		if err != nil {
			logger.FromContext(ctx).Warn("Failed to parse certificate file for expiry check",
				slog.String("path", p),
				slog.String("error", err.Error()),
			)
			continue
		}
		// 剩余天数 <= 15 天时触发预警
		if info.DaysLeft <= 15 {
			alert := domain.CertAlert{
				DomainName: info.DomainName,
				DaysLeft:   info.DaysLeft,
				NotAfter:   info.NotAfter.Format("2006-01-02 15:04:05"),
				Path:       info.Path,
			}
			_ = s.sendDebouncedAlert(
				ctx,
				fmt.Sprintf("cert_alert:%s", info.DomainName),
				24*time.Hour,
				func() error { return s.notifier.SendCertAlert(ctx, alert) },
				"Send certificate alert failed",
				slog.String("domain", info.DomainName),
				slog.String("path", info.Path),
			)
		}
	}
	return nil
}

// NotifyRealityAbnormal sends a notification when a Reality domain check yields warning or error,
// with a 24-hour debounce cooldown per (inboundTag, serverName, errorType).
func (s *AlertService) NotifyRealityAbnormal(ctx context.Context, item domain.RealityCheckItem) error {
	if item.Status == domain.RealityStatusOk || item.Status == "" || s.notifier == nil {
		return nil
	}

	statusBadge := "🟠 预警 (Warning)"
	if item.Status == domain.RealityStatusError {
		statusBadge = "🔴 异常 (Error)"
	}

	text := fmt.Sprintf(
		"⚠️ <b>Reality 域名合规性告警</b>\n\n"+
			"🏷️ <b>入站标签:</b> <code>%s</code>\n"+
			"🌐 <b>目标域名:</b> <code>%s</code>\n"+
			"🚨 <b>错误类型:</b> %s\n"+
			"📊 <b>健康状态:</b> %s\n"+
			"📝 <b>详细描述:</b> %s\n"+
			"⏰ <b>检测时间:</b> %s",
		item.InboundTag,
		item.ServerName,
		item.ErrorType,
		statusBadge,
		item.Details,
		time.Now().Format("2006-01-02 15:04:05"),
	)

	return s.sendDebouncedAlert(
		ctx,
		fmt.Sprintf("reality_alert:%s:%s:%s", item.InboundTag, item.ServerName, item.ErrorType),
		24*time.Hour,
		func() error { return s.notifier.SendMessage(ctx, text) },
		"Send reality abnormal alert failed",
		slog.String("inbound_tag", item.InboundTag),
		slog.String("server_name", item.ServerName),
		slog.String("error_type", item.ErrorType),
	)
}

// CheckNodeQuotas checks all enabled quota-limited nodes against their warn threshold with 24h cooldown.
func (s *AlertService) CheckNodeQuotas(ctx context.Context) error {
	return s.CheckNodeQuotasAt(ctx, time.Now())
}

// CheckNodeQuotasAt evaluates node quota warnings and 24h depletion forecasts relative to now.
func (s *AlertService) CheckNodeQuotasAt(ctx context.Context, now time.Time) error {
	if s.nodeRepo == nil || s.notifier == nil {
		return nil
	}

	nodes, err := s.nodeRepo.ListAll(ctx)
	if err != nil {
		return err
	}

	type nodeWarnCandidate struct {
		node     domain.Node
		used     int64
		warnPct  int
		cacheKey string
	}

	defaultCycleMonth := now.Year()*100 + int(now.Month())
	candidates := make([]nodeWarnCandidate, 0)
	forecastNodeIDs := make([]uint, 0)

	for _, n := range nodes {
		if !n.Enabled || n.TrafficLimitBytes <= 0 {
			continue
		}
		used := n.CalcCycleUsedBytes()
		warnPct, _, _ := n.EffectiveThresholds()
		if !domain.ReachedQuotaThreshold(used, n.TrafficLimitBytes, warnPct) {
			continue
		}

		cycleMonth := n.LastResetMonth
		if cycleMonth <= 0 {
			cycleMonth = defaultCycleMonth
		}
		cacheKey := fmt.Sprintf("node_alert:%d:warn:%d", n.ID, cycleMonth)
		if _, found := s.cache.Get(cacheKey); found {
			continue
		}

		candidates = append(candidates, nodeWarnCandidate{
			node:     n,
			used:     used,
			warnPct:  warnPct,
			cacheKey: cacheKey,
		})
		if n.TrafficLimitBytes-used > 0 {
			forecastNodeIDs = append(forecastNodeIDs, n.ID)
		}
	}

	if len(candidates) == 0 {
		return nil
	}

	var dailiesByNode map[uint][]domain.NodeTrafficDaily
	if len(forecastNodeIDs) > 0 {
		if loaded, err := s.nodeRepo.ListRecentDailyTrafficByNodes(ctx, forecastNodeIDs, 2); err == nil {
			dailiesByNode = loaded
		}
	}

	for _, c := range candidates {
		n := c.node
		used := c.used
		warnPct := c.warnPct
		usagePct := float64(used) * 100.0 / float64(n.TrafficLimitBytes)
		forecast := estimateNodeDepletionFromDailies(n, used, dailiesByNode[n.ID], now)
		usedGB := float64(used) / (1024 * 1024 * 1024)
		limitGB := float64(n.TrafficLimitBytes) / (1024 * 1024 * 1024)
		state := n.DesiredState
		if state == "" {
			state = domain.NodeStateActive
		}

		text := fmt.Sprintf(
			"⚠️ <b>节点流量配额预警</b>\n\n"+
				"🖥️ <b>节点:</b> #%d <code>%s</code> (%s)\n"+
				"📊 <b>周期已用:</b> %.2f GB / %.2f GB (%.1f%%, 阈值 %d%%)\n"+
				"🚦 <b>当前状态:</b> <code>%s</code>\n"+
				"⏳ <b>按近24h速率预计剩余:</b> %s",
			n.ID,
			html.EscapeString(n.Name),
			html.EscapeString(n.Region),
			usedGB,
			limitGB,
			usagePct,
			warnPct,
			html.EscapeString(state),
			html.EscapeString(forecast),
		)

		_ = s.sendDebouncedAlert(
			ctx,
			c.cacheKey,
			24*time.Hour,
			func() error { return s.notifier.SendMessage(ctx, text) },
			"Send node quota alert failed",
			slog.Uint64("node_id", uint64(n.ID)),
		)
	}
	return nil
}

func estimateNodeDepletionFromDailies(node domain.Node, usedBytes int64, dailies []domain.NodeTrafficDaily, now time.Time) string {
	remaining := node.TrafficLimitBytes - usedBytes
	if remaining <= 0 {
		return "已耗尽"
	}
	if len(dailies) == 0 {
		return "暂无足够速率样本"
	}

	todayDate := now.Format("2006-01-02")
	yesterdayDate := now.AddDate(0, 0, -1).Format("2006-01-02")
	var todayBytes, yesterdayBytes int64
	for _, d := range dailies {
		up, down := d.XrayUpBytes, d.XrayDownBytes
		if d.NicUpBytes > 0 || d.NicDownBytes > 0 {
			up, down = d.NicUpBytes, d.NicDownBytes
		}
		billable := domain.CalcTrafficByMode(up, down, node.EffectiveTrafficCountMode(), node.EffectiveMultiplier())
		switch d.Date {
		case todayDate:
			todayBytes = billable
		case yesterdayDate:
			yesterdayBytes = billable
		}
	}

	elapsedHours := now.Sub(time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())).Hours()
	var dailyRate float64
	switch {
	case todayBytes > 0 && yesterdayBytes > 0:
		dailyRate = float64(todayBytes) + float64(yesterdayBytes)*((24.0-elapsedHours)/24.0)
	case todayBytes > 0:
		if elapsedHours < 1.0 {
			elapsedHours = 1.0
		}
		dailyRate = float64(todayBytes) * (24.0 / elapsedHours)
	case yesterdayBytes > 0:
		dailyRate = float64(yesterdayBytes)
	}

	if dailyRate <= 0 {
		return "暂无足够速率样本"
	}
	daysLeft := float64(remaining) / dailyRate
	return fmt.Sprintf("约 %.1f 天", daysLeft)
}

// NotifyNodeStateChange sends an immediate Telegram notification for automatic node quota transitions or recovery.
func (s *AlertService) NotifyNodeStateChange(ctx context.Context, node *domain.Node, oldState, newState, reason string) {
	if s == nil || s.notifier == nil || node == nil {
		return
	}

	used := node.CalcCycleUsedBytes()
	usedGB := float64(used) / (1024 * 1024 * 1024)
	limitStr := "无限制"
	pctStr := "-"
	if node.TrafficLimitBytes > 0 {
		limitGB := float64(node.TrafficLimitBytes) / (1024 * 1024 * 1024)
		limitStr = fmt.Sprintf("%.2f GB", limitGB)
		pctStr = fmt.Sprintf("%.1f%%", float64(used)*100.0/float64(node.TrafficLimitBytes))
	}

	title := "🔔 <b>节点状态自动变更</b>"
	switch newState {
	case domain.NodeStateCircuitBroken:
		title = "🔴 <b>节点触发自动硬熔断 (停止业务入站)</b>"
	case domain.NodeStateDraining:
		title = "🟠 <b>节点触发自动软摘流 (停止新订阅分发)</b>"
	case domain.NodeStateActive:
		title = "🟢 <b>节点配额重置并自动恢复</b>"
	}

	text := fmt.Sprintf(
		"%s\n\n"+
			"🖥️ <b>节点:</b> #%d <code>%s</code>\n"+
			"🔄 <b>状态流转:</b> <code>%s</code> → <code>%s</code>\n"+
			"📊 <b>周期用量:</b> %.2f GB / %s (%s)\n"+
			"📝 <b>触发原因:</b> <code>%s</code>",
		title,
		node.ID,
		html.EscapeString(node.Name),
		html.EscapeString(oldState),
		html.EscapeString(newState),
		usedGB,
		limitStr,
		pctStr,
		html.EscapeString(reason),
	)

	if err := s.notifier.SendMessage(ctx, text); err != nil {
		logger.FromContext(ctx).Warn("Send node state change notification failed",
			slog.Uint64("node_id", uint64(node.ID)),
			slog.String("new_state", newState),
			slog.String("error", err.Error()),
		)
	}
}

type ipLimitDirectNotifier interface {
	SendIPLimitAlert(ctx context.Context, alert domain.IPLimitAlert) error
	SendIPLimitRecovered(ctx context.Context, email string) error
}

// NotifyIPLimitViolation sends a Telegram alert when a user exceeds their IPLimit,
// guarded by a per-user debounce cooldown to prevent notification floods.
func (s *AlertService) NotifyIPLimitViolation(ctx context.Context, alert domain.IPLimitAlert, cooldown time.Duration) error {
	if s == nil || s.notifier == nil {
		return nil
	}
	if cooldown <= 0 {
		cooldown = time.Duration(domain.IPLimitDefaultAlertCooldownMinutes) * time.Minute
	}

	return s.sendDebouncedAlert(
		ctx,
		fmt.Sprintf("ip_limit_alert:%s", alert.Email),
		cooldown,
		func() error {
			if direct, ok := s.notifier.(ipLimitDirectNotifier); ok {
				return direct.SendIPLimitAlert(ctx, alert)
			}
			title := "⚠️ <b>用户并发 IP 超限告警</b>"
			actionText := "仅告警（未自动限流）"
			if alert.AutoSuspended {
				title = "🚫 <b>用户并发 IP 超限 · 已临时限流</b>"
				actionText = fmt.Sprintf("已临时限流 %d 分钟（到期自动恢复）", alert.SuspendMinutes)
			}
			escapedIPs := make([]string, 0, len(alert.OnlineIPs))
			for i, ip := range alert.OnlineIPs {
				if i >= 10 {
					escapedIPs = append(escapedIPs, fmt.Sprintf("... 等共 %d 个 IP", alert.OnlineIPCount))
					break
				}
				escapedIPs = append(escapedIPs, html.EscapeString(ip))
			}
			ipList := "-"
			if len(escapedIPs) > 0 {
				ipList = strings.Join(escapedIPs, ", ")
			}
			text := fmt.Sprintf(
				"%s\n\n"+
					"👤 <b>用户:</b> <code>%s</code>\n"+
					"🌐 <b>在线 IP 数:</b> %d / 上限 %d\n"+
					"📡 <b>活跃 IP:</b> <code>%s</code>\n"+
					"🛡️ <b>处置动作:</b> %s",
				title,
				html.EscapeString(alert.Email),
				alert.OnlineIPCount,
				alert.IPLimit,
				ipList,
				html.EscapeString(actionText),
			)
			return s.notifier.SendMessage(ctx, text)
		},
		"Send IP limit violation alert failed",
		slog.String("email", alert.Email),
	)
}

// NotifyIPLimitRecovered sends a concise HTML-escaped recovery notice when a temporary IP suspension expires.
func (s *AlertService) NotifyIPLimitRecovered(ctx context.Context, email string) error {
	if s == nil || s.notifier == nil {
		return nil
	}
	var err error
	if direct, ok := s.notifier.(ipLimitDirectNotifier); ok {
		err = direct.SendIPLimitRecovered(ctx, email)
	} else {
		text := fmt.Sprintf(
			"🟢 <b>用户 IP 限流冷却已结束</b>\n\n"+
				"👤 <b>用户:</b> <code>%s</code>\n"+
				"✅ <b>状态:</b> 已自动恢复节点访问权限",
			html.EscapeString(email),
		)
		err = s.notifier.SendMessage(ctx, text)
	}
	if err != nil {
		logger.FromContext(ctx).Warn("Send IP limit recovery notification failed",
			slog.String("email", email),
			slog.String("error", err.Error()),
		)
		return err
	}
	return nil
}

func parseCertFile(certPath string) (*certInfo, error) {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return nil, fmt.Errorf("read cert file failed: %w", err)
	}

	block, _ := pem.Decode(data)
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block from %s", certPath)
	}

	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse x509 cert failed: %w", err)
	}

	domainName := cert.Subject.CommonName
	if len(cert.DNSNames) > 0 {
		domainName = strings.Join(cert.DNSNames, ", ")
	}

	daysLeft := int(time.Until(cert.NotAfter).Hours() / 24)

	return &certInfo{
		DomainName: domainName,
		DaysLeft:   daysLeft,
		NotAfter:   cert.NotAfter,
		Path:       certPath,
	}, nil
}
