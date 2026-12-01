package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"panel/internal/domain"
	"panel/internal/pkg/jsonc"
)

// cleanMux 规范化 Mux 字段:
// 1. 若为 ""、"{}"、"null" 或 {"enabled":false}，视为显式清空 Mux，返回 ""；
// 2. 否则返回去除首尾空白的 JSON 字符串。
func cleanMux(muxVal string) string {
	trimmed := strings.TrimSpace(muxVal)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return ""
	}
	var mc struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(trimmed), &mc); err == nil && !mc.Enabled {
		return ""
	}
	return trimmed
}

type rawOutboundItem struct {
	Tag            string          `json:"tag"`
	Protocol       string          `json:"protocol"`
	SendThrough    string          `json:"sendThrough"`
	TargetStrategy string          `json:"targetStrategy"`
	Settings       json.RawMessage `json:"settings"`
	StreamSettings json.RawMessage `json:"streamSettings"`
	Mux            json.RawMessage `json:"mux"`
}

type parsedRawSections struct {
	rawBytes  []byte
	outbounds []domain.Outbound
	routing   *domain.RoutingConfig
	dns       *domain.DNSConfig
}

func parseOutboundsList(items []rawOutboundItem) []domain.Outbound {
	var list []domain.Outbound
	for _, ob := range items {
		var muxStr string
		if len(ob.Mux) > 0 {
			muxStr = cleanMux(string(ob.Mux))
		}
		var streamSettingsStr string
		if len(ob.StreamSettings) > 0 && string(ob.StreamSettings) != "null" {
			streamSettingsStr = string(ob.StreamSettings)
		}
		var settingsJSONStr string
		if len(ob.Settings) > 0 && string(ob.Settings) != "null" {
			settingsJSONStr = string(ob.Settings)
		}

		list = append(list, domain.Outbound{
			Tag:            ob.Tag,
			Protocol:       ob.Protocol,
			SendThrough:    ob.SendThrough,
			TargetStrategy: ob.TargetStrategy,
			SettingsJSON:   settingsJSONStr,
			StreamSettings: streamSettingsStr,
			Mux:            muxStr,
		})
	}
	return list
}

func normalizeDNSConfig(cfg domain.DNSConfig) *domain.DNSConfig {
	if len(cfg.Servers) == 0 {
		cfg.Servers = []interface{}{"https://1.1.1.1/dns-query", "8.8.8.8", "localhost"}
	}
	if cfg.QueryStrategy == "" {
		cfg.QueryStrategy = "UseIP"
	}
	return &cfg
}

func (s *ConfigService) readParsedSectionsLocked(ctx context.Context, inbounds []domain.Inbound, hasInbounds bool) (*parsedRawSections, error) {
	if s.configMgr == nil {
		return nil, domain.ErrNotFound
	}
	raw, err := s.configMgr.ReadRawConfig()
	if err != nil {
		return nil, err
	}
	cleaned := jsonc.StripJSONC(raw)

	var root struct {
		Outbounds []rawOutboundItem    `json:"outbounds"`
		Routing   domain.RoutingConfig `json:"routing"`
		DNS       domain.DNSConfig     `json:"dns"`
	}
	if err := json.Unmarshal(cleaned, &root); err != nil {
		return nil, err
	}

	routing, err := s.normalizeRoutingConfig(ctx, root.Routing, inbounds, hasInbounds)
	if err != nil {
		return nil, err
	}

	return &parsedRawSections{
		rawBytes:  raw,
		outbounds: parseOutboundsList(root.Outbounds),
		routing:   routing,
		dns:       normalizeDNSConfig(root.DNS),
	}, nil
}

func (s *ConfigService) ListOutbounds(ctx context.Context) ([]domain.Outbound, error) {
	return s.ListOutboundsByNode(ctx, 0)
}

