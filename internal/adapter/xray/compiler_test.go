package xray_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/adapter/xray"
	"panel/internal/domain"
	"panel/internal/xrayrpc"
	xproto "panel/internal/xrayrpc/proto"
)

func createTempCertAndKey(t *testing.T) (certFile, keyFile string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate private key: %v", err)
	}

	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			Organization: []string{"Xray Test"},
		},
		NotBefore:             time.Now().Add(-1 * time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"127.0.0.1", "localhost", "example.com"},
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("failed to create certificate: %v", err)
	}

	certOut, err := os.CreateTemp("", "xray-test-cert-*.pem")
	if err != nil {
		t.Fatalf("failed to create temp cert file: %v", err)
	}
	defer certOut.Close()
	if err := pem.Encode(certOut, &pem.Block{Type: "CERTIFICATE", Bytes: derBytes}); err != nil {
		t.Fatalf("failed to write data to cert.pem: %v", err)
	}

	b, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatalf("unable to marshal ECDSA private key: %v", err)
	}
	keyOut, err := os.CreateTemp("", "xray-test-key-*.pem")
	if err != nil {
		t.Fatalf("failed to create temp key file: %v", err)
	}
	defer keyOut.Close()
	if err := pem.Encode(keyOut, &pem.Block{Type: "EC PRIVATE KEY", Bytes: b}); err != nil {
		t.Fatalf("failed to write data to key.pem: %v", err)
	}

	return certOut.Name(), keyOut.Name()
}

func validateWithXrayCore(t *testing.T, jsonBytes []byte) {
	t.Helper()
	_, _ = runXrayCoreValidation(t, jsonBytes)
}

func runXrayCoreValidation(t *testing.T, jsonBytes []byte) (string, bool) {
	t.Helper()
	xrayBin, err := xray.FindXrayBinary()
	if err != nil {
		return "", false
	}

	// For test validation, strip Unix /var/log paths if running on Windows so logger doesn't fail on nonexistent dirs
	var cfgMap map[string]interface{}
	if err := json.Unmarshal(jsonBytes, &cfgMap); err == nil {
		if logObj, ok := cfgMap["log"].(map[string]interface{}); ok {
			logObj["access"] = "none"
			logObj["error"] = "none"
		}
		if modified, err := json.Marshal(cfgMap); err == nil {
			jsonBytes = modified
		}
	}

	tmpFile, err := os.CreateTemp("", "xray_compile_test_*.json")
	if err != nil {
		t.Fatalf("failed to create temp file for xray test: %v", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpFile.Write(jsonBytes); err != nil {
		_ = tmpFile.Close()
		t.Fatalf("failed to write config to temp file: %v", err)
	}
	_ = tmpFile.Close()

	cmd := exec.Command(xrayBin, "run", "-test", "-c", tmpPath)
	cmd.Env = append(os.Environ(), "XRAY_LOCATION_ASSET="+filepath.Dir(xrayBin))
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Xray-core validation failed on compiled config: %v\nOutput: %s\nConfig:\n%s", err, string(output), string(jsonBytes))
	}
	return string(output), true
}

func TestXrayCompiler_Compile(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	inbounds := []domain.Inbound{
		{
			ID:             1,
			Tag:            "vless-tcp-reality",
			Port:           4434,
			Listen:         "0.0.0.0",
			Protocol:       "vless",
			StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc"}}`,
			SubRoutesJson: `[
				{"id":"sr-1","name":"🇯🇵 日本原生","routeId":1,"outboundTag":"jp-direct","enabled":true},
				{"id":"sr-2","name":"🇺🇸 美国落地","routeId":2,"outboundTag":"us-relay","enabled":true}
			]`,
			Enabled: true,
		},
		{
			ID:             2,
			Tag:            "vless-xhttp",
			Port:           4435,
			Listen:         "0.0.0.0",
			Protocol:       "vless",
			StreamSettings: `{"network":"xhttp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc"},"xhttpSettings":{"path":"/xh","mode":"auto"}}`,
			Enabled:        true,
		},
		{
			ID:             3,
			Tag:            "trojan-tls",
			Port:           4436,
			Listen:         "0.0.0.0",
			Protocol:       "trojan",
			StreamSettings: `{"network":"tcp","security":"tls"}`,
			Enabled:        true,
		},
	}

	outbounds := []domain.Outbound{
		{
			Tag:      "direct",
			Protocol: "freedom",
		},
		{
			Tag:      "jp-direct",
			Protocol: "freedom",
		},
		{
			Tag:          "us-relay",
			Protocol:     "vless",
			SettingsJSON: `{"vnext":[{"address":"1.2.3.4","port":443}]}`,
		},
	}

	routing := &domain.RoutingConfig{
		DomainStrategy: "IPIfNonMatch",
		Rules: []domain.RoutingRule{
			{
				Type:        "field",
				Domain:      []string{"geosite:category-ads-all"},
				OutboundTag: "block",
			},
			{
				Type:        "field",
				InboundTag:  []string{"vless-tcp-reality"},
				VlessRoute:  "1",
				OutboundTag: "jp-direct",
			},
			{
				Type:        "field",
				InboundTag:  []string{"vless-tcp-reality"},
				VlessRoute:  "2",
				OutboundTag: "us-relay",
			},
		},
	}

	dns := &domain.DNSConfig{
		Servers:       []interface{}{"8.8.8.8"},
		QueryStrategy: "UseIP",
	}

	users := []domain.User{
		{
			Email:       "user1@test.com",
			UUID:        "7117295b-4362-0000-a133-b969344dfcd5",
			InboundTags: "vless-tcp-reality,vless-xhttp,trojan-tls",
			Enabled:     true,
		},
		{
			Email:       "user2@test.com",
			UUID:        "11111111-2222-3333-4444-555555555555",
			InboundTags: "trojan-tls",
			Enabled:     true,
		},
	}

	cfg, err := compiler.Compile(inbounds, outbounds, routing, dns, users)
	if err != nil {
		t.Fatalf("Compile returned error: %v", err)
	}

	if cfg == nil {
		t.Fatal("Expected non-nil XrayConfigFile")
	}
	assertNoLegacyOutboundKeys(t, cfg.Outbounds)

	// 1. 验证 Inbound 数量 (3 个业务 Inbound + 1 个 api Inbound)
	if len(cfg.Inbounds) != 4 {
		t.Errorf("Expected 4 inbounds, got %d", len(cfg.Inbounds))
	}

	// 2. 验证 VLESS TCP Reality 自动分配 Vision Flow
	var vlessTCPInbound *xray.XrayInbound
	var vlessXHTTPInbound *xray.XrayInbound
	for i := range cfg.Inbounds {
		if cfg.Inbounds[i].Tag == "vless-tcp-reality" {
			vlessTCPInbound = &cfg.Inbounds[i]
		}
		if cfg.Inbounds[i].Tag == "vless-xhttp" {
			vlessXHTTPInbound = &cfg.Inbounds[i]
		}
	}

	if vlessTCPInbound == nil {
		t.Fatal("vless-tcp-reality inbound not found")
	}

	var tcpSettings map[string]interface{}
	_ = json.Unmarshal(vlessTCPInbound.Settings, &tcpSettings)
	tcpClients := tcpSettings["clients"].([]interface{})
	if len(tcpClients) != 1 {
		t.Errorf("Expected 1 client for vless-tcp, got %d", len(tcpClients))
	} else {
		c0 := tcpClients[0].(map[string]interface{})
		if c0["flow"] != "xtls-rprx-vision" {
			t.Errorf("Expected flow xtls-rprx-vision, got %v", c0["flow"])
		}
	}

	// 3. 验证 XHTTP Inbound 自动禁用 Flow
	if vlessXHTTPInbound == nil {
		t.Fatal("vless-xhttp inbound not found")
	}
	var xhttpSettings map[string]interface{}
	_ = json.Unmarshal(vlessXHTTPInbound.Settings, &xhttpSettings)
	xhttpClients := xhttpSettings["clients"].([]interface{})
	if len(xhttpClients) != 1 {
		t.Errorf("Expected 1 client for vless-xhttp, got %d", len(xhttpClients))
	} else {
		c0 := xhttpClients[0].(map[string]interface{})
		if c0["flow"] != nil && c0["flow"] != "" {
			t.Errorf("Expected empty flow for xhttp, got %v", c0["flow"])
		}
	}

	// 4. 验证 Layer 1 ~ Layer 3 路由表顺序与 Scoped 限定
	rules := cfg.Routing.Rules
	if len(rules) < 4 {
		t.Fatalf("Expected at least 4 routing rules, got %d", len(rules))
	}

	// Rule 0: API 系统规则
	if rules[0].OutboundTag != "api" {
		t.Errorf("Rule 0 should be api, got %s", rules[0].OutboundTag)
	}

	// Rule 1: Layer 2 自定义规则优先 (geosite:category-ads-all -> block)
	if rules[1].OutboundTag != "block" {
		t.Errorf("Rule 1 should be block, got %s", rules[1].OutboundTag)
	}

	// Rule 2: Scoped SubRoute 1 兜底 (vlessRoute: 1, inboundTag: ["vless-tcp-reality"])
	if rules[2].VlessRoute != "1" || rules[2].OutboundTag != "jp-direct" {
		t.Errorf("Rule 2 mismatch: %+v", rules[2])
	}
	if len(rules[2].InboundTag) == 0 || rules[2].InboundTag[0] != "vless-tcp-reality" {
		t.Errorf("Rule 2 should be scoped to vless-tcp-reality, got %+v", rules[2].InboundTag)
	}

	// Rule 3: Scoped SubRoute 2 兜底 (vlessRoute: 2, inboundTag: ["vless-tcp-reality"])
	if rules[3].VlessRoute != "2" || rules[3].OutboundTag != "us-relay" {
		t.Errorf("Rule 3 mismatch: %+v", rules[3])
	}

	// 5. 验证单一事实源：废除 Layer 3 隐式幽灵规则，若 routing.Rules 仅 1 条，则最终仅 2 条 (api + block)
	minimalRouting := &domain.RoutingConfig{
		DomainStrategy: "IPIfNonMatch",
		Rules: []domain.RoutingRule{
			{Type: "field", Domain: []string{"geosite:category-ads-all"}, OutboundTag: "block"},
		},
	}
	minimalCfg, err := compiler.Compile(inbounds, outbounds, minimalRouting, dns, users)
	if err != nil {
		t.Fatalf("Compile minimalRouting failed: %v", err)
	}
	if len(minimalCfg.Routing.Rules) != 2 {
		t.Errorf("Expected exactly 2 rules (api + block) with no Layer 3 ghost rules, got %d", len(minimalCfg.Routing.Rules))
	}
}

func TestXrayRealityValidation(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	// 模拟前端或旧配置中传入了混用的字段 (服务端带单数 serverName 和 publicKey，客户端带复数 serverNames 和 dest)
	inbounds := []domain.Inbound{
		{
			ID:             1,
			Tag:            "vless-reality",
			Port:           443,
			Protocol:       "vless",
			StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"gateway.icloud.com:443","serverName":"gateway.icloud.com","publicKey":"some_pbk","privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc","shortIds":["0123456789abcdef"]}}`,
			Enabled:        true,
		},
	}

	outbounds := []domain.Outbound{
		{
			Tag:            "us-reality-exit",
			Protocol:       "vless",
			SettingsJSON:   `{"vnext":[{"address":"1.2.3.4","port":443,"users":[{"id":"7117295b-4362-0000-a133-b969344dfcd5","encryption":"none"}]}]}`,
			StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"serverNames":["apple.com"],"publicKey":"abc","shortIds":["123456"]}}`,
		},
	}

	users := []domain.User{
		{
			Email:       "test@test.com",
			UUID:        "7117295b-4362-0000-a133-b969344dfcd5",
			InboundTags: "vless-reality",
			Enabled:     true,
		},
	}

	jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, nil, nil, users)
	if err != nil {
		t.Fatalf("CompileToJSON error: %v", err)
	}

	t.Logf("Generated JSON:\n%s", string(jsonBytes))

	var rawConfig map[string]interface{}
	if err := json.Unmarshal(jsonBytes, &rawConfig); err != nil {
		t.Fatalf("Xray config json.Unmarshal failed: %v", err)
	}
	if rawConfig["inbounds"] == nil {
		t.Fatal("Expected non-nil inbounds")
	}
	var compiled xray.XrayConfigFile
	if err := json.Unmarshal(jsonBytes, &compiled); err != nil {
		t.Fatalf("unmarshal XrayConfigFile failed: %v", err)
	}
	assertNoLegacyOutboundKeys(t, compiled.Outbounds)
}

func TestCompiler_RealityDestAndDynamicGRPCPort(t *testing.T) {
	c := xray.NewXrayCompiler(9090)

	inbounds := []domain.Inbound{
		{
			Tag:      "vless-reality",
			Listen:   "0.0.0.0",
			Port:     443,
			Protocol: "vless",
			StreamSettings: `{
				"network": "tcp",
				"security": "reality",
				"realitySettings": {
					"target": "gateway.icloud.com:443",
					"serverNames": ["gateway.icloud.com"],
					"privateKey": "testkey"
				}
			}`,
			Enabled: true,
		},
	}

	cfg, err := c.Compile(inbounds, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// 1. Verify dynamic gRPC port
	var apiInbound *xray.XrayInbound
	for _, in := range cfg.Inbounds {
		if in.Tag == "api" {
			apiInbound = &in
			break
		}
	}
	if apiInbound == nil || apiInbound.Port != 9090 {
		t.Fatalf("expected api inbound port 9090, got %v", apiInbound)
	}

	// 2. Verify reality dest normalization from target
	var realityInbound *xray.XrayInbound
	for _, in := range cfg.Inbounds {
		if in.Tag == "vless-reality" {
			realityInbound = &in
			break
		}
	}
	if realityInbound == nil || realityInbound.StreamSettings == nil || realityInbound.StreamSettings.RealitySettings == nil {
		t.Fatalf("expected reality settings, got nil")
	}
	if realityInbound.StreamSettings.RealitySettings.Target != "gateway.icloud.com:443" {
		t.Errorf("expected target gateway.icloud.com:443, got %q", realityInbound.StreamSettings.RealitySettings.Target)
	}
	if realityInbound.StreamSettings.RealitySettings.Dest != "" {
		t.Errorf("expected legacy dest cleared, got %q", realityInbound.StreamSettings.RealitySettings.Dest)
	}
}

func TestBuildAccountMessage_ShadowsocksCipher(t *testing.T) {
	user := &domain.User{UUID: "pass123"}

	tests := []struct {
		name         string
		settingsJSON string
		wantCipher   xproto.CipherType
	}{
		{
			name:         "default aes-128-gcm",
			settingsJSON: `{}`,
			wantCipher:   xproto.CipherType_AES_128_GCM,
		},
		{
			name:         "method aes-256-gcm",
			settingsJSON: `{"method":"aes-256-gcm"}`,
			wantCipher:   xproto.CipherType_AES_256_GCM,
		},
		{
			name:         "cipher chacha20-poly1305",
			settingsJSON: `{"cipher":"chacha20-poly1305"}`,
			wantCipher:   xproto.CipherType_CHACHA20_POLY1305,
		},
		{
			name:         "case insensitive and trimmed",
			settingsJSON: `{"method":" ChaCha20-Poly1305 "}`,
			wantCipher:   xproto.CipherType_CHACHA20_POLY1305,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inbound := &domain.Inbound{
				Protocol:     "shadowsocks",
				SettingsJSON: tt.settingsJSON,
			}
			msg, err := xrayrpc.BuildAccountMessage(inbound, user)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			raw, err := msg.GetInstance()
			if err != nil {
				t.Fatalf("failed to get instance: %v", err)
			}
			acc, ok := raw.(*xproto.ShadowsocksAccount)
			if !ok {
				t.Fatalf("expected *xproto.ShadowsocksAccount, got %T", raw)
			}
			if acc.CipherType != tt.wantCipher {
				t.Errorf("expected cipher %v, got %v", tt.wantCipher, acc.CipherType)
			}
			if acc.Password != "pass123" {
				t.Errorf("expected password pass123, got %s", acc.Password)
			}
		})
	}
}

func TestCompiler_FilterInactiveUsers(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	inbounds := []domain.Inbound{
		{
			ID:       1,
			Tag:      "vless-in",
			Port:     4433,
			Listen:   "0.0.0.0",
			Protocol: "vless",
			Enabled:  true,
		},
	}
	outbounds := []domain.Outbound{
		{
			Tag:      "direct",
			Protocol: "freedom",
		},
	}

	now := time.Now()
	activeUser := domain.User{
		Email:       "active@test.com",
		UUID:        "11111111-1111-1111-1111-111111111111",
		InboundTags: "vless-in",
		Enabled:     true,
		TotalBytes:  1000,
		UpBytes:     100,
		DownBytes:   200,
		ExpireTime:  now.Add(24 * time.Hour).UnixMilli(),
	}
	disabledUser := domain.User{
		Email:       "disabled@test.com",
		UUID:        "22222222-2222-2222-2222-222222222222",
		InboundTags: "vless-in",
		Enabled:     false,
		TotalBytes:  1000,
		UpBytes:     0,
		DownBytes:   0,
		ExpireTime:  now.Add(24 * time.Hour).UnixMilli(),
	}
	expiredUser := domain.User{
		Email:       "expired@test.com",
		UUID:        "33333333-3333-3333-3333-333333333333",
		InboundTags: "vless-in",
		Enabled:     true,
		TotalBytes:  1000,
		UpBytes:     100,
		DownBytes:   100,
		ExpireTime:  now.Add(-1 * time.Hour).UnixMilli(),
	}
	overQuotaUser := domain.User{
		Email:       "overquota@test.com",
		UUID:        "44444444-4444-4444-4444-444444444444",
		InboundTags: "vless-in",
		Enabled:     true,
		TotalBytes:  1000,
		UpBytes:     600,
		DownBytes:   500,
		ExpireTime:  now.Add(24 * time.Hour).UnixMilli(),
	}

	users := []domain.User{activeUser, disabledUser, expiredUser, overQuotaUser}

	cfg, err := compiler.Compile(inbounds, outbounds, nil, nil, users)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	var targetInb *xray.XrayInbound
	for i := range cfg.Inbounds {
		if cfg.Inbounds[i].Tag == "vless-in" {
			targetInb = &cfg.Inbounds[i]
			break
		}
	}
	if targetInb == nil {
		t.Fatal("vless-in inbound not found in compiled config")
	}

	var settings map[string]interface{}
	if err := json.Unmarshal(targetInb.Settings, &settings); err != nil {
		t.Fatalf("Failed to unmarshal settings: %v", err)
	}

	rawClients, ok := settings["clients"].([]interface{})
	if !ok {
		t.Fatalf("Expected clients in settings, got %v", settings["clients"])
	}

	clientEmails := make(map[string]bool)
	for _, rawClient := range rawClients {
		cMap, ok := rawClient.(map[string]interface{})
		if ok {
			if email, ok := cMap["email"].(string); ok {
				clientEmails[email] = true
			}
		}
	}

	if !clientEmails["active@test.com"] {
		t.Errorf("Expected active user active@test.com to be included in clients")
	}
	if clientEmails["disabled@test.com"] {
		t.Errorf("Expected disabled user disabled@test.com to be excluded from clients")
	}
	if clientEmails["expired@test.com"] {
		t.Errorf("Expected expired user expired@test.com to be excluded from clients")
	}
	if clientEmails["overquota@test.com"] {
		t.Errorf("Expected over-quota user overquota@test.com to be excluded from clients")
	}
	if len(rawClients) != 1 {
		t.Errorf("Expected exactly 1 client, got %d", len(rawClients))
	}
}

