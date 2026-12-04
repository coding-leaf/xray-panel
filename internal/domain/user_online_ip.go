package domain

import (
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	SettingIPLimitAutoSuspend          = "ip_limit_auto_suspend"
	SettingIPLimitSuspendMinutes       = "ip_limit_suspend_minutes"
	SettingIPLimitAlertCooldownMinutes = "ip_limit_alert_cooldown_minutes"

	IPLimitMinMinutes                  = 1
	IPLimitMaxMinutes                  = 1440
	IPLimitDefaultSuspendMinutes       = 10
	IPLimitDefaultAlertCooldownMinutes = 30

	ActionIPLimitSuspend   = "ip_limit_suspend"
	ActionIPLimitRecover   = "ip_limit_recover"
	ActionIPLimitUnsuspend = "ip_limit_unsuspend"

	MaxDisplayedOnlineIPs = 64
	MasterOnlineIPTTL     = 60 * time.Second
)

// IPLimitAlert carries structured details for a user concurrent-IP limit violation notification.
type IPLimitAlert struct {
	Email          string
	OnlineIPCount  int
	IPLimit        int
	OnlineIPs      []string
	AutoSuspended  bool
	SuspendMinutes int
	SuspendedUntil int64 // Unix milliseconds (0 when alert-only)
}

// UserOnlineIPSnapshot is a point-in-time deduplicated view of a user's active source IPs across all nodes.
type UserOnlineIPSnapshot struct {
	Count int
	IPs   []string // sorted, deduplicated, capped at MaxDisplayedOnlineIPs; always non-nil
}

// RemoteOnlineIPTTL computes the source TTL for a remote agent node: max(3*interval, 180s).
func RemoteOnlineIPTTL(syncIntervalSec int) time.Duration {
	ttl := time.Duration(syncIntervalSec) * 3 * time.Second
	if ttl < 180*time.Second {
		ttl = 180 * time.Second
	}
	return ttl
}

type nodeOnlineIPSource struct {
	expiresAt time.Time
	byEmail   map[string][]string
}

// UserOnlineIPTracker maintains race-safe, TTL-expiring per-node active user IP sets
// and computes deduplicated cluster-wide unions.
type UserOnlineIPTracker struct {
	mu      sync.RWMutex
	sources map[uint]*nodeOnlineIPSource
	nowFn   func() time.Time
}

func NewUserOnlineIPTracker() *UserOnlineIPTracker {
	return &UserOnlineIPTracker{
		sources: make(map[uint]*nodeOnlineIPSource),
		nowFn:   time.Now,
	}
}

// WithNowFunc overrides the tracker clock for deterministic testing.
func (t *UserOnlineIPTracker) WithNowFunc(fn func() time.Time) *UserOnlineIPTracker {
	if t == nil || fn == nil {
		return t
	}
	t.mu.Lock()
	t.nowFn = fn
	t.mu.Unlock()
	return t
}

func (t *UserOnlineIPTracker) now() time.Time {
	if t != nil && t.nowFn != nil {
		return t.nowFn()
	}
	return time.Now()
}

// UpdateNodeSnapshot atomically replaces the active IP map reported by nodeID with the given TTL.
func (t *UserOnlineIPTracker) UpdateNodeSnapshot(nodeID uint, byEmail map[string][]string, ttl time.Duration) {
	if t == nil {
		return
	}
	if ttl <= 0 {
		if nodeID == 0 {
			ttl = MasterOnlineIPTTL
		} else {
			ttl = 180 * time.Second
		}
	}

	cleaned := make(map[string][]string, len(byEmail))
	for rawEmail, rawIPs := range byEmail {
		email := strings.TrimSpace(rawEmail)
		if email == "" || len(rawIPs) == 0 {
			continue
		}
		seen := make(map[string]struct{}, len(rawIPs))
		ips := make([]string, 0, len(rawIPs))
		for _, rawIP := range rawIPs {
			ip := strings.TrimSpace(rawIP)
			if ip == "" {
				continue
			}
			if _, ok := seen[ip]; ok {
				continue
			}
			seen[ip] = struct{}{}
			ips = append(ips, ip)
		}
		if len(ips) > 0 {
			cleaned[email] = ips
		}
	}

	t.mu.Lock()
	now := t.now()
	t.sources[nodeID] = &nodeOnlineIPSource{
		expiresAt: now.Add(ttl),
		byEmail:   cleaned,
	}
	t.mu.Unlock()
}

