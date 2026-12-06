package service

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"panel/internal/domain"
)

// XrayOnlineIPQuerier queries active online source IPs from local Master Xray gRPC.
type XrayOnlineIPQuerier interface {
	QueryUsersOnlineIPs(ctx context.Context, emails []string) (map[string][]string, error)
}

// IPLimitAlertNotifier delivers concurrent-IP violation and recovery notifications.
type IPLimitAlertNotifier interface {
	NotifyIPLimitViolation(ctx context.Context, alert domain.IPLimitAlert, cooldown time.Duration) error
	NotifyIPLimitRecovered(ctx context.Context, email string) error
}

// UserOnlineIPProvider exposes cluster-wide online IP views and suspension cache sync to UserService/HTTP handlers.
type UserOnlineIPProvider interface {
	GetUserOnlineSnapshot(email string) domain.UserOnlineIPSnapshot
	SnapshotAllOnlineIPs() map[string]domain.UserOnlineIPSnapshot
	RemoveUser(email string)
	SetUserSuspendedUntil(email string, until int64)
	SyncSuspendedUsers(users []domain.User)
}

var (
	_ NodeOnlineIPReporter = (*IPLimitService)(nil)
	_ UserOnlineIPProvider = (*IPLimitService)(nil)
)

// IPLimitService aggregates Master and remote node active IPs, evaluates User.IPLimit policies,
// triggers alerts / optional temporary suspensions, and restores users after cooldown expiration.
type IPLimitService struct {
	tracker       *domain.UserOnlineIPTracker
	userRepo      domain.UserRepository
	settingRepo   domain.SettingRepository
	xrayManager   XrayUserManager
	onlineQuerier XrayOnlineIPQuerier
	nodeCacheInv  NodeCacheInvalidator
	alertNotifier IPLimitAlertNotifier
	auditSvc      *AuditLogService
	nowFn         func() time.Time

	suspendMu     sync.RWMutex
	suspendedMap  map[string]int64
	suspendLoaded bool
}

func NewIPLimitService(
	tracker *domain.UserOnlineIPTracker,
	userRepo domain.UserRepository,
	settingRepo domain.SettingRepository,
	xrayManager XrayUserManager,
	onlineQuerier XrayOnlineIPQuerier,
	nodeCacheInv NodeCacheInvalidator,
	alertNotifier IPLimitAlertNotifier,
	auditSvc *AuditLogService,
) *IPLimitService {
	if tracker == nil {
		tracker = domain.NewUserOnlineIPTracker()
	}
	return &IPLimitService{
		tracker:       tracker,
		userRepo:      userRepo,
		settingRepo:   settingRepo,
		xrayManager:   xrayManager,
		onlineQuerier: onlineQuerier,
		nodeCacheInv:  nodeCacheInv,
		alertNotifier: alertNotifier,
		auditSvc:      auditSvc,
		nowFn:         time.Now,
		suspendedMap:  make(map[string]int64),
	}
}

// WithNowFunc overrides the service and tracker clock for deterministic testing.
func (s *IPLimitService) WithNowFunc(fn func() time.Time) *IPLimitService {
	if fn != nil {
		s.nowFn = fn
		if s.tracker != nil {
			s.tracker.WithNowFunc(fn)
		}
	}
	return s
}

func (s *IPLimitService) now() time.Time {
	if s != nil && s.nowFn != nil {
		return s.nowFn()
	}
	return time.Now()
}

// ReportRemoteNodeOnlineIPs stores validated remote-node user online IP snapshots with TTL.
func (s *IPLimitService) ReportRemoteNodeOnlineIPs(nodeID uint, byEmail map[string][]string, ttl time.Duration) {
	if s == nil || s.tracker == nil {
		return
	}
	s.tracker.UpdateNodeSnapshot(nodeID, byEmail, ttl)
}

// RemoveNodeOnlineIPs purges all online IP records originating from a deleted node.
func (s *IPLimitService) RemoveNodeOnlineIPs(nodeID uint) {
	if s == nil || s.tracker == nil {
		return
	}
	s.tracker.RemoveNode(nodeID)
}