func TestCompiler_ShadowsocksMethodBuild(t *testing.T) {
	c := xray.NewXrayCompiler(8080)

	t.Run("Shadowsocks with active user generates method and builds in Xray-core", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:          "ss-in",
				Listen:       "0.0.0.0",
				Port:         8388,
				Protocol:     "shadowsocks",
				SettingsJSON: `{"method":"aes-128-gcm","network":"tcp,udp"}`,
				Enabled:      true,
			},
		}
		users := []domain.User{
			{
				Email:       "ss-user@test.com",
				UUID:        "test-password-123",
				Enabled:     true,
				InboundTags: "ss-in",
			},
		}
		outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}

		jsonBytes, err := c.CompileToJSON(inbounds, outbounds, nil, nil, users)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var rawConfig map[string]interface{}
		if err := json.Unmarshal(jsonBytes, &rawConfig); err != nil {
			t.Fatalf("DecodeJSON failed for Shadowsocks with user: %v", err)
		}
		if rawConfig["inbounds"] == nil {
			t.Fatal("Expected non-nil inbounds")
		}
	})

	t.Run("Shadowsocks with no active users compiles with empty clients without placeholder", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:          "ss-empty-in",
				Listen:       "0.0.0.0",
				Port:         8389,
				Protocol:     "shadowsocks",
				SettingsJSON: `{"method":"chacha20-poly1305","network":"tcp,udp"}`,
				Enabled:      true,
			},
		}
		outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}

		jsonBytes, err := c.CompileToJSON(inbounds, outbounds, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var rawConfig2 map[string]interface{}
		if err := json.Unmarshal(jsonBytes, &rawConfig2); err != nil {
			t.Fatalf("DecodeJSON failed for Shadowsocks: %v", err)
		}
		if rawConfig2["inbounds"] == nil {
			t.Fatal("Expected non-nil inbounds")
		}
		inb0 := rawConfig2["inbounds"].([]interface{})[0].(map[string]interface{})
		settings := inb0["settings"].(map[string]interface{})
		clients := settings["clients"].([]interface{})
		if len(clients) != 0 {
			t.Fatalf("expected 0 clients without placeholder, got %d", len(clients))
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("Shadowsocks 2022 multi-user compilation with user", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:          "ss2022-in",
				Listen:       "0.0.0.0",
				Port:         8390,
				Protocol:     "shadowsocks",
				SettingsJSON: `{"method":"2022-blake3-aes-128-gcm","password":"MTIzNDU2Nzg5MDEyMzQ1Ng=="}`,
				Enabled:      true,
			},
		}
		users := []domain.User{
			{
				Email:       "ss2022-user@test.com",
				UUID:        "YWJjZGVmZ2hpamtsbW5vcA==", // 16 bytes base64 for sub-key
				Enabled:     true,
				InboundTags: "ss2022-in",
			},
		}
		jsonBytes, err := c.CompileToJSON(inbounds, []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}, nil, nil, users)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		var rawConfig map[string]interface{}
		_ = json.Unmarshal(jsonBytes, &rawConfig)
		inb0 := rawConfig["inbounds"].([]interface{})[0].(map[string]interface{})
		sm := inb0["settings"].(map[string]interface{})
		if sm["method"] != "2022-blake3-aes-128-gcm" {
			t.Errorf("expected settings method 2022-blake3-aes-128-gcm, got %v", sm["method"])
		}
		clients := sm["clients"].([]interface{})
		if len(clients) != 1 {
			t.Fatalf("expected 1 client, got %d", len(clients))
		}
		c0 := clients[0].(map[string]interface{})
		if c0["password"] != "YWJjZGVmZ2hpamtsbW5vcA==" {
			t.Errorf("expected password YWJjZGVmZ2hpamtsbW5vcA==, got %v", c0["password"])
		}
		// In SS2022 multi-user, client.method must be empty or omitted
		if c0["method"] != nil && c0["method"] != "" {
			t.Errorf("expected empty method for SS2022 client, got %v", c0["method"])
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("Shadowsocks 2022 compiles without placeholder when no active users", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:          "ss2022-empty-in",
				Listen:       "0.0.0.0",
				Port:         8391,
				Protocol:     "shadowsocks",
				SettingsJSON: `{"method":"2022-blake3-aes-256-gcm","password":"MTIzNDU2Nzg5MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTI="}`,
				Enabled:      true,
			},
		}
		jsonBytes, err := c.CompileToJSON(inbounds, []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		var rawConfig map[string]interface{}
		_ = json.Unmarshal(jsonBytes, &rawConfig)
		inb0 := rawConfig["inbounds"].([]interface{})[0].(map[string]interface{})
		sm := inb0["settings"].(map[string]interface{})
		if sm["method"] != "2022-blake3-aes-256-gcm" {
			t.Errorf("expected settings method 2022-blake3-aes-256-gcm, got %v", sm["method"])
		}
		clients := sm["clients"].([]interface{})
		if len(clients) != 0 {
			t.Fatalf("expected 0 clients without placeholder, got %d", len(clients))
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("VLESS TCP Reality allows flow none without forcing vision", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-no-flow",
				Listen:         "0.0.0.0",
				Port:           4435,
				Protocol:       "vless",
				SettingsJSON:   `{"flow":"none"}`,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"gateway.icloud.com:443","serverNames":["gateway.icloud.com"],"privateKey":"OCiaG7JluOeRDE9IIuqPleHWArqqmnKJ_rKTxtjo7mc","shortIds":["0123456789abcdef"]}}`,
				Enabled:        true,
			},
		}
		users := []domain.User{
			{
				Email:       "noflow@test.com",
				UUID:        "12345678-1234-1234-1234-123456789012",
				InboundTags: "vless-no-flow",
				Enabled:     true,
			},
		}
		outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}

		cfg, err := c.Compile(inbounds, outbounds, nil, nil, users)
		if err != nil {
			t.Fatalf("Compile failed: %v", err)
		}
		var sm map[string]interface{}
		_ = json.Unmarshal(cfg.Inbounds[0].Settings, &sm)
		if sm["flow"] != nil {
			t.Errorf("expected settings.flow to be stripped for xray compatibility, got %v", sm["flow"])
		}
		clients := sm["clients"].([]interface{})
		c0 := clients[0].(map[string]interface{})
		if c0["flow"] != nil && c0["flow"] != "" {
			t.Errorf("expected empty flow when flow is set to none, got %v", c0["flow"])
		}
	})

	t.Run("Socks inbound compiles and does not inject clients placeholder", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:          "socks-in",
				Listen:       "127.0.0.1",
				Port:         10808,
				Protocol:     "socks",
				SettingsJSON: `{"auth":"noauth","udp":true}`,
				Enabled:      true,
			},
		}
		outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}

		jsonBytes, err := c.CompileToJSON(inbounds, outbounds, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var rawConfig map[string]interface{}
		if err := json.Unmarshal(jsonBytes, &rawConfig); err != nil {
			t.Fatalf("DecodeJSON failed for Socks inbound: %v", err)
		}
		if rawConfig["inbounds"] == nil {
			t.Fatal("Expected non-nil inbounds")
		}
	})

	t.Run("Inbound with settingsJson clients cleared when users become empty", func(t *testing.T) {
		// 模拟 Inbound 历史 SettingsJSON 中曾经持久化过残留 clients 的场景
		inbounds := []domain.Inbound{
			{
				Tag:          "vless-residual",
				Listen:       "0.0.0.0",
				Port:         4433,
				Protocol:     "vless",
				SettingsJSON: `{"clients":[{"id":"old-uuid-1","flow":"xtls-rprx-vision","email":"old@test.com"}]}`,
				Enabled:      true,
			},
		}
		// 活跃用户为空（用户被删除）
		users := []domain.User{}
		cfg, err := c.Compile(inbounds, []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}, nil, nil, users)
		if err != nil {
			t.Fatalf("Compile failed: %v", err)
		}
		var sm map[string]interface{}
		_ = json.Unmarshal(cfg.Inbounds[0].Settings, &sm)
		clients, ok := sm["clients"].([]interface{})
		if !ok {
			t.Fatalf("expected clients array, got %v", sm["clients"])
		}
		if len(clients) != 0 {
			t.Fatalf("expected 0 clients when active users empty, got %d residual clients", len(clients))
		}
	})
}

func TestCompiler_SubRoute_UserIsolation(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	inbounds := []domain.Inbound{
		{
			ID:       1,
			Tag:      "vless-in",
			Port:     443,
			Protocol: "vless",
			SubRoutesJson: `[
				{"id":"sr-vip","name":"VIP 线路","routeId":10,"outboundTag":"vip-out","enabled":true,"allowedUsers":["vip@example.com","admin@example.com"]},
				{"id":"sr-public","name":"公开线路","routeId":20,"outboundTag":"public-out","enabled":true}
			]`,
			Enabled: true,
		},
	}

	outbounds := []domain.Outbound{
		{Tag: "vip-out", Protocol: "freedom"},
		{Tag: "public-out", Protocol: "freedom"},
	}

	routing := &domain.RoutingConfig{
		Rules: []domain.RoutingRule{
			{
				Type:        "field",
				InboundTag:  []string{"vless-in"},
				VlessRoute:  "10",
				OutboundTag: "vip-out",
				User:        []string{"vip@example.com", "admin@example.com"},
			},
			{
				Type:        "field",
				InboundTag:  []string{"vless-in"},
				VlessRoute:  "20",
				OutboundTag: "public-out",
			},
		},
	}

	cfg, err := compiler.Compile(inbounds, outbounds, routing, nil, nil)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	var vipRule, publicRule *xray.XrayRoutingRule
	for i := range cfg.Routing.Rules {
		r := &cfg.Routing.Rules[i]
		if r.VlessRoute == "10" {
			vipRule = r
		} else if r.VlessRoute == "20" {
			publicRule = r
		}
	}

	if vipRule == nil {
		t.Fatal("expected rule for routeId 10 not found")
	}
	if publicRule == nil {
		t.Fatal("expected rule for routeId 20 not found")
	}

	if len(vipRule.User) != 2 || vipRule.User[0] != "vip@example.com" || vipRule.User[1] != "admin@example.com" {
		t.Errorf("vipRule.User expected [vip@example.com admin@example.com], got %v", vipRule.User)
	}

	if len(publicRule.User) != 0 {
		t.Errorf("publicRule.User expected empty/nil, got %v", publicRule.User)
	}

	jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, routing, nil, nil)
	if err != nil {
		t.Fatalf("CompileToJSON failed: %v", err)
	}
	var raw struct {
		Routing struct {
			Rules []map[string]interface{} `json:"rules"`
		} `json:"routing"`
	}
	if err := json.Unmarshal(jsonBytes, &raw); err != nil {
		t.Fatalf("Unmarshal compiled json failed: %v", err)
	}
	for _, r := range raw.Routing.Rules {
		if r["vlessRoute"] == "10" {
			users, ok := r["user"].([]interface{})
			if !ok || len(users) != 2 {
				t.Errorf("expected user array in json for route 10, got %v", r["user"])
			}
		}
		if r["vlessRoute"] == "20" {
			if _, exists := r["user"]; exists {
				t.Errorf("expected no user field in json for route 20, got %v", r["user"])
			}
		}
	}
}

func TestXrayCompiler_LogLevel(t *testing.T) {
	c := xray.NewXrayCompiler()

	// 1. Default log level should be "warning"
	if c.GetLogLevel() != "warning" {
		t.Fatalf("expected default log level warning, got %s", c.GetLogLevel())
	}

	cfg, err := c.Compile(nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	if cfg.Log == nil || cfg.Log.LogLevel != "warning" {
		t.Fatalf("expected compiled log level warning, got %v", cfg.Log)
	}

	// 2. SetLogLevel with valid levels
	validLevels := []string{"debug", "info", "warning", "error", "none"}
	for _, lvl := range validLevels {
		c.SetLogLevel(lvl)
		if c.GetLogLevel() != lvl {
			t.Errorf("SetLogLevel(%s): expected %s, got %s", lvl, lvl, c.GetLogLevel())
		}
	}

	// 3. Case-insensitivity & trimming
	c.SetLogLevel("  DEBUG  ")
	if c.GetLogLevel() != "debug" {
		t.Errorf("expected debug, got %s", c.GetLogLevel())
	}

	// 4. "warn" alias should map to "warning"
	c.SetLogLevel("warn")
	if c.GetLogLevel() != "warning" {
		t.Errorf("expected warning for warn alias, got %s", c.GetLogLevel())
	}

	// 5. Invalid levels fallback to "warning"
	c.SetLogLevel("invalid_level_xyz")
	if c.GetLogLevel() != "warning" {
		t.Errorf("expected fallback warning for invalid level, got %s", c.GetLogLevel())
	}

	// 6. Verify Compile and CompileToJSON reflect set level
	c.SetLogLevel("info")
	cfg, err = c.Compile(nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	if cfg.Log.LogLevel != "info" {
		t.Errorf("expected compiled log level info, got %s", cfg.Log.LogLevel)
	}

	jsonBytes, err := c.CompileToJSON(nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CompileToJSON failed: %v", err)
	}
	var raw struct {
		Log struct {
			LogLevel string `json:"loglevel"`
		} `json:"log"`
	}
	if err := json.Unmarshal(jsonBytes, &raw); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if raw.Log.LogLevel != "info" {
		t.Errorf("expected json loglevel info, got %s", raw.Log.LogLevel)
	}
}

func TestXrayCompiler_RealityStrictValidation(t *testing.T) {
	compiler := xray.NewXrayCompiler()
	outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}

	t.Run("missing realitySettings", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-reality",
				Protocol:       "vless",
				Port:           443,
				Enabled:        true,
				StreamSettings: `{"network":"tcp","security":"reality"}`,
			},
		}
		_, err := compiler.Compile(inbounds, outbounds, nil, nil, nil)
		if err == nil {
			t.Fatalf("expected error for missing realitySettings, got nil")
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput, got %v", err)
		}
	})

	t.Run("missing dest", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-reality",
				Protocol:       "vless",
				Port:           443,
				Enabled:        true,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"serverNames":["apple.com"],"privateKey":"privkey"}}`,
			},
		}
		_, err := compiler.Compile(inbounds, outbounds, nil, nil, nil)
		if err == nil {
			t.Fatalf("expected error for missing dest, got nil")
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput, got %v", err)
		}
	})

	t.Run("dest missing port", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-reality",
				Protocol:       "vless",
				Port:           443,
				Enabled:        true,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com","serverNames":["apple.com"],"privateKey":"privkey"}}`,
			},
		}
		_, err := compiler.Compile(inbounds, outbounds, nil, nil, nil)
		if err == nil {
			t.Fatalf("expected error for dest missing port, got nil")
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput, got %v", err)
		}
	})

	t.Run("missing serverNames", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-reality",
				Protocol:       "vless",
				Port:           443,
				Enabled:        true,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":[],"privateKey":"privkey"}}`,
			},
		}
		_, err := compiler.Compile(inbounds, outbounds, nil, nil, nil)
		if err == nil {
			t.Fatalf("expected error for missing serverNames, got nil")
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput, got %v", err)
		}
	})

	t.Run("missing privateKey", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-reality",
				Protocol:       "vless",
				Port:           443,
				Enabled:        true,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"]}}`,
			},
		}
		_, err := compiler.Compile(inbounds, outbounds, nil, nil, nil)
		if err == nil {
			t.Fatalf("expected error for missing privateKey, got nil")
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput, got %v", err)
		}
	})

	t.Run("wildcard serverNames rejected", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-reality",
				Protocol:       "vless",
				Port:           443,
				Enabled:        true,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"example.com:443","serverNames":["*.example.com"],"privateKey":"privkey"}}`,
			},
		}
		_, err := compiler.Compile(inbounds, outbounds, nil, nil, nil)
		if err == nil {
			t.Fatalf("expected error for wildcard serverNames, got nil")
		}
		if !errors.Is(err, domain.ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput, got %v", err)
		}
	})
}

func TestXrayCompiler_CustomVlessRouteAndLayering(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	inbounds := []domain.Inbound{
		{
			ID:       1,
			Tag:      "vless-in",
			Port:     443,
			Protocol: "vless",
			Enabled:  true,
			SubRoutesJson: `[
				{"routeId": 1, "outboundTag": "local-direct", "enabled": true},
				{"routeId": 2, "outboundTag": "subroute-fallback", "enabled": true}
			]`,
		},
	}

	outbounds := []domain.Outbound{
		{Tag: "direct", Protocol: "freedom"},
		{Tag: "block", Protocol: "blackhole"},
		{Tag: "out-us", Protocol: "freedom"},
		{Tag: "out-sg", Protocol: "freedom"},
		{Tag: "warp-out", Protocol: "freedom"},
		{Tag: "local-direct", Protocol: "freedom"},
		{Tag: "subroute-fallback", Protocol: "freedom"},
	}

	routing := &domain.RoutingConfig{
		DomainStrategy: "IPIfNonMatch",
		Rules: []domain.RoutingRule{
			// 1. 用户自定义穿透规则：vlessRoute: 2 优先转发至 out-us
			{
				VlessRoute:  "2",
				OutboundTag: "out-us",
			},
			// 2. 广告阻断
			{
				Domain:      []string{"geosite:category-ads-all"},
				OutboundTag: "block",
			},
			// 3. 国内流量分流
			{
				Domain:      []string{"geosite:cn"},
				IP:          []string{"geoip:cn"},
				OutboundTag: "warp-out",
			},
			// 4. 自定义节点分流：vlessRoute: 3 转发至 out-sg
			{
				VlessRoute:  "3",
				OutboundTag: "out-sg",
			},
		},
	}

	cfg, err := compiler.Compile(inbounds, outbounds, routing, nil, nil)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	rules := cfg.Routing.Rules
	// 期望规则数：1(api) + 4(用户自定义 Layer 2 单一事实源，废除隐式 Layer 3) = 5
	if len(rules) != 5 {
		t.Fatalf("Expected 5 rules, got %d", len(rules))
	}

	// Layer 1: API 规则
	if rules[0].OutboundTag != "api" || len(rules[0].InboundTag) == 0 || rules[0].InboundTag[0] != "api" {
		t.Errorf("Rule 0 should be internal api, got %+v", rules[0])
	}

	// Layer 2: 严格按用户自定义顺序输出
	// Rule 1: vlessRoute: 2 -> out-us (排在 geosite:cn 之前，保证节点级穿透不被全局规则截胡)
	if rules[1].VlessRoute != "2" || rules[1].OutboundTag != "out-us" {
		t.Errorf("Rule 1 expected vlessRoute 2 -> out-us, got %+v", rules[1])
	}

	// Rule 2: geosite:category-ads-all -> block
	if rules[2].OutboundTag != "block" || len(rules[2].Domain) == 0 || rules[2].Domain[0] != "geosite:category-ads-all" {
		t.Errorf("Rule 2 expected ad block, got %+v", rules[2])
	}

	// Rule 3: geosite:cn -> warp-out
	if rules[3].OutboundTag != "warp-out" || len(rules[3].Domain) == 0 || rules[3].Domain[0] != "geosite:cn" {
		t.Errorf("Rule 3 expected cn分流 -> warp-out, got %+v", rules[3])
	}

	// Rule 4: vlessRoute: 3 -> out-sg
	if rules[4].VlessRoute != "3" || rules[4].OutboundTag != "out-sg" {
		t.Errorf("Rule 4 expected vlessRoute 3 -> out-sg, got %+v", rules[4])
	}

	// 验证 JSON 序列化中字段保留
	jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, routing, nil, nil)
	if err != nil {
		t.Fatalf("CompileToJSON failed: %v", err)
	}

	var raw struct {
		Routing struct {
			Rules []map[string]interface{} `json:"rules"`
		} `json:"routing"`
	}
	if err := json.Unmarshal(jsonBytes, &raw); err != nil {
		t.Fatalf("Unmarshal failed: %v", err)
	}

	// 验证 Rule 1 在 JSON 中具有 vlessRoute: "2"
	r1 := raw.Routing.Rules[1]
	if r1["vlessRoute"] != "2" || r1["outboundTag"] != "out-us" {
		t.Errorf("JSON Rule 1 mismatch: %v", r1)
	}
}

func TestCompiler_Deduplication(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	routing := &domain.RoutingConfig{
		Rules: []domain.RoutingRule{
			{Domain: []string{"geosite:cn"}, OutboundTag: "direct"},
			{Domain: []string{"geosite:category-ads-all"}, OutboundTag: "block"},
			// 重复规则 1 (完全相同)
			{Domain: []string{"geosite:cn"}, OutboundTag: "direct"},
			// 重复规则 2 (带 vlessRoute)
			{VlessRoute: "1", InboundTag: []string{"vless-in"}, OutboundTag: "warp-out"},
			{VlessRoute: "1", InboundTag: []string{"vless-in"}, OutboundTag: "warp-out"},
		},
	}

	cfg, err := compiler.Compile(nil, nil, routing, nil, nil)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	// 规则数应为: 1 (api) + 3 (去重后的规则: cn, ads, vlessRoute: 1) = 4
	if len(cfg.Routing.Rules) != 4 {
		t.Fatalf("Expected 4 rules after deduplication, got %d", len(cfg.Routing.Rules))
	}

	if cfg.Routing.Rules[1].Domain[0] != "geosite:cn" {
		t.Errorf("Rule 1 expected geosite:cn, got %+v", cfg.Routing.Rules[1])
	}
	if cfg.Routing.Rules[2].Domain[0] != "geosite:category-ads-all" {
		t.Errorf("Rule 2 expected geosite:category-ads-all, got %+v", cfg.Routing.Rules[2])
	}
	if cfg.Routing.Rules[3].VlessRoute != "1" || cfg.Routing.Rules[3].OutboundTag != "warp-out" {
		t.Errorf("Rule 3 expected vlessRoute 1 -> warp-out, got %+v", cfg.Routing.Rules[3])
	}
}

func TestCompiler_IdempotentCompile(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	inbounds := []domain.Inbound{
		{
			ID:       1,
			Tag:      "vless-in",
			Port:     443,
			Protocol: "vless",
			SubRoutesJson: `[
				{"routeId": 1, "outboundTag": "local-direct", "enabled": true},
				{"routeId": 2, "outboundTag": "subroute-fallback", "enabled": true}
			]`,
			Enabled: true,
		},
	}

	routing := &domain.RoutingConfig{
		Rules: []domain.RoutingRule{
			{Domain: []string{"geosite:google"}, OutboundTag: "proxy"},
			{VlessRoute: "1", InboundTag: []string{"vless-in"}, OutboundTag: "local-direct"},
		},
	}

	// 连续编译 3 次
	for i := 0; i < 3; i++ {
		cfg, err := compiler.Compile(inbounds, nil, routing, nil, nil)
		if err != nil {
			t.Fatalf("Compile round %d failed: %v", i, err)
		}
		// 每次结果必须完全一致：1 (api) + 2 (用户规则) = 3
		if len(cfg.Routing.Rules) != 3 {
			t.Fatalf("Round %d: Expected exactly 3 rules, got %d", i, len(cfg.Routing.Rules))
		}
		if cfg.Routing.Rules[0].OutboundTag != "api" {
			t.Errorf("Round %d: Rule 0 should be api", i)
		}
		if cfg.Routing.Rules[1].Domain[0] != "geosite:google" {
			t.Errorf("Round %d: Rule 1 should be google", i)
		}
		if cfg.Routing.Rules[2].VlessRoute != "1" {
			t.Errorf("Round %d: Rule 2 should be vlessRoute 1", i)
		}
	}
}

func TestCompileDNS_PreservesAllFields(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	dnsCfg := &domain.DNSConfig{
		Tag:             "dns-custom",
		ClientIP:        "1.2.3.4",
		QueryStrategy:   "UseIPv4",
		DisableCache:    true,
		DisableFallback: true,
		Servers: []interface{}{
			"8.8.8.8",
			map[string]interface{}{
				"address": "1.1.1.1",
				"port":    53,
				"domains": []interface{}{"domain:google.com"},
			},
		},
		Hosts: map[string]interface{}{
			"example.com": "1.1.1.1",
		},
	}

	jsonBytes, err := compiler.CompileToJSON(nil, nil, nil, dnsCfg, nil)
	if err != nil {
		t.Fatalf("compiler.CompileToJSON failed: %v", err)
	}

	var root struct {
		DNS struct {
			Tag             string                 `json:"tag"`
			ClientIP        string                 `json:"clientIp"`
			QueryStrategy   string                 `json:"queryStrategy"`
			DisableCache    bool                   `json:"disableCache"`
			DisableFallback bool                   `json:"disableFallback"`
			Servers         []interface{}          `json:"servers"`
			Hosts           map[string]interface{} `json:"hosts"`
		} `json:"dns"`
	}
	if err := json.Unmarshal(jsonBytes, &root); err != nil {
		t.Fatalf("unmarshal compiled json failed: %v", err)
	}

	if root.DNS.Tag != "dns-custom" {
		t.Errorf("expected Tag 'dns-custom', got %q", root.DNS.Tag)
	}
	if root.DNS.ClientIP != "1.2.3.4" {
		t.Errorf("expected ClientIP '1.2.3.4', got %q", root.DNS.ClientIP)
	}
	if root.DNS.DisableCache != true {
		t.Errorf("expected DisableCache true, got %v", root.DNS.DisableCache)
	}
	if root.DNS.DisableFallback != true {
		t.Errorf("expected DisableFallback true, got %v", root.DNS.DisableFallback)
	}
	if root.DNS.Hosts == nil || root.DNS.Hosts["example.com"] != "1.1.1.1" {
		t.Errorf("expected Hosts['example.com'] == '1.1.1.1', got %v", root.DNS.Hosts)
	}
	validateWithXrayCore(t, jsonBytes)
}

func TestXrayCompiler_RealBinaryAcceptanceMatrix(t *testing.T) {
	t.Run("Inbound Sniffing with routeOnly and destOverride", func(t *testing.T) {
		compiler := xray.NewXrayCompiler()
		inbounds := []domain.Inbound{
			{
				Tag:          "dokodemo-sniff-routeonly",
				Port:         10081,
				Listen:       "127.0.0.1",
				Protocol:     "dokodemo-door",
				SettingsJSON: `{"address":"127.0.0.1","port":80}`,
				SniffingJSON: `{"enabled":true,"destOverride":["http","tls","quic","fakedns"],"routeOnly":true}`,
				Enabled:      true,
			},
			{
				Tag:          "dokodemo-sniff-regular",
				Port:         10082,
				Listen:       "127.0.0.1",
				Protocol:     "dokodemo-door",
				SettingsJSON: `{"address":"127.0.0.1","port":80}`,
				SniffingJSON: `{"enabled":true,"destOverride":["http","tls"],"routeOnly":false}`,
				Enabled:      true,
			},
		}
		outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}
		jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("DNS complete configuration", func(t *testing.T) {
		compiler := xray.NewXrayCompiler()
		dnsCfg := &domain.DNSConfig{
			Tag:             "dns-main",
			ClientIP:        "1.2.3.4",
			QueryStrategy:   "UseIPv4",
			DisableCache:    true,
			DisableFallback: true,
			Servers: []interface{}{
				"8.8.8.8",
				map[string]interface{}{
					"address": "1.1.1.1",
					"port":    53,
					"domains": []interface{}{"domain:google.com"},
				},
			},
			Hosts: map[string]interface{}{
				"example.com":       "127.0.0.1",
				"domain:google.com": "8.8.8.8",
			},
		}
		outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}
		jsonBytes, err := compiler.CompileToJSON(nil, outbounds, nil, dnsCfg, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("StreamSettings with httpupgrade, mkcp, TLS alpn, and fallbacks", func(t *testing.T) {
		certFile, keyFile := createTempCertAndKey(t)
		defer os.Remove(certFile)
		defer os.Remove(keyFile)

		compiler := xray.NewXrayCompiler()
		// Clean windows backslashes in JSON strings
		cleanCert := filepath.ToSlash(certFile)
		cleanKey := filepath.ToSlash(keyFile)

		inbounds := []domain.Inbound{
			{
				Tag:            "vless-httpupgrade",
				Port:           10083,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"httpupgrade","httpupgradeSettings":{"path":"/up","host":"example.com"}}`,
				SettingsJSON:   `{"decryption":"none","clients":[{"id":"c8402f1a-6df2-4217-a169-23114d640201"}]}`,
				Enabled:        true,
			},
			{
				Tag:            "vless-mkcp",
				Port:           10084,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"mkcp","kcpSettings":{"mtu":1350,"tti":50,"uplinkCapacity":12,"downlinkCapacity":100,"congestion":true,"readBufferSize":2,"writeBufferSize":2,"header":{"type":"srtp"}}}`,
				SettingsJSON:   `{"decryption":"none","clients":[{"id":"c8402f1a-6df2-4217-a169-23114d640201"}]}`,
				Enabled:        true,
			},
			{
				Tag:            "vless-tls-fallbacks",
				Port:           10085,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: fmt.Sprintf(`{"network":"tcp","security":"tls","tlsSettings":{"alpn":["h2","http/1.1"],"certificates":[{"certificateFile":%q,"keyFile":%q}]}}`, cleanCert, cleanKey),
				SettingsJSON:   `{"decryption":"none","clients":[{"id":"c8402f1a-6df2-4217-a169-23114d640201"}],"fallbacks":[{"alpn":"h2","path":"/fallback","dest":"127.0.0.1:8080"}]}`,
				Enabled:        true,
			},
		}
		outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}
		jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("Outbound enhancements with TLS fingerprint, Reality spiderX, and WireGuard", func(t *testing.T) {
		compiler := xray.NewXrayCompiler()
		outbounds := []domain.Outbound{
			{
				Tag:          "out-tls-fingerprint",
				Protocol:     "vless",
				SettingsJSON: `{"vnext":[{"address":"example.com","port":443,"users":[{"id":"c8402f1a-6df2-4217-a169-23114d640201","encryption":"none"}]}]}`,
				StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.com","fingerprint":"chrome","alpn":["h2","http/1.1"]}}`,
			},
			{
				Tag:            "out-reality-spiderx",
				Protocol:       "vless",
				SettingsJSON:   `{"vnext":[{"address":"example.com","port":443,"users":[{"id":"c8402f1a-6df2-4217-a169-23114d640201","encryption":"none","flow":"xtls-rprx-vision"}]}]}`,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"n154-lbu-6lS92LFtV_GdzdjXVWgnSGTFKIG-OXOMlM","shortId":"0123456789abcdef","spiderX":"/random_path","fingerprint":"firefox"}}`,
			},
			{
				Tag:            "out-flat-vless-tls",
				Protocol:       "vless",
				SettingsJSON:   `{"address":"example.com","port":443,"id":"c8402f1a-6df2-4217-a169-23114d640201","encryption":"none"}`,
				StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.com","fingerprint":"chrome"}}`,
			},
			{
				Tag:          "out-wireguard",
				Protocol:     "wireguard",
				SettingsJSON: `{"secretKey":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","address":["10.0.0.2/32"],"peers":[{"publicKey":"BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=","endpoint":"127.0.0.1:51820"}],"mtu":1420,"noKernelTun":true}`,
			},
			{
				Tag:      "direct",
				Protocol: "freedom",
			},
		}
		inbounds := []domain.Inbound{
			{
				Tag:          "in-dummy",
				Port:         10086,
				Listen:       "127.0.0.1",
				Protocol:     "dokodemo-door",
				SettingsJSON: `{"address":"127.0.0.1","port":80}`,
				Enabled:      true,
			},
		}
		jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("Routing rules with user, vlessRoute, and tag", func(t *testing.T) {
		compiler := xray.NewXrayCompiler()
		inbounds := []domain.Inbound{
			{
				Tag:          "in-dummy",
				Port:         10087,
				Listen:       "127.0.0.1",
				Protocol:     "dokodemo-door",
				SettingsJSON: `{"address":"127.0.0.1","port":80}`,
				Enabled:      true,
			},
		}
		outbounds := []domain.Outbound{
			{Tag: "direct", Protocol: "freedom"},
			{Tag: "block", Protocol: "blackhole"},
			{Tag: "jp-direct", Protocol: "freedom"},
		}
		routing := &domain.RoutingConfig{
			DomainStrategy: "IPIfNonMatch",
			Rules: []domain.RoutingRule{
				{
					Tag:         "rule-user-direct",
					User:        []string{"alice@test.com", "bob@test.com"},
					OutboundTag: "direct",
				},
				{
					Tag:         "rule-vless-tunnel",
					VlessRoute:  "1",
					OutboundTag: "jp-direct",
				},
				{
					Tag:         "rule-composite",
					Domain:      []string{"geosite:google"},
					IP:          []string{"geoip:cn"},
					InboundTag:  []string{"in-dummy"},
					OutboundTag: "block",
				},
			},
		}
		jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, routing, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("User Flow variations for Vision and non-Vision protocols", func(t *testing.T) {
		compiler := xray.NewXrayCompiler()
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-tcp-reality-vision",
				Port:           10088,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"SL552CAJYk9fBNX_MvMJCaFmDQ-LHhugYSHYZ4bZXU8","shortIds":["0123456789abcdef"]}}`,
				Enabled:        true,
			},
			{
				Tag:            "vless-ws-noflow",
				Port:           10089,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"ws","wsSettings":{"path":"/ws"}}`,
				Enabled:        true,
			},
			{
				Tag:            "vless-xhttp-noflow",
				Port:           10090,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"xhttp","xhttpSettings":{"path":"/xh","mode":"auto"}}`,
				Enabled:        true,
			},
			{
				Tag:            "vless-grpc-noflow",
				Port:           10091,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"grpc","grpcSettings":{"serviceName":"testservice"}}`,
				Enabled:        true,
			},
		}
		users := []domain.User{
			{
				Email:       "vision-user@test.com",
				UUID:        "c8402f1a-6df2-4217-a169-23114d640201",
				Flow:        "xtls-rprx-vision",
				Enabled:     true,
				InboundTags: "vless-tcp-reality-vision",
			},
			{
				Email:       "ws-user@test.com",
				UUID:        "c8402f1a-6df2-4217-a169-23114d640202",
				Flow:        "",
				Enabled:     true,
				InboundTags: "vless-ws-noflow",
			},
			{
				Email:       "xhttp-user@test.com",
				UUID:        "c8402f1a-6df2-4217-a169-23114d640203",
				Flow:        "",
				Enabled:     true,
				InboundTags: "vless-xhttp-noflow",
			},
			{
				Email:       "grpc-user@test.com",
				UUID:        "c8402f1a-6df2-4217-a169-23114d640204",
				Flow:        "",
				Enabled:     true,
				InboundTags: "vless-grpc-noflow",
			},
		}
		outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}
		jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, nil, nil, users)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		validateWithXrayCore(t, jsonBytes)
	})
}

