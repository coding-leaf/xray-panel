package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"panel/internal/agent"
	"panel/internal/domain"
)

const localMasterNodeName = "本机 Master"

// RelayOutboundSource associates an outbound with its owning node (0 = local Master, >0 = remote managed node).
type RelayOutboundSource struct {
	SourceNodeID   uint
	SourceNodeName string
	Outbound       domain.Outbound
}

type outboundTargetEndpoint struct {
	Protocol string
	Address  string
	Port     int
	CredID   string
	Flow     string
}

// GetNodeDependencies inspects bound inbounds, Master & remote relay outbounds targeting node.Host or inbound ExternalHost, and node custom config flags.
func (s *NodeService) GetNodeDependencies(ctx context.Context, id uint) (*domain.NodeDependencies, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	node.PopulateConfigFlags()

	boundInbounds := make([]domain.NodeBoundInboundSummary, 0)
	targetHosts := make(map[string]struct{})
	if h := normalizeHostForMatch(node.Host); h != "" {
		targetHosts[strings.ToLower(h)] = struct{}{}
	}
	if s.inboundRepo != nil {
		inbounds, err := s.inboundRepo.FindByNodeID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("list bound inbounds failed: %w", err)
		}
		for _, inb := range inbounds {
			if eh := normalizeHostForMatch(inb.ExternalHost); eh != "" {
				targetHosts[strings.ToLower(eh)] = struct{}{}
			}
			boundInbounds = append(boundInbounds, domain.NodeBoundInboundSummary{
				ID:         inb.ID,
				Tag:        inb.Tag,
				Remark:     inb.Remark,
				Protocol:   inb.Protocol,
				Port:       inb.Port,
				Enabled:    inb.Enabled,
				SubExposed: inb.IsSubExposed(),
			})
		}
	}

	referencingOutbounds := make([]domain.NodeReferencingOutboundSummary, 0)
	if len(targetHosts) > 0 {
		var localOutbounds []domain.Outbound
		if s.localOutboundsProvider != nil {
			localOutbounds, err = s.localOutboundsProvider(ctx)
			if err != nil {
				if !errors.Is(err, domain.ErrNotFound) {
					slog.Warn("Failed to load local outbounds for node dependencies",
						slog.Uint64("node_id", uint64(id)),
						slog.String("error", err.Error()),
					)
				}
				localOutbounds = nil
			}
		}
		allNodes, err := s.nodeRepo.ListAll(ctx)
		if err != nil {
			return nil, fmt.Errorf("list nodes for dependencies failed: %w", err)
		}
		sources := collectAllRelayOutboundSources(localOutbounds, allNodes)
		seen := make(map[string]struct{})
		for _, src := range sources {
			if src.SourceNodeID == id {
				continue
			}
			for _, ep := range extractOutboundTargetEndpoints(src.Outbound) {
				if _, matched := targetHosts[strings.ToLower(ep.Address)]; !matched {
					continue
				}
				key := fmt.Sprintf("%d|%s|%s|%d", src.SourceNodeID, src.Outbound.Tag, strings.ToLower(ep.Address), ep.Port)
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				referencingOutbounds = append(referencingOutbounds, domain.NodeReferencingOutboundSummary{
					SourceNodeID:   src.SourceNodeID,
					SourceNodeName: src.SourceNodeName,
					Tag:            src.Outbound.Tag,
					Protocol:       ep.Protocol,
					TargetAddress:  ep.Address,
					TargetPort:     ep.Port,
				})
			}
		}
		if len(referencingOutbounds) > 1 {
			sort.Slice(referencingOutbounds, func(i, j int) bool {
				if referencingOutbounds[i].SourceNodeID != referencingOutbounds[j].SourceNodeID {
					return referencingOutbounds[i].SourceNodeID < referencingOutbounds[j].SourceNodeID
				}
				if referencingOutbounds[i].Tag != referencingOutbounds[j].Tag {
					return referencingOutbounds[i].Tag < referencingOutbounds[j].Tag
				}
				return referencingOutbounds[i].TargetPort < referencingOutbounds[j].TargetPort
			})
		}
	}

	return &domain.NodeDependencies{
		NodeID:               node.ID,
		NodeName:             node.Name,
		CanDelete:            len(boundInbounds) == 0,
		BoundInbounds:        boundInbounds,
		ReferencingOutbounds: referencingOutbounds,
		HasCustomOutbounds:   node.HasCustomOutbounds,
		HasCustomRouting:     node.HasCustomRouting,
		HasCustomDNS:         node.HasCustomDNS,
	}, nil
}

