package clientip

import (
	"fmt"
	"net"
	"os"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
)

var (
	trustedProxiesMu sync.RWMutex
	trustedProxyNets = defaultTrustedProxyNets()
)

func defaultTrustedProxyNets() []*net.IPNet {
	nets, err := ParseTrustedProxyCIDRs([]string{"127.0.0.1/8", "::1/128"})
	if err != nil {
		return nil
	}
	return nets
}

// ParseTrustedProxyCIDRs parses a list of CIDR strings or bare IP addresses into []*net.IPNet.
func ParseTrustedProxyCIDRs(cidrs []string) ([]*net.IPNet, error) {
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if strings.Contains(s, "/") {
			_, ipNet, err := net.ParseCIDR(s)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", raw, err)
			}
			nets = append(nets, ipNet)
			continue
		}
		ip := net.ParseIP(s)
		if ip == nil {
			return nil, fmt.Errorf("invalid trusted proxy IP %q", raw)
		}
		maskBits := 128
		if ip4 := ip.To4(); ip4 != nil {
			ip = ip4
			maskBits = 32
		}
		nets = append(nets, &net.IPNet{
			IP:   ip,
			Mask: net.CIDRMask(maskBits, maskBits),
		})
	}
	return nets, nil
}

// SetTrustedProxyCIDRs configures optional extra trusted proxy CIDRs alongside loopback (127.0.0.1/8, ::1/128).
// Passing nil or an empty slice resets trusted proxies to loopback defaults.
func SetTrustedProxyCIDRs(extraCIDRs []string) error {
	extraNets, err := ParseTrustedProxyCIDRs(extraCIDRs)
	if err != nil {
		return err
	}
	combined := defaultTrustedProxyNets()
	combined = append(combined, extraNets...)

	trustedProxiesMu.Lock()
	trustedProxyNets = combined
	trustedProxiesMu.Unlock()
	return nil
}

func isTrustedProxyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	trustedProxiesMu.RLock()
	nets := trustedProxyNets
	trustedProxiesMu.RUnlock()

	for _, ipNet := range nets {
		if ipNet != nil && ipNet.Contains(ip) {
			return true
		}
	}
	return false
}

func extractRemoteIP(remoteAddr string) (net.IP, string) {
	raw := strings.TrimSpace(remoteAddr)
	if raw == "" {
		return nil, ""
	}
	host := raw
	if h, _, err := net.SplitHostPort(raw); err == nil {
		host = h
	}
	host = strings.TrimPrefix(host, "[")
	host = strings.TrimSuffix(host, "]")
	if ip := net.ParseIP(host); ip != nil {
		return ip, ip.String()
	}
	return nil, host
}

func parseValidIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if ip := net.ParseIP(s); ip != nil {
		return ip.String()
	}
	return ""
}

// IsTrustedProxyRequest reports whether the direct peer of c is a configured trusted proxy.
func IsTrustedProxyRequest(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	remoteAddr := strings.TrimSpace(c.Request.RemoteAddr)
	if remoteAddr == "" {
		return true
	}
	remoteIP, _ := extractRemoteIP(remoteAddr)
	return isTrustedProxyIP(remoteIP)
}

func trustCFHeaderEnabled() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("PANEL_TRUST_CF_HEADER")), "true")
}

// GetRealClientIP 提取客户端真实 IP：
// 仅当直连 RemoteAddr 属于受信代理时采信转发头；默认优先 X-Real-IP -> X-Forwarded-For，
// 仅在显式配置 PANEL_TRUST_CF_HEADER=true 时才优先采信 CF-Connecting-IP。
func GetRealClientIP(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}

	remoteAddr := strings.TrimSpace(c.Request.RemoteAddr)
	remoteIP, socketIP := extractRemoteIP(remoteAddr)
	if remoteAddr != "" && !isTrustedProxyIP(remoteIP) {
		if socketIP != "" {
			return socketIP
		}
		return strings.TrimSpace(c.ClientIP())
	}

	if trustCFHeaderEnabled() {
		if cfIP := parseValidIP(c.GetHeader("CF-Connecting-IP")); cfIP != "" {
			return cfIP
		}
	}
	if realIP := parseValidIP(c.GetHeader("X-Real-IP")); realIP != "" {
		return realIP
	}
	if xff := strings.TrimSpace(c.GetHeader("X-Forwarded-For")); xff != "" {
		for _, part := range strings.Split(xff, ",") {
			if ip := parseValidIP(part); ip != "" {
				return ip
			}
		}
	}

	if socketIP != "" {
		return socketIP
	}
	return strings.TrimSpace(c.ClientIP())
}

func isSafeHostHeader(host string) bool {
	if host == "" {
		return false
	}
	for _, r := range host {
		if r <= 0x20 || r == 0x7f {
			return false
		}
		switch r {
		case '/', '\\', '@', '?', '#':
			return false
		}
	}
	return true
}

// ResolveRequestOrigin 安全解析请求外部访问 Origin（scheme://host）。
// 仅当直连对端属于受信代理时才采信 X-Forwarded-Proto 与 X-Forwarded-Host，非受信直连强制忽略转发头防止 Host 投毒。
func ResolveRequestOrigin(c *gin.Context) string {
	if c == nil || c.Request == nil {
		return ""
	}

	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}

	host := strings.TrimSpace(c.Request.Host)
	if !isSafeHostHeader(host) {
		host = ""
	}

	if IsTrustedProxyRequest(c) {
		if rawProto := strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")); rawProto != "" {
			firstProto := strings.TrimSpace(strings.Split(rawProto, ",")[0])
			switch strings.ToLower(firstProto) {
			case "https":
				scheme = "https"
			case "http":
				if c.Request.TLS == nil {
					scheme = "http"
				}
			}
		}
		if rawFwdHost := strings.TrimSpace(c.GetHeader("X-Forwarded-Host")); rawFwdHost != "" {
			firstHost := strings.TrimSpace(strings.Split(rawFwdHost, ",")[0])
			if isSafeHostHeader(firstHost) {
				host = firstHost
			}
		}
	}

	if host == "" {
		return ""
	}
	return scheme + "://" + host
}