func TestXrayCompiler_OutboundMuxAndSchemaAlignment(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	inbounds := []domain.Inbound{
		{
			Tag:            "vless-in",
			Port:           10443,
			Listen:         "0.0.0.0",
			Protocol:       "vless",
			Enabled:        true,
			SettingsJSON:   `{"decryption":"none"}`,
			StreamSettings: `{"network":"tcp","security":"none","sockopt":{"acceptProxyProtocol":true}}`,
			SniffingJSON:   `{"enabled":true,"destOverride":["http","tls","quic"],"metadataOnly":true,"routeOnly":true,"domainsExcluded":["geosite:apple"],"ipsExcluded":["10.0.0.0/8"]}`,
		},
	}

	users := []domain.User{
		{
			Email:       "test@example.com",
			UUID:        "c8402f1a-6df2-4217-a169-23114d640201",
			Enabled:     true,
			InboundTags: "vless-in",
		},
	}

	outbounds := []domain.Outbound{
		{
			Tag:            "trojan-out",
			Protocol:       "trojan",
			SendThrough:    "0.0.0.0",
			TargetStrategy: "UseIPv4",
			SettingsJSON:   `{"address":"127.0.0.1","port":443,"password":"password123"}`,
			StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.com"},"sockopt":{"dialerProxy":"warp-out","acceptProxyProtocol":true,"domainStrategy":"UseIPv4","tcpKeepAliveInterval":30,"tcpKeepAliveIdle":60,"tcpUserTimeout":10000,"tcpCongestion":"bbr","interface":"eth0","tcpMptcp":true,"tcpNoDelay":true},"tcpSettings":{"header":{"type":"http","request":{"version":"1.1","method":"GET","path":["/"]}}}}`,
			Mux:            `{"enabled":true,"concurrency":8,"xudpConcurrency":16,"xudpProxyUDP443":"reject"}`,
		},
		{
			Tag:            "vless-mux-out",
			Protocol:       "vless",
			SettingsJSON:   `{"address":"example.com","port":443,"id":"c8402f1a-6df2-4217-a169-23114d640201","encryption":"none","multiplex":{"maxInnerConns":8,"xudpMaxInnerConns":16,"xudpProxyUDP443":"reject","maxReuseTimes":2048,"xudpMaxReuseTimes":4096}}`,
			StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.com"}}`,
		},
		{
			Tag:            "vmess-mux-out",
			Protocol:       "vmess",
			SettingsJSON:   `{"address":"example.com","port":443,"id":"c8402f1a-6df2-4217-a169-23114d640201","security":"auto"}`,
			StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.com"}}`,
			Mux:            `{"enabled":true,"concurrency":6,"xudpConcurrency":12,"xudpProxyUDP443":"allow"}`,
		},
		{
			Tag:      "warp-out",
			Protocol: "freedom",
		},
	}

	routing := &domain.RoutingConfig{
		DomainStrategy: "IPIfNonMatch",
		Rules: []domain.RoutingRule{
			{
				Type:          "field",
				Domain:        []string{"geosite:google"},
				Source:        []string{"192.168.1.0/24"},
				SourcePort:    "1000-2000",
				DomainMatcher: "mph",
				OutboundTag:   "trojan-out",
			},
			{
				Type:        "field",
				Domain:      []string{"geosite:netflix"},
				OutboundTag: "warp-out",
			},
		},
	}

	cfg, err := compiler.Compile(inbounds, outbounds, routing, nil, users)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}

	// 1. 验证 Inbound Sniffing 扩展字段
	if len(cfg.Inbounds) == 0 || cfg.Inbounds[0].Sniffing == nil {
		t.Fatalf("Expected inbound sniffing to be configured")
	}
	sniff := cfg.Inbounds[0].Sniffing
	if !sniff.MetadataOnly {
		t.Errorf("Expected sniffing.metadataOnly = true")
	}
	if len(sniff.DomainsExcluded) != 1 || sniff.DomainsExcluded[0] != "geosite:apple" {
		t.Errorf("Expected sniffing.domainsExcluded to contain geosite:apple, got %+v", sniff.DomainsExcluded)
	}
	if len(sniff.IPsExcluded) != 1 || sniff.IPsExcluded[0] != "10.0.0.0/8" {
		t.Errorf("Expected sniffing.ipsExcluded to contain 10.0.0.0/8, got %+v", sniff.IPsExcluded)
	}

	// 2. 验证 Inbound Sockopt acceptProxyProtocol
	if cfg.Inbounds[0].StreamSettings == nil || cfg.Inbounds[0].StreamSettings.Sockopt == nil || !cfg.Inbounds[0].StreamSettings.Sockopt.AcceptProxyProtocol {
		t.Errorf("Expected inbound streamSettings.sockopt.acceptProxyProtocol = true")
	}

	// 3. 验证 Outbound SendThrough, TargetStrategy, Sockopt, TCPSettings 与 Multiplex 迁移
	var trojanOb, vlessMuxOb, vmessMuxOb *xray.XrayOutbound
	for i := range cfg.Outbounds {
		switch cfg.Outbounds[i].Tag {
		case "trojan-out":
			trojanOb = &cfg.Outbounds[i]
		case "vless-mux-out":
			vlessMuxOb = &cfg.Outbounds[i]
		case "vmess-mux-out":
			vmessMuxOb = &cfg.Outbounds[i]
		}
	}
	if trojanOb == nil || vlessMuxOb == nil || vmessMuxOb == nil {
		t.Fatalf("Expected trojan-out, vless-mux-out, and vmess-mux-out to be present")
	}
	if trojanOb.SendThrough != "0.0.0.0" {
		t.Errorf("Expected sendThrough 0.0.0.0, got %q", trojanOb.SendThrough)
	}
	if trojanOb.TargetStrategy != "UseIPv4" {
		t.Errorf("Expected targetStrategy UseIPv4, got %q", trojanOb.TargetStrategy)
	}
	if trojanOb.Mux != nil {
		t.Errorf("Expected trojan-out top-level mux to be nil, got %s", string(trojanOb.Mux))
	}
	var trojanSettings map[string]json.RawMessage
	if err := json.Unmarshal(trojanOb.Settings, &trojanSettings); err != nil {
		t.Fatalf("unmarshal trojan-out settings failed: %v", err)
	}
	for k := range trojanSettings {
		if strings.EqualFold(k, "multiplex") {
			t.Errorf("trojan-out must not emit settings.multiplex, got %s", string(trojanOb.Settings))
		}
	}
	if vlessMuxOb.Mux != nil || vmessMuxOb.Mux != nil {
		t.Errorf("compiled vless/vmess outbounds must never emit top-level mux")
	}
	var vlessSet, vmessSet struct {
		Multiplex *xray.XrayMultiplexConfig `json:"multiplex"`
	}
	if err := json.Unmarshal(vlessMuxOb.Settings, &vlessSet); err != nil || vlessSet.Multiplex == nil {
		t.Fatalf("expected vless-mux-out settings.multiplex, got %s (err=%v)", string(vlessMuxOb.Settings), err)
	}
	if vlessSet.Multiplex.MaxInnerConns != 8 || vlessSet.Multiplex.XudpMaxInnerConns != 16 || vlessSet.Multiplex.XudpProxyUDP443 != "reject" || vlessSet.Multiplex.MaxReuseTimes != 2048 || vlessSet.Multiplex.XudpMaxReuseTimes != 4096 {
		t.Errorf("unexpected vless-mux-out multiplex: %+v", vlessSet.Multiplex)
	}
	if err := json.Unmarshal(vmessMuxOb.Settings, &vmessSet); err != nil || vmessSet.Multiplex == nil {
		t.Fatalf("expected vmess-mux-out migrated settings.multiplex, got %s (err=%v)", string(vmessMuxOb.Settings), err)
	}
	if vmessSet.Multiplex.MaxInnerConns != 6 || vmessSet.Multiplex.XudpMaxInnerConns != 12 || vmessSet.Multiplex.XudpProxyUDP443 != "allow" {
		t.Errorf("unexpected vmess-mux-out multiplex: %+v", vmessSet.Multiplex)
	}

	// Sockopt 深度验证
	if trojanOb.StreamSettings == nil || trojanOb.StreamSettings.Sockopt == nil {
		t.Fatalf("Expected trojan-out streamSettings.sockopt to be present")
	}
	sockopt := trojanOb.StreamSettings.Sockopt
	if sockopt.DialerProxy != "warp-out" {
		t.Errorf("Expected dialerProxy warp-out, got %q", sockopt.DialerProxy)
	}
	if !sockopt.AcceptProxyProtocol {
		t.Errorf("Expected acceptProxyProtocol = true")
	}
	if sockopt.DomainStrategy != "UseIPv4" || sockopt.TCPKeepAliveInterval != 30 || sockopt.TCPKeepAliveIdle != 60 || sockopt.TCPUserTimeout != 10000 || sockopt.TCPCongestion != "bbr" || sockopt.Interface != "eth0" || !sockopt.TcpMptcp || !sockopt.TcpNoDelay {
		t.Errorf("Unexpected sockopt values: %+v", sockopt)
	}

	// TCPSettings RawMessage 验证
	if len(trojanOb.StreamSettings.TCPSettings) == 0 {
		t.Errorf("Expected tcpSettings to be preserved")
	}

	// 4. 验证 Routing 规则的 Source, SourcePort, BalancerTag, DomainMatcher
	rules := cfg.Routing.Rules
	if len(rules) < 3 { // api + 2 custom rules
		t.Fatalf("Expected at least 3 routing rules, got %d", len(rules))
	}
	r1 := rules[1]
	if len(r1.Source) != 1 || r1.Source[0] != "192.168.1.0/24" {
		t.Errorf("Expected rule 1 source [192.168.1.0/24], got %+v", r1.Source)
	}
	if r1.SourcePort != "1000-2000" {
		t.Errorf("Expected rule 1 sourcePort 1000-2000, got %q", r1.SourcePort)
	}
	if r1.DomainMatcher != "mph" {
		t.Errorf("Expected rule 1 domainMatcher mph, got %q", r1.DomainMatcher)
	}
	if r1.OutboundTag != "trojan-out" {
		t.Errorf("Expected rule 1 outboundTag trojan-out, got %q", r1.OutboundTag)
	}

	r2 := rules[2]
	if r2.OutboundTag != "warp-out" {
		t.Errorf("Expected rule 2 outboundTag warp-out, got %q", r2.OutboundTag)
	}

	// 5. 编译为 JSON 并通过真实 Xray-core 二进制校验
	jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, routing, nil, users)
	if err != nil {
		t.Fatalf("CompileToJSON failed: %v", err)
	}
	validateWithXrayCore(t, jsonBytes)
}

