package agent

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"panel/internal/pkg/safego"
)

const (
	MaxOutboundProbeTargets = 32
	defaultProbeConcurrency = 4
	defaultProbeTargetTTL   = 5 * time.Second
)

var (
	awsIMDSv2IPv6 = netip.MustParseAddr("fd00:ec2::254")
	ipv4ZeroNet   = netip.MustParsePrefix("0.0.0.0/8")
)

// OutboundRTTProber probes TCP and optional TLS/REALITY handshake RTT for outbound targets.
type OutboundRTTProber interface {
	ProbeTargets(ctx context.Context, targets []OutboundProbeTarget) []OutboundProbeResult
}

// RTTProber measures TCP connect and TLS handshake RTT with cloud-metadata SSRF blocking.
type RTTProber struct {
	concurrency      int
	perTargetTimeout time.Duration
	resolver         *net.Resolver
}

func NewRTTProber() *RTTProber {
	return &RTTProber{
		concurrency:      defaultProbeConcurrency,
		perTargetTimeout: defaultProbeTargetTTL,
		resolver:         net.DefaultResolver,
	}
}

// WithPerTargetTimeout overrides the per-target dial/handshake timeout.
func (p *RTTProber) WithPerTargetTimeout(d time.Duration) *RTTProber {
	if d > 0 {
		p.perTargetTimeout = d
	}
	return p
}

// IsBlockedProbeIP reports whether ip falls into blocked cloud-metadata, link-local, or unspecified ranges.
// Normal public IPs and private/VPC relay IPs (10/8, 172.16/12, 192.168/16) are allowed.
func IsBlockedProbeIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return true
	}
	if addr.Is4() && ipv4ZeroNet.Contains(addr) {
		return true
	}
	if addr == awsIMDSv2IPv6 {
		return true
	}
	return false
}

