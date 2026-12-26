package xray

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"

	"panel/internal/domain"
	"panel/internal/xrayrpc"
)

func (c *XrayCompiler) compileInbound(inb *domain.Inbound, users []domain.User) (*XrayInbound, error) {
	return c.compileInboundWithStatic(inb, users, nil)
}

func mergeStaticClients(inboundProto string, base []XrayClient, staticClients []domain.StaticInboundClient) []XrayClient {
	if len(staticClients) == 0 {
		return base
	}
	proto := strings.ToLower(strings.TrimSpace(inboundProto))
	if proto != "vless" && proto != "vmess" && proto != "trojan" {
		return base
	}

	seen := make(map[string]bool, len(base))
	for _, cl := range base {
		switch proto {
		case "trojan":
			if k := strings.TrimSpace(cl.Password); k != "" {
				seen[k] = true
			}
		default:
			if k := strings.ToLower(strings.TrimSpace(cl.ID)); k != "" {
				seen[k] = true
			}
		}
	}

	merged := make([]XrayClient, len(base), len(base)+len(staticClients))
	copy(merged, base)

	for _, sc := range staticClients {
		if sc.Protocol != "" && !strings.EqualFold(sc.Protocol, proto) {
			continue
		}
		cred := strings.TrimSpace(sc.ID)
		if cred == "" {
			continue
		}
		dedupKey := cred
		if proto != "trojan" {
			dedupKey = strings.ToLower(cred)
		}
		if seen[dedupKey] {
			continue
		}
		seen[dedupKey] = true

		switch proto {
		case "vless":
			flow := strings.TrimSpace(sc.Flow)
			if strings.EqualFold(flow, "none") {
				flow = ""
			}
			merged = append(merged, XrayClient{
				ID:    cred,
				Flow:  flow,
				Email: sc.Email,
				Level: 0,
			})
		case "vmess":
			merged = append(merged, XrayClient{
				ID:    cred,
				Email: sc.Email,
				Level: 0,
			})
		case "trojan":
			merged = append(merged, XrayClient{
				Password: cred,
				Email:    sc.Email,
				Level:    0,
			})
		}
	}
	return merged
}