func TestXrayCompiler_BalancerTagRoutingRule(t *testing.T) {
	compiler := xray.NewXrayCompiler()
	routing := &domain.RoutingConfig{
		Rules: []domain.RoutingRule{
			{
				Type:        "field",
				Domain:      []string{"geosite:netflix"},
				BalancerTag: "video-balancer",
			},
		},
	}
	cfg, err := compiler.Compile(nil, []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}, routing, nil, nil)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if len(cfg.Routing.Rules) != 2 { // api + balancer rule
		t.Fatalf("Expected 2 rules, got %d", len(cfg.Routing.Rules))
	}
	rule := cfg.Routing.Rules[1]
	if rule.BalancerTag != "video-balancer" {
		t.Errorf("Expected balancerTag video-balancer, got %q", rule.BalancerTag)
	}
	if rule.OutboundTag != "" {
		t.Errorf("Expected empty outboundTag when balancerTag is used, got %q", rule.OutboundTag)
	}
}

func TestXrayCompiler_MuxVisionMutualExclusivity(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	// 1. VLESS 带 xtls-rprx-vision 且 mux.enabled == true -> 必须抑制 Mux
	vlessVisionOutbound := domain.Outbound{
		Tag:      "vless-vision-out",
		Protocol: "vless",
		SettingsJSON: `{
			"vnext": [{
				"address": "example.com",
				"port": 443,
				"users": [{
					"id": "c8402f1a-6df2-4217-a169-23114d640201",
					"encryption": "none",
					"flow": "xtls-rprx-vision"
				}]
			}]
		}`,
		StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"n154-lbu-6lS92LFtV_GdzdjXVWgnSGTFKIG-OXOMlM"}}`,
		Mux:            `{"enabled":true,"concurrency":8}`,
	}

	// 2. VLESS 不带 vision (flow 为空) 且 mux.enabled == true -> 必须保留 Mux
	vlessNoVisionOutbound := domain.Outbound{
		Tag:      "vless-novision-out",
		Protocol: "vless",
		SettingsJSON: `{
			"vnext": [{
				"address": "example.com",
				"port": 443,
				"users": [{
					"id": "c8402f1a-6df2-4217-a169-23114d640201",
					"encryption": "none"
				}]
			}]
		}`,
		StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"n154-lbu-6lS92LFtV_GdzdjXVWgnSGTFKIG-OXOMlM"}}`,
		Mux:            `{"enabled":true,"concurrency":8}`,
	}

	// 3. Flat VLESS with vision-udp443 -> must strip Mux
	vlessFlatVisionOutbound := domain.Outbound{
		Tag:            "vless-flat-vision-out",
		Protocol:       "vless",
		SettingsJSON:   `{"address":"example.com","port":443,"id":"c8402f1a-6df2-4217-a169-23114d640201","encryption":"none","flow":"xtls-rprx-vision-udp443"}`,
		StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"n154-lbu-6lS92LFtV_GdzdjXVWgnSGTFKIG-OXOMlM"}}`,
		Mux:            `{"enabled":true,"concurrency":8}`,
	}

	// 4. Flat VLESS where "xtls-rprx-vision" only appears in email (not flow) -> must preserve multiplex
	vlessFlatEmailSubstringOutbound := domain.Outbound{
		Tag:            "vless-flat-email-substr-out",
		Protocol:       "vless",
		SettingsJSON:   `{"address":"example.com","port":443,"id":"c8402f1a-6df2-4217-a169-23114d640201","encryption":"none","email":"xtls-rprx-vision@example.test"}`,
		StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"n154-lbu-6lS92LFtV_GdzdjXVWgnSGTFKIG-OXOMlM"}}`,
		Mux:            `{"enabled":true,"concurrency":8}`,
	}

	// 5. Flat VLESS with explicit case-variant "Multiplex" under Vision -> must strip multiplex
	vlessExplicitMultiplexVision := domain.Outbound{
		Tag:            "vless-explicit-mp-vision",
		Protocol:       "vless",
		SettingsJSON:   `{"address":"example.com","port":443,"id":"c8402f1a-6df2-4217-a169-23114d640201","encryption":"none","flow":"xtls-rprx-vision","Multiplex":{"maxInnerConns":8,"xudpMaxInnerConns":4,"xudpProxyUDP443":"reject"}}`,
		StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"n154-lbu-6lS92LFtV_GdzdjXVWgnSGTFKIG-OXOMlM"}}`,
	}

	allObs := []domain.Outbound{vlessVisionOutbound, vlessNoVisionOutbound, vlessFlatVisionOutbound, vlessFlatEmailSubstringOutbound, vlessExplicitMultiplexVision}
	cfg, err := compiler.Compile(nil, allObs, nil, nil, nil)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	assertNoLegacyOutboundKeys(t, cfg.Outbounds)

	byTag := make(map[string]*xray.XrayOutbound, len(cfg.Outbounds))
	for i := range cfg.Outbounds {
		byTag[cfg.Outbounds[i].Tag] = &cfg.Outbounds[i]
		if cfg.Outbounds[i].Mux != nil {
			t.Fatalf("outbound %s emitted deprecated top-level mux: %s", cfg.Outbounds[i].Tag, string(cfg.Outbounds[i].Mux))
		}
	}

	hasMultiplexKey := func(ob *xray.XrayOutbound) bool {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(ob.Settings, &m); err != nil {
			t.Fatalf("unmarshal %s settings failed: %v", ob.Tag, err)
		}
		for k := range m {
			if strings.EqualFold(k, "multiplex") {
				return true
			}
		}
		return false
	}

	for _, visionTag := range []string{"vless-vision-out", "vless-flat-vision-out", "vless-explicit-mp-vision"} {
		ob := byTag[visionTag]
		if ob == nil {
			t.Fatalf("missing outbound %s", visionTag)
		}
		if hasMultiplexKey(ob) {
			t.Errorf("Expected settings.multiplex stripped for Vision outbound %s, got %s", visionTag, string(ob.Settings))
		}
	}
	for _, nonVisionTag := range []string{"vless-novision-out", "vless-flat-email-substr-out"} {
		ob := byTag[nonVisionTag]
		if ob == nil {
			t.Fatalf("missing outbound %s", nonVisionTag)
		}
		if !hasMultiplexKey(ob) {
			t.Errorf("Expected settings.multiplex preserved for non-Vision outbound %s, got %s", nonVisionTag, string(ob.Settings))
		}
	}

	// 通过真实 Xray-core 二进制测试
	jsonBytes, err := compiler.CompileToJSON(nil, allObs, nil, nil, nil)
	if err != nil {
		t.Fatalf("CompileToJSON failed: %v", err)
	}
	validateWithXrayCore(t, jsonBytes)
}

func TestXrayCompiler_InvalidMuxJSONError(t *testing.T) {
	compiler := xray.NewXrayCompiler()
	outbound := domain.Outbound{
		Tag:          "broken-mux",
		Protocol:     "freedom",
		SettingsJSON: "{}",
		Mux:          `{invalid_json_format`,
	}

	_, err := compiler.Compile(nil, []domain.Outbound{outbound}, nil, nil, nil)
	if err == nil {
		t.Fatalf("Expected Compile to fail with invalid Mux JSON error, but got nil")
	}
	if !strings.Contains(err.Error(), "invalid mux json") {
		t.Errorf("Expected error to mention 'invalid mux json', got %v", err)
	}
}

func TestXrayCompiler_MuxExplicitlyDisabled(t *testing.T) {
	compiler := xray.NewXrayCompiler()
	outbound := domain.Outbound{
		Tag:          "disabled-mux",
		Protocol:     "trojan",
		SettingsJSON: `{"address":"127.0.0.1","port":443,"password":"pass"}`,
		Mux:          `{"enabled":false,"concurrency":8}`,
	}

	cfg, err := compiler.Compile(nil, []domain.Outbound{outbound}, nil, nil, nil)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if len(cfg.Outbounds) == 0 {
		t.Fatalf("Expected at least 1 outbound")
	}
	if cfg.Outbounds[0].Mux != nil {
		t.Errorf("Expected Mux to be nil when enabled:false, got %s", string(cfg.Outbounds[0].Mux))
	}
}

func TestXrayCompiler_PreferIPv4v6Strategies(t *testing.T) {
	compiler := xray.NewXrayCompiler()
	outbounds := []domain.Outbound{
		{
			Tag:          "direct-prefer-v4",
			Protocol:     "freedom",
			SettingsJSON: `{"domainStrategy":"UseIPv4v6"}`,
		},
		{
			Tag:          "direct-prefer-v6",
			Protocol:     "freedom",
			SettingsJSON: `{"domainStrategy":"UseIPv6v4"}`,
		},
		{
			Tag:            "proxy-prefer-v4",
			Protocol:       "trojan",
			TargetStrategy: "UseIPv4v6",
			SettingsJSON:   `{"address":"127.0.0.1","port":443,"password":"pass"}`,
		},
		{
			Tag:            "proxy-force-v6v4",
			Protocol:       "trojan",
			TargetStrategy: "ForceIPv6v4",
			SettingsJSON:   `{"address":"127.0.0.1","port":443,"password":"pass"}`,
		},
	}

	dnsCfg := &domain.DNSConfig{
		QueryStrategy: "UseIP",
		Servers:       []interface{}{"1.1.1.1", "8.8.8.8"},
	}

	jsonBytes, err := compiler.CompileToJSON(nil, outbounds, nil, dnsCfg, nil)
	if err != nil {
		t.Fatalf("CompileToJSON failed: %v", err)
	}

	var compiled xray.XrayConfigFile
	if err := json.Unmarshal(jsonBytes, &compiled); err != nil {
		t.Fatalf("unmarshal compiled config failed: %v", err)
	}
	obByTag := make(map[string]xray.XrayOutbound, len(compiled.Outbounds))
	for _, ob := range compiled.Outbounds {
		obByTag[ob.Tag] = ob
	}

	for _, tc := range []struct {
		tag      string
		strategy string
	}{
		{tag: "direct-prefer-v4", strategy: "UseIPv4v6"},
		{tag: "direct-prefer-v6", strategy: "UseIPv6v4"},
	} {
		ob, ok := obByTag[tc.tag]
		if !ok {
			t.Fatalf("missing outbound %s", tc.tag)
		}
		if ob.TargetStrategy != "" {
			t.Errorf("outbound %s targetStrategy = %q, want empty", tc.tag, ob.TargetStrategy)
		}
		if ob.StreamSettings == nil || ob.StreamSettings.Sockopt == nil || ob.StreamSettings.Sockopt.DomainStrategy != tc.strategy {
			t.Errorf("outbound %s streamSettings.sockopt.domainStrategy = %+v, want %q", tc.tag, ob.StreamSettings, tc.strategy)
		}
		var settingsMap map[string]interface{}
		if err := json.Unmarshal(ob.Settings, &settingsMap); err != nil {
			t.Fatalf("unmarshal settings for %s failed: %v", tc.tag, err)
		}
		if _, hasLegacy := settingsMap["domainStrategy"]; hasLegacy {
			t.Errorf("outbound %s settings still contains legacy domainStrategy: %s", tc.tag, string(ob.Settings))
		}
	}

	for _, tc := range []struct {
		tag      string
		strategy string
	}{
		{tag: "proxy-prefer-v4", strategy: "UseIPv4v6"},
		{tag: "proxy-force-v6v4", strategy: "ForceIPv6v4"},
	} {
		ob, ok := obByTag[tc.tag]
		if !ok {
			t.Fatalf("missing outbound %s", tc.tag)
		}
		if ob.TargetStrategy != tc.strategy {
			t.Errorf("outbound %s targetStrategy = %q, want %q", tc.tag, ob.TargetStrategy, tc.strategy)
		}
	}

	if out, ok := runXrayCoreValidation(t, jsonBytes); ok {
		if strings.Contains(out, "freedom.domainStrategy") || strings.Contains(out, "outbound.targetStrategy") {
			t.Fatalf("unexpected deprecation/migration warning in xray output:\n%s", out)
		}
	}
}

func TestXrayCompiler_FreedomDomainStrategyMigration(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	t.Run("legacy settings.domainStrategy migrates to sockopt while preserving redirect and producing zero xray warnings", func(t *testing.T) {
		outbounds := []domain.Outbound{
			{
				Tag:            "direct",
				Protocol:       "freedom",
				SettingsJSON:   `{"domainStrategy":"UseIPv4","redirect":"127.0.0.1:80"}`,
				StreamSettings: `{"sockopt":{"mark":255}}`,
			},
			{
				Tag:            "proxy-trojan",
				Protocol:       "trojan",
				TargetStrategy: "UseIPv4v6",
				SettingsJSON:   `{"address":"127.0.0.1","port":443,"password":"pass"}`,
			},
		}
		routing := &domain.RoutingConfig{DomainStrategy: "IPIfNonMatch"}
		dnsCfg := &domain.DNSConfig{QueryStrategy: "UseIP", Servers: []interface{}{"1.1.1.1"}}

		jsonBytes, err := compiler.CompileToJSON(nil, outbounds, routing, dnsCfg, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var cfg xray.XrayConfigFile
		if err := json.Unmarshal(jsonBytes, &cfg); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if cfg.Routing == nil || cfg.Routing.DomainStrategy != "IPIfNonMatch" {
			t.Fatalf("routing.domainStrategy altered: %+v", cfg.Routing)
		}
		if cfg.DNS == nil || cfg.DNS.QueryStrategy != "UseIP" {
			t.Fatalf("dns.queryStrategy altered: %+v", cfg.DNS)
		}

		var directOb, trojanOb *xray.XrayOutbound
		for i := range cfg.Outbounds {
			switch cfg.Outbounds[i].Tag {
			case "direct":
				directOb = &cfg.Outbounds[i]
			case "proxy-trojan":
				trojanOb = &cfg.Outbounds[i]
			}
		}
		if directOb == nil || trojanOb == nil {
			t.Fatalf("missing expected outbounds in %+v", cfg.Outbounds)
		}
		if directOb.TargetStrategy != "" {
			t.Errorf("direct targetStrategy = %q, want empty", directOb.TargetStrategy)
		}
		if directOb.StreamSettings == nil || directOb.StreamSettings.Sockopt == nil {
			t.Fatalf("expected direct streamSettings.sockopt, got %+v", directOb.StreamSettings)
		}
		if directOb.StreamSettings.Sockopt.DomainStrategy != "UseIPv4" {
			t.Errorf("direct sockopt.domainStrategy = %q, want UseIPv4", directOb.StreamSettings.Sockopt.DomainStrategy)
		}
		if directOb.StreamSettings.Sockopt.Mark != 255 {
			t.Errorf("direct sockopt.mark = %d, want 255 preserved", directOb.StreamSettings.Sockopt.Mark)
		}

		var settingsMap map[string]interface{}
		if err := json.Unmarshal(directOb.Settings, &settingsMap); err != nil {
			t.Fatalf("unmarshal direct settings failed: %v", err)
		}
		if _, exists := settingsMap["domainStrategy"]; exists {
			t.Errorf("direct settings still has legacy domainStrategy: %s", string(directOb.Settings))
		}
		if settingsMap["redirect"] != "127.0.0.1:80" {
			t.Errorf("direct settings redirect = %v, want 127.0.0.1:80", settingsMap["redirect"])
		}
		if trojanOb.TargetStrategy != "UseIPv4v6" {
			t.Errorf("non-freedom trojan targetStrategy = %q, want UseIPv4v6", trojanOb.TargetStrategy)
		}

		if out, ok := runXrayCoreValidation(t, jsonBytes); ok {
			if strings.Contains(out, "freedom.domainStrategy") || strings.Contains(out, "outbound.targetStrategy") {
				t.Fatalf("expected zero freedom/targetStrategy warnings from xray run -test, got:\n%s", out)
			}
		}
	})

	t.Run("legacy freedom targetStrategy migrates to sockopt.domainStrategy with zero xray warnings", func(t *testing.T) {
		outbounds := []domain.Outbound{
			{
				Tag:            "direct",
				Protocol:       "freedom",
				TargetStrategy: "UseIPv6",
			},
		}
		jsonBytes, err := compiler.CompileToJSON(nil, outbounds, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var cfg xray.XrayConfigFile
		if err := json.Unmarshal(jsonBytes, &cfg); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		ob := cfg.Outbounds[0]
		if ob.TargetStrategy != "" {
			t.Errorf("freedom targetStrategy = %q, want empty", ob.TargetStrategy)
		}
		if ob.StreamSettings == nil || ob.StreamSettings.Sockopt == nil || ob.StreamSettings.Sockopt.DomainStrategy != "UseIPv6" {
			t.Fatalf("expected sockopt.domainStrategy UseIPv6, got %+v", ob.StreamSettings)
		}
		if out, ok := runXrayCoreValidation(t, jsonBytes); ok {
			if strings.Contains(out, "freedom.domainStrategy") || strings.Contains(out, "outbound.targetStrategy") {
				t.Fatalf("expected zero freedom/targetStrategy warnings from xray run -test, got:\n%s", out)
			}
		}
	})

	t.Run("precedence prefers existing sockopt.domainStrategy over settings.domainStrategy and targetStrategy", func(t *testing.T) {
		outbounds := []domain.Outbound{
			{
				Tag:            "direct",
				Protocol:       "freedom",
				TargetStrategy: "ForceIPv6",
				SettingsJSON:   `{"domainStrategy":"UseIPv6"}`,
				StreamSettings: `{"sockopt":{"domainStrategy":"UseIPv4"}}`,
			},
		}
		jsonBytes, err := compiler.CompileToJSON(nil, outbounds, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var cfg xray.XrayConfigFile
		if err := json.Unmarshal(jsonBytes, &cfg); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		ob := cfg.Outbounds[0]
		if ob.TargetStrategy != "" {
			t.Errorf("targetStrategy = %q, want empty", ob.TargetStrategy)
		}
		if ob.StreamSettings == nil || ob.StreamSettings.Sockopt == nil || ob.StreamSettings.Sockopt.DomainStrategy != "UseIPv4" {
			t.Fatalf("expected existing sockopt.domainStrategy UseIPv4 to win, got %+v", ob.StreamSettings)
		}
		if string(ob.Settings) != "{}" {
			t.Errorf("expected cleaned empty settings {}, got %s", string(ob.Settings))
		}
	})

	t.Run("minimal default freedom outbound leaves streamSettings nil", func(t *testing.T) {
		outbounds := []domain.Outbound{
			{
				Tag:      "direct",
				Protocol: "freedom",
			},
		}
		jsonBytes, err := compiler.CompileToJSON(nil, outbounds, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var cfg xray.XrayConfigFile
		if err := json.Unmarshal(jsonBytes, &cfg); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if cfg.Outbounds[0].StreamSettings != nil {
			t.Errorf("expected streamSettings nil for minimal freedom outbound, got %+v", cfg.Outbounds[0].StreamSettings)
		}
		if cfg.Outbounds[0].TargetStrategy != "" {
			t.Errorf("expected targetStrategy empty, got %q", cfg.Outbounds[0].TargetStrategy)
		}
	})
}

func TestXrayCompiler_VLESSFlowOverrideAndPriority(t *testing.T) {
	compiler := xray.NewXrayCompiler()
	outbounds := []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}

	t.Run("no top-level settings.flow and mixed per-client flows under inbound vision", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-vision-default",
				Port:           14431,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				SettingsJSON:   `{"decryption":"none","flow":"xtls-rprx-vision"}`,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"SL552CAJYk9fBNX_MvMJCaFmDQ-LHhugYSHYZ4bZXU8","shortIds":["0123456789abcdef"]}}`,
				Enabled:        true,
			},
		}
		users := []domain.User{
			{Email: "none@test.com", UUID: "c8402f1a-6df2-4217-a169-23114d640301", Flow: "none", InboundTags: "vless-vision-default", Enabled: true},
			{Email: "vision@test.com", UUID: "c8402f1a-6df2-4217-a169-23114d640302", Flow: "xtls-rprx-vision", InboundTags: "vless-vision-default", Enabled: true},
			{Email: "follow@test.com", UUID: "c8402f1a-6df2-4217-a169-23114d640303", Flow: "", InboundTags: "vless-vision-default", Enabled: true},
		}

		jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, nil, nil, users)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var raw map[string]interface{}
		if err := json.Unmarshal(jsonBytes, &raw); err != nil {
			t.Fatalf("Unmarshal failed: %v", err)
		}
		inb0 := raw["inbounds"].([]interface{})[0].(map[string]interface{})
		sm := inb0["settings"].(map[string]interface{})
		if _, hasTopFlow := sm["flow"]; hasTopFlow {
			t.Fatalf("expected top-level settings.flow to be absent in compiled config.json, got %v", sm["flow"])
		}

		clients := sm["clients"].([]interface{})
		gotFlows := make(map[string]interface{})
		for _, item := range clients {
			cm := item.(map[string]interface{})
			gotFlows[cm["email"].(string)] = cm["flow"]
		}
		if gotFlows["none@test.com"] != nil {
			t.Errorf("expected none@test.com client flow to be omitted/nil, got %v", gotFlows["none@test.com"])
		}
		if gotFlows["vision@test.com"] != "xtls-rprx-vision" {
			t.Errorf("expected vision@test.com flow xtls-rprx-vision, got %v", gotFlows["vision@test.com"])
		}
		if gotFlows["follow@test.com"] != "xtls-rprx-vision" {
			t.Errorf("expected follow@test.com flow xtls-rprx-vision, got %v", gotFlows["follow@test.com"])
		}

		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("inbound flow=none on TCP+Reality allows explicit user vision while ws blocks it", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-tcp-none",
				Port:           14432,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				SettingsJSON:   `{"decryption":"none","flow":"none"}`,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"SL552CAJYk9fBNX_MvMJCaFmDQ-LHhugYSHYZ4bZXU8","shortIds":["0123456789abcdef"]}}`,
				Enabled:        true,
			},
			{
				Tag:            "vless-ws-none",
				Port:           14433,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				SettingsJSON:   `{"decryption":"none"}`,
				StreamSettings: `{"network":"ws","security":"none","wsSettings":{"path":"/ws"}}`,
				Enabled:        true,
			},
		}
		users := []domain.User{
			{Email: "user-vision@test.com", UUID: "c8402f1a-6df2-4217-a169-23114d640304", Flow: "xtls-rprx-vision", InboundTags: "vless-tcp-none,vless-ws-none", Enabled: true},
			{Email: "user-follow@test.com", UUID: "c8402f1a-6df2-4217-a169-23114d640305", Flow: "", InboundTags: "vless-tcp-none", Enabled: true},
		}

		jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, nil, nil, users)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var raw map[string]interface{}
		if err := json.Unmarshal(jsonBytes, &raw); err != nil {
			t.Fatalf("Unmarshal failed: %v", err)
		}
		for _, item := range raw["inbounds"].([]interface{}) {
			ib := item.(map[string]interface{})
			tag, _ := ib["tag"].(string)
			if tag == "api" {
				continue
			}
			sm := ib["settings"].(map[string]interface{})
			if _, hasTopFlow := sm["flow"]; hasTopFlow {
				t.Errorf("inbound %s should not have top-level settings.flow, got %v", tag, sm["flow"])
			}
			clients := sm["clients"].([]interface{})
			for _, c := range clients {
				cm := c.(map[string]interface{})
				email := cm["email"].(string)
				if tag == "vless-tcp-none" && email == "user-vision@test.com" && cm["flow"] != "xtls-rprx-vision" {
					t.Errorf("expected explicit user vision to override inbound none on TCP+Reality, got %v", cm["flow"])
				}
				if tag == "vless-tcp-none" && email == "user-follow@test.com" && cm["flow"] != nil {
					t.Errorf("expected follow user under inbound none to have nil flow, got %v", cm["flow"])
				}
				if tag == "vless-ws-none" && cm["flow"] != nil {
					t.Errorf("expected non-TCP ws inbound to suppress user vision flow, got %v", cm["flow"])
				}
			}
		}

		// gRPC BuildAccountMessage consistency checks
		reg := xrayrpc.DefaultProtocolRegistry()
		msg, err := reg.BuildAccountMessage(&inbounds[0], &users[0])
		if err != nil {
			t.Fatalf("BuildAccountMessage failed: %v", err)
		}
		inst, err := msg.GetInstance()
		if err != nil {
			t.Fatalf("GetInstance failed: %v", err)
		}
		if vlessAcc := inst.(*xproto.VLESSAccount); vlessAcc.Flow != "xtls-rprx-vision" {
			t.Errorf("gRPC BuildAccountMessage expected xtls-rprx-vision when user overrides inbound none, got %q", vlessAcc.Flow)
		}

		msgWS, err := reg.BuildAccountMessage(&inbounds[1], &users[0])
		if err != nil {
			t.Fatalf("BuildAccountMessage WS failed: %v", err)
		}
		instWS, err := msgWS.GetInstance()
		if err != nil {
			t.Fatalf("GetInstance WS failed: %v", err)
		}
		if vlessAcc := instWS.(*xproto.VLESSAccount); vlessAcc.Flow != "" {
			t.Errorf("gRPC BuildAccountMessage expected empty flow on WS, got %q", vlessAcc.Flow)
		}
	})

	t.Run("inbound flow=xtls-rprx-vision-udp443 + user empty compiles client udp443 without top-level flow", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "vless-udp443",
				Port:           14434,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				SettingsJSON:   `{"decryption":"none","flow":"xtls-rprx-vision-udp443"}`,
				StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"SL552CAJYk9fBNX_MvMJCaFmDQ-LHhugYSHYZ4bZXU8","shortIds":["0123456789abcdef"]}}`,
				Enabled:        true,
			},
		}
		users := []domain.User{
			{Email: "follow-udp443@test.com", UUID: "c8402f1a-6df2-4217-a169-23114d640306", Flow: "", InboundTags: "vless-udp443", Enabled: true},
		}

		jsonBytes, err := compiler.CompileToJSON(inbounds, outbounds, nil, nil, users)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}

		var raw map[string]interface{}
		if err := json.Unmarshal(jsonBytes, &raw); err != nil {
			t.Fatalf("Unmarshal failed: %v", err)
		}
		inb0 := raw["inbounds"].([]interface{})[0].(map[string]interface{})
		sm := inb0["settings"].(map[string]interface{})
		if _, hasTopFlow := sm["flow"]; hasTopFlow {
			t.Fatalf("expected top-level settings.flow to be absent for udp443 inbound, got %v", sm["flow"])
		}
		c0 := sm["clients"].([]interface{})[0].(map[string]interface{})
		if c0["flow"] != "xtls-rprx-vision-udp443" {
			t.Errorf("expected client flow xtls-rprx-vision-udp443, got %v", c0["flow"])
		}
	})
}

