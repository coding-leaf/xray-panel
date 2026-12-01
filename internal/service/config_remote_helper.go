package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"panel/internal/domain"
)

// GetNodeCompiledConfigRaw returns the compiled JSON preview for nodeID (delegating to GetRawConfig when nodeID == 0).
func (s *ConfigService) GetNodeCompiledConfigRaw(ctx context.Context, nodeID uint) ([]byte, error) {
	if nodeID == 0 {
		return s.GetRawConfig(ctx)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	node, nodeInbounds, outbounds, routing, dns, users, err := s.loadRemoteNodeStateLocked(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	relaySources, err := s.collectRelayOutboundSourcesLocked(ctx, 0, nil, false)
	if err != nil {
		return nil, err
	}
	staticClients := extractStaticRelayClientsFromSources(node, nodeInbounds, relaySources)
	return s.validateRemoteNodeConfig(nodeInbounds, outbounds, routing, dns, users, staticClients)
}

func (s *ConfigService) getNodeForConfigLocked(ctx context.Context, nodeID uint) (*domain.Node, error) {
	if s.nodeRepo == nil {
		return nil, fmt.Errorf("node repository is not configured")
	}
	return s.nodeRepo.GetByID(ctx, nodeID)
}

func (s *ConfigService) readLocalOutboundsBestEffortLocked(ctx context.Context) ([]domain.Outbound, error) {
	outbounds, err := s.listOutboundsLocked(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("read local outbounds failed: %w", err)
	}
	return outbounds, nil
}

func (s *ConfigService) collectRelayOutboundSourcesLocked(
	ctx context.Context,
	overrideNodeID uint,
	overrideOutbounds []domain.Outbound,
	hasOverride bool,
) ([]RelayOutboundSource, error) {
	localOutbounds, err := s.readLocalOutboundsBestEffortLocked(ctx)
	if err != nil {
		return nil, err
	}
	var allNodes []domain.Node
	if s.nodeRepo != nil {
		allNodes, err = s.nodeRepo.ListAll(ctx)
		if err != nil {
			return nil, fmt.Errorf("read nodes for relay sources failed: %w", err)
		}
		if hasOverride && overrideNodeID > 0 {
			encoded, err := json.Marshal(overrideOutbounds)
			if err != nil {
				return nil, fmt.Errorf("marshal candidate outbounds for node %d failed: %w", overrideNodeID, err)
			}
			for i := range allNodes {
				if allNodes[i].ID == overrideNodeID {
					allNodes[i].OutboundsJSON = string(encoded)
					break
				}
			}
		}
	}
	return collectAllRelayOutboundSources(localOutbounds, allNodes), nil
}

func (s *ConfigService) loadRemoteNodeStateLocked(ctx context.Context, nodeID uint) (
	node *domain.Node,
	nodeInbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
	err error,
) {
	node, err = s.getNodeForConfigLocked(ctx, nodeID)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	if s.inboundRepo != nil {
		nodeInbounds, err = s.inboundRepo.FindByNodeID(ctx, nodeID)
		if err != nil {
			return nil, nil, nil, nil, nil, nil, fmt.Errorf("read node %d inbounds failed: %w", nodeID, err)
		}
	}
	if s.userRepo != nil {
		users, err = s.userRepo.ListAll(ctx)
		if err != nil {
			return nil, nil, nil, nil, nil, nil, fmt.Errorf("read users failed: %w", err)
		}
	}
	outbounds, err = parseNodeOutbounds(node.OutboundsJSON, false)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, fmt.Errorf("parse node %d outbounds failed: %w", nodeID, err)
	}
	rawRouting, err := parseNodeRouting(node.RoutingJSON)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, fmt.Errorf("parse node %d routing failed: %w", nodeID, err)
	}
	routing, err = normalizeNodeRouting(rawRouting, nodeInbounds)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, fmt.Errorf("normalize node %d routing failed: %w", nodeID, err)
	}
	dns, err = parseNodeDNS(node.DNSJSON)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, fmt.Errorf("parse node %d dns failed: %w", nodeID, err)
	}
	return node, nodeInbounds, outbounds, routing, dns, users, nil
}

func (s *ConfigService) validateRemoteNodeConfig(
	nodeInbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	users []domain.User,
	staticClients []domain.StaticInboundClient,
) ([]byte, error) {
	if s.compiler == nil {
		return nil, fmt.Errorf("compiler not configured")
	}
	return s.compiler.CompileRemoteNodeFullToJSON(nodeInbounds, outbounds, routing, dns, users, staticClients)
}

func (s *ConfigService) persistRemoteNodeConfig(ctx context.Context, nodeID uint, outboundsJSON, routingJSON, dnsJSON string) error {
	if s.nodeRepo == nil {
		return fmt.Errorf("node repository is not configured")
	}
	return s.nodeRepo.UpdateNodeConfig(ctx, nodeID, outboundsJSON, routingJSON, dnsJSON)
}
