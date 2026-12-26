package xray

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"panel/internal/domain"
	"panel/internal/xrayrpc"
)

func compileDNSConfig(dns *domain.DNSConfig) *XrayDNSConfig {
	if dns == nil {
		return nil
	}
	servers := dns.Servers
	if len(servers) == 0 {
		servers = []interface{}{"https://1.1.1.1/dns-query", "8.8.8.8", "localhost"}
	}
	qStrategy := dns.QueryStrategy
	if qStrategy == "" {
		qStrategy = "UseIP"
	}
	tag := dns.Tag
	if tag == "" {
		tag = "dns-in"
	}
	return &XrayDNSConfig{
		Tag:             tag,
		ClientIP:        dns.ClientIP,
		QueryStrategy:   qStrategy,
		DisableCache:    dns.DisableCache,
		DisableFallback: dns.DisableFallback,
		Servers:         servers,
		Hosts:           dns.Hosts,
	}
}

func (c *XrayCompiler) compileOutbounds(outbounds []domain.Outbound) ([]XrayOutbound, error) {
	result := make([]XrayOutbound, 0, len(outbounds)+2)
	hasDirect := false
	hasBlock := false
	for _, ob := range outbounds {
		if ob.Tag == "direct" {
			hasDirect = true
		}
		if ob.Tag == "block" {
			hasBlock = true
		}
		compiledOb, err := c.compileOutbound(&ob)
		if err != nil {
			return nil, fmt.Errorf("compile outbound %s failed: %w", ob.Tag, err)
		}
		result = append(result, *compiledOb)
	}

	if !hasDirect {
		result = append(result, XrayOutbound{
			Tag:      "direct",
			Protocol: "freedom",
		})
	}
	if !hasBlock {
		result = append(result, XrayOutbound{
			Tag:      "block",
			Protocol: "blackhole",
		})
	}
	return result, nil
}

func compileRoutingConfig(routing *domain.RoutingConfig) *XrayRoutingConfig {
	domainStrategy := "IPIfNonMatch"
	if routing != nil && routing.DomainStrategy != "" {
		domainStrategy = routing.DomainStrategy
	}

	var layeredRules []XrayRoutingRule

	// Layer 1: 系统内置核心 API 规则 (仅保障面板本地 gRPC 调度)
	layeredRules = append(layeredRules, XrayRoutingRule{
		Type:        "field",
		InboundTag:  []string{"api"},
		OutboundTag: "api",
	})

	// Layer 2: 统一分流规则池 (完全放权、单一事实源，忠实按序输出并做幂等去重保护)
	if routing != nil {
		seen := make(map[string]bool)
		for _, r := range routing.Rules {
			// 过滤掉已被自动管理的 api 规则，防止重复
			if (len(r.InboundTag) > 0 && r.InboundTag[0] == "api") || r.OutboundTag == "api" {
				continue
			}
			outboundTag := strings.TrimSpace(r.OutboundTag)
			balancerTag := strings.TrimSpace(r.BalancerTag)
			if outboundTag == "" && balancerTag == "" {
				continue
			}
			ruleType := strings.TrimSpace(r.Type)
			if ruleType == "" {
				ruleType = "field"
			}
			rule := XrayRoutingRule{
				Type:          ruleType,
				Tag:           strings.TrimSpace(r.Tag),
				InboundTag:    cleanStringSlice(r.InboundTag),
				OutboundTag:   outboundTag,
				BalancerTag:   balancerTag,
				DomainMatcher: strings.TrimSpace(r.DomainMatcher),
				VlessRoute:    strings.TrimSpace(r.VlessRoute),
				Domain:        cleanStringSlice(r.Domain),
				IP:            cleanStringSlice(r.IP),
				Port:          strings.TrimSpace(r.Port),
				Network:       strings.TrimSpace(r.Network),
				Protocol:      cleanStringSlice(r.Protocol),
				User:          cleanStringSlice(r.User),
				Attrs:         strings.TrimSpace(r.Attrs),
				Source:        cleanStringSlice(r.Source),
				SourcePort:    strings.TrimSpace(r.SourcePort),
			}
			hasMatchCondition := len(rule.InboundTag) > 0 ||
				rule.VlessRoute != "" ||
				len(rule.Domain) > 0 ||
				len(rule.IP) > 0 ||
				rule.Port != "" ||
				rule.Network != "" ||
				len(rule.Protocol) > 0 ||
				len(rule.User) > 0 ||
				rule.Attrs != "" ||
				len(rule.Source) > 0 ||
				rule.SourcePort != ""
			if !hasMatchCondition {
				continue
			}
			keyBytes, err := json.Marshal(rule)
			if err != nil {
				slog.Warn("Failed to marshal routing rule for deduplication, keeping rule",
					slog.String("outbound_tag", rule.OutboundTag),
					slog.String("error", err.Error()),
				)
				layeredRules = append(layeredRules, rule)
				continue
			}
			key := string(keyBytes)
			if seen[key] {
				continue
			}
			seen[key] = true
			layeredRules = append(layeredRules, rule)
		}
	}

	return &XrayRoutingConfig{
		DomainStrategy: domainStrategy,
		Rules:          layeredRules,
	}
}

