package reality_test

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"panel/internal/adapter/reality"
	"panel/internal/domain"
)

func TestProbe_Success(t *testing.T) {
	// Start local TLS server forcing TLS 1.3
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "test-server")
		w.Header().Set("X-Custom-Header", "probe-ok")
		w.WriteHeader(http.StatusOK)
	}))
	ts.TLS = &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		NextProtos: []string{"http/1.1"},
	}
	ts.StartTLS()
	defer ts.Close()

	host, portStr, err := net.SplitHostPort(ts.Listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("failed to parse port: %v", err)
	}

	prober := reality.NewDefaultRealityProber()
	prober.AllowPrivate = true
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res, err := prober.Probe(ctx, host, port, "example.com")
	if err != nil {
		t.Fatalf("prober.Probe returned unexpected error: %v", err)
	}
	if res == nil {
		t.Fatalf("prober.Probe returned nil result")
	}
	if res.TCPError != nil {
		t.Fatalf("expected TCPError to be nil, got: %v", res.TCPError)
	}
	if res.TLSVersion != tls.VersionTLS13 {
		t.Errorf("expected TLS 1.3 (0x%04x), got 0x%04x", tls.VersionTLS13, res.TLSVersion)
	}
	if res.Cert == nil {
		t.Errorf("expected peer certificate, got nil")
	}
	if res.Headers == nil || res.Headers.Get("Server") != "test-server" {
		t.Errorf("expected header Server='test-server', got '%s'", res.Headers.Get("Server"))
	}
}

func TestProbe_Timeout(t *testing.T) {
	prober := reality.NewDefaultRealityProber()
	// Use an unrouteable private IP with very short timeout
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	res, err := prober.Probe(ctx, "10.255.255.1", 443, "timeout.example.com")
	if err != nil {
		// Handled via error return is also acceptable
		return
	}
	if res == nil {
		t.Fatalf("expected non-nil result or error")
	}
	if res.TCPError == nil {
		t.Errorf("expected TCPError on timeout, got nil")
	}
}

func TestProbe_ConnectionRefused(t *testing.T) {
	// Find an unused port by binding and immediately closing
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen on port 0: %v", err)
	}
	addr := l.Addr().String()
	_ = l.Close()

	host, portStr, _ := net.SplitHostPort(addr)
	port, _ := strconv.Atoi(portStr)

	prober := reality.NewDefaultRealityProber()
	prober.AllowPrivate = true
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	res, err := prober.Probe(ctx, host, port, "example.com")
	if err != nil {
		return
	}
	if res == nil || res.TCPError == nil {
		t.Errorf("expected TCPError for closed port, got res=%v", res)
	}
}

func TestProbe_HTTP2HeadersAndCloudflareDetection(t *testing.T) {
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "cloudflare")
		w.Header().Set("Cf-Ray", "8a1b2c3d4e5f-SJC")
		w.Header().Set("X-Probe-Proto", r.Proto)
		w.WriteHeader(http.StatusOK)
	}))
	ts.EnableHTTP2 = true
	ts.TLS = &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		NextProtos: []string{"h2", "http/1.1"},
	}
	ts.StartTLS()
	defer ts.Close()

	host, portStr, err := net.SplitHostPort(ts.Listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("failed to parse port: %v", err)
	}

	prober := reality.NewDefaultRealityProber()
	prober.AllowPrivate = true
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res, err := prober.Probe(ctx, host, port, "example.com")
	if err != nil {
		t.Fatalf("prober.Probe returned unexpected error: %v", err)
	}
	if res == nil {
		t.Fatalf("prober.Probe returned nil result")
	}
	if res.TCPError != nil {
		t.Fatalf("expected TCPError to be nil, got: %v", res.TCPError)
	}
	if res.ALPN != "h2" {
		t.Fatalf("expected ALPN 'h2', got %q", res.ALPN)
	}
	if got := res.Headers.Get("Server"); got != "cloudflare" {
		t.Fatalf("expected Server='cloudflare', got %q", got)
	}
	if got := res.Headers.Get("Cf-Ray"); got != "8a1b2c3d4e5f-SJC" {
		t.Fatalf("expected Cf-Ray='8a1b2c3d4e5f-SJC', got %q", got)
	}

	status, errType, _ := domain.EvaluateRealityProbe(
		res.TCPError,
		res.TLSVersion,
		res.ALPN,
		res.Cert,
		res.Headers,
		time.Now(),
		"example.com",
	)
	if status != domain.RealityStatusWarning || errType != domain.ErrTypeCDNDetected {
		t.Fatalf("expected CDN_DETECTED warning, got status=%s errType=%s", status, errType)
	}
}

func TestProbe_HTTP2NonCDNSuccess(t *testing.T) {
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "nginx")
		w.Header().Set("X-Custom-H2", "ok")
		w.WriteHeader(http.StatusOK)
	}))
	ts.EnableHTTP2 = true
	ts.TLS = &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		NextProtos: []string{"h2", "http/1.1"},
	}
	ts.StartTLS()
	defer ts.Close()

	host, portStr, err := net.SplitHostPort(ts.Listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("failed to parse port: %v", err)
	}

	prober := reality.NewDefaultRealityProber()
	prober.AllowPrivate = true
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res, err := prober.Probe(ctx, host, port, "example.com")
	if err != nil {
		t.Fatalf("prober.Probe returned unexpected error: %v", err)
	}
	if res.TCPError != nil {
		t.Fatalf("expected TCPError to be nil, got: %v", res.TCPError)
	}
	if res.ALPN != "h2" {
		t.Fatalf("expected ALPN 'h2', got %q", res.ALPN)
	}
	if got := res.Headers.Get("Server"); got != "nginx" {
		t.Fatalf("expected Server='nginx', got %q", got)
	}
	if got := res.Headers.Get("X-Custom-H2"); got != "ok" {
		t.Fatalf("expected X-Custom-H2='ok', got %q", got)
	}
}

