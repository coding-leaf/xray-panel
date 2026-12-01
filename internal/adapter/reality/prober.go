package reality

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"panel/internal/domain"

	"golang.org/x/net/http2"
)

// ProbeResult stores the network and TLS probing outcome for a Reality target.
type ProbeResult = domain.RealityProbeResult

// RealityProber defines the interface for probing a Reality destination.
type RealityProber = domain.RealityProber

var _ domain.RealityProber = (*DefaultRealityProber)(nil)

// DefaultRealityProber implements RealityProber using Go's standard net and crypto/tls packages.
type DefaultRealityProber struct {
	DialTimeout  time.Duration
	AllowPrivate bool
}

// NewDefaultRealityProber creates a DefaultRealityProber with a standard 3-second timeout.
func NewDefaultRealityProber() *DefaultRealityProber {
	return &DefaultRealityProber{
		DialTimeout: 3 * time.Second,
	}
}

// Probe connects to dest:port, performs a TLS handshake with serverName, and inspects HTTP response headers.
func (p *DefaultRealityProber) Probe(ctx context.Context, dest string, port int, serverName string) (*ProbeResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	timeout := p.DialTimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}

	// Ensure context has a deadline if none exists
	var cancel context.CancelFunc
	if _, ok := ctx.Deadline(); !ok {
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	// Parse host and port
	rawDest := strings.TrimSpace(dest)
	if hasForbiddenProbeChars(rawDest) {
		return nil, fmt.Errorf("invalid reality probe dest: contains forbidden whitespace or control characters")
	}
	targetHost := rawDest
	targetPort := port
	if h, pStr, err := net.SplitHostPort(targetHost); err == nil {
		targetHost = h
		if parsedPort, err := strconv.Atoi(pStr); err == nil && parsedPort > 0 {
			targetPort = parsedPort
		}
	}
	targetHost = strings.TrimSpace(targetHost)
	if targetHost == "" || hasForbiddenProbeChars(targetHost) {
		return nil, fmt.Errorf("invalid reality probe host")
	}
	if targetPort <= 0 {
		targetPort = 443
	}
	addr := net.JoinHostPort(targetHost, strconv.Itoa(targetPort))

	sni := strings.TrimSpace(serverName)
	if hasForbiddenProbeChars(sni) {
		return nil, fmt.Errorf("invalid reality probe serverName: contains forbidden whitespace or control characters")
	}
	if sni == "" {
		sni = strings.Trim(targetHost, "[]")
	}

	start := time.Now()
	dialer := &net.Dialer{
		Timeout: timeout,
	}
	if !p.AllowPrivate {
		dialer.Control = func(network, address string, _ syscall.RawConn) error {
			h, _, err := net.SplitHostPort(address)
			if err != nil {
				h = address
			}
			cleanHost := strings.Trim(h, "[]")
			if zoneIdx := strings.IndexByte(cleanHost, '%'); zoneIdx >= 0 {
				cleanHost = cleanHost[:zoneIdx]
			}
			ip := net.ParseIP(cleanHost)
			if isBlockedProbeIP(ip) {
				return fmt.Errorf("reality probe target IP %s is blocked (non-public/private address)", cleanHost)
			}
			return nil
		}
	}

	// 1. TCP connection
	tcpConn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return &ProbeResult{
			TCPError:  err,
			LatencyMs: time.Since(start).Milliseconds(),
			Headers:   make(http.Header),
		}, nil
	}
	defer tcpConn.Close()

	// 2. TLS Handshake
	tlsConfig := &tls.Config{
		ServerName:         sni,
		InsecureSkipVerify: true,
		NextProtos:         []string{"h2", "http/1.1"},
		MinVersion:         tls.VersionTLS10,
	}
	tlsConn := tls.Client(tcpConn, tlsConfig)
	defer tlsConn.Close()

	if deadline, ok := ctx.Deadline(); ok {
		_ = tlsConn.SetDeadline(deadline)
	} else {
		_ = tlsConn.SetDeadline(time.Now().Add(timeout))
	}

	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return &ProbeResult{
			TCPError:  fmt.Errorf("TLS 握手失败: %w", err),
			LatencyMs: time.Since(start).Milliseconds(),
			Headers:   make(http.Header),
		}, nil
	}

	tlsState := tlsConn.ConnectionState()
	result := &ProbeResult{
		TLSVersion: tlsState.Version,
		CurveID:    tlsState.CurveID,
		ALPN:       tlsState.NegotiatedProtocol,
		LatencyMs:  time.Since(start).Milliseconds(),
		Headers:    make(http.Header),
	}
	if len(tlsState.PeerCertificates) > 0 {
		result.Cert = tlsState.PeerCertificates[0]
		intermediates := x509.NewCertPool()
		for _, ic := range tlsState.PeerCertificates[1:] {
			intermediates.AddCert(ic)
		}
		_, result.CertVerifyErr = tlsState.PeerCertificates[0].Verify(x509.VerifyOptions{
			DNSName:       sni,
			Intermediates: intermediates,
			CurrentTime:   time.Now(),
		})
	}

	// 3. Lightweight HTTP GET to read response headers for CDN detection
	httpDeadline := time.Now().Add(1 * time.Second)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(httpDeadline) {
		httpDeadline = ctxDeadline
	}
	_ = tlsConn.SetDeadline(httpDeadline)

	var statusCode int
	var headers http.Header
	if tlsState.NegotiatedProtocol == "h2" {
		statusCode, headers = probeHTTP2Headers(ctx, tlsConn, sni, httpDeadline)
	} else {
		statusCode, headers = probeHTTP1Headers(ctx, tlsConn, sni)
	}
	result.StatusCode = statusCode
	if headers != nil {
		result.Headers = headers
		result.Location = headers.Get("Location")
	}
	return result, nil
}

func buildProbeURL(sni string) string {
	host := sni
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return "https://" + host + "/"
}

func probeHTTP2Headers(ctx context.Context, tlsConn *tls.Conn, sni string, deadline time.Time) (int, http.Header) {
	reqCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()

	tr := &http2.Transport{}
	cc, err := tr.NewClientConn(tlsConn)
	if err != nil {
		return 0, nil
	}
	defer func() {
		_ = cc.Close()
	}()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, buildProbeURL(sni), nil)
	if err != nil {
		return 0, nil
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36")

	resp, err := cc.RoundTrip(req)
	if err != nil || resp == nil {
		return 0, nil
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode > 0 {
		return resp.StatusCode, resp.Header.Clone()
	}
	return 0, nil
}

func probeHTTP1Headers(ctx context.Context, tlsConn *tls.Conn, sni string) (int, http.Header) {
	reqStr := fmt.Sprintf("GET / HTTP/1.1\r\nHost: %s\r\nUser-Agent: Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36\r\nConnection: close\r\n\r\n", sni)
	if _, err := io.WriteString(tlsConn, reqStr); err != nil {
		return 0, nil
	}
	reader := bufio.NewReader(tlsConn)
	dummyReq, err := http.NewRequestWithContext(ctx, http.MethodGet, buildProbeURL(sni), nil)
	if err != nil {
		return 0, nil
	}
	resp, err := http.ReadResponse(reader, dummyReq)
	if err != nil || resp == nil {
		return 0, nil
	}
	defer func() {
		_ = resp.Body.Close()
	}()
	return resp.StatusCode, resp.Header.Clone()
}

func hasForbiddenProbeChars(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func isBlockedProbeIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 {
			return true
		}
		// 100.64.0.0/10 (CGNAT / shared address space)
		if ip4[0] == 100 && ip4[1]&0xc0 == 64 {
			return true
		}
	}
	return false
}