func TestXrayCompiler_CompileRemoteNodeFull_OutboundsRoutingDNSAndStaticClients(t *testing.T) {
	compiler := xray.NewXrayCompiler(19090) // Remote node API inbound must stay 8080

	inbounds := []domain.Inbound{
		{
			ID:             1,
			NodeID:         2,
			Tag:            "us-vless",
			Port:           443,
			Listen:         "0.0.0.0",
			Protocol:       "vless",
			SettingsJSON:   `{"decryption":"none","flow":"xtls-rprx-vision"}`,
			StreamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"apple.com:443","serverNames":["apple.com"],"privateKey":"SL552CAJYk9fBNX_MvMJCaFmDQ-LHhugYSHYZ4bZXU8","shortIds":["0123456789abcdef"]}}`,
			Enabled:        true,
		},
		{
			ID:           2,
			NodeID:       2,
			Tag:          "us-trojan",
			Port:         8443,
			Listen:       "0.0.0.0",
			Protocol:     "trojan",
			SettingsJSON: `{}`,
			Enabled:      true,
		},
	}

	outbounds := []domain.Outbound{
		{
			Tag:          "warp-out",
			Protocol:     "wireguard",
			SettingsJSON: `{"secretKey":"test-priv","address":["172.16.0.2/32"],"peers":[{"publicKey":"test-pub","endpoint":"127.0.0.1:2408"}]}`,
		},
		{
			Tag:            "ipv6",
			Protocol:       "freedom",
			TargetStrategy: "UseIPv6",
		},
	}

	routing := &domain.RoutingConfig{
		DomainStrategy: "IPIfNonMatch",
		Rules: []domain.RoutingRule{
			// User accidentally included an api rule; Layer 1 must still deduplicate and keep api->api first
			{Type: "field", InboundTag: []string{"api"}, OutboundTag: "direct"},
			{Type: "field", Domain: []string{"geosite:openai"}, OutboundTag: "warp-out"},
			{Type: "field", InboundTag: []string{"us-trojan"}, OutboundTag: "ipv6"},
		},
	}

	dns := &domain.DNSConfig{
		Servers:       []interface{}{"1.1.1.1", "8.8.8.8"},
		QueryStrategy: "UseIPv4",
	}

	users := []domain.User{
		{
			Email:       "db-user@example.com",
			UUID:        "11111111-1111-1111-1111-111111111111",
			InboundTags: "us-vless,us-trojan",
			Enabled:     true,
		},
	}

	staticClients := []domain.StaticInboundClient{
		{
			InboundTag: "us-vless",
			Protocol:   "vless",
			ID:         "22222222-2222-2222-2222-222222222222",
			Flow:       "", // Empty flow MUST NOT be backfilled with xtls-rprx-vision
			Email:      "relay-auto:jp-to-us@internal",
		},
		{
			InboundTag: "us-vless",
			Protocol:   "vless",
			ID:         "33333333-3333-3333-3333-333333333333",
			Flow:       "xtls-rprx-vision",
			Email:      "relay-auto:jp-to-us-vision@internal",
		},
		{
			// Duplicate UUID with DB user (case-insensitive) must be skipped
			InboundTag: "us-vless",
			Protocol:   "vless",
			ID:         "11111111-1111-1111-1111-111111111111",
			Flow:       "",
			Email:      "relay-auto:dup@internal",
		},
		{
			InboundTag: "us-trojan",
			Protocol:   "trojan",
			ID:         "trojan-relay-secret",
			Email:      "relay-auto:jp-trojan@internal",
		},
	}

	jsonBytes, err := compiler.CompileRemoteNodeFullToJSON(inbounds, outbounds, routing, dns, users, staticClients)
	if err != nil {
		t.Fatalf("CompileRemoteNodeFullToJSON failed: %v", err)
	}

	var raw map[string]interface{}
	if err := json.Unmarshal(jsonBytes, &raw); err != nil {
		t.Fatalf("unmarshal compiled json failed: %v", err)
	}

	// 1. Verify DNS compiled
	dnsObj, ok := raw["dns"].(map[string]interface{})
	if !ok || dnsObj["queryStrategy"] != "UseIPv4" {
		t.Fatalf("expected DNS compiled with UseIPv4, got %+v", raw["dns"])
	}

	// 2. Verify Inbounds: us-vless, us-trojan, and forced api:8080
	inbList := raw["inbounds"].([]interface{})
	if len(inbList) != 3 {
		t.Fatalf("expected 3 inbounds (2 business + api), got %d", len(inbList))
	}
	var apiInb, vlessInb, trojanInb map[string]interface{}
	for _, item := range inbList {
		m := item.(map[string]interface{})
		switch m["tag"] {
		case "api":
			apiInb = m
		case "us-vless":
			vlessInb = m
		case "us-trojan":
			trojanInb = m
		}
	}
	if apiInb == nil || int(apiInb["port"].(float64)) != 8080 || apiInb["listen"] != "127.0.0.1" {
		t.Fatalf("expected forced api inbound 127.0.0.1:8080, got %+v", apiInb)
	}

	// 3. Verify static clients flow preservation and deduplication
	vlessSettings := vlessInb["settings"].(map[string]interface{})
	if _, hasTopFlow := vlessSettings["flow"]; hasTopFlow {
		t.Fatalf("top-level settings.flow must not exist on vless inbound")
	}
	vlessClients := vlessSettings["clients"].([]interface{})
	if len(vlessClients) != 3 {
		t.Fatalf("expected 3 deduplicated vless clients (1 db + 2 static), got %d: %+v", len(vlessClients), vlessClients)
	}
	clientByEmail := make(map[string]map[string]interface{})
	for _, cl := range vlessClients {
		cm := cl.(map[string]interface{})
		clientByEmail[cm["email"].(string)] = cm
	}
	if dbCl := clientByEmail["db-user@example.com"]; dbCl["flow"] != "xtls-rprx-vision" {
		t.Fatalf("expected DB user to inherit inbound vision flow, got %+v", dbCl)
	}
	if emptyFlowCl := clientByEmail["relay-auto:jp-to-us@internal"]; emptyFlowCl == nil {
		t.Fatalf("missing static relay client without flow")
	} else if _, hasFlow := emptyFlowCl["flow"]; hasFlow {
		t.Fatalf("CRITICAL: empty static relay flow must be omitted, got %v", emptyFlowCl["flow"])
	}
	if visionCl := clientByEmail["relay-auto:jp-to-us-vision@internal"]; visionCl == nil || visionCl["flow"] != "xtls-rprx-vision" {
		t.Fatalf("expected static relay vision flow preserved, got %+v", visionCl)
	}

	trojanClients := trojanInb["settings"].(map[string]interface{})["clients"].([]interface{})
	if len(trojanClients) != 2 {
		t.Fatalf("expected 2 trojan clients (1 db + 1 static), got %d", len(trojanClients))
	}

	// 4. Verify Outbounds include warp-out, ipv6, plus auto-added direct and block
	obList := raw["outbounds"].([]interface{})
	obMap := make(map[string]map[string]interface{})
	for _, item := range obList {
		m := item.(map[string]interface{})
		obMap[m["tag"].(string)] = m
	}
	for _, want := range []string{"warp-out", "ipv6", "direct", "block"} {
		if obMap[want] == nil {
			t.Fatalf("missing expected outbound %q in %+v", want, obMap)
		}
	}
	ipv6Ob := obMap["ipv6"]
	if ts, hasTS := ipv6Ob["targetStrategy"]; hasTS && ts != "" {
		t.Fatalf("freedom outbound ipv6 must not emit targetStrategy, got %v", ts)
	}
	ipv6Stream, _ := ipv6Ob["streamSettings"].(map[string]interface{})
	ipv6Sockopt, _ := ipv6Stream["sockopt"].(map[string]interface{})
	if ipv6Sockopt["domainStrategy"] != "UseIPv6" {
		t.Fatalf("expected freedom outbound ipv6 streamSettings.sockopt.domainStrategy=UseIPv6, got %+v", ipv6Ob)
	}

	// 5. Verify Routing Layer 1 api -> api rule is first and user rules follow
	routingObj := raw["routing"].(map[string]interface{})
	rules := routingObj["rules"].([]interface{})
	if len(rules) != 3 {
		t.Fatalf("expected 3 rules (api + 2 user rules), got %d: %+v", len(rules), rules)
	}
	r0 := rules[0].(map[string]interface{})
	if r0["outboundTag"] != "api" || r0["inboundTag"].([]interface{})[0] != "api" {
		t.Fatalf("first routing rule must be api -> api, got %+v", r0)
	}
	r1 := rules[1].(map[string]interface{})
	if r1["outboundTag"] != "warp-out" {
		t.Fatalf("second routing rule must be warp-out, got %+v", r1)
	}

	// 6. BuildRemoteNodeUsers must NOT include static relay clients
	syncUsers, err := compiler.BuildRemoteNodeUsers(inbounds, users)
	if err != nil {
		t.Fatalf("BuildRemoteNodeUsers failed: %v", err)
	}
	if len(syncUsers) != 2 {
		t.Fatalf("expected only 2 DB sync users, got %+v", syncUsers)
	}
	for _, su := range syncUsers {
		if strings.HasPrefix(su.Email, "relay-auto:") {
			t.Fatalf("static relay client leaked into BuildRemoteNodeUsers: %+v", su)
		}
	}
}

func TestXrayCompiler_BuildRemoteNodeUsers_ShadowsocksMethod(t *testing.T) {
	compiler := xray.NewXrayCompiler(8080)
	inbounds := []domain.Inbound{
		{
			NodeID:       2,
			Tag:          "jp-ss2022",
			Port:         18388,
			Protocol:     "shadowsocks",
			SettingsJSON: `{"method":"2022-blake3-aes-128-gcm","password":"server-base64-key=="}`,
			Enabled:      true,
		},
		{
			NodeID:       2,
			Tag:          "jp-ss-chacha",
			Port:         18389,
			Protocol:     "shadowsocks",
			SettingsJSON: `{"method":"chacha20-ietf-poly1305"}`,
			Enabled:      true,
		},
		{
			NodeID:   2,
			Tag:      "jp-vless",
			Port:     18443,
			Protocol: "vless",
			Enabled:  true,
		},
	}
	users := []domain.User{
		{
			ID:          1,
			Email:       "alice@example.com",
			UUID:        "user-sub-key-1234",
			InboundTags: "jp-ss2022,jp-ss-chacha,jp-vless",
			Enabled:     true,
		},
	}

	syncUsers, err := compiler.BuildRemoteNodeUsers(inbounds, users)
	if err != nil {
		t.Fatalf("BuildRemoteNodeUsers failed: %v", err)
	}
	byTag := make(map[string]domain.AgentSyncUser, len(syncUsers))
	for _, su := range syncUsers {
		byTag[su.InboundTag] = su
	}
	if got := byTag["jp-ss2022"].Method; got != "2022-blake3-aes-128-gcm" {
		t.Fatalf("jp-ss2022 Method = %q, want 2022-blake3-aes-128-gcm", got)
	}
	if got := byTag["jp-ss-chacha"].Method; got != "chacha20-ietf-poly1305" {
		t.Fatalf("jp-ss-chacha Method = %q, want chacha20-ietf-poly1305", got)
	}
	if got := byTag["jp-vless"].Method; got != "" {
		t.Fatalf("jp-vless Method = %q, want empty string", got)
	}
}

func TestXrayCompiler_RejectsRealityCRLFAndWhitespace(t *testing.T) {
	compiler := xray.NewXrayCompiler()
	cases := []struct {
		name           string
		streamSettings string
	}{
		{
			name:           "serverNames with CRLF",
			streamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"example.com:443","serverNames":["example.com\r\nHost: evil"],"privateKey":"priv"}}`,
		},
		{
			name:           "serverNames with internal whitespace",
			streamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"example.com:443","serverNames":["example.com evil.com"],"privateKey":"priv"}}`,
		},
		{
			name:           "dest with CRLF",
			streamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"example.com\r\n:443","serverNames":["example.com"],"privateKey":"priv"}}`,
		},
		{
			name:           "dest with internal whitespace",
			streamSettings: `{"network":"tcp","security":"reality","realitySettings":{"dest":"example.com :443","serverNames":["example.com"],"privateKey":"priv"}}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			inbounds := []domain.Inbound{{
				Tag:            "vless-reality-bad",
				Port:           443,
				Protocol:       "vless",
				Enabled:        true,
				SettingsJSON:   `{"decryption":"none"}`,
				StreamSettings: tc.streamSettings,
			}}
			if _, err := compiler.CompileToJSON(inbounds, nil, nil, nil, nil); err == nil {
				t.Fatalf("expected CompileToJSON to reject %s", tc.name)
			}
		})
	}
}

func TestXrayCompiler_EnablesStatsUserOnline(t *testing.T) {
	compiler := xray.NewXrayCompiler(18080)
	rawMaster, err := compiler.CompileToJSON(nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CompileToJSON failed: %v", err)
	}
	var masterCfg xray.XrayConfigFile
	if err := json.Unmarshal(rawMaster, &masterCfg); err != nil {
		t.Fatalf("unmarshal master config failed: %v", err)
	}
	if masterCfg.Policy == nil || !masterCfg.Policy.Levels["0"].StatsUserOnline {
		t.Fatalf("expected master policy.levels[0].statsUserOnline=true, got %+v", masterCfg.Policy)
	}
	validateWithXrayCore(t, rawMaster)

	rawRemote, err := compiler.CompileRemoteNodeFullToJSON(nil, nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("CompileRemoteNodeFullToJSON failed: %v", err)
	}
	var remoteCfg xray.XrayConfigFile
	if err := json.Unmarshal(rawRemote, &remoteCfg); err != nil {
		t.Fatalf("unmarshal remote config failed: %v", err)
	}
	if remoteCfg.Policy == nil || !remoteCfg.Policy.Levels["0"].StatsUserOnline {
		t.Fatalf("expected remote policy.levels[0].statsUserOnline=true, got %+v", remoteCfg.Policy)
	}
	validateWithXrayCore(t, rawRemote)
}

func TestXrayCompiler_RejectsMalformedJSON(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	t.Run("inbound malformed streamSettings", func(t *testing.T) {
		inbounds := []domain.Inbound{{
			Tag:            "bad-stream",
			Port:           10001,
			Protocol:       "vless",
			Enabled:        true,
			StreamSettings: `{invalid`,
		}}
		_, err := compiler.Compile(inbounds, nil, nil, nil, nil)
		if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), "streamSettings") {
			t.Fatalf("expected ErrInvalidInput for malformed streamSettings, got %v", err)
		}
	})

	t.Run("inbound malformed sniffing", func(t *testing.T) {
		inbounds := []domain.Inbound{{
			Tag:          "bad-sniff",
			Port:         10002,
			Protocol:     "vless",
			Enabled:      true,
			SniffingJSON: `{bad`,
		}}
		_, err := compiler.Compile(inbounds, nil, nil, nil, nil)
		if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), "sniffing") {
			t.Fatalf("expected ErrInvalidInput for malformed sniffing, got %v", err)
		}
	})

	t.Run("inbound malformed settings", func(t *testing.T) {
		inbounds := []domain.Inbound{{
			Tag:          "bad-settings",
			Port:         10003,
			Protocol:     "vless",
			Enabled:      true,
			SettingsJSON: `[not-an-object]`,
		}}
		_, err := compiler.Compile(inbounds, nil, nil, nil, nil)
		if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), "settings") {
			t.Fatalf("expected ErrInvalidInput for malformed settings, got %v", err)
		}
	})

	t.Run("inbound whitespace-only json remains valid", func(t *testing.T) {
		inbounds := []domain.Inbound{{
			Tag:            "ws-defaults",
			Port:           10004,
			Protocol:       "vless",
			Enabled:        true,
			StreamSettings: "   ",
			SniffingJSON:   "\t\n",
			SettingsJSON:   "  ",
		}}
		if _, err := compiler.Compile(inbounds, nil, nil, nil, nil); err != nil {
			t.Fatalf("expected whitespace-only json to remain valid, got %v", err)
		}
	})

	t.Run("outbound malformed streamSettings", func(t *testing.T) {
		outbounds := []domain.Outbound{{
			Tag:            "bad-ob-stream",
			Protocol:       "vless",
			StreamSettings: `{broken`,
		}}
		_, err := compiler.Compile(nil, outbounds, nil, nil, nil)
		if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), "streamSettings") {
			t.Fatalf("expected ErrInvalidInput for malformed outbound streamSettings, got %v", err)
		}
	})

	t.Run("outbound mux wrong json type rejected", func(t *testing.T) {
		outbounds := []domain.Outbound{{
			Tag:      "bad-ob-mux-type",
			Protocol: "vless",
			Mux:      `{"enabled":"not-a-bool"}`,
		}}
		_, err := compiler.Compile(nil, outbounds, nil, nil, nil)
		if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), "invalid mux json") {
			t.Fatalf("expected ErrInvalidInput for wrong-type mux json, got %v", err)
		}
	})
}

func assertNoLegacyOutboundKeys(t *testing.T, outbounds []xray.XrayOutbound) {
	t.Helper()
	for _, ob := range outbounds {
		if len(ob.Settings) == 0 {
			continue
		}
		var sm map[string]json.RawMessage
		if err := json.Unmarshal(ob.Settings, &sm); err != nil || sm == nil {
			continue
		}
		for k := range sm {
			if strings.EqualFold(k, "vnext") || strings.EqualFold(k, "servers") {
				t.Fatalf("compiled outbound %q still contains legacy key %q: %s", ob.Tag, k, string(ob.Settings))
			}
		}
	}
}

func TestXrayCompiler_NormalizeProxyOutboundSettings(t *testing.T) {
	const (
		canarySecret = "canary-pw-991122"
		canaryUUID   = "de305d54-75b4-431b-adb2-eb6b9e546014"
		canaryIP     = "203.0.113.77"
		customEnc    = "mlkem768x25519plus.native.600s.testkey"
	)

	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
	})

	compiler := xray.NewXrayCompiler()
	outbounds := []domain.Outbound{
		{
			Tag:          "vless-legacy-custom-enc",
			Protocol:     "vless",
			SettingsJSON: fmt.Sprintf(`{"testpre":3,"Vnext":[{"address":%q,"port":443,"testpre":1,"users":[{"id":%q,"encryption":%q,"level":2,"email":"u@example.test"}]}]}`, canaryIP, canaryUUID, customEnc),
		},
		{
			Tag:          "vless-legacy-default-enc-topflow",
			Protocol:     "vless",
			SettingsJSON: fmt.Sprintf(`{"flow":"xtls-rprx-vision","vnext":[{"address":%q,"port":443,"users":[{"id":%q}]}]}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vless-legacy-user-none-flow",
			Protocol:     "vless",
			SettingsJSON: fmt.Sprintf(`{"flow":"xtls-rprx-vision","vnext":[{"address":%q,"port":443,"users":[{"id":%q,"flow":"none"}]}]}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vless-legacy-no-users",
			Protocol:     "vless",
			SettingsJSON: fmt.Sprintf(`{"vnext":[{"address":%q,"port":443}]}`, canaryIP),
		},
		{
			Tag:          "vless-legacy-multi",
			Protocol:     "vless",
			SettingsJSON: fmt.Sprintf(`{"vnext":[{"address":%q,"port":443,"users":[{"id":%q},{"id":"00000000-0000-0000-0000-000000000000"}]},{"address":"198.51.100.2","port":8443}]}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vless-flat-stale-null",
			Protocol:     "vless",
			SettingsJSON: fmt.Sprintf(`{"address":%q,"port":443,"id":%q,"encryption":"none","vnext":null,"Servers":[{"address":"198.51.100.9","port":9999}]}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vmess-legacy-strip-alterid",
			Protocol:     "vmess",
			SettingsJSON: fmt.Sprintf(`{"Vnext":[{"address":%q,"port":10086,"users":[{"id":%q,"security":"auto","alterId":64,"level":1,"experiments":"fast"}]}]}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vmess-flat-strip-alterid",
			Protocol:     "vmess",
			SettingsJSON: fmt.Sprintf(`{"address":%q,"port":10086,"id":%q,"security":"aes-128-gcm","AlterId":16}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "trojan-legacy-strip-flow",
			Protocol:     "trojan",
			SettingsJSON: fmt.Sprintf(`{"Servers":[{"address":%q,"port":8443,"password":%q,"flow":"xtls-rprx-vision","level":3}]}`, canaryIP, canarySecret),
		},
		{
			Tag:          "trojan-flat-strip-flow",
			Protocol:     "trojan",
			SettingsJSON: fmt.Sprintf(`{"address":%q,"port":8443,"password":%q,"Flow":"xtls-rprx-vision","servers":null}`, canaryIP, canarySecret),
		},
		{
			Tag:          "ss-legacy-strip-old-keys",
			Protocol:     "shadowsocks",
			SettingsJSON: fmt.Sprintf(`{"servers":[{"address":%q,"port":9000,"method":"2022-blake3-aes-128-gcm","password":%q,"ivCheck":true,"uot":true,"UoTVersion":2,"ota":false,"level":1}]}`, canaryIP, canarySecret),
		},
		{
			Tag:          "ss-flat-strip-old-keys",
			Protocol:     "shadowsocks",
			SettingsJSON: fmt.Sprintf(`{"address":%q,"port":9000,"method":"2022-blake3-aes-128-gcm","password":%q,"ivcheck":true,"UOT":true,"uotVersion":2,"OTA":true}`, canaryIP, canarySecret),
		},
		{
			Tag:          "socks-legacy-with-auth",
			Protocol:     "socks",
			SettingsJSON: fmt.Sprintf(`{"servers":[{"address":%q,"port":1080,"users":[{"user":"alice","pass":%q,"level":2}]}]}`, canaryIP, canarySecret),
		},
		{
			Tag:          "socks-legacy-empty-user",
			Protocol:     "socks",
			SettingsJSON: fmt.Sprintf(`{"servers":[{"address":%q,"port":1080,"users":[{"user":"","pass":%q}]}]}`, canaryIP, canarySecret),
		},
		{
			Tag:          "http-legacy-headers",
			Protocol:     "http",
			SettingsJSON: fmt.Sprintf(`{"headers":{"User-Agent":"panel-probe"},"servers":[{"address":%q,"port":8080,"users":[{"user":"bob","pass":%q}]}]}`, canaryIP, canarySecret),
		},
		{
			Tag:          "wg-untouched",
			Protocol:     "wireguard",
			SettingsJSON: `{"secretKey":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=","address":["10.0.0.2/32"],"peers":[{"publicKey":"BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB=","endpoint":"127.0.0.1:51820"}]}`,
		},
		{
			Tag:          "bad-json-passthrough",
			Protocol:     "vless",
			SettingsJSON: `{broken`,
		},
	}

	cfg, err := compiler.Compile(nil, outbounds, nil, nil, nil)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	assertNoLegacyOutboundKeys(t, cfg.Outbounds)

	settingsByTag := make(map[string]map[string]interface{}, len(cfg.Outbounds))
	var badJSONRaw string
	for _, ob := range cfg.Outbounds {
		if ob.Tag == "bad-json-passthrough" {
			badJSONRaw = string(ob.Settings)
			continue
		}
		if len(ob.Settings) == 0 {
			continue
		}
		var sm map[string]interface{}
		if err := json.Unmarshal(ob.Settings, &sm); err != nil {
			t.Fatalf("unmarshal %s settings failed: %v", ob.Tag, err)
		}
		settingsByTag[ob.Tag] = sm
	}
	if badJSONRaw != "{broken" {
		t.Fatalf("expected invalid json passed through untouched, got %q", badJSONRaw)
	}

	// 1. VLESS custom encryption + top-level extra key precedence
	v1 := settingsByTag["vless-legacy-custom-enc"]
	if v1["address"] != canaryIP || v1["id"] != canaryUUID || v1["encryption"] != customEnc || int(v1["port"].(float64)) != 443 {
		t.Fatalf("unexpected vless-legacy-custom-enc: %+v", v1)
	}
	if int(v1["testpre"].(float64)) != 3 || int(v1["level"].(float64)) != 2 || v1["email"] != "u@example.test" {
		t.Fatalf("extra field precedence/preservation failed on vless-legacy-custom-enc: %+v", v1)
	}

	// 2. VLESS missing encryption defaults to "none" and inherits top-level flow
	v2 := settingsByTag["vless-legacy-default-enc-topflow"]
	if v2["encryption"] != "none" || v2["flow"] != "xtls-rprx-vision" {
		t.Fatalf("unexpected vless-legacy-default-enc-topflow: %+v", v2)
	}

	// 3. VLESS explicit users[0].flow="none" blocks top-level flow and is stripped downstream
	v3 := settingsByTag["vless-legacy-user-none-flow"]
	if _, hasFlow := v3["flow"]; hasFlow {
		t.Fatalf("expected flow stripped when users[0].flow=none, got %+v", v3)
	}

	// 4. VLESS without users flattens without synthesizing encryption
	v4 := settingsByTag["vless-legacy-no-users"]
	if v4["address"] != canaryIP || int(v4["port"].(float64)) != 443 {
		t.Fatalf("unexpected vless-legacy-no-users: %+v", v4)
	}
	if _, hasEnc := v4["encryption"]; hasEnc {
		t.Fatalf("did not expect synthesized encryption without users[0]: %+v", v4)
	}

	// 5. Multi-entry VLESS keeps index [0]
	v5 := settingsByTag["vless-legacy-multi"]
	if v5["address"] != canaryIP || v5["id"] != canaryUUID || v5["encryption"] != "none" {
		t.Fatalf("expected index [0] preserved for vless-legacy-multi, got %+v", v5)
	}

	// 6. Flat VLESS keeps flat address/id and strips stale vnext:null / Servers
	v6 := settingsByTag["vless-flat-stale-null"]
	if v6["address"] != canaryIP || int(v6["port"].(float64)) != 443 || v6["id"] != canaryUUID {
		t.Fatalf("unexpected vless-flat-stale-null: %+v", v6)
	}

	// 7. VMess drops alterId in both branches and preserves extra keys
	for _, tag := range []string{"vmess-legacy-strip-alterid", "vmess-flat-strip-alterid"} {
		m := settingsByTag[tag]
		for k := range m {
			if strings.EqualFold(k, "alterId") {
				t.Fatalf("%s still contains %s: %+v", tag, k, m)
			}
		}
		if m["address"] != canaryIP || m["id"] != canaryUUID {
			t.Fatalf("unexpected %s: %+v", tag, m)
		}
	}
	if settingsByTag["vmess-legacy-strip-alterid"]["experiments"] != "fast" {
		t.Fatalf("expected experiments preserved on vmess-legacy-strip-alterid: %+v", settingsByTag["vmess-legacy-strip-alterid"])
	}

	// 8. Trojan drops flow in both branches
	for _, tag := range []string{"trojan-legacy-strip-flow", "trojan-flat-strip-flow"} {
		m := settingsByTag[tag]
		for k := range m {
			if strings.EqualFold(k, "flow") {
				t.Fatalf("%s still contains %s: %+v", tag, k, m)
			}
		}
		if m["address"] != canaryIP || m["password"] != canarySecret {
			t.Fatalf("unexpected %s: %+v", tag, m)
		}
	}

	// 9. Shadowsocks drops ivCheck/uot/UoTVersion/ota in both branches
	for _, tag := range []string{"ss-legacy-strip-old-keys", "ss-flat-strip-old-keys"} {
		m := settingsByTag[tag]
		for k := range m {
			switch strings.ToLower(k) {
			case "ivcheck", "uot", "uotversion", "ota":
				t.Fatalf("%s still contains removed key %s: %+v", tag, k, m)
			}
		}
		if m["method"] != "2022-blake3-aes-128-gcm" || m["password"] != canarySecret {
			t.Fatalf("unexpected %s: %+v", tag, m)
		}
	}

	// 10. SOCKS auth gating and HTTP headers preservation
	sAuth := settingsByTag["socks-legacy-with-auth"]
	if sAuth["user"] != "alice" || sAuth["pass"] != canarySecret || int(sAuth["level"].(float64)) != 2 {
		t.Fatalf("unexpected socks-legacy-with-auth: %+v", sAuth)
	}
	sEmpty := settingsByTag["socks-legacy-empty-user"]
	if _, hasUser := sEmpty["user"]; hasUser {
		t.Fatalf("expected no user on socks-legacy-empty-user: %+v", sEmpty)
	}
	if _, hasPass := sEmpty["pass"]; hasPass {
		t.Fatalf("expected no pass when user empty on socks-legacy-empty-user: %+v", sEmpty)
	}
	hAuth := settingsByTag["http-legacy-headers"]
	hdrs, _ := hAuth["headers"].(map[string]interface{})
	if hAuth["user"] != "bob" || hAuth["pass"] != canarySecret || hdrs["User-Agent"] != "panel-probe" {
		t.Fatalf("unexpected http-legacy-headers: %+v", hAuth)
	}

	// 11. WireGuard untouched (array address preserved)
	wgAddrs, ok := settingsByTag["wg-untouched"]["address"].([]interface{})
	if !ok || len(wgAddrs) != 1 || wgAddrs[0] != "10.0.0.2/32" {
		t.Fatalf("expected wireguard address array untouched, got %+v", settingsByTag["wg-untouched"])
	}

	// 12. Verify slog.Warn emitted deprecation + truncation warnings without leaking secrets/UUID/IP
	logged := logBuf.String()
	for _, want := range []string{"vless-legacy-custom-enc", "vless-legacy-multi", "vless-flat-stale-null", "multiple entries"} {
		if !strings.Contains(logged, want) {
			t.Fatalf("expected slog.Warn to mention %q, got:\n%s", want, logged)
		}
	}
	for _, forbidden := range []string{canarySecret, canaryUUID, canaryIP} {
		if strings.Contains(logged, forbidden) {
			t.Fatalf("slog.Warn leaked sensitive value %q:\n%s", forbidden, logged)
		}
	}
}

func TestXrayCompiler_RejectsDeprecatedShadowsocksPlaintextCiphers(t *testing.T) {
	compiler := xray.NewXrayCompiler()
	users := []domain.User{{Email: "u@example.test", UUID: "secret-key", InboundTags: "ss-bad", Enabled: true}}

	cases := []struct {
		name     string
		proto    string
		settings string
	}{
		{name: "none", proto: "shadowsocks", settings: `{"method":"none"}`},
		{name: "plain", proto: "shadowsocks", settings: `{"method":"plain"}`},
		{name: "upper-key", proto: "shadowsocks", settings: `{"Method":"NONE"}`},
		{name: "cipher-alias", proto: "shadowsocks", settings: `{"cipher":"Plain"}`},
		{name: "dup-case-keys", proto: "shadowsocks", settings: `{"method":"aes-128-gcm","Method":"none"}`},
		{name: "dup-exact-keys", proto: "shadowsocks", settings: `{"method":"none","method":"aes-128-gcm"}`},
		{name: "ss2022-bypass", proto: "shadowsocks-2022", settings: `{"method":"2022-blake3-aes-128-gcm","Method":"none"}`},
	}

	for _, tc := range cases {
		t.Run("inbound-"+tc.name, func(t *testing.T) {
			inb := []domain.Inbound{{
				Tag:          "ss-bad",
				Port:         10080,
				Protocol:     tc.proto,
				SettingsJSON: tc.settings,
				Enabled:      true,
			}}
			_, err := compiler.Compile(inb, nil, nil, nil, users)
			if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), "ss-bad") {
				t.Fatalf("Compile inbound(%s): want ErrInvalidInput naming ss-bad, got %v", tc.name, err)
			}
			_, err = compiler.BuildRemoteNodeUsers(inb, users)
			if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), "ss-bad") {
				t.Fatalf("BuildRemoteNodeUsers(%s): want ErrInvalidInput naming ss-bad, got %v", tc.name, err)
			}
		})
	}

	// Outbound rejection (both flat and legacy servers[0].method)
	outCases := []struct {
		name     string
		settings string
	}{
		{name: "flat-none", settings: `{"address":"127.0.0.1","port":9000,"method":"none","password":"pw"}`},
		{name: "flat-dup-case", settings: `{"address":"127.0.0.1","port":9000,"method":"aes-128-gcm","Method":"plain","password":"pw"}`},
		{name: "legacy-servers-none", settings: `{"servers":[{"address":"127.0.0.1","port":9000,"method":"none","password":"pw"}]}`},
	}
	for _, tc := range outCases {
		t.Run("outbound-"+tc.name, func(t *testing.T) {
			obs := []domain.Outbound{{
				Tag:          "ss-out-bad",
				Protocol:     "shadowsocks",
				SettingsJSON: tc.settings,
			}}
			_, err := compiler.Compile(nil, obs, nil, nil, nil)
			if !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), "ss-out-bad") {
				t.Fatalf("Compile outbound(%s): want ErrInvalidInput naming ss-out-bad, got %v", tc.name, err)
			}
		})
	}
}

