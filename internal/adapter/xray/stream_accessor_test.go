package xray

import (
	"testing"

	"panel/internal/pkg/crypto"
	"panel/internal/xrayrpc"
)

func TestInboundStreamAccessor_VisionFlowResolution(t *testing.T) {
	tests := []struct {
		name         string
		protocol     string
		streamJSON   string
		settingsJSON string
		wantFlow     string
	}{
		{
			name:       "VLESS TCP REALITY default -> vision",
			protocol:   "vless",
			streamJSON: `{"network":"tcp","security":"reality","realitySettings":{"dest":"example.com:443"}}`,
			wantFlow:   "xtls-rprx-vision",
		},
		{
			name:       "VLESS TCP TLS default -> vision",
			protocol:   "vless",
			streamJSON: `{"network":"tcp","security":"tls"}`,
			wantFlow:   "xtls-rprx-vision",
		},
		{
			name:         "VLESS TCP REALITY explicit none -> empty",
			protocol:     "vless",
			streamJSON:   `{"network":"tcp","security":"reality"}`,
			settingsJSON: `{"flow":"none"}`,
			wantFlow:     "",
		},
		{
			name:         "VLESS TCP REALITY custom flow -> custom",
			protocol:     "vless",
			streamJSON:   `{"network":"tcp","security":"reality"}`,
			settingsJSON: `{"flow":"xtls-rprx-vision-udp443"}`,
			wantFlow:     "xtls-rprx-vision-udp443",
		},
		{
			name:       "VLESS WS TLS -> empty (non-tcp never carries flow)",
			protocol:   "vless",
			streamJSON: `{"network":"ws","security":"tls"}`,
			wantFlow:   "",
		},
		{
			name:       "VLESS XHTTP REALITY -> empty",
			protocol:   "vless",
			streamJSON: `{"network":"xhttp","security":"reality"}`,
			wantFlow:   "",
		},
		{
			name:       "Trojan TCP TLS -> empty (non-vless)",
			protocol:   "trojan",
			streamJSON: `{"network":"tcp","security":"tls"}`,
			wantFlow:   "",
		},
		{
			name:       "VLESS TCP none security -> empty",
			protocol:   "vless",
			streamJSON: `{"network":"tcp","security":"none"}`,
			wantFlow:   "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			accessor := xrayrpc.NewStreamAccessor(tt.streamJSON, tt.settingsJSON)
			got := accessor.ResolveVisionFlow(tt.protocol)
			if got != tt.wantFlow {
				t.Errorf("ResolveVisionFlow() = %q, want %q", got, tt.wantFlow)
			}
		})
	}
}

func TestInboundStreamAccessor_ShadowsocksMethod(t *testing.T) {
	tests := []struct {
		name         string
		settingsJSON string
		wantMethod   string
	}{
		{
			name:         "default fallback",
			settingsJSON: `{}`,
			wantMethod:   "aes-128-gcm",
		},
		{
			name:         "explicit method",
			settingsJSON: `{"method":"aes-256-gcm"}`,
			wantMethod:   "aes-256-gcm",
		},
		{
			name:         "legacy cipher alias",
			settingsJSON: `{"cipher":"chacha20-poly1305"}`,
			wantMethod:   "chacha20-poly1305",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			accessor := xrayrpc.NewStreamAccessor("", tt.settingsJSON)
			if got := accessor.ResolveShadowsocksMethod(); got != tt.wantMethod {
				t.Errorf("ResolveShadowsocksMethod() = %q, want %q", got, tt.wantMethod)
			}
		})
	}
}