func (s *ConfigService) ListOutboundsByNode(ctx context.Context, nodeID uint) ([]domain.Outbound, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if nodeID == 0 {
		return s.listOutboundsLocked(ctx)
	}
	node, err := s.getNodeForConfigLocked(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	return parseNodeOutbounds(node.OutboundsJSON, true)
}

func (s *ConfigService) listOutboundsLocked(ctx context.Context) ([]domain.Outbound, error) {
	if s.configMgr == nil {
		return nil, domain.ErrNotFound
	}
	raw, err := s.configMgr.ReadRawConfig()
	if err != nil {
		return nil, err
	}
	cleaned := jsonc.StripJSONC(raw)

	var root struct {
		Outbounds []rawOutboundItem `json:"outbounds"`
	}

	if err := json.Unmarshal(cleaned, &root); err != nil {
		return nil, err
	}

	return parseOutboundsList(root.Outbounds), nil
}

func upsertOutboundItem(existingList []domain.Outbound, outbound domain.Outbound) []domain.Outbound {
	found := false
	updatedList := make([]domain.Outbound, 0, len(existingList)+1)
	for _, ob := range existingList {
		if ob.Tag == outbound.Tag {
			found = true
			targetOb := outbound
			if strings.TrimSpace(targetOb.Mux) == "" {
				// 旧版/未传 mux 字段时保留已有配置
				targetOb.Mux = ob.Mux
			} else {
				targetOb.Mux = cleanMux(targetOb.Mux)
			}
			updatedList = append(updatedList, targetOb)
		} else {
			updatedList = append(updatedList, ob)
		}
	}
	if !found {
		outbound.Mux = cleanMux(outbound.Mux)
		updatedList = append(updatedList, outbound)
	}
	return updatedList
}

func (s *ConfigService) SaveOutbound(ctx context.Context, outbound domain.Outbound) error {
	return s.SaveOutboundByNode(ctx, 0, outbound)
}

func (s *ConfigService) SaveOutboundByNode(ctx context.Context, nodeID uint, outbound domain.Outbound) error {
	if strings.TrimSpace(outbound.Tag) == "" {
		return fmt.Errorf("%w: outbound tag is required", domain.ErrInvalidInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if nodeID == 0 {
		existingList, err := s.listOutboundsLocked(ctx)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("read outbounds failed, abort saving to protect config: %w", err)
		}

		updatedList := upsertOutboundItem(existingList, outbound)
		if err := s.saveOutboundsListAndRecompileLocked(ctx, updatedList, fmt.Sprintf("保存出站节点 %s", outbound.Tag)); err != nil {
			return err
		}
		s.invalidateAllNodeCaches()
		return nil
	}

	node, nodeInbounds, _, routing, dns, users, err := s.loadRemoteNodeStateLocked(ctx, nodeID)
	if err != nil {
		return err
	}
	existingList, err := parseNodeOutbounds(node.OutboundsJSON, true)
	if err != nil {
		return fmt.Errorf("parse node %d outbounds failed: %w", nodeID, err)
	}
	updatedList := upsertOutboundItem(existingList, outbound)
	return s.saveRemoteOutboundsLocked(ctx, nodeID, node, nodeInbounds, updatedList, routing, dns, users)
}

func (s *ConfigService) DeleteOutbound(ctx context.Context, tag string) error {
	return s.DeleteOutboundByNode(ctx, 0, tag)
}

func (s *ConfigService) DeleteOutboundByNode(ctx context.Context, nodeID uint, tag string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if nodeID == 0 {
		existingList, err := s.listOutboundsLocked(ctx)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("read outbounds failed, abort deleting to protect config: %w", err)
		}
		var updatedList []domain.Outbound
		for _, ob := range existingList {
			if ob.Tag != tag {
				updatedList = append(updatedList, ob)
			}
		}

		if err := s.saveOutboundsListAndRecompileLocked(ctx, updatedList, fmt.Sprintf("删除出站节点 %s", tag)); err != nil {
			return err
		}
		s.invalidateAllNodeCaches()
		return nil
	}

	node, nodeInbounds, _, routing, dns, users, err := s.loadRemoteNodeStateLocked(ctx, nodeID)
	if err != nil {
		return err
	}
	existingList, err := parseNodeOutbounds(node.OutboundsJSON, true)
	if err != nil {
		return fmt.Errorf("parse node %d outbounds failed: %w", nodeID, err)
	}
	updatedList := make([]domain.Outbound, 0, len(existingList))
	for _, ob := range existingList {
		if ob.Tag != tag {
			updatedList = append(updatedList, ob)
		}
	}
	return s.saveRemoteOutboundsLocked(ctx, nodeID, node, nodeInbounds, updatedList, routing, dns, users)
}

func (s *ConfigService) saveRemoteOutboundsLocked(
	ctx context.Context,
	nodeID uint,
	node *domain.Node,
	nodeInbounds []domain.Inbound,
	updatedList []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
) error {
	relaySources, err := s.collectRelayOutboundSourcesLocked(ctx, nodeID, updatedList, true)
	if err != nil {
		return err
	}
	staticClients := extractStaticRelayClientsFromSources(node, nodeInbounds, relaySources)
	if _, err := s.validateRemoteNodeConfig(nodeInbounds, updatedList, routing, dns, users, staticClients); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}

	encoded, err := json.Marshal(updatedList)
	if err != nil {
		return fmt.Errorf("marshal node %d outbounds failed: %w", nodeID, err)
	}
	if err := s.persistRemoteNodeConfig(ctx, nodeID, string(encoded), node.RoutingJSON, node.DNSJSON); err != nil {
		return err
	}
	s.invalidateAllNodeCaches()
	return nil
}