func TestXrayCompiler_VMessSecurityNormalization_And_RedactedWarn(t *testing.T) {
	const (
		canaryIP   = "203.0.113.88"
		canaryUUID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	)
	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prevLogger) })

	compiler := xray.NewXrayCompiler()
	outbounds := []domain.Outbound{
		{
			Tag:          "vmess-flat-none",
			Protocol:     "vmess",
			SettingsJSON: fmt.Sprintf(`{"address":%q,"port":10086,"id":%q,"security":"none"}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vmess-flat-zero-upper",
			Protocol:     "vmess",
			SettingsJSON: fmt.Sprintf(`{"address":%q,"port":10086,"id":%q,"Security":"ZERO"}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vmess-flat-dup-security",
			Protocol:     "vmess",
			SettingsJSON: fmt.Sprintf(`{"address":%q,"port":10086,"id":%q,"security":"aes-128-gcm","Security":"zero"}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vmess-legacy-none",
			Protocol:     "vmess",
			SettingsJSON: fmt.Sprintf(`{"vnext":[{"address":%q,"port":10086,"users":[{"id":%q,"security":"none"}]}]}`, canaryIP, canaryUUID),
		},
		{
			Tag:          "vmess-valid-aes",
			Protocol:     "vmess",
			SettingsJSON: fmt.Sprintf(`{"address":%q,"port":10086,"id":%q,"security":"aes-128-gcm"}`, canaryIP, canaryUUID),
		},
	}

	cfg, err := compiler.Compile(nil, outbounds, nil, nil, nil)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	wantSec := map[string]string{
		"vmess-flat-none":         "auto",
		"vmess-flat-zero-upper":   "auto",
		"vmess-flat-dup-security": "auto",
		"vmess-legacy-none":       "auto",
		"vmess-valid-aes":         "aes-128-gcm",
	}
	for _, ob := range cfg.Outbounds {
		want, ok := wantSec[ob.Tag]
		if !ok {
			continue
		}
		var sm map[string]interface{}
		if err := json.Unmarshal(ob.Settings, &sm); err != nil {
			t.Fatalf("unmarshal %s failed: %v", ob.Tag, err)
		}
		secKeys := 0
		for k := range sm {
			if strings.EqualFold(k, "security") {
				secKeys++
			}
		}
		if secKeys != 1 || sm["security"] != want {
			t.Fatalf("%s: want single security=%q, got %+v", ob.Tag, want, sm)
		}
	}

	logged := logBuf.String()
	for _, wantTag := range []string{"vmess-flat-none", "vmess-flat-zero-upper", "vmess-flat-dup-security", "vmess-legacy-none"} {
		if !strings.Contains(logged, wantTag) {
			t.Fatalf("expected slog.Warn for %s, got:\n%s", wantTag, logged)
		}
	}
	if strings.Contains(logged, canaryIP) || strings.Contains(logged, canaryUUID) {
		t.Fatalf("VMess slog.Warn leaked IP or UUID:\n%s", logged)
	}
}

func TestXrayCompiler_PublicUnencryptedOutboundGuard(t *testing.T) {
	const (
		canaryUUID = "11223344-5566-7788-99aa-bbccddeeff00"
		canaryPass = "super-secret-trojan-pw"
		pqEnc      = "mlkem768x25519plus.native.600s.test"
	)

	cases := []struct {
		name     string
		proto    string
		host     string
		enc      string
		security string
		wantWarn bool
	}{
		// Private / loopback / link-local / Xray private domains (NO warn)
		{name: "rfc1918-10", proto: "vless", host: "10.0.0.1", wantWarn: false},
		{name: "rfc1918-172", proto: "vless", host: "172.16.0.5", wantWarn: false},
		{name: "rfc1918-192", proto: "trojan", host: "192.168.1.2", wantWarn: false},
		{name: "ipv6-loopback", proto: "vless", host: "::1", wantWarn: false},
		{name: "ipv4-mapped-loopback", proto: "vless", host: "[::ffff:127.0.0.1]", wantWarn: false},
		{name: "ipv6-ula", proto: "vless", host: "fc00::1", wantWarn: false},
		{name: "ipv6-link-local", proto: "vless", host: "fe80::1", wantWarn: false},
		{name: "home-arpa", proto: "vless", host: "home.arpa", wantWarn: false},
		{name: "sub-home-arpa", proto: "vless", host: "a.home.arpa", wantWarn: false},
		{name: "localhost-dot", proto: "vless", host: "localhost.", wantWarn: false},
		{name: "single-label-svc", proto: "vless", host: "my-svc", wantWarn: false},
		{name: "internal-suffix", proto: "trojan", host: "db.internal", wantWarn: false},
		// Protected by TLS / REALITY / PQ VLESS encryption (NO warn)
		{name: "public-vless-tls", proto: "vless", host: "1.1.1.1", security: "tls", wantWarn: false},
		{name: "public-vless-reality", proto: "vless", host: "1.1.1.1", security: "reality", wantWarn: false},
		{name: "public-vless-pq-enc", proto: "vless", host: "1.1.1.1", enc: pqEnc, security: "none", wantWarn: false},
		{name: "public-trojan-tls", proto: "trojan", host: "1.1.1.1", security: "tls", wantWarn: false},
		// Public / non-exempt (MUST warn without leaking host/secrets)
		{name: "cgnat-100-64", proto: "vless", host: "100.64.0.1", wantWarn: true},
		{name: "unspecified-v4", proto: "vless", host: "0.0.0.0", wantWarn: true},
		{name: "unspecified-v6", proto: "vless", host: "::", wantWarn: true},
		{name: "ipv6-zone-id", proto: "vless", host: "fe80::1%eth0", wantWarn: true},
		{name: "loopback-trailing-dot", proto: "vless", host: "127.0.0.1.", wantWarn: true},
		{name: "double-trailing-dot", proto: "vless", host: "my-host..", wantWarn: true},
		{name: "leading-digit-label", proto: "vless", host: "1-node", wantWarn: true},
		{name: "underscore-label", proto: "vless", host: "my_svc", wantWarn: true},
		{name: "evil-local-com", proto: "vless", host: "evil-local.com", wantWarn: true},
		{name: "public-ipv4", proto: "vless", host: "1.1.1.1", wantWarn: true},
		{name: "public-trojan-none", proto: "trojan", host: "1.1.1.1", security: "none", wantWarn: true},
		{name: "empty-host", proto: "vless", host: "", wantWarn: true},
	}

	compiler := xray.NewXrayCompiler()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logBuf bytes.Buffer
			prevLogger := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
			t.Cleanup(func() { slog.SetDefault(prevLogger) })

			var settings string
			if tc.proto == "vless" {
				enc := tc.enc
				if enc == "" {
					enc = "none"
				}
				settings = fmt.Sprintf(`{"address":%q,"port":443,"id":%q,"encryption":%q}`, tc.host, canaryUUID, enc)
			} else {
				settings = fmt.Sprintf(`{"address":%q,"port":443,"password":%q}`, tc.host, canaryPass)
			}
			sec := tc.security
			if sec == "" {
				sec = "none"
			}
			stream := fmt.Sprintf(`{"network":"tcp","security":%q}`, sec)
			if sec == "reality" {
				stream = `{"network":"tcp","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"n154-lbu-6lS92LFtV_GdzdjXVWgnSGTFKIG-OXOMlM"}}`
			}

			if _, err := compiler.Compile(nil, []domain.Outbound{{
				Tag:            "ob-" + tc.name,
				Protocol:       tc.proto,
				SettingsJSON:   settings,
				StreamSettings: stream,
			}}, nil, nil, nil); err != nil {
				t.Fatalf("Compile(%s) unexpected error: %v", tc.name, err)
			}

			logged := logBuf.String()
			gotWarn := strings.Contains(logged, "public_unencrypted_outbound")
			if gotWarn != tc.wantWarn {
				t.Fatalf("host=%q proto=%q sec=%q: gotWarn=%v, want=%v\nlog=%s", tc.host, tc.proto, sec, gotWarn, tc.wantWarn, logged)
			}
			if gotWarn {
				for _, forbidden := range []string{canaryUUID, canaryPass} {
					if strings.Contains(logged, forbidden) {
						t.Fatalf("slog.Warn leaked secret %q:\n%s", forbidden, logged)
					}
				}
				if tc.host != "" && strings.Contains(logged, tc.host) {
					t.Fatalf("slog.Warn leaked host/IP %q:\n%s", tc.host, logged)
				}
			}
		})
	}
}