func (c *XrayCompiler) compileInboundWithStatic(inb *domain.Inbound, users []domain.User, staticClients []domain.StaticInboundClient) (*XrayInbound, error) {
	var streamSettings *XrayStreamSettings
	if raw := strings.TrimSpace(inb.StreamSettings); raw != "" {
		if err := json.Unmarshal([]byte(raw), &streamSettings); err != nil {
			return nil, fmt.Errorf("%w: inbound %s has invalid streamSettings json: %w", domain.ErrInvalidInput, inb.Tag, err)
		}
	}
	if err := normalizeStreamSettings(streamSettings); err != nil {
		return nil, fmt.Errorf("inbound %s: %w", inb.Tag, err)
	}

	var sniffing *XraySniffingConfig
	if raw := strings.TrimSpace(inb.SniffingJSON); raw != "" {
		if err := json.Unmarshal([]byte(raw), &sniffing); err != nil {
			return nil, fmt.Errorf("%w: inbound %s has invalid sniffing json: %w", domain.ErrInvalidInput, inb.Tag, err)
		}
	}
	accessor := xrayrpc.NewStreamAccessorFromInbound(inb)

	// 服务端 Inbound REALITY 字段规范化清洗与严格校验 (杜绝 Xray 内核 non-empty serverName 报错及假兜底)
	if streamSettings != nil {
		if streamSettings.TLSSettings != nil {
			streamSettings.TLSSettings.Fingerprint = "" // 服务端入站严禁包含客户端 uTLS fingerprint
		}
		if strings.EqualFold(streamSettings.Security, "reality") {
			if streamSettings.RealitySettings == nil {
				return nil, fmt.Errorf("%w: realitySettings is required when security is reality", domain.ErrInvalidInput)
			}
			r := streamSettings.RealitySettings
			if len(r.ServerNames) == 0 && r.ServerName != "" {
				r.ServerNames = []string{r.ServerName}
			}
			r.ServerName = ""  // 服务端严禁包含单数 serverName
			r.PublicKey = ""   // 服务端严禁包含 publicKey
			r.Fingerprint = "" // 服务端严禁包含 fingerprint
			r.SpiderX = ""     // 服务端严禁包含 spiderX
			if len(r.ShortIds) == 0 && r.ShortId != "" {
				r.ShortIds = []string{r.ShortId}
			}
			r.ShortId = "" // 服务端严禁包含单数 shortId
			target := strings.TrimSpace(string(r.Target))
			dest := strings.TrimSpace(string(r.Dest))
			if target == "" && dest != "" {
				target = dest
			}
			r.Target = xrayrpc.RealityTarget(target)
			r.Dest = "" // Normalize server-side REALITY endpoint to target (Xray v26.9.9+ / v26.12.22).

			if target == "" {
				return nil, fmt.Errorf("%w: reality target is required", domain.ErrInvalidInput)
			}
			if hasControlOrWhitespace(target) {
				return nil, fmt.Errorf("%w: reality target contains forbidden whitespace or control characters", domain.ErrInvalidInput)
			}
			host, portStr, err := net.SplitHostPort(target)
			if err != nil || host == "" || portStr == "" {
				return nil, fmt.Errorf("%w: reality target must be in host:port format, got %q", domain.ErrInvalidInput, target)
			}
			portNum, err := strconv.Atoi(portStr)
			if err != nil || portNum <= 0 || portNum > 65535 {
				return nil, fmt.Errorf("%w: reality target has invalid port %q", domain.ErrInvalidInput, portStr)
			}

			var validSN []string
			for _, sn := range r.ServerNames {
				sn = strings.TrimSpace(sn)
				if sn != "" {
					if hasControlOrWhitespace(sn) {
						return nil, fmt.Errorf("%w: reality serverNames contains forbidden whitespace or control characters", domain.ErrInvalidInput)
					}
					if strings.Contains(sn, "*") {
						return nil, fmt.Errorf("%w: reality serverNames 不支持通配符 (*): %s", domain.ErrInvalidInput, sn)
					}
					validSN = append(validSN, sn)
				}
			}
			r.ServerNames = validSN
			if len(r.ServerNames) == 0 {
				return nil, fmt.Errorf("%w: reality serverNames is required and must contain at least one non-empty server name", domain.ErrInvalidInput)
			}

			r.PrivateKey = strings.TrimSpace(r.PrivateKey)
			if r.PrivateKey == "" {
				return nil, fmt.Errorf("%w: reality privateKey is required", domain.ErrInvalidInput)
			}
		} else {
			streamSettings.RealitySettings = nil
		}
	}

	// 组装 Settings
	var settingsMap map[string]interface{}
	if raw := strings.TrimSpace(inb.SettingsJSON); raw != "" {
		if err := json.Unmarshal([]byte(raw), &settingsMap); err != nil {
			return nil, fmt.Errorf("%w: inbound %s has invalid settings json: %w", domain.ErrInvalidInput, inb.Tag, err)
		}
	}
	if settingsMap == nil {
		settingsMap = make(map[string]interface{})
	}
	switch strings.ToLower(strings.TrimSpace(inb.Protocol)) {
	case "shadowsocks", "shadowsocks-2022", "ss", "ss-2022", "ss2022":
		if err := xrayrpc.ValidateShadowsocksSettingsMethod(inb.SettingsJSON); err != nil {
			return nil, fmt.Errorf("inbound %s: %w", inb.Tag, err)
		}
	}

	adapter, hasAdapter := c.getRegistry().ResolveAdapter(inb)
	if hasAdapter {
		clients, err := adapter.CompileClients(inb, users, accessor)
		if err != nil {
			return nil, err
		}
		if len(staticClients) > 0 {
			clients = mergeStaticClients(inb.Protocol, clients, staticClients)
		}
		if clients != nil {
			// Single-source emit: clear any stale case-variant users/clients before writing canonical "clients".
			for k := range settingsMap {
				if strings.EqualFold(k, "users") || strings.EqualFold(k, "clients") {
					delete(settingsMap, k)
				}
			}
			settingsMap["clients"] = clients
		}
		adapter.DecorateSettings(inb, settingsMap)
	}
	stripDeprecatedInboundFields(inb.Protocol, settingsMap)

	settingsBytes, err := json.Marshal(settingsMap)
	if err != nil {
		return nil, err
	}

	listen := inb.Listen
	if listen == "" {
		listen = "0.0.0.0"
	}

	return &XrayInbound{
		Tag:            inb.Tag,
		Listen:         listen,
		Port:           inb.Port,
		Protocol:       inb.Protocol,
		Settings:       settingsBytes,
		StreamSettings: streamSettings,
		Sniffing:       sniffing,
	}, nil
}

func migrateHeaderHost(host string, headers map[string]string) (string, map[string]string) {
	resolved := strings.TrimSpace(host)
	if resolved == "" {
		resolved = xrayrpc.FirstHeaderHost(headers)
	}
	if headers != nil {
		for k := range headers {
			if strings.EqualFold(k, "host") {
				delete(headers, k)
			}
		}
		if len(headers) == 0 {
			headers = nil
		}
	}
	return resolved, headers
}