func TestInboundStreamAccessor_RealityAndTransports(t *testing.T) {
	streamJSON := `{
		"network": "ws",
		"security": "reality",
		"realitySettings": {
			"serverNames": ["example.com"],
			"privateKey": "OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc",
			"shortIds": ["0123456789abcdef"]
		},
		"wsSettings": {
			"path": "/websocket",
			"headers": {"Host": "ws.example.com"}
		},
		"xhttpSettings": {
			"path": "/xhttp-path",
			"mode": "auto",
			"host": "xhttp.example.com"
		}
	}`

	accessor := xrayrpc.NewStreamAccessor(streamJSON, "")

	if accessor.Network() != "ws" {
		t.Errorf("Network() = %s, want ws", accessor.Network())
	}
	if accessor.Security() != "reality" {
		t.Errorf("Security() = %s, want reality", accessor.Security())
	}
	if accessor.GetRealityServerName() != "example.com" {
		t.Errorf("GetRealityServerName() = %s, want example.com", accessor.GetRealityServerName())
	}
	if accessor.GetRealityShortID() != "0123456789abcdef" {
		t.Errorf("GetRealityShortID() = %s, want 0123456789abcdef", accessor.GetRealityShortID())
	}
	if crypto.DerivePublicKeyFromPrivate(accessor.StreamSettings.RealitySettings.PrivateKey) == "" {
		t.Errorf("expected auto-derived public key from private key")
	}
	if accessor.GetWSPath() != "/websocket" {
		t.Errorf("GetWSPath() = %s, want /websocket", accessor.GetWSPath())
	}
	if accessor.GetWSHost() != "ws.example.com" {
		t.Errorf("GetWSHost() = %s, want ws.example.com", accessor.GetWSHost())
	}
	if accessor.GetXHTTPPath() != "/xhttp-path" {
		t.Errorf("GetXHTTPPath() = %s, want /xhttp-path", accessor.GetXHTTPPath())
	}
	if accessor.GetXHTTPMode() != "auto" {
		t.Errorf("GetXHTTPMode() = %s, want auto", accessor.GetXHTTPMode())
	}
	if accessor.GetXHTTPHost() != "xhttp.example.com" {
		t.Errorf("GetXHTTPHost() = %s, want xhttp.example.com", accessor.GetXHTTPHost())
	}
}

func TestStreamAccessor_FirstHeaderHost_WSHostPriority_And_RealityTarget(t *testing.T) {
	// Deterministic precedence: "Host" > "host" > remaining case-insensitive keys sorted lexically
	if got := xrayrpc.FirstHeaderHost(map[string]string{"hOsT": "z.example", "HOst": "a.example", "host": "lower.example", "Host": "canon.example"}); got != "canon.example" {
		t.Fatalf("expected exact Host, got %q", got)
	}
	if got := xrayrpc.FirstHeaderHost(map[string]string{"hOsT": "z.example", "HOst": "a.example", "host": "lower.example"}); got != "lower.example" {
		t.Fatalf("expected exact host, got %q", got)
	}
	if got := xrayrpc.FirstHeaderHost(map[string]string{"hOsT": "z.example", "HOst": "a.example"}); got != "a.example" {
		t.Fatalf("expected lexically first variant HOst, got %q", got)
	}

	// wsSettings.host takes priority over headers.Host
	wsAcc := xrayrpc.NewStreamAccessor(`{"network":"ws","wsSettings":{"host":" top.example ","headers":{"Host":"hdr.example"}}}`, "")
	if got := wsAcc.GetWSHost(); got != "top.example" {
		t.Fatalf("expected ws.host priority, got %q", got)
	}

	// REALITY target > dest and numeric uint16 port support
	rtTarget := xrayrpc.NewStreamAccessor(`{"security":"reality","realitySettings":{"dest":"old.example:443","target":"new.example:8443"}}`, "")
	if got := rtTarget.GetRealityTarget(); got != "new.example:8443" {
		t.Fatalf("expected target priority, got %q", got)
	}
	rtNum := xrayrpc.NewStreamAccessor(`{"security":"reality","realitySettings":{"target":443}}`, "")
	if got := rtNum.GetRealityTarget(); got != "443" {
		t.Fatalf("expected numeric target 443, got %q", got)
	}
	rtBad := xrayrpc.NewStreamAccessor(`{"security":"reality","realitySettings":{"target":70000}}`, "")
	if rtBad.StreamSettings != nil && rtBad.StreamSettings.RealitySettings != nil && rtBad.GetRealityTarget() != "" {
		t.Fatalf("expected out-of-range uint16 port rejected, got %q", rtBad.GetRealityTarget())
	}
}