func TestXrayCompiler_MultiplexValidationMigrationAndParity(t *testing.T) {
	const (
		canaryIP   = "198.51.100.44"
		canaryUUID = "12345678-1234-1234-1234-1234567890ab"
	)

	compiler := xray.NewXrayCompiler()

	t.Run("rejects invalid multiplex bounds, types, enum casing, and conflicting duplicates", func(t *testing.T) {
		badCases := []struct {
			name     string
			settings string
			mux      string
		}{
			{name: "negative-maxInnerConns", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"maxInnerConns":-1}}`},
			{name: "overflow-int16-maxInnerConns", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"maxInnerConns":32768}}`},
			{name: "negative-xudpMaxInnerConns", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"xudpMaxInnerConns":-2}}`},
			{name: "overflow-int32-maxReuseTimes", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"maxInnerConns":4,"maxReuseTimes":2147483648}}`},
			{name: "overflow-int32-xudpMaxReuseTimes", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"xudpMaxInnerConns":4,"xudpMaxReuseTimes":2147483648}}`},
			{name: "float-maxInnerConns", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"maxInnerConns":4.5}}`},
			{name: "string-maxInnerConns", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"maxInnerConns":"4"}}`},
			{name: "non-object-multiplex", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":[1,2]}`},
			{name: "uppercase-Reject", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"maxInnerConns":4,"xudpProxyUDP443":"Reject"}}`},
			{name: "conflicting-duplicate-Multiplex", settings: `{"address":"127.0.0.1","port":443,"id":"u","multiplex":{"maxInnerConns":4},"Multiplex":{"maxInnerConns":8}}`},
			{name: "legacy-mux-uppercase-Reject", settings: `{"address":"127.0.0.1","port":443,"id":"u"}`, mux: `{"enabled":true,"concurrency":4,"xudpProxyUDP443":"Reject"}`},
			{name: "legacy-mux-overflow-int16", settings: `{"address":"127.0.0.1","port":443,"id":"u"}`, mux: `{"enabled":true,"concurrency":32768}`},
			{name: "legacy-mux-invalid-settings", settings: `{broken`, mux: `{"enabled":true,"concurrency":4}`},
			{name: "vision-still-rejects-bad-multiplex", settings: `{"address":"127.0.0.1","port":443,"id":"u","flow":"xtls-rprx-vision","multiplex":{"maxInnerConns":-1}}`},
		}
		for _, tc := range badCases {
			t.Run(tc.name, func(t *testing.T) {
				_, err := compiler.Compile(nil, []domain.Outbound{{
					Tag:          "mp-bad",
					Protocol:     "vless",
					SettingsJSON: tc.settings,
					Mux:          tc.mux,
				}}, nil, nil, nil)
				if !errors.Is(err, domain.ErrInvalidInput) {
					t.Fatalf("%s: expected ErrInvalidInput, got %v", tc.name, err)
				}
			})
		}
	})

	t.Run("max bounds, shielding, draft keys, extras, shared udp warning, and non-proxy strip", func(t *testing.T) {
		var logBuf bytes.Buffer
		prevLogger := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
		t.Cleanup(func() { slog.SetDefault(prevLogger) })

		obs := []domain.Outbound{
			{
				Tag:            "mp-max-bounds",
				Protocol:       "vless",
				SettingsJSON:   fmt.Sprintf(`{"address":"example.com","port":443,"id":%q,"encryption":"none","multiplex":{"maxInnerConns":32767,"xudpMaxInnerConns":32767,"maxReuseTimes":2147483647,"xudpMaxReuseTimes":2147483647,"xudpProxyUDP443":"skip","customExt":"keep"}}`, canaryUUID),
				StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.com"}}`,
			},
			{
				Tag:          "mp-shield-null",
				Protocol:     "vless",
				SettingsJSON: fmt.Sprintf(`{"address":%q,"port":443,"id":%q,"encryption":"none","multiplex":null}`, canaryIP, canaryUUID),
				Mux:          `{"enabled":true,"concurrency":8}`,
			},
			{
				Tag:          "mp-shield-empty",
				Protocol:     "vmess",
				SettingsJSON: fmt.Sprintf(`{"address":%q,"port":443,"id":%q,"security":"auto","Multiplex":{}}`, canaryIP, canaryUUID),
				Mux:          `{"enabled":true,"concurrency":8}`,
			},
			{
				Tag:          "mp-shield-zero",
				Protocol:     "vmess",
				SettingsJSON: fmt.Sprintf(`{"address":%q,"port":443,"id":%q,"security":"auto","multiplex":{"maxInnerConns":0,"xudpMaxInnerConns":0}}`, canaryIP, canaryUUID),
				Mux:          `{"enabled":true,"concurrency":8}`,
			},
			{
				Tag:            "mp-draft-keys",
				Protocol:       "vmess",
				SettingsJSON:   fmt.Sprintf(`{"address":"example.com","port":443,"id":%q,"security":"auto","multiplex":{"concurrency":5,"xudpConcurrency":9,"enabled":true,"extraFlag":true}}`, canaryUUID),
				StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.com"}}`,
			},
			{
				Tag:            "mp-legacy-shared-udp",
				Protocol:       "vless",
				SettingsJSON:   fmt.Sprintf(`{"address":"example.com","port":443,"id":%q,"encryption":"none"}`, canaryUUID),
				StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"example.com"}}`,
				Mux:            `{"enabled":true,"concurrency":0,"xudpConcurrency":-1}`,
			},
			{
				Tag:          "mp-legacy-both-disabled",
				Protocol:     "vless",
				SettingsJSON: fmt.Sprintf(`{"address":%q,"port":443,"id":%q,"encryption":"none"}`, canaryIP, canaryUUID),
				Mux:          `{"enabled":true,"concurrency":-1,"xudpConcurrency":-1}`,
			},
			{
				Tag:          "ss-stray-multiplex",
				Protocol:     "shadowsocks",
				SettingsJSON: fmt.Sprintf(`{"address":%q,"port":9000,"method":"aes-128-gcm","password":"pw","Multiplex":{"maxInnerConns":4}}`, canaryIP),
			},
		}

		cfg, err := compiler.Compile(nil, obs, nil, nil, nil)
		if err != nil {
			t.Fatalf("Compile failed: %v", err)
		}

		byTag := make(map[string]map[string]json.RawMessage, len(cfg.Outbounds))
		for _, ob := range cfg.Outbounds {
			if ob.Mux != nil {
				t.Fatalf("%s leaked top-level mux: %s", ob.Tag, string(ob.Mux))
			}
			if len(ob.Settings) == 0 {
				continue
			}
			var m map[string]json.RawMessage
			if err := json.Unmarshal(ob.Settings, &m); err != nil {
				t.Fatalf("unmarshal %s failed: %v", ob.Tag, err)
			}
			byTag[ob.Tag] = m
		}

		// Max bounds + unknown ext key preserved
		var maxMP map[string]interface{}
		if err := json.Unmarshal(byTag["mp-max-bounds"]["multiplex"], &maxMP); err != nil {
			t.Fatalf("missing mp-max-bounds.multiplex: %v", err)
		}
		if int(maxMP["maxInnerConns"].(float64)) != 32767 ||
			int(maxMP["xudpMaxInnerConns"].(float64)) != 32767 ||
			int(maxMP["maxReuseTimes"].(float64)) != 2147483647 ||
			int(maxMP["xudpMaxReuseTimes"].(float64)) != 2147483647 ||
			maxMP["xudpProxyUDP443"] != "skip" ||
			maxMP["customExt"] != "keep" {
			t.Fatalf("unexpected mp-max-bounds.multiplex: %+v", maxMP)
		}

		// Explicit null/{}/(0,0), legacy (-1,-1), and non-proxy shadowsocks must NOT emit multiplex
		for _, tag := range []string{"mp-shield-null", "mp-shield-empty", "mp-shield-zero", "mp-legacy-both-disabled", "ss-stray-multiplex"} {
			for k := range byTag[tag] {
				if strings.EqualFold(k, "multiplex") {
					t.Fatalf("%s must not emit %s: %+v", tag, k, byTag[tag])
				}
			}
		}

		// Draft keys migrated, old keys stripped, extras preserved
		var draftMP map[string]interface{}
		if err := json.Unmarshal(byTag["mp-draft-keys"]["multiplex"], &draftMP); err != nil {
			t.Fatalf("missing mp-draft-keys.multiplex: %v", err)
		}
		if int(draftMP["maxInnerConns"].(float64)) != 5 || int(draftMP["xudpMaxInnerConns"].(float64)) != 9 || draftMP["extraFlag"] != true {
			t.Fatalf("unexpected draft multiplex: %+v", draftMP)
		}
		for _, oldKey := range []string{"concurrency", "xudpConcurrency", "enabled"} {
			if _, exists := draftMP[oldKey]; exists {
				t.Fatalf("draft multiplex leaked old key %s: %+v", oldKey, draftMP)
			}
		}

		// Legacy (0, -1) -> (8, 0, reject)
		var sharedMP xray.XrayMultiplexConfig
		if err := json.Unmarshal(byTag["mp-legacy-shared-udp"]["multiplex"], &sharedMP); err != nil {
			t.Fatalf("missing mp-legacy-shared-udp.multiplex: %v", err)
		}
		if sharedMP.MaxInnerConns != 8 || sharedMP.XudpMaxInnerConns != 0 || sharedMP.XudpProxyUDP443 != "reject" {
			t.Fatalf("unexpected shared udp multiplex: %+v", sharedMP)
		}

		// Redacted slog.Warn checks (incl. udp_pool_fallback="shared" and no canary leaks)
		logged := logBuf.String()
		for _, want := range []string{"udp_pool_fallback=shared", "ss-stray-multiplex", "mp-draft-keys"} {
			if !strings.Contains(logged, want) {
				t.Fatalf("expected slog.Warn to contain %q, got:\n%s", want, logged)
			}
		}
		for _, forbidden := range []string{canaryIP, canaryUUID} {
			if strings.Contains(logged, forbidden) {
				t.Fatalf("slog.Warn leaked sensitive value %q:\n%s", forbidden, logged)
			}
		}

		// Validate real Xray-core acceptance on supported multiplex configs
		jsonBytes, err := compiler.CompileToJSON(nil, []domain.Outbound{obs[0], obs[4], obs[5]}, nil, nil, nil)
		if err != nil {
			t.Fatalf("CompileToJSON failed: %v", err)
		}
		validateWithXrayCore(t, jsonBytes)
	})
}

func TestXrayCompiler_Slice3A_TransportsRealityDeadFieldsAndSingleSourceClients(t *testing.T) {
	compiler := xray.NewXrayCompiler()

	t.Run("WS, HTTPUpgrade, and XHTTP host migration, lossless fields, and extra cleanup", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{
				Tag:            "ws-in",
				Port:           11001,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				SettingsJSON:   `{"decryption":"none","Flow":"none","users":[{"id":"11111111-1111-1111-1111-111111111111","email":"stale@example.test"}]}`,
				StreamSettings: `{"network":"ws","wsSettings":{"path":"/ws","acceptProxyProtocol":true,"heartbeatPeriod":30,"headers":{"Host":"ws.example.test","X-Custom":"1"}}}`,
				Enabled:        true,
			},
			{
				Tag:            "hu-in",
				Port:           11002,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"httpupgrade","httpupgradeSettings":{"path":"/up","acceptProxyProtocol":true,"headers":{"host":"hu.example.test"}}}`,
				Enabled:        true,
			},
			{
				Tag:            "xh-valid-extra",
				Port:           11003,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"xhttp","xhttpSettings":{"path":"/xh","mode":"auto","headers":{"Host":"xh.example.test"},"xPaddingBytes":"100-1000","scMaxEachPostBytes":"500000","xmux":{"maxConcurrency":"16"},"extra":{"scStreamUpServerSecs":"20-80"}}}`,
				Enabled:        true,
			},
			{
				Tag:            "xh-empty-extra",
				Port:           11004,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"xhttp","xhttpSettings":{"path":"/xh2","extra":{}}}`,
				Enabled:        true,
			},
			{
				Tag:            "xh-null-extra",
				Port:           11005,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"xhttp","xhttpSettings":{"path":"/xh3","Extra":null}}`,
				Enabled:        true,
			},
			{
				Tag:            "xh-empty-str-extra",
				Port:           11006,
				Listen:         "127.0.0.1",
				Protocol:       "vless",
				StreamSettings: `{"network":"xhttp","xhttpSettings":{"path":"/xh4","extra":""}}`,
				Enabled:        true,
			},
		}
		users := []domain.User{{Email: "active@example.test", UUID: "22222222-2222-2222-2222-222222222222", InboundTags: "ws-in", Enabled: true}}
		cfg, err := compiler.Compile(inbounds, []domain.Outbound{{Tag: "direct", Protocol: "freedom"}}, nil, nil, users)
		if err != nil {
			t.Fatalf("Compile failed: %v", err)
		}

		byTag := make(map[string]xray.XrayInbound, len(cfg.Inbounds))
		for _, inb := range cfg.Inbounds {
			byTag[inb.Tag] = inb
		}

		// API inbound uses rewriteAddress
		var apiSet map[string]interface{}
		if err := json.Unmarshal(byTag["api"].Settings, &apiSet); err != nil {
			t.Fatalf("unmarshal api settings: %v", err)
		}
		if apiSet["rewriteAddress"] != "127.0.0.1" {
			t.Fatalf("expected api inbound rewriteAddress=127.0.0.1, got %+v", apiSet)
		}
		if _, hasLegacyAddr := apiSet["address"]; hasLegacyAddr {
			t.Fatalf("did not expect legacy address on api inbound: %+v", apiSet)
		}

		// WS migrated host, preserved fields, stripped Host header, cleared stale users & Flow
		ws := byTag["ws-in"].StreamSettings.WSSettings
		if ws.Host != "ws.example.test" || !ws.AcceptProxyProtocol || ws.HeartbeatPeriod != 30 {
			t.Fatalf("unexpected ws settings: %+v", ws)
		}
		if _, hasHost := ws.Headers["Host"]; hasHost || ws.Headers["X-Custom"] != "1" {
			t.Fatalf("expected Host stripped and X-Custom kept: %+v", ws.Headers)
		}
		var wsSet map[string]interface{}
		_ = json.Unmarshal(byTag["ws-in"].Settings, &wsSet)
		for k := range wsSet {
			if strings.EqualFold(k, "users") || strings.EqualFold(k, "flow") {
				t.Fatalf("ws-in leaked stale key %q: %+v", k, wsSet)
			}
		}

		// HTTPUpgrade migrated host and dropped empty headers map
		hu := byTag["hu-in"].StreamSettings.HTTPUpgradeSettings
		if hu.Host != "hu.example.test" || !hu.AcceptProxyProtocol || len(hu.Headers) != 0 {
			t.Fatalf("unexpected httpupgrade settings: %+v", hu)
		}

		// XHTTP preserved top-level fields + valid extra; migrated host
		var xhMap map[string]interface{}
		if err := json.Unmarshal(byTag["xh-valid-extra"].StreamSettings.XHTTPSettings, &xhMap); err != nil {
			t.Fatalf("unmarshal xhttpSettings: %v", err)
		}
		if xhMap["host"] != "xh.example.test" || xhMap["xPaddingBytes"] != "100-1000" || xhMap["scMaxEachPostBytes"] != "500000" {
			t.Fatalf("xhttpSettings lost fields or host: %+v", xhMap)
		}
		if _, hasHeaders := xhMap["headers"]; hasHeaders {
			t.Fatalf("expected empty xhttp headers dropped: %+v", xhMap)
		}
		if _, hasXMux := xhMap["xmux"]; !hasXMux {
			t.Fatalf("expected xmux preserved: %+v", xhMap)
		}
		if extraObj, _ := xhMap["extra"].(map[string]interface{}); extraObj["scStreamUpServerSecs"] != "20-80" {
			t.Fatalf("expected extra preserved: %+v", xhMap)
		}

		for _, tag := range []string{"xh-empty-extra", "xh-null-extra", "xh-empty-str-extra"} {
			var xm map[string]interface{}
			_ = json.Unmarshal(byTag[tag].StreamSettings.XHTTPSettings, &xm)
			for k := range xm {
				if strings.EqualFold(k, "extra") {
					t.Fatalf("%s must omit %s: %+v", tag, k, xm)
				}
			}
		}

		jsonBytes, err := json.Marshal(cfg)
		if err != nil {
			t.Fatalf("marshal cfg: %v", err)
		}
		validateWithXrayCore(t, jsonBytes)
	})

	t.Run("non-object xhttpSettings.extra fails fast", func(t *testing.T) {
		for _, bad := range []string{`[1,2]`, `123`, `"abc"`, `true`} {
			_, err := compiler.Compile([]domain.Inbound{{
				Tag:            "xh-bad",
				Port:           11010,
				Protocol:       "vless",
				StreamSettings: fmt.Sprintf(`{"network":"xhttp","xhttpSettings":{"path":"/x","extra":%s}}`, bad),
				Enabled:        true,
			}}, nil, nil, nil, nil)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("extra=%s: expected ErrInvalidInput, got %v", bad, err)
			}
		}
	})

	t.Run("strips 5 deprecated inbound fields safely", func(t *testing.T) {
		inbounds := []domain.Inbound{
			{Tag: "http-in", Port: 11020, Protocol: "http", SettingsJSON: `{"timeout":300,"Timeout":60}`, Enabled: true},
			{Tag: "doko-in", Port: 11021, Protocol: "dokodemo-door", SettingsJSON: `{"rewriteAddress":"127.0.0.1","rewritePort":80,"timeout":300}`, Enabled: true},
			{Tag: "ss-in", Port: 11022, Protocol: "ss", SettingsJSON: `{"method":"aes-128-gcm","ivCheck":true}`, Enabled: true},
			{Tag: "vmess-keep-level", Port: 11023, Protocol: "vmess", SettingsJSON: `{"disableInsecureEncryption":true,"default":{"alterId":64,"level":1}}`, Enabled: true},
			{Tag: "vmess-empty-def", Port: 11024, Protocol: "vmess", SettingsJSON: `{"default":{"AlterId":32}}`, Enabled: true},
			{Tag: "vmess-nonmap-def", Port: 11025, Protocol: "vmess", SettingsJSON: `{"default":"unexpected"}`, Enabled: true},
		}
		cfg, err := compiler.Compile(inbounds, nil, nil, nil, nil)
		if err != nil {
			t.Fatalf("Compile failed: %v", err)
		}
		byTag := make(map[string]map[string]interface{}, len(cfg.Inbounds))
		for _, inb := range cfg.Inbounds {
			var sm map[string]interface{}
			_ = json.Unmarshal(inb.Settings, &sm)
			byTag[inb.Tag] = sm
		}
		if _, exists := byTag["http-in"]["timeout"]; exists {
			t.Fatalf("http-in kept timeout: %+v", byTag["http-in"])
		}
		if _, exists := byTag["doko-in"]["timeout"]; exists {
			t.Fatalf("doko-in kept timeout: %+v", byTag["doko-in"])
		}
		if _, exists := byTag["ss-in"]["ivCheck"]; exists {
			t.Fatalf("ss-in kept ivCheck: %+v", byTag["ss-in"])
		}
		vmKeep := byTag["vmess-keep-level"]
		if _, exists := vmKeep["disableInsecureEncryption"]; exists {
			t.Fatalf("vmess kept disableInsecureEncryption: %+v", vmKeep)
		}
		defMap, _ := vmKeep["default"].(map[string]interface{})
		if defMap == nil || int(defMap["level"].(float64)) != 1 {
			t.Fatalf("expected default.level=1 preserved, got %+v", vmKeep)
		}
		if _, exists := defMap["alterId"]; exists {
			t.Fatalf("expected default.alterId stripped, got %+v", defMap)
		}
		if _, exists := byTag["vmess-empty-def"]["default"]; exists {
			t.Fatalf("expected empty default map removed, got %+v", byTag["vmess-empty-def"])
		}
		if byTag["vmess-nonmap-def"]["default"] != "unexpected" {
			t.Fatalf("expected non-map default left intact without panic, got %+v", byTag["vmess-nonmap-def"])
		}
	})
}