// GetUserOnlineSnapshot returns deduplicated active IP count & list (non-nil) for email.
func (s *IPLimitService) GetUserOnlineSnapshot(email string) domain.UserOnlineIPSnapshot {
	if s == nil || s.tracker == nil {
		return domain.UserOnlineIPSnapshot{IPs: make([]string, 0)}
	}
	return s.tracker.GetUserSnapshot(email)
}

// SnapshotAllOnlineIPs returns deduplicated active IP snapshots for every online user.
func (s *IPLimitService) SnapshotAllOnlineIPs() map[string]domain.UserOnlineIPSnapshot {
	if s == nil || s.tracker == nil {
		return make(map[string]domain.UserOnlineIPSnapshot)
	}
	return s.tracker.SnapshotAll()
}

// RemoveUser purges runtime IP and suspension entries for a deleted or renamed user email.
func (s *IPLimitService) RemoveUser(email string) {
	if s == nil {
		return
	}
	if s.tracker != nil {
		s.tracker.RemoveUser(email)
	}
	s.suspendMu.Lock()
	delete(s.suspendedMap, strings.TrimSpace(email))
	s.suspendMu.Unlock()
}

// SetUserSuspendedUntil updates the in-memory suspension deadline cache for email.
func (s *IPLimitService) SetUserSuspendedUntil(email string, until int64) {
	if s == nil {
		return
	}
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return
	}
	s.suspendMu.Lock()
	if until > 0 {
		s.suspendedMap[trimmed] = until
	} else {
		delete(s.suspendedMap, trimmed)
	}
	s.suspendMu.Unlock()
}

// SyncSuspendedUsers refreshes the in-memory suspension deadline cache from a user slice.
func (s *IPLimitService) SyncSuspendedUsers(users []domain.User) {
	if s == nil {
		return
	}
	next := make(map[string]int64)
	for _, u := range users {
		if u.SuspendedUntil > 0 && u.Email != "" {
			next[u.Email] = u.SuspendedUntil
		}
	}
	s.suspendMu.Lock()
	s.suspendedMap = next
	s.suspendLoaded = true
	s.suspendMu.Unlock()
}

func (s *IPLimitService) ensureSuspendedCacheLoaded(ctx context.Context) map[string]int64 {
	s.suspendMu.RLock()
	loaded := s.suspendLoaded
	if loaded {
		cp := make(map[string]int64, len(s.suspendedMap))
		for k, v := range s.suspendedMap {
			cp[k] = v
		}
		s.suspendMu.RUnlock()
		return cp
	}
	s.suspendMu.RUnlock()

	if s.userRepo != nil {
		if users, err := s.userRepo.ListAll(ctx); err == nil {
			s.SyncSuspendedUsers(users)
		}
	}

	s.suspendMu.RLock()
	cp := make(map[string]int64, len(s.suspendedMap))
	for k, v := range s.suspendedMap {
		cp[k] = v
	}
	s.suspendMu.RUnlock()
	return cp
}

// EnrichUserSpeeds merges cluster-wide online IPs and temporary suspension deadlines into GET /api/users/speeds.
func (s *IPLimitService) EnrichUserSpeeds(ctx context.Context, base map[string]domain.UserSpeedStatus) map[string]domain.UserSpeedStatus {
	out := make(map[string]domain.UserSpeedStatus, len(base))
	for email, st := range base {
		if st.OnlineIPs == nil {
			st.OnlineIPs = make([]string, 0)
		}
		out[email] = st
	}
	if s == nil {
		return out
	}

	onlineAll := s.SnapshotAllOnlineIPs()
	for email, snap := range onlineAll {
		st, exists := out[email]
		if !exists {
			st = domain.UserSpeedStatus{
				Email:     email,
				OnlineIPs: make([]string, 0),
			}
		}
		st.OnlineIPCount = snap.Count
		st.OnlineIPs = snap.IPs
		if snap.Count > 0 {
			st.IsOnline = true
		}
		out[email] = st
	}

	nowMs := s.now().UnixMilli()
	suspended := s.ensureSuspendedCacheLoaded(ctx)
	for email, until := range suspended {
		if until <= nowMs {
			continue
		}
		st, exists := out[email]
		if !exists {
			st = domain.UserSpeedStatus{
				Email:     email,
				OnlineIPs: make([]string, 0),
			}
		}
		st.SuspendedUntil = until
		out[email] = st
	}

	return out
}