// RemoveNode removes all tracked online IP state originating from nodeID (e.g., on node deletion).
func (t *UserOnlineIPTracker) RemoveNode(nodeID uint) {
	if t == nil {
		return
	}
	t.mu.Lock()
	delete(t.sources, nodeID)
	t.mu.Unlock()
}

// RemoveUser purges email from all node sources (e.g., when a user is deleted or renamed).
func (t *UserOnlineIPTracker) RemoveUser(email string) {
	if t == nil {
		return
	}
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return
	}
	t.mu.Lock()
	for _, src := range t.sources {
		delete(src.byEmail, trimmed)
	}
	t.mu.Unlock()
}

// PruneExpired evicts all node sources whose TTL has elapsed.
func (t *UserOnlineIPTracker) PruneExpired() {
	if t == nil {
		return
	}
	t.mu.Lock()
	now := t.now()
	for nodeID, src := range t.sources {
		if src == nil || !now.Before(src.expiresAt) {
			delete(t.sources, nodeID)
		}
	}
	t.mu.Unlock()
}

func buildOnlineIPSnapshot(ipSet map[string]struct{}) UserOnlineIPSnapshot {
	if len(ipSet) == 0 {
		return UserOnlineIPSnapshot{
			Count: 0,
			IPs:   make([]string, 0),
		}
	}
	all := make([]string, 0, len(ipSet))
	for ip := range ipSet {
		all = append(all, ip)
	}
	sort.Strings(all)
	total := len(all)
	if len(all) > MaxDisplayedOnlineIPs {
		all = all[:MaxDisplayedOnlineIPs]
	}
	return UserOnlineIPSnapshot{
		Count: total,
		IPs:   all,
	}
}

// GetUserSnapshot returns the deduplicated cluster-wide online IP snapshot for email.
func (t *UserOnlineIPTracker) GetUserSnapshot(email string) UserOnlineIPSnapshot {
	if t == nil {
		return UserOnlineIPSnapshot{IPs: make([]string, 0)}
	}
	trimmed := strings.TrimSpace(email)
	if trimmed == "" {
		return UserOnlineIPSnapshot{IPs: make([]string, 0)}
	}

	t.mu.RLock()
	now := t.now()
	var ipSet map[string]struct{}
	for _, src := range t.sources {
		if src == nil || !now.Before(src.expiresAt) {
			continue
		}
		ips := src.byEmail[trimmed]
		if len(ips) == 0 {
			continue
		}
		if ipSet == nil {
			ipSet = make(map[string]struct{}, len(ips))
		}
		for _, ip := range ips {
			ipSet[ip] = struct{}{}
		}
	}
	t.mu.RUnlock()

	return buildOnlineIPSnapshot(ipSet)
}

// SnapshotAll returns deduplicated cluster-wide online IP snapshots for every currently online user.
func (t *UserOnlineIPTracker) SnapshotAll() map[string]UserOnlineIPSnapshot {
	out := make(map[string]UserOnlineIPSnapshot)
	if t == nil {
		return out
	}

	t.mu.RLock()
	now := t.now()
	union := make(map[string]map[string]struct{})
	for _, src := range t.sources {
		if src == nil || !now.Before(src.expiresAt) {
			continue
		}
		for email, ips := range src.byEmail {
			if len(ips) == 0 {
				continue
			}
			set := union[email]
			if set == nil {
				set = make(map[string]struct{}, len(ips))
				union[email] = set
			}
			for _, ip := range ips {
				set[ip] = struct{}{}
			}
		}
	}
	t.mu.RUnlock()

	for email, set := range union {
		out[email] = buildOnlineIPSnapshot(set)
	}
	return out
}
