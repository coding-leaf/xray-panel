package middleware

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"panel/internal/pkg/clientip"

	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

type ipLimiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

const (
	defaultShardCount = 16
	maxShardEntries   = 4096
	limiterEntryTTL   = 10 * time.Minute
)

// ParseTrustedProxyCIDRs parses a list of CIDR strings or bare IP addresses into []*net.IPNet.
func ParseTrustedProxyCIDRs(cidrs []string) ([]*net.IPNet, error) {
	return clientip.ParseTrustedProxyCIDRs(cidrs)
}

// SetTrustedProxyCIDRs configures optional extra trusted proxy CIDRs alongside loopback (127.0.0.1/8, ::1/128).
// Passing nil or an empty slice resets trusted proxies to loopback defaults.
func SetTrustedProxyCIDRs(extraCIDRs []string) error {
	return clientip.SetTrustedProxyCIDRs(extraCIDRs)
}

// IsTrustedProxyRequest reports whether the direct peer of c is a configured trusted proxy.
func IsTrustedProxyRequest(c *gin.Context) bool {
	return clientip.IsTrustedProxyRequest(c)
}

// ResolveRequestOrigin 安全解析请求外部访问 Origin（scheme://host）。
func ResolveRequestOrigin(c *gin.Context) string {
	return clientip.ResolveRequestOrigin(c)
}

type ipLimiterShard struct {
	mu       sync.Mutex
	limiters map[string]*ipLimiterEntry
	calls    uint64
}

type shardedIPRateLimiter struct {
	shards [defaultShardCount]*ipLimiterShard
	r      rate.Limit
	b      int
}

func newShardedIPRateLimiter(r rate.Limit, b int) *shardedIPRateLimiter {
	limiter := &shardedIPRateLimiter{
		r: r,
		b: b,
	}
	for i := 0; i < defaultShardCount; i++ {
		limiter.shards[i] = &ipLimiterShard{
			limiters: make(map[string]*ipLimiterEntry),
		}
	}
	return limiter
}

// HashIPToShard 基于 FNV-1a 确定性哈希将 IP 分散到分段锁桶
func HashIPToShard(ip string, shardCount int) int {
	if shardCount <= 0 {
		return 0
	}
	var hash uint32 = 2166136261
	for i := 0; i < len(ip); i++ {
		hash ^= uint32(ip[i])
		hash *= 16777619
	}
	return int(hash % uint32(shardCount))
}

func evictExpiredLocked(shard *ipLimiterShard, now time.Time) {
	for k, entry := range shard.limiters {
		if now.Sub(entry.lastSeen) > limiterEntryTTL {
			delete(shard.limiters, k)
		}
	}
}

func evictOldestLocked(shard *ipLimiterShard) {
	var oldestKey string
	var oldestTime time.Time
	first := true
	for k, entry := range shard.limiters {
		if first || entry.lastSeen.Before(oldestTime) {
			oldestKey = k
			oldestTime = entry.lastSeen
			first = false
		}
	}
	if !first {
		delete(shard.limiters, oldestKey)
	}
}

func (l *shardedIPRateLimiter) getLimiter(ip string) *rate.Limiter {
	shardIdx := HashIPToShard(ip, defaultShardCount)
	shard := l.shards[shardIdx]

	shard.mu.Lock()
	defer shard.mu.Unlock()

	now := time.Now()
	shard.calls++
	if shard.calls%256 == 0 && len(shard.limiters) > 50 {
		evictExpiredLocked(shard, now)
	}

	if entry, exists := shard.limiters[ip]; exists {
		entry.lastSeen = now
		return entry.limiter
	}

	if len(shard.limiters) >= maxShardEntries {
		evictExpiredLocked(shard, now)
		for len(shard.limiters) >= maxShardEntries {
			evictOldestLocked(shard)
		}
	}

	lim := rate.NewLimiter(l.r, l.b)
	shard.limiters[ip] = &ipLimiterEntry{limiter: lim, lastSeen: now}
	return lim
}

func parseRate(rateFormatted string, defaultLimit int) (rate.Limit, int) {
	parts := strings.Split(rateFormatted, "-")
	if len(parts) != 2 {
		return rate.Limit(float64(defaultLimit) / 60.0), defaultLimit
	}
	limit, err := strconv.Atoi(parts[0])
	if err != nil || limit <= 0 {
		return rate.Limit(float64(defaultLimit) / 60.0), defaultLimit
	}

	var period time.Duration
	switch strings.ToUpper(parts[1]) {
	case "S":
		period = time.Second
	case "M":
		period = time.Minute
	case "H":
		period = time.Hour
	default:
		period = time.Minute
	}

	return rate.Limit(float64(limit) / period.Seconds()), limit
}

// GetRealClientIP 通用获取客户端真实 IP 函数（委托 clientip.GetRealClientIP）。
func GetRealClientIP(c *gin.Context) string {
	return clientip.GetRealClientIP(c)
}

func NewRateLimiter(rateFormatted string) gin.HandlerFunc {
	r, b := parseRate(rateFormatted, 10)
	limiter := newShardedIPRateLimiter(r, b)

	return func(c *gin.Context) {
		ip := GetRealClientIP(c)
		if !limiter.getLimiter(ip).Allow() {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "请求过于频繁，已被限流保护，请稍后再试",
				"code":  "RATE_LIMITED",
			})
			return
		}
		c.Next()
	}
}

func NewGlobalRateLimiter(rateFormatted string, key string) gin.HandlerFunc {
	r, b := parseRate(rateFormatted, 60)
	limiter := rate.NewLimiter(r, b)

	return func(c *gin.Context) {
		if !limiter.Allow() {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"error": "服务暂时繁忙，全局限流保护中，请稍后再试",
				"code":  "RATE_LIMITED",
			})
			return
		}
		c.Next()
	}
}
