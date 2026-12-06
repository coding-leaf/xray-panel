package xray

import (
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
			if r.Dest == "" && r.Target != "" {
				r.Dest = r.Target
			}
			r.Target = "" // 服务端严禁包含 target 兼容字段

			r.Dest = strings.TrimSpace(r.Dest)
			if r.Dest == "" {
				return nil, fmt.Errorf("%w: reality dest is required", domain.ErrInvalidInput)
			}
			if hasControlOrWhitespace(r.Dest) {
				return nil, fmt.Errorf("%w: reality dest contains forbidden whitespace or control characters", domain.ErrInvalidInput)
			}
			host, portStr, err := net.SplitHostPort(r.Dest)
			if err != nil || host == "" || portStr == "" {
				return nil, fmt.Errorf("%w: reality dest must be in host:port format, got %q", domain.ErrInvalidInput, r.Dest)
			}
			portNum, err := strconv.Atoi(portStr)
			if err != nil || portNum <= 0 || portNum > 65535 {
				return nil, fmt.Errorf("%w: reality dest has invalid port %q", domain.ErrInvalidInput, portStr)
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
			settingsMap["clients"] = clients
		}
		adapter.DecorateSettings(inb, settingsMap)
	}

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

func hasControlOrWhitespace(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}