func (c *XrayCompiler) compileOutbound(ob *domain.Outbound) (*XrayOutbound, error) {
	var streamSettings *XrayStreamSettings
	streamStr := strings.TrimSpace(ob.StreamSettings)
	if streamStr != "" && streamStr != "null" && streamStr != "{}" {
		if err := json.Unmarshal([]byte(streamStr), &streamSettings); err != nil {
			return nil, fmt.Errorf("%w: outbound %s has invalid streamSettings json: %w", domain.ErrInvalidInput, ob.Tag, err)
		}
	}
	if err := normalizeStreamSettings(streamSettings); err != nil {
		return nil, fmt.Errorf("outbound %s: %w", ob.Tag, err)
	}

	// 客户端 Outbound REALITY 字段规范化清洗 (杜绝 Xray 内核 non-empty serverNames 报错)
	if streamSettings != nil && streamSettings.RealitySettings != nil {
		r := streamSettings.RealitySettings
		if r.ServerName == "" && len(r.ServerNames) > 0 {
			r.ServerName = r.ServerNames[0]
		}
		r.ServerNames = nil // 客户端严禁包含复数 serverNames
		r.PrivateKey = ""   // 客户端严禁包含 privateKey
		r.Dest = ""         // 客户端严禁包含 dest
		r.Target = ""       // 客户端严禁包含 target
		if r.ShortId == "" && len(r.ShortIds) > 0 {
			r.ShortId = r.ShortIds[0]
		}
		r.ShortIds = nil // 客户端严禁包含复数 shortIds
	}

	settingsStr := strings.TrimSpace(ob.SettingsJSON)
	if settingsStr == "" || settingsStr == "null" {
		settingsStr = "{}"
	}

	// Normalize legacy nested vnext/servers settings into Xray v26.12+ flat format before flow/mux checks.
	settingsStr = normalizeProxyOutboundSettings(ob.Tag, ob.Protocol, settingsStr)
	protoLower := strings.ToLower(strings.TrimSpace(ob.Protocol))
	switch protoLower {
	case "shadowsocks", "shadowsocks-2022", "ss", "ss-2022", "ss2022":
		if err := xrayrpc.ValidateShadowsocksSettingsMethod(settingsStr); err != nil {
			return nil, fmt.Errorf("outbound %s: %w", ob.Tag, err)
		}
	}

	// 针对 VLESS 出站清洗顶层 settings.flow（Xray 客户端 VLessOutboundConfig 仅支持 "" 或有效 flow，杜绝 "none"）
	if protoLower == "vless" && settingsStr != "{}" {
		var sm map[string]interface{}
		if err := json.Unmarshal([]byte(settingsStr), &sm); err == nil {
			changed := false
			for k, rawVal := range sm {
				if !strings.EqualFold(k, "flow") {
					continue
				}
				if f, ok := rawVal.(string); ok && !strings.EqualFold(f, "xtls-rprx-vision") && !strings.EqualFold(f, "xtls-rprx-vision-udp443") {
					delete(sm, k)
					changed = true
				}
			}
			if changed {
				if b, err := json.Marshal(sm); err == nil {
					settingsStr = string(b)
				}
			}
		}
	}

	if protoLower == "vless" || protoLower == "trojan" {
		warnIfPublicUnencryptedProxyOutbound(ob.Tag, protoLower, settingsStr, streamSettings)
	}

	targetStrategy := strings.TrimSpace(ob.TargetStrategy)
	if strings.EqualFold(strings.TrimSpace(ob.Protocol), "freedom") {
		settingsStr, streamSettings = normalizeFreedomDomainStrategy(settingsStr, targetStrategy, streamSettings)
		targetStrategy = ""
	}

	settingsStr, err := normalizeOutboundMultiplex(ob.Tag, ob.Protocol, settingsStr, ob.Mux)
	if err != nil {
		return nil, err
	}

	return &XrayOutbound{
		Tag:            ob.Tag,
		Protocol:       ob.Protocol,
		SendThrough:    strings.TrimSpace(ob.SendThrough),
		TargetStrategy: targetStrategy,
		Settings:       json.RawMessage(settingsStr),
		StreamSettings: streamSettings,
		Mux:            nil,
	}, nil
}

