package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"panel/internal/domain"
	"panel/internal/pkg/jsonc"
)

func normalizeNodeRouting(rawCfg *domain.RoutingConfig, nodeInbounds []domain.Inbound) (*domain.RoutingConfig, error) {
	var cfg domain.RoutingConfig
	if rawCfg != nil {
		cfg = *rawCfg
		if len(rawCfg.Rules) > 0 {
			cfg.Rules = append([]domain.RoutingRule(nil), rawCfg.Rules...)
		}
	}
	return normalizeRoutingWithInbounds(cfg, nodeInbounds)
}

func normalizeRoutingWithInbounds(cfg domain.RoutingConfig, inbounds []domain.Inbound) (*domain.RoutingConfig, error) {
	if cfg.DomainStrategy == "" {
		cfg.DomainStrategy = "IPIfNonMatch"
	}

	// 自动过滤内部 api 规则，并对历史遗留堆叠规则进行幂等去重
	seen := make(map[string]bool)
	cleanRules := make([]domain.RoutingRule, 0, len(cfg.Rules))
	for _, r := range cfg.Rules {
		if (len(r.InboundTag) > 0 && r.InboundTag[0] == "api") || r.OutboundTag == "api" {
			continue
		}
		keyBytes, err := json.Marshal(r)
		if err != nil {
			return nil, fmt.Errorf("marshal routing rule failed: %w", err)
		}
		key := string(keyBytes)
		if seen[key] {
			continue
		}
		seen[key] = true
		cleanRules = append(cleanRules, r)
	}
	cfg.Rules = cleanRules

	ensureSubRouteRules(&cfg, inbounds)

	return &cfg, nil
}

func (s *ConfigService) normalizeRoutingConfig(
	ctx context.Context,
	cfg domain.RoutingConfig,
	inbounds []domain.Inbound,
	hasInbounds bool,
) (*domain.RoutingConfig, error) {
	// 未传入作用域入站时默认加载本机入站 (NodeID == 0)；已传入时尊重调用方的节点作用域。
	if !hasInbounds && s.inboundRepo != nil {
		allInbounds, err := s.inboundRepo.ListAll(ctx)
		if err != nil {
			return nil, fmt.Errorf("read inbounds for routing failed: %w", err)
		}
		inbounds = filterLocalInbounds(allInbounds)
	}
	if s.inboundRepo != nil || hasInbounds {
		return normalizeRoutingWithInbounds(cfg, inbounds)
	}
	return normalizeRoutingWithInbounds(cfg, nil)
}

func (s *ConfigService) GetRoutingConfig(ctx context.Context) (*domain.RoutingConfig, error) {
	return s.GetRoutingConfigByNode(ctx, 0)
}