func parseNodeOutbounds(raw string, withDefaults bool) ([]domain.Outbound, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if !withDefaults {
			return nil, nil
		}
		return []domain.Outbound{
			{Tag: "direct", Protocol: "freedom"},
			{Tag: "block", Protocol: "blackhole"},
		}, nil
	}
	var outbounds []domain.Outbound
	if err := json.Unmarshal([]byte(trimmed), &outbounds); err != nil {
		return nil, err
	}
	return outbounds, nil
}

func parseNodeRouting(raw string) (*domain.RoutingConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var cfg domain.RoutingConfig
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func parseNodeDNS(raw string) (*domain.DNSConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	var cfg domain.DNSConfig
	if err := json.Unmarshal([]byte(trimmed), &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func normalizeHostForMatch(host string) string {
	h := strings.TrimSpace(host)
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	return strings.TrimSpace(h)
}

func extractOutboundTargetEndpoints(ob domain.Outbound) []outboundTargetEndpoint {
	proto := strings.ToLower(strings.TrimSpace(ob.Protocol))
	settingsStr := strings.TrimSpace(ob.SettingsJSON)
	if settingsStr == "" || settingsStr == "{}" || settingsStr == "null" {
		return nil
	}

	var settings struct {
		Address string `json:"address"`
		Port    int    `json:"port"`
		Vnext   []struct {
			Address string `json:"address"`
			Port    int    `json:"port"`
			Users   []struct {
				ID   string `json:"id"`
				Flow string `json:"flow"`
			} `json:"users"`
		} `json:"vnext"`
		Servers []struct {
			Address  string `json:"address"`
			Port     int    `json:"port"`
			Password string `json:"password"`
		} `json:"servers"`
	}
	if err := json.Unmarshal([]byte(settingsStr), &settings); err != nil {
		return nil
	}

	var endpoints []outboundTargetEndpoint
	switch proto {
	case "vless", "vmess":
		for _, v := range settings.Vnext {
			addr := normalizeHostForMatch(v.Address)
			if addr == "" {
				continue
			}
			var credID, flow string
			if len(v.Users) > 0 {
				credID = strings.TrimSpace(v.Users[0].ID)
				if proto == "vless" {
					flow = strings.TrimSpace(v.Users[0].Flow)
					if strings.EqualFold(flow, "none") {
						flow = ""
					}
				}
			}
			endpoints = append(endpoints, outboundTargetEndpoint{
				Protocol: proto,
				Address:  addr,
				Port:     v.Port,
				CredID:   credID,
				Flow:     flow,
			})
		}
	case "trojan", "shadowsocks", "socks", "http":
		for _, srv := range settings.Servers {
			addr := normalizeHostForMatch(srv.Address)
			if addr == "" {
				continue
			}
			endpoints = append(endpoints, outboundTargetEndpoint{
				Protocol: proto,
				Address:  addr,
				Port:     srv.Port,
				CredID:   strings.TrimSpace(srv.Password),
			})
		}
	default:
		if addr := normalizeHostForMatch(settings.Address); addr != "" {
			endpoints = append(endpoints, outboundTargetEndpoint{
				Protocol: proto,
				Address:  addr,
				Port:     settings.Port,
			})
		}
	}
	return endpoints
}

func collectAllRelayOutboundSources(localOutbounds []domain.Outbound, allNodes []domain.Node) []RelayOutboundSource {
	sources := make([]RelayOutboundSource, 0, len(localOutbounds))
	for _, ob := range localOutbounds {
		sources = append(sources, RelayOutboundSource{
			SourceNodeID:   0,
			SourceNodeName: localMasterNodeName,
			Outbound:       ob,
		})
	}
	for _, n := range allNodes {
		if strings.TrimSpace(n.OutboundsJSON) == "" {
			continue
		}
		obs, err := parseNodeOutbounds(n.OutboundsJSON, false)
		if err != nil {
			slog.Warn("Failed to parse remote node outbounds for relay source collection",
				slog.Uint64("source_node_id", uint64(n.ID)),
				slog.String("source_node_name", n.Name),
				slog.String("error", err.Error()),
			)
			continue
		}
		for _, ob := range obs {
			sources = append(sources, RelayOutboundSource{
				SourceNodeID:   n.ID,
				SourceNodeName: n.Name,
				Outbound:       ob,
			})
		}
	}
	return sources
}

// extractStaticRelayClients matches local Master VLESS/VMess/Trojan outbounds pointing to node.Host (or inbound ExternalHost)
// and a remote inbound's Port/ExternalPort, preserving each outbound's exact flow value without synthesizing vision flow.
func extractStaticRelayClients(node *domain.Node, nodeInbounds []domain.Inbound, localOutbounds []domain.Outbound) []domain.StaticInboundClient {
	if len(localOutbounds) == 0 {
		return nil
	}
	sources := make([]RelayOutboundSource, 0, len(localOutbounds))
	for _, ob := range localOutbounds {
		sources = append(sources, RelayOutboundSource{
			SourceNodeID:   0,
			SourceNodeName: localMasterNodeName,
			Outbound:       ob,
		})
	}
	return extractStaticRelayClientsFromSources(node, nodeInbounds, sources)
}

// extractStaticRelayClientsFromSources matches Master and remote VLESS/VMess/Trojan outbounds pointing to targetNode.Host
// or target inbound's ExternalHost and Port/ExternalPort, skipping self-loops and prefixing remote client emails by SourceNodeID.
func extractStaticRelayClientsFromSources(targetNode *domain.Node, targetInbounds []domain.Inbound, sources []RelayOutboundSource) []domain.StaticInboundClient {
	if targetNode == nil || len(targetInbounds) == 0 || len(sources) == 0 {
		return nil
	}
	nodeHost := normalizeHostForMatch(targetNode.Host)

	var result []domain.StaticInboundClient
	for _, src := range sources {
		if src.SourceNodeID > 0 && src.SourceNodeID == targetNode.ID {
			continue
		}
		ob := src.Outbound
		proto := strings.ToLower(strings.TrimSpace(ob.Protocol))
		if proto != "vless" && proto != "vmess" && proto != "trojan" {
			continue
		}
		endpoints := extractOutboundTargetEndpoints(ob)
		if len(endpoints) == 0 {
			continue
		}
		ep := endpoints[0]
		if ep.Address == "" || ep.Port <= 0 || ep.CredID == "" {
			continue
		}

		email := "relay-auto:" + ob.Tag + "@internal"
		if src.SourceNodeID > 0 {
			email = fmt.Sprintf("relay-auto:n%d:%s@internal", src.SourceNodeID, ob.Tag)
		}

		for _, inb := range targetInbounds {
			if !inb.Enabled || inb.Tag == "api" {
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(inb.Protocol), proto) {
				continue
			}
			extHost := normalizeHostForMatch(inb.ExternalHost)
			hostMatched := (nodeHost != "" && strings.EqualFold(ep.Address, nodeHost)) ||
				(extHost != "" && strings.EqualFold(ep.Address, extHost))
			if !hostMatched {
				continue
			}
			if ep.Port != inb.Port && !(inb.ExternalPort > 0 && ep.Port == inb.ExternalPort) {
				continue
			}
			result = append(result, domain.StaticInboundClient{
				InboundTag: inb.Tag,
				Protocol:   proto,
				ID:         ep.CredID,
				Flow:       ep.Flow,
				Email:      email,
			})
		}
	}

	if len(result) > 1 {
		sort.Slice(result, func(i, j int) bool {
			if result[i].InboundTag != result[j].InboundTag {
				return result[i].InboundTag < result[j].InboundTag
			}
			if result[i].Email != result[j].Email {
				return result[i].Email < result[j].Email
			}
			return result[i].ID < result[j].ID
		})
	}
	return result
}

func extractOutboundStreamSecurity(streamSettingsJSON string) (security string, serverName string) {
	trimmed := strings.TrimSpace(streamSettingsJSON)
	if trimmed == "" || trimmed == "{}" || trimmed == "null" {
		return "none", ""
	}
	var stream struct {
		Security    string `json:"security"`
		TLSSettings *struct {
			ServerName string `json:"serverName"`
		} `json:"tlsSettings"`
		RealitySettings *struct {
			ServerName  string   `json:"serverName"`
			ServerNames []string `json:"serverNames"`
		} `json:"realitySettings"`
	}
	if err := json.Unmarshal([]byte(trimmed), &stream); err != nil {
		return "none", ""
	}
	sec := strings.ToLower(strings.TrimSpace(stream.Security))
	if sec == "" {
		sec = "none"
	}
	switch sec {
	case "tls":
		if stream.TLSSettings != nil {
			serverName = strings.TrimSpace(stream.TLSSettings.ServerName)
		}
	case "reality":
		if stream.RealitySettings != nil {
			if sn := strings.TrimSpace(stream.RealitySettings.ServerName); sn != "" {
				serverName = sn
			} else if len(stream.RealitySettings.ServerNames) > 0 {
				serverName = strings.TrimSpace(stream.RealitySettings.ServerNames[0])
			}
		}
	}
	return sec, serverName
}

// ExtractOutboundProbeTargets derives bounded (<=32) proxy/relay probe targets from an outbound list.
func ExtractOutboundProbeTargets(outbounds []domain.Outbound) []domain.OutboundProbeTarget {
	targets := make([]domain.OutboundProbeTarget, 0)
	seen := make(map[string]struct{})
	for _, ob := range outbounds {
		tag := strings.TrimSpace(ob.Tag)
		proto := strings.ToLower(strings.TrimSpace(ob.Protocol))
		if tag == "" || proto == "" || proto == "freedom" || proto == "blackhole" || proto == "dns" {
			continue
		}
		if _, dup := seen[tag]; dup {
			continue
		}
		eps := extractOutboundTargetEndpoints(ob)
		if len(eps) == 0 {
			continue
		}
		ep := eps[0]
		if ep.Address == "" || ep.Port <= 0 || ep.Port > 65535 {
			continue
		}
		sec, serverName := extractOutboundStreamSecurity(ob.StreamSettings)
		seen[tag] = struct{}{}
		targets = append(targets, domain.OutboundProbeTarget{
			Tag:        tag,
			Protocol:   ep.Protocol,
			Address:    ep.Address,
			Port:       ep.Port,
			Security:   sec,
			ServerName: serverName,
		})
	}
	sort.Slice(targets, func(i, j int) bool {
		return targets[i].Tag < targets[j].Tag
	})
	if len(targets) > agent.MaxOutboundProbeTargets {
		targets = targets[:agent.MaxOutboundProbeTargets]
	}
	return targets
}

// ExtractNodeOutboundProbeTargets loads outbounds for Master (nodeID==0) or a managed remote node (nodeID>0)
// and extracts bounded proxy/relay targets suitable for RTT probing.
func (s *NodeService) ExtractNodeOutboundProbeTargets(ctx context.Context, nodeID uint) ([]domain.OutboundProbeTarget, error) {
	if nodeID == 0 {
		if s.localOutboundsProvider == nil {
			return make([]domain.OutboundProbeTarget, 0), nil
		}
		outbounds, err := s.localOutboundsProvider(ctx)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return make([]domain.OutboundProbeTarget, 0), nil
			}
			return nil, fmt.Errorf("load master outbounds for rtt probe failed: %w", err)
		}
		return ExtractOutboundProbeTargets(outbounds), nil
	}

	node, err := s.nodeRepo.GetByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	outbounds, err := parseNodeOutbounds(node.OutboundsJSON, false)
	if err != nil {
		return nil, fmt.Errorf("parse node %d outbounds for rtt probe failed: %w", nodeID, err)
	}
	return ExtractOutboundProbeTargets(outbounds), nil
}