// warnIfPublicUnencryptedProxyOutbound emits a redacted warning when a VLESS/Trojan outbound
// targets a non-private host without TLS/REALITY (or custom non-"none" VLESS encryption).
func warnIfPublicUnencryptedProxyOutbound(tag, proto, settingsStr string, streamSettings *XrayStreamSettings) {
	sec := ""
	if streamSettings != nil {
		sec = strings.ToLower(strings.TrimSpace(streamSettings.Security))
	}
	if sec == "tls" || sec == "reality" {
		return
	}
	var sm map[string]json.RawMessage
	if err := json.Unmarshal([]byte(settingsStr), &sm); err != nil || sm == nil {
		return
	}
	if proto == "vless" {
		if enc := strings.ToLower(strings.TrimSpace(decodeRawString(lookupValueOrNil(sm, "encryption")))); enc != "" && enc != "none" {
			return
		}
	}
	addr := decodeRawString(lookupValueOrNil(sm, "address"))
	if isPrivateOrLocalOutboundHost(addr) {
		return
	}
	slog.Warn("Public unencrypted proxy outbound is rejected by Xray-core v26.7.11+; enable TLS/REALITY or VLESS encryption",
		slog.String("outbound_tag", strings.TrimSpace(tag)),
		slog.String("protocol", proto),
		slog.String("reason", "public_unencrypted_outbound"),
	)
}

// normalizeFreedomDomainStrategy migrates deprecated freedom settings.domainStrategy and
// unsupported outbound.targetStrategy into canonical streamSettings.sockopt.domainStrategy.
func normalizeFreedomDomainStrategy(settingsStr, targetStrategy string, streamSettings *XrayStreamSettings) (string, *XrayStreamSettings) {
	var legacySettingsDS string
	if settingsStr != "{}" {
		var sm map[string]interface{}
		if err := json.Unmarshal([]byte(settingsStr), &sm); err == nil && sm != nil {
			if rawDS, exists := sm["domainStrategy"]; exists {
				if ds, ok := rawDS.(string); ok {
					legacySettingsDS = strings.TrimSpace(ds)
				}
				delete(sm, "domainStrategy")
				if len(sm) == 0 {
					settingsStr = "{}"
				} else if b, err := json.Marshal(sm); err == nil {
					settingsStr = string(b)
				}
			}
		}
	}

	if streamSettings != nil && streamSettings.Sockopt != nil {
		if ds := strings.TrimSpace(streamSettings.Sockopt.DomainStrategy); ds != "" {
			streamSettings.Sockopt.DomainStrategy = ds
			return settingsStr, streamSettings
		}
	}

	resolved := legacySettingsDS
	if resolved == "" {
		resolved = strings.TrimSpace(targetStrategy)
	}
	if resolved != "" {
		if streamSettings == nil {
			streamSettings = &XrayStreamSettings{}
		}
		if streamSettings.Sockopt == nil {
			streamSettings.Sockopt = &XraySockopt{}
		}
		streamSettings.Sockopt.DomainStrategy = resolved
	}
	return settingsStr, streamSettings
}

// cleanStringSlice 去除空白字符串并过滤空元素
func cleanStringSlice(arr []string) []string {
	if len(arr) == 0 {
		return nil
	}
	var res []string
	for _, item := range arr {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			res = append(res, trimmed)
		}
	}
	if len(res) == 0 {
		return nil
	}
	return res
}