func (s *ConfigService) GetRoutingConfigByNode(ctx context.Context, nodeID uint) (*domain.RoutingConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if nodeID == 0 {
		res, err := s.getRoutingConfigLocked(ctx)
		if err != nil {
			return nil, err
		}
		if res.Rules == nil {
			res.Rules = make([]domain.RoutingRule, 0)
		}
		return res, nil
	}
	node, err := s.getNodeForConfigLocked(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	rawCfg, err := parseNodeRouting(node.RoutingJSON)
	if err != nil {
		return nil, fmt.Errorf("parse node %d routing failed: %w", nodeID, err)
	}
	var nodeInbounds []domain.Inbound
	if s.inboundRepo != nil {
		nodeInbounds, err = s.inboundRepo.FindByNodeID(ctx, nodeID)
		if err != nil {
			return nil, fmt.Errorf("read node %d inbounds failed: %w", nodeID, err)
		}
	}
	res, err := normalizeNodeRouting(rawCfg, nodeInbounds)
	if err != nil {
		return nil, err
	}
	if res.Rules == nil {
		res.Rules = make([]domain.RoutingRule, 0)
	}
	return res, nil
}

func (s *ConfigService) getRoutingConfigLocked(ctx context.Context) (*domain.RoutingConfig, error) {
	if s.configMgr == nil {
		return nil, domain.ErrNotFound
	}
	raw, err := s.configMgr.ReadRawConfig()
	if err != nil {
		return nil, err
	}
	cleaned := jsonc.StripJSONC(raw)

	var root struct {
		Routing domain.RoutingConfig `json:"routing"`
	}

	if err := json.Unmarshal(cleaned, &root); err != nil {
		return nil, err
	}

	return s.normalizeRoutingConfig(ctx, root.Routing, nil, false)
}

func (s *ConfigService) SaveRoutingConfig(ctx context.Context, cfg *domain.RoutingConfig) error {
	return s.SaveRoutingConfigByNode(ctx, 0, cfg)
}

func (s *ConfigService) SaveRoutingConfigByNode(ctx context.Context, nodeID uint, cfg *domain.RoutingConfig) error {
	if cfg == nil {
		return fmt.Errorf("%w: routing config is required", domain.ErrInvalidInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if nodeID == 0 {
		return s.saveRoutingConfigLocked(ctx, cfg)
	}

	node, nodeInbounds, outbounds, _, dns, users, err := s.loadRemoteNodeStateLocked(ctx, nodeID)
	if err != nil {
		return err
	}
	normalizedRouting, err := normalizeNodeRouting(cfg, nodeInbounds)
	if err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}
	if normalizedRouting.Rules == nil {
		normalizedRouting.Rules = make([]domain.RoutingRule, 0)
	}

	relaySources, err := s.collectRelayOutboundSourcesLocked(ctx, 0, nil, false)
	if err != nil {
		return err
	}
	staticClients := extractStaticRelayClientsFromSources(node, nodeInbounds, relaySources)
	if _, err := s.validateRemoteNodeConfig(nodeInbounds, outbounds, normalizedRouting, dns, users, staticClients); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}

	encoded, err := json.Marshal(normalizedRouting)
	if err != nil {
		return fmt.Errorf("marshal node %d routing failed: %w", nodeID, err)
	}
	if err := s.persistRemoteNodeConfig(ctx, nodeID, node.OutboundsJSON, string(encoded), node.DNSJSON); err != nil {
		return err
	}
	s.invalidateNodeCache(nodeID)
	return nil
}

func (s *ConfigService) saveRoutingConfigLocked(ctx context.Context, cfg *domain.RoutingConfig) error {
	return s.recompileLocalConfigLocked(ctx, "更新分流路由规则", true, func(inbounds []domain.Inbound, _ *[]domain.Outbound, routing **domain.RoutingConfig, _ **domain.DNSConfig, _ error) {
		ensureSubRouteRules(cfg, inbounds)
		*routing = cfg
	})
}

func isPureSubRouteFallbackRule(r domain.RoutingRule) bool {
	return len(r.Domain) == 0 &&
		len(r.IP) == 0 &&
		r.Port == "" &&
		r.Network == "" &&
		len(r.Protocol) == 0 &&
		r.Attrs == "" &&
		r.Tag == "" &&
		len(r.Source) == 0 &&
		r.SourcePort == "" &&
		r.BalancerTag == "" &&
		r.DomainMatcher == ""
}

func ensureSubRouteRules(routing *domain.RoutingConfig, inbounds []domain.Inbound) {
	if routing == nil {
		return
	}

	// 1. 建立受管入站及其启用 SubRoute 的权威索引: inboundTag -> (routeIDStr -> SubRoute)
	managedInbounds := make(map[string]map[string]domain.SubRoute, len(inbounds))
	for _, inb := range inbounds {
		activeMap := make(map[string]domain.SubRoute)
		if inb.Enabled {
			for _, sr := range inb.GetSubRoutes() {
				if !sr.Enabled || sr.RouteID <= 0 || sr.OutboundTag == "" {
					continue
				}
				routeIDStr := fmt.Sprintf("%d", sr.RouteID)
				activeMap[routeIDStr] = sr
			}
		}
		managedInbounds[inb.Tag] = activeMap
	}

	// 2. 清理已删除入站/已删改号的僵尸 SubRoute 纯兜底规则，并就地同步已修改的 OutboundTag 与 AllowedUsers
	reconciled := make([]domain.RoutingRule, 0, len(routing.Rules))
	for _, r := range routing.Rules {
		if r.VlessRoute != "" && len(r.InboundTag) == 1 && isPureSubRouteFallbackRule(r) {
			inbTag := r.InboundTag[0]
			activeMap, isManaged := managedInbounds[inbTag]
			if !isManaged {
				continue
			}
			sr, stillExists := activeMap[r.VlessRoute]
			if !stillExists {
				continue
			}
			r.OutboundTag = sr.OutboundTag
			if len(sr.AllowedUsers) > 0 {
				r.User = sr.AllowedUsers
			} else {
				r.User = nil
			}
		}
		reconciled = append(reconciled, r)
	}
	routing.Rules = reconciled

	// 3. 补齐尚未存在于 routing.Rules 中的新增 SubRoute 兜底规则
	for _, inb := range inbounds {
		if !inb.Enabled {
			continue
		}
		for _, sr := range inb.GetSubRoutes() {
			if !sr.Enabled || sr.RouteID <= 0 || sr.OutboundTag == "" {
				continue
			}
			routeIDStr := fmt.Sprintf("%d", sr.RouteID)

			matched := false
			for _, r := range routing.Rules {
				if r.VlessRoute == routeIDStr && isPureSubRouteFallbackRule(r) {
					if len(r.InboundTag) == 0 || sliceContains(r.InboundTag, inb.Tag) {
						matched = true
						break
					}
				}
			}

			if !matched {
				rule := domain.RoutingRule{
					Type:        "field",
					InboundTag:  []string{inb.Tag},
					VlessRoute:  routeIDStr,
					OutboundTag: sr.OutboundTag,
				}
				if len(sr.AllowedUsers) > 0 {
					rule.User = sr.AllowedUsers
				}
				routing.Rules = append(routing.Rules, rule)
			}
		}
	}
}

func sliceContains(slice []string, val string) bool {
	for _, s := range slice {
		if s == val {
			return true
		}
	}
	return false
}

// renameInboundTagInRouting rewrites exact/trimmed matches of oldTag to newTag
// in every routing rule's inboundTag list with order-preserving deduplication.
func renameInboundTagInRouting(cfg *domain.RoutingConfig, oldTag, newTag string) bool {
	oldTag = strings.TrimSpace(oldTag)
	newTag = strings.TrimSpace(newTag)
	if cfg == nil || oldTag == "" || newTag == "" || oldTag == newTag {
		return false
	}

	anyChanged := false
	for i := range cfg.Rules {
		tags := cfg.Rules[i].InboundTag
		if len(tags) == 0 {
			continue
		}
		matched := false
		for _, t := range tags {
			if strings.TrimSpace(t) == oldTag {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		next := make([]string, 0, len(tags))
		seen := make(map[string]struct{}, len(tags))
		for _, t := range tags {
			trimmed := strings.TrimSpace(t)
			if trimmed == "" {
				continue
			}
			if trimmed == oldTag {
				trimmed = newTag
			}
			if _, exists := seen[trimmed]; exists {
				continue
			}
			seen[trimmed] = struct{}{}
			next = append(next, trimmed)
		}
		cfg.Rules[i].InboundTag = next
		anyChanged = true
	}
	return anyChanged
}