func (s *ConfigService) saveOutboundsListAndRecompileLocked(ctx context.Context, newOutbounds []domain.Outbound, remark string) error {
	return s.recompileLocalConfigLocked(ctx, remark, true, func(_ []domain.Inbound, outbounds *[]domain.Outbound, _ **domain.RoutingConfig, _ **domain.DNSConfig, _ error) {
		*outbounds = newOutbounds
	})
}

// === DNS 设置 (DNS Management) ===

func (s *ConfigService) GetDNSConfig(ctx context.Context) (*domain.DNSConfig, error) {
	return s.GetDNSConfigByNode(ctx, 0)
}

func (s *ConfigService) GetDNSConfigByNode(ctx context.Context, nodeID uint) (*domain.DNSConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if nodeID == 0 {
		return s.getDNSConfigLocked(ctx)
	}
	node, err := s.getNodeForConfigLocked(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	rawDNS, err := parseNodeDNS(node.DNSJSON)
	if err != nil {
		return nil, fmt.Errorf("parse node %d dns failed: %w", nodeID, err)
	}
	if rawDNS == nil {
		return normalizeDNSConfig(domain.DNSConfig{}), nil
	}
	return normalizeDNSConfig(*rawDNS), nil
}

func (s *ConfigService) getDNSConfigLocked(ctx context.Context) (*domain.DNSConfig, error) {
	if s.configMgr == nil {
		return nil, domain.ErrNotFound
	}
	raw, err := s.configMgr.ReadRawConfig()
	if err != nil {
		return nil, err
	}
	cleaned := jsonc.StripJSONC(raw)

	var root struct {
		DNS domain.DNSConfig `json:"dns"`
	}

	if err := json.Unmarshal(cleaned, &root); err != nil {
		return nil, err
	}

	return normalizeDNSConfig(root.DNS), nil
}

func (s *ConfigService) SaveDNSConfig(ctx context.Context, cfg *domain.DNSConfig) error {
	return s.SaveDNSConfigByNode(ctx, 0, cfg)
}

func (s *ConfigService) SaveDNSConfigByNode(ctx context.Context, nodeID uint, cfg *domain.DNSConfig) error {
	if cfg == nil {
		return fmt.Errorf("%w: dns config is required", domain.ErrInvalidInput)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if nodeID == 0 {
		return s.saveDNSConfigLocked(ctx, cfg)
	}

	node, nodeInbounds, outbounds, routing, _, users, err := s.loadRemoteNodeStateLocked(ctx, nodeID)
	if err != nil {
		return err
	}
	normalized := normalizeDNSConfig(*cfg)

	relaySources, err := s.collectRelayOutboundSourcesLocked(ctx, 0, nil, false)
	if err != nil {
		return err
	}
	staticClients := extractStaticRelayClientsFromSources(node, nodeInbounds, relaySources)
	if _, err := s.validateRemoteNodeConfig(nodeInbounds, outbounds, routing, normalized, users, staticClients); err != nil {
		return fmt.Errorf("%w: %v", domain.ErrInvalidInput, err)
	}

	encoded, err := json.Marshal(normalized)
	if err != nil {
		return fmt.Errorf("marshal node %d dns failed: %w", nodeID, err)
	}
	if err := s.persistRemoteNodeConfig(ctx, nodeID, node.OutboundsJSON, node.RoutingJSON, string(encoded)); err != nil {
		return err
	}
	s.invalidateNodeCache(nodeID)
	return nil
}

func (s *ConfigService) saveDNSConfigLocked(ctx context.Context, cfg *domain.DNSConfig) error {
	return s.recompileLocalConfigLocked(ctx, "更新 DNS 解析设置", true, func(_ []domain.Inbound, _ *[]domain.Outbound, _ **domain.RoutingConfig, dns **domain.DNSConfig, _ error) {
		*dns = cfg
	})
}