func normalizeXHTTPSettings(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &m); err != nil || m == nil {
		return nil, fmt.Errorf("%w: invalid xhttpSettings json", domain.ErrInvalidInput)
	}

	// 1. Migrate headers.Host -> top-level host and strip all case-variant Host headers.
	host := strings.TrimSpace(decodeRawString(lookupValueOrNil(m, "host")))
	hasHostKey := false
	for k := range m {
		if strings.EqualFold(k, "host") {
			hasHostKey = true
			break
		}
	}
	headersMigrated := false
	if hdrKey, hdrRaw, ok := lookupExactOrFold(m, "headers"); ok && !isNullJSON(hdrRaw) {
		var hdrs map[string]string
		if err := json.Unmarshal(hdrRaw, &hdrs); err == nil && hdrs != nil {
			newHost, cleaned := migrateHeaderHost(host, hdrs)
			if newHost != host {
				host = newHost
				headersMigrated = true
			}
			if cleaned == nil {
				deleteKeysFold(m, []string{"headers"})
			} else {
				encoded, err := json.Marshal(cleaned)
				if err != nil {
					return nil, err
				}
				setKeyFold(m, hdrKey, json.RawMessage(encoded))
			}
		}
	}
	if host != "" && (headersMigrated || hasHostKey) {
		setKeyFold(m, "host", marshalStringRaw(host))
	}

	// 2. Validate and clean all case-variant/duplicate extra keys.
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%w: invalid xhttpSettings json: %w", domain.ErrInvalidInput, err)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("%w: xhttpSettings must be a json object", domain.ErrInvalidInput)
	}
	var extraVals []json.RawMessage
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%w: invalid xhttpSettings json: %w", domain.ErrInvalidInput, err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, fmt.Errorf("%w: xhttpSettings key must be string", domain.ErrInvalidInput)
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return nil, fmt.Errorf("%w: invalid xhttpSettings json: %w", domain.ErrInvalidInput, err)
		}
		if strings.EqualFold(key, "extra") {
			extraVals = append(extraVals, val)
		}
	}

	if len(extraVals) > 0 {
		var keepExtra json.RawMessage
		var keepCompact []byte
		for _, ev := range extraVals {
			evTrim := bytes.TrimSpace(ev)
			if len(evTrim) == 0 || bytes.Equal(evTrim, []byte("null")) {
				continue
			}
			if evTrim[0] == '"' {
				var s string
				if err := json.Unmarshal(evTrim, &s); err != nil {
					return nil, fmt.Errorf("%w: invalid xhttpSettings.extra string: %w", domain.ErrInvalidInput, err)
				}
				if strings.TrimSpace(s) == "" {
					continue
				}
				return nil, fmt.Errorf("%w: xhttpSettings.extra must be a json object", domain.ErrInvalidInput)
			}
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(evTrim, &obj); err != nil || obj == nil {
				return nil, fmt.Errorf("%w: xhttpSettings.extra must be a json object", domain.ErrInvalidInput)
			}
			if len(obj) == 0 {
				continue
			}
			c, err := compactRawJSON(evTrim)
			if err != nil {
				return nil, fmt.Errorf("%w: invalid xhttpSettings.extra json: %w", domain.ErrInvalidInput, err)
			}
			if keepCompact != nil && !bytes.Equal(keepCompact, c) {
				return nil, fmt.Errorf("%w: conflicting duplicate xhttpSettings.extra keys", domain.ErrInvalidInput)
			}
			keepExtra = json.RawMessage(append([]byte(nil), evTrim...))
			keepCompact = c
		}
		deleteKeysFold(m, []string{"extra"})
		if keepExtra != nil {
			m["extra"] = keepExtra
		}
	}

	encoded, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(encoded), nil
}

// normalizeStreamSettings migrates deprecated headers.Host -> host for WS, HTTPUpgrade, and XHTTP,
// and cleans xhttpSettings.extra. Note: nested xhttpSettings.extra.downloadSettings sub-streams are
// intentionally passed through without recursive normalization.
func normalizeStreamSettings(ss *XrayStreamSettings) error {
	if ss == nil {
		return nil
	}
	if ss.WSSettings != nil {
		ss.WSSettings.Host, ss.WSSettings.Headers = migrateHeaderHost(ss.WSSettings.Host, ss.WSSettings.Headers)
	}
	if ss.HTTPUpgradeSettings != nil {
		ss.HTTPUpgradeSettings.Host, ss.HTTPUpgradeSettings.Headers = migrateHeaderHost(ss.HTTPUpgradeSettings.Host, ss.HTTPUpgradeSettings.Headers)
	}
	if len(ss.XHTTPSettings) > 0 {
		normalized, err := normalizeXHTTPSettings(ss.XHTTPSettings)
		if err != nil {
			return err
		}
		ss.XHTTPSettings = normalized
	}
	return nil
}

func stripDeprecatedInboundFields(protocol string, settingsMap map[string]interface{}) {
	if settingsMap == nil {
		return
	}
	proto := strings.ToLower(strings.TrimSpace(protocol))
	switch proto {
	case "http", "dokodemo-door":
		for k := range settingsMap {
			if strings.EqualFold(k, "timeout") {
				delete(settingsMap, k)
			}
		}
	case "shadowsocks", "shadowsocks-2022", "ss", "ss-2022", "ss2022":
		for k := range settingsMap {
			if strings.EqualFold(k, "ivCheck") {
				delete(settingsMap, k)
			}
		}
	case "vmess":
		for k, v := range settingsMap {
			if strings.EqualFold(k, "disableInsecureEncryption") {
				delete(settingsMap, k)
				continue
			}
			if strings.EqualFold(k, "default") {
				defMap, ok := v.(map[string]interface{})
				if !ok || defMap == nil {
					continue
				}
				for dk := range defMap {
					if strings.EqualFold(dk, "alterId") {
						delete(defMap, dk)
					}
				}
				if len(defMap) == 0 {
					delete(settingsMap, k)
				}
			}
		}
	}
}

func hasControlOrWhitespace(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
