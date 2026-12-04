package agent

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"
)

func generateSelfSignedCertForRTTTest(t *testing.T) tls.Certificate {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "relay.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	return tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
}

func TestRTTProber_TCPAndTLSProbes(t *testing.T) {
	// 1. Plain TCP listener
	tcpLis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("tcp listen failed: %v", err)
	}
	defer tcpLis.Close()
	go func() {
		for {
			c, err := tcpLis.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()
	tcpPort := tcpLis.Addr().(*net.TCPAddr).Port

	// 2. TLS listener
	cert := generateSelfSignedCertForRTTTest(t)
	tlsLis, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatalf("tls listen failed: %v", err)
	}
	defer tlsLis.Close()
	go func() {
		for {
			c, err := tlsLis.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				if tc, ok := conn.(*tls.Conn); ok {
					_ = tc.Handshake()
				}
			}(c)
		}
	}()
	tlsPort := tlsLis.Addr().(*net.TCPAddr).Port

	prober := NewRTTProber().WithPerTargetTimeout(3 * time.Second)
	results := prober.ProbeTargets(context.Background(), []OutboundProbeTarget{
		{Tag: "z-tls-relay", Protocol: "vless", Address: "127.0.0.1", Port: tlsPort, Security: "tls", ServerName: "relay.example.com"},
		{Tag: "a-plain-ss", Protocol: "shadowsocks", Address: "127.0.0.1", Port: tcpPort, Security: "none"},
	})

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// Results must be sorted by Tag
	if results[0].Tag != "a-plain-ss" || !results[0].OK || results[0].TCPRttMs < 1 || results[0].TLSRttMs != 0 {
		t.Fatalf("unexpected plain TCP result: %+v", results[0])
	}
	if results[1].Tag != "z-tls-relay" || !results[1].OK || results[1].TCPRttMs < 1 || results[1].TLSRttMs < 1 {
		t.Fatalf("unexpected TLS result: %+v", results[1])
	}
}

func TestRTTProber_BlocksCloudMetadataAndInvalidTargets(t *testing.T) {
	prober := NewRTTProber().WithPerTargetTimeout(1 * time.Second)

	blockedCases := []OutboundProbeTarget{
		{Tag: "aws-imds-v4", Protocol: "vless", Address: "169.254.169.254", Port: 80},
		{Tag: "aws-imds-v6", Protocol: "vless", Address: "fd00:ec2::254", Port: 80},
		{Tag: "link-local-v6", Protocol: "vless", Address: "fe80::1", Port: 443},
		{Tag: "unspec-v4", Protocol: "vless", Address: "0.0.0.0", Port: 443},
		{Tag: "unspec-v6", Protocol: "vless", Address: "::", Port: 443},
		{Tag: "bad-port-zero", Protocol: "vless", Address: "203.0.113.10", Port: 0},
		{Tag: "bad-port-high", Protocol: "vless", Address: "203.0.113.10", Port: 70000},
	}

	results := prober.ProbeTargets(context.Background(), blockedCases)
	for _, r := range results {
		if r.OK {
			t.Fatalf("expected blocked/invalid target %s (%s:%d) to fail, got OK", r.Tag, r.Address, r.Port)
		}
		if strings.TrimSpace(r.Error) == "" {
			t.Fatalf("expected non-empty error for %s", r.Tag)
		}
	}

	// Verify normal private/VPC relay IPs and public IPs are NOT blocked by IsBlockedProbeIP
	for _, allowed := range []string{"10.0.1.5", "172.16.5.2", "192.168.10.20", "203.0.113.10", "2001:db8::1"} {
		if IsBlockedProbeIP(net.ParseIP(allowed)) {
			t.Fatalf("expected %s to be allowed by probe policy", allowed)
		}
	}
}