func hasControlOrSpace(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func (p *RTTProber) resolveAllowedIP(ctx context.Context, host string) (net.IP, error) {
	clean := strings.TrimSpace(host)
	clean = strings.TrimPrefix(clean, "[")
	clean = strings.TrimSuffix(clean, "]")
	if clean == "" || hasControlOrSpace(clean) {
		return nil, errors.New("invalid target address")
	}

	if ip := net.ParseIP(clean); ip != nil {
		if IsBlockedProbeIP(ip) {
			return nil, fmt.Errorf("target IP %s is blocked by probe security policy", ip.String())
		}
		return ip, nil
	}

	resolver := p.resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	addrs, err := resolver.LookupIPAddr(ctx, clean)
	if err != nil {
		return nil, fmt.Errorf("resolve host failed: %w", err)
	}
	if len(addrs) == 0 {
		return nil, errors.New("host resolved to no IP addresses")
	}
	for _, a := range addrs {
		if IsBlockedProbeIP(a.IP) {
			return nil, fmt.Errorf("resolved IP %s is blocked by probe security policy", a.IP.String())
		}
	}
	return addrs[0].IP, nil
}

// ProbeTarget measures TCP (and TLS handshake for tls/reality security) RTT for a single target.
func (p *RTTProber) ProbeTarget(ctx context.Context, target OutboundProbeTarget) OutboundProbeResult {
	sec := strings.ToLower(strings.TrimSpace(target.Security))
	if sec == "" {
		sec = "none"
	}
	res := OutboundProbeResult{
		Tag:      strings.TrimSpace(target.Tag),
		Protocol: strings.ToLower(strings.TrimSpace(target.Protocol)),
		Address:  strings.TrimSpace(target.Address),
		Port:     target.Port,
		Security: sec,
		ProbedAt: time.Now().UTC().Format(time.RFC3339),
	}

	if target.Port <= 0 || target.Port > 65535 {
		res.Error = fmt.Sprintf("invalid port: %d", target.Port)
		return res
	}
	if res.Address == "" || hasControlOrSpace(res.Address) {
		res.Error = "invalid target address"
		return res
	}

	timeout := p.perTargetTimeout
	if timeout <= 0 {
		timeout = defaultProbeTargetTTL
	}
	targetCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	ip, err := p.resolveAllowedIP(targetCtx, res.Address)
	if err != nil {
		res.Error = err.Error()
		return res
	}

	dialAddr := net.JoinHostPort(ip.String(), strconv.Itoa(target.Port))
	dialer := &net.Dialer{Timeout: timeout}

	tcpStart := time.Now()
	conn, err := dialer.DialContext(targetCtx, "tcp", dialAddr)
	if err != nil {
		res.Error = fmt.Sprintf("tcp dial failed: %v", err)
		return res
	}
	tcpMs := time.Since(tcpStart).Milliseconds()
	if tcpMs < 1 {
		tcpMs = 1
	}
	res.TCPRttMs = tcpMs

	if sec == "tls" || sec == "reality" {
		sni := strings.TrimSpace(target.ServerName)
		if sni == "" && net.ParseIP(strings.Trim(res.Address, "[]")) == nil {
			sni = res.Address
		}
		// InsecureSkipVerify is intentional: probing REALITY/self-signed relay endpoints
		// only measures transport reachability and handshake RTT without transmitting credentials.
		tlsConn := tls.Client(conn, &tls.Config{
			InsecureSkipVerify: true, //nolint:gosec
			ServerName:         sni,
		})
		tlsStart := time.Now()
		if err := tlsConn.HandshakeContext(targetCtx); err != nil {
			_ = tlsConn.Close()
			res.Error = fmt.Sprintf("tls handshake failed: %v", err)
			return res
		}
		tlsMs := time.Since(tlsStart).Milliseconds()
		if tlsMs < 1 {
			tlsMs = 1
		}
		res.TLSRttMs = tlsMs
		_ = tlsConn.Close()
	} else {
		_ = conn.Close()
	}

	res.OK = true
	res.ProbedAt = time.Now().UTC().Format(time.RFC3339)
	return res
}

// ProbeTargets probes up to MaxOutboundProbeTargets with bounded concurrency (4) and returns results sorted by Tag.
func (p *RTTProber) ProbeTargets(ctx context.Context, targets []OutboundProbeTarget) []OutboundProbeResult {
	if len(targets) == 0 {
		return make([]OutboundProbeResult, 0)
	}
	if len(targets) > MaxOutboundProbeTargets {
		targets = targets[:MaxOutboundProbeTargets]
	}
	concurrency := p.concurrency
	if concurrency <= 0 {
		concurrency = defaultProbeConcurrency
	}

	results := make([]OutboundProbeResult, len(targets))
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup

	for i, target := range targets {
		i, target := i, target
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer safego.Recover("agent.rtt_probe", func(r any, _ []byte) {
				results[i] = OutboundProbeResult{
					Tag:      strings.TrimSpace(target.Tag),
					Protocol: strings.ToLower(strings.TrimSpace(target.Protocol)),
					Address:  strings.TrimSpace(target.Address),
					Port:     target.Port,
					Security: strings.ToLower(strings.TrimSpace(target.Security)),
					Error:    fmt.Sprintf("probe panicked: %v", r),
					ProbedAt: time.Now().UTC().Format(time.RFC3339),
				}
			})
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				results[i] = OutboundProbeResult{
					Tag:      strings.TrimSpace(target.Tag),
					Protocol: strings.ToLower(strings.TrimSpace(target.Protocol)),
					Address:  strings.TrimSpace(target.Address),
					Port:     target.Port,
					Security: strings.ToLower(strings.TrimSpace(target.Security)),
					Error:    ctx.Err().Error(),
					ProbedAt: time.Now().UTC().Format(time.RFC3339),
				}
				return
			}
			defer func() { <-sem }()
			results[i] = p.ProbeTarget(ctx, target)
		}()
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		if results[i].Tag != results[j].Tag {
			return results[i].Tag < results[j].Tag
		}
		return results[i].Address < results[j].Address
	})
	return results
}