func TestProbe_HTTP2ResponseTimeoutDoesNotFailHandshake(t *testing.T) {
	unblock := make(chan struct{})
	defer close(unblock)

	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-unblock:
		case <-r.Context().Done():
		}
	}))
	ts.EnableHTTP2 = true
	ts.TLS = &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		NextProtos: []string{"h2", "http/1.1"},
	}
	ts.StartTLS()
	defer ts.Close()

	host, portStr, err := net.SplitHostPort(ts.Listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("failed to parse port: %v", err)
	}

	prober := reality.NewDefaultRealityProber()
	prober.AllowPrivate = true
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	res, err := prober.Probe(ctx, host, port, "example.com")
	if err != nil {
		t.Fatalf("prober.Probe returned unexpected error: %v", err)
	}
	if res == nil {
		t.Fatalf("prober.Probe returned nil result")
	}
	if res.TCPError != nil {
		t.Fatalf("expected TCPError to be nil when TLS handshake succeeded, got: %v", res.TCPError)
	}
	if res.ALPN != "h2" {
		t.Fatalf("expected ALPN 'h2', got %q", res.ALPN)
	}
}

func TestProbe_CollectsCurveCertVerifyStatusAndLocation(t *testing.T) {
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://example.com/login")
		w.WriteHeader(http.StatusFound)
	}))
	ts.EnableHTTP2 = true
	ts.TLS = &tls.Config{
		MinVersion: tls.VersionTLS13,
		MaxVersion: tls.VersionTLS13,
		NextProtos: []string{"h2", "http/1.1"},
	}
	ts.StartTLS()
	defer ts.Close()

	host, portStr, err := net.SplitHostPort(ts.Listener.Addr().String())
	if err != nil {
		t.Fatalf("failed to split host port: %v", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("failed to parse port: %v", err)
	}

	prober := reality.NewDefaultRealityProber()
	prober.AllowPrivate = true
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	res, err := prober.Probe(ctx, host, port, "example.com")
	if err != nil {
		t.Fatalf("prober.Probe returned unexpected error: %v", err)
	}
	if res.CurveID == 0 {
		t.Errorf("expected non-zero CurveID")
	}
	if res.CertVerifyErr == nil {
		t.Errorf("expected CertVerifyErr for httptest self-signed cert, got nil")
	}
	if res.StatusCode != http.StatusFound {
		t.Errorf("expected StatusCode=%d, got %d", http.StatusFound, res.StatusCode)
	}
	if res.Location != "https://example.com/login" {
		t.Errorf("expected Location='https://example.com/login', got %q", res.Location)
	}
}

func TestProbe_BlocksSSRFAndCRLF(t *testing.T) {
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	ts.TLS = &tls.Config{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13}
	ts.StartTLS()
	defer ts.Close()

	host, portStr, _ := net.SplitHostPort(ts.Listener.Addr().String())
	port, _ := strconv.Atoi(portStr)

	prober := reality.NewDefaultRealityProber()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// 1. Default prober must block loopback (even with live local TLS listener)
	res, err := prober.Probe(ctx, host, port, "example.com")
	if err == nil && (res == nil || res.TCPError == nil) {
		t.Fatalf("expected SSRF protection to block dialing loopback %s:%d", host, port)
	}

	// 2. Block private / link-local metadata / CGNAT / unspecified IPs
	for _, blockedIP := range []string{"127.0.0.1", "::1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0"} {
		r, pErr := prober.Probe(ctx, blockedIP, 443, "example.com")
		if pErr == nil && (r == nil || r.TCPError == nil) {
			t.Fatalf("expected SSRF protection to block %s", blockedIP)
		}
		if r != nil && r.TCPError != nil && !strings.Contains(strings.ToLower(r.TCPError.Error()), "blocked") && !strings.Contains(strings.ToLower(r.TCPError.Error()), "private") {
			t.Fatalf("expected explicit SSRF block error for %s, got: %v", blockedIP, r.TCPError)
		}
	}

	// 3. Reject CRLF / whitespace in serverName and dest
	for _, tc := range []struct {
		dest string
		sni  string
	}{
		{dest: "example.com", sni: "evil.com\r\nX-Injected: true"},
		{dest: "example.com", sni: "evil.com extra"},
		{dest: "evil.com\r\n:443", sni: "example.com"},
		{dest: "evil.com :443", sni: "example.com"},
	} {
		r, pErr := prober.Probe(ctx, tc.dest, 443, tc.sni)
		if pErr == nil && (r == nil || r.TCPError == nil) {
			t.Fatalf("expected CRLF/whitespace rejection for dest=%q sni=%q", tc.dest, tc.sni)
		}
	}
}