type ipLimitPolicy struct {
	autoSuspend    bool
	suspendMinutes int
	alertCooldown  time.Duration
}

func (s *IPLimitService) loadPolicy(ctx context.Context) ipLimitPolicy {
	p := ipLimitPolicy{
		autoSuspend:    false,
		suspendMinutes: domain.IPLimitDefaultSuspendMinutes,
		alertCooldown:  time.Duration(domain.IPLimitDefaultAlertCooldownMinutes) * time.Minute,
	}
	if s.settingRepo == nil {
		return p
	}
	settings, err := s.settingRepo.GetAll(ctx)
	if err != nil {
		slog.Warn("Failed to load ip_limit settings; using safe defaults (alert-only)", slog.String("error", err.Error()))
		return p
	}
	p.autoSuspend = strings.EqualFold(strings.TrimSpace(settings[domain.SettingIPLimitAutoSuspend]), "true")
	if n, err := strconv.Atoi(strings.TrimSpace(settings[domain.SettingIPLimitSuspendMinutes])); err == nil &&
		n >= domain.IPLimitMinMinutes && n <= domain.IPLimitMaxMinutes {
		p.suspendMinutes = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(settings[domain.SettingIPLimitAlertCooldownMinutes])); err == nil &&
		n >= domain.IPLimitMinMinutes && n <= domain.IPLimitMaxMinutes {
		p.alertCooldown = time.Duration(n) * time.Minute
	}
	return p
}

func updateUserSuspendedUntil(ctx context.Context, repo domain.UserRepository, id uint, suspendedUntil int64) error {
	if sr, ok := repo.(domain.UserSuspensionRepository); ok {
		return sr.UpdateSuspendedUntil(ctx, id, suspendedUntil)
	}
	return repo.UpdateFields(ctx, id, map[string]interface{}{
		"suspended_until": suspendedUntil,
		"updated_at":      time.Now(),
	})
}

// Evaluate collects local Master online IPs (if available), recovers expired suspensions,
// and checks all active users against their IPLimit across the cluster.
func (s *IPLimitService) Evaluate(ctx context.Context) error {
	if s == nil || s.userRepo == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.tracker.PruneExpired()

	users, err := s.userRepo.ListAll(ctx)
	if err != nil {
		return fmt.Errorf("list users for ip limit evaluation failed: %w", err)
	}
	s.SyncSuspendedUsers(users)

	// 1. Collect local Master Xray online IPs (best-effort; pure-control Master with nil querier skips cleanly)
	if s.onlineQuerier != nil {
		emails := make([]string, 0, len(users))
		for _, u := range users {
			if u.Enabled && u.Email != "" {
				emails = append(emails, u.Email)
			}
		}
		if len(emails) > 0 {
			qCtx, qCancel := context.WithTimeout(ctx, 10*time.Second)
			masterOnline, qErr := s.onlineQuerier.QueryUsersOnlineIPs(qCtx, emails)
			qCancel()
			if qErr != nil {
				slog.Warn("Failed to query Master Xray online user IPs (continuing with remote sources)",
					slog.String("error", qErr.Error()),
				)
			} else {
				s.tracker.UpdateNodeSnapshot(0, masterOnline, domain.MasterOnlineIPTTL)
			}
		} else {
			s.tracker.UpdateNodeSnapshot(0, nil, domain.MasterOnlineIPTTL)
		}
	}

	policy := s.loadPolicy(ctx)
	nowMs := s.now().UnixMilli()
	onlineAll := s.tracker.SnapshotAll()
	usersChanged := false

	// 2. Phase A: Auto-recover users whose temporary suspension cooldown has elapsed
	for i := range users {
		u := &users[i]
		if u.SuspendedUntil <= 0 || nowMs < u.SuspendedUntil {
			continue
		}
		if err := updateUserSuspendedUntil(ctx, s.userRepo, u.ID, 0); err != nil {
			slog.Warn("Failed to clear expired user IP-limit suspension",
				slog.Uint64("user_id", uint64(u.ID)),
				slog.String("email", u.Email),
				slog.String("error", err.Error()),
			)
			continue
		}
		u.SuspendedUntil = 0
		s.SetUserSuspendedUntil(u.Email, 0)
		usersChanged = true

		if u.IsActiveAt(nowMs) && s.xrayManager != nil {
			for _, tag := range u.GetInboundTagList() {
				if addErr := s.xrayManager.AddUser(ctx, tag, u); addErr != nil && !isXrayIgnorableAddUserError(addErr) {
					slog.Warn("Failed to restore unsuspended user to local Xray inbound",
						slog.String("email", u.Email),
						slog.String("inbound", tag),
						slog.String("error", addErr.Error()),
					)
				}
			}
		}

		s.recordAudit(ctx, domain.ActionIPLimitRecover, u.Email, "IP 并发超限临时限流冷却期满，已自动恢复访问")
		if s.alertNotifier != nil {
			if err := s.alertNotifier.NotifyIPLimitRecovered(ctx, u.Email); err != nil {
				slog.Warn("Failed to send IP limit recovery notification",
					slog.String("email", u.Email),
					slog.String("error", err.Error()),
				)
			}
		}
	}

	// 3. Phase B: Evaluate active users with IPLimit > 0 against cluster-wide deduplicated IP count
	for i := range users {
		u := &users[i]
		if u.IPLimit <= 0 || !u.IsActiveAt(nowMs) {
			continue
		}
		snap, ok := onlineAll[u.Email]
		if !ok || snap.Count <= u.IPLimit {
			continue
		}

		alert := domain.IPLimitAlert{
			Email:          u.Email,
			OnlineIPCount:  snap.Count,
			IPLimit:        u.IPLimit,
			OnlineIPs:      snap.IPs,
			AutoSuspended:  policy.autoSuspend,
			SuspendMinutes: policy.suspendMinutes,
		}

		if policy.autoSuspend {
			until := nowMs + int64(policy.suspendMinutes)*60*1000
			if err := updateUserSuspendedUntil(ctx, s.userRepo, u.ID, until); err != nil {
				slog.Warn("Failed to persist user IP-limit temporary suspension",
					slog.Uint64("user_id", uint64(u.ID)),
					slog.String("email", u.Email),
					slog.String("error", err.Error()),
				)
				continue
			}
			u.SuspendedUntil = until
			alert.SuspendedUntil = until
			s.SetUserSuspendedUntil(u.Email, until)
			usersChanged = true

			if s.xrayManager != nil {
				for _, tag := range u.GetInboundTagList() {
					if remErr := s.xrayManager.RemoveUser(ctx, tag, u.Email); remErr != nil && !IsXrayIgnorableRemoveError(remErr) {
						slog.Warn("Failed to remove IP-limit suspended user from local Xray inbound",
							slog.String("email", u.Email),
							slog.String("inbound", tag),
							slog.String("error", remErr.Error()),
						)
					}
				}
			}
			s.tracker.RemoveUser(u.Email)
			s.recordAudit(ctx, domain.ActionIPLimitSuspend, u.Email,
				fmt.Sprintf("并发在线 IP 超限 (%d/%d)，自动临时限流 %d 分钟", snap.Count, u.IPLimit, policy.suspendMinutes))
		}

		if s.alertNotifier != nil {
			if err := s.alertNotifier.NotifyIPLimitViolation(ctx, alert, policy.alertCooldown); err != nil {
				slog.Warn("Failed to send IP limit violation notification",
					slog.String("email", u.Email),
					slog.String("error", err.Error()),
				)
			}
		}
	}

	if usersChanged && s.nodeCacheInv != nil {
		s.nodeCacheInv.InvalidateUsers()
	}

	return nil
}

func (s *IPLimitService) recordAudit(ctx context.Context, action, target, details string) {
	if s.auditSvc == nil {
		return
	}
	aCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := s.auditSvc.Record(aCtx, "system", "127.0.0.1", action, target, details, "SUCCESS"); err != nil {
		slog.Warn("Failed to record IP limit audit log",
			slog.String("action", action),
			slog.String("target", target),
			slog.String("error", err.Error()),
		)
	}
}
