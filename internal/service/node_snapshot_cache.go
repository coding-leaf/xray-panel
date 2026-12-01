package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"golang.org/x/sync/singleflight"

	"panel/internal/domain"
)

func sha256HexBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (s *NodeService) resolveExpectedConfigHash(ctx context.Context, nodeID uint) string {
	if s.compiler == nil {
		return ""
	}
	hash, err := s.getOrBuildStructuralHash(ctx, nodeID)
	if err != nil {
		slog.Warn("Failed to resolve expected config hash for node",
			slog.Uint64("node_id", uint64(nodeID)),
			slog.String("error", err.Error()),
		)
		return ""
	}
	return hash
}

func detachedFlightContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(context.WithoutCancel(ctx), defaultSnapshotBuildTimeout)
}

func waitSingleflight[T any](ctx context.Context, ch <-chan singleflight.Result) (T, error) {
	var zero T
	if ctx == nil {
		res := <-ch
		if res.Err != nil {
			return zero, res.Err
		}
		val, ok := res.Val.(T)
		if !ok {
			return zero, fmt.Errorf("unexpected singleflight result type %T", res.Val)
		}
		return val, nil
	}
	select {
	case <-ctx.Done():
		return zero, ctx.Err()
	case res := <-ch:
		if res.Err != nil {
			return zero, res.Err
		}
		val, ok := res.Val.(T)
		if !ok {
			return zero, fmt.Errorf("unexpected singleflight result type %T", res.Val)
		}
		return val, nil
	}
}

func prepareNodeCompileInputs(
	node *domain.Node,
	nodeInbounds []domain.Inbound,
	relaySources []RelayOutboundSource,
) ([]domain.Outbound, *domain.RoutingConfig, *domain.DNSConfig, []domain.StaticInboundClient, error) {
	outbounds, err := parseNodeOutbounds(node.OutboundsJSON, false)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("parse node %d outbounds failed: %w", node.ID, err)
	}
	rawRouting, err := parseNodeRouting(node.RoutingJSON)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("parse node %d routing failed: %w", node.ID, err)
	}
	routing, err := normalizeNodeRouting(rawRouting, nodeInbounds)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("normalize node %d routing failed: %w", node.ID, err)
	}
	dns, err := parseNodeDNS(node.DNSJSON)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("parse node %d dns failed: %w", node.ID, err)
	}
	var staticClients []domain.StaticInboundClient
	if len(relaySources) > 0 {
		staticClients = extractStaticRelayClientsFromSources(node, nodeInbounds, relaySources)
	}
	return outbounds, routing, dns, staticClients, nil
}

func (s *NodeService) loadNodeAndRelaySources(ctx context.Context, nodeID uint, needRelaySources bool) (*domain.Node, []RelayOutboundSource, error) {
	if !needRelaySources {
		node, err := s.nodeRepo.GetByID(ctx, nodeID)
		if err != nil {
			return nil, nil, fmt.Errorf("load node %d failed: %w", nodeID, err)
		}
		return node, nil, nil
	}

	allNodes, err := s.nodeRepo.ListAll(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("load nodes for node %d failed: %w", nodeID, err)
	}
	var targetNode *domain.Node
	for i := range allNodes {
		if allNodes[i].ID == nodeID {
			n := allNodes[i]
			targetNode = &n
			break
		}
	}
	if targetNode == nil {
		return nil, nil, fmt.Errorf("load node %d failed: %w", nodeID, domain.ErrNotFound)
	}

	var localOutbounds []domain.Outbound
	if s.localOutboundsProvider != nil {
		localOutbounds, err = s.localOutboundsProvider(ctx)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, nil, fmt.Errorf("load local outbounds for node %d relay injection failed: %w", nodeID, err)
		}
		if errors.Is(err, domain.ErrNotFound) {
			localOutbounds = nil
		}
	}
	return targetNode, collectAllRelayOutboundSources(localOutbounds, allNodes), nil
}

func (s *NodeService) getOrBuildStructuralHashPreparsed(
	ctx context.Context,
	nodeID uint,
	startStructEpoch uint64,
	startNodeEpoch uint64,
	nodeInbounds []domain.Inbound,
	outbounds []domain.Outbound,
	routing *domain.RoutingConfig,
	dns *domain.DNSConfig,
	staticClients []domain.StaticInboundClient,
) (string, error) {
	if s.compiler == nil {
		return "", fmt.Errorf("remote node compiler is not configured")
	}

	s.mu.RLock()
	if h, ok := s.structuralHashes[nodeID]; ok && s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
		s.mu.RUnlock()
		return h, nil
	}
	s.mu.RUnlock()

	flightKey := fmt.Sprintf("%d:%d:%d", nodeID, startStructEpoch, startNodeEpoch)
	ch := s.hashFlight.DoChan(flightKey, func() (any, error) {
		s.mu.RLock()
		if h, ok := s.structuralHashes[nodeID]; ok && s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.mu.RUnlock()
			return h, nil
		}
		s.mu.RUnlock()

		structuralBytes, err := s.compiler.CompileRemoteNodeFullToJSON(nodeInbounds, outbounds, routing, dns, nil, staticClients)
		if err != nil {
			return "", fmt.Errorf("compile structural config for node %d failed: %w", nodeID, err)
		}
		hash := sha256HexBytes(structuralBytes)

		s.mu.Lock()
		if s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.structuralHashes[nodeID] = hash
		}
		s.mu.Unlock()
		return hash, nil
	})
	return waitSingleflight[string](ctx, ch)
}

func (s *NodeService) getOrBuildStructuralHashWithInputs(
	ctx context.Context,
	node *domain.Node,
	nodeInbounds []domain.Inbound,
	relaySources []RelayOutboundSource,
	startStructEpoch uint64,
	startNodeEpoch uint64,
) (string, error) {
	if s.compiler == nil {
		return "", fmt.Errorf("remote node compiler is not configured")
	}
	if node == nil {
		return "", fmt.Errorf("node is nil")
	}

	s.mu.RLock()
	if h, ok := s.structuralHashes[node.ID]; ok && s.structuralEpoch == startStructEpoch && s.nodeEpochs[node.ID] == startNodeEpoch {
		s.mu.RUnlock()
		return h, nil
	}
	s.mu.RUnlock()

	outbounds, routing, dns, staticClients, err := prepareNodeCompileInputs(node, nodeInbounds, relaySources)
	if err != nil {
		return "", err
	}
	return s.getOrBuildStructuralHashPreparsed(
		ctx,
		node.ID,
		startStructEpoch,
		startNodeEpoch,
		nodeInbounds,
		outbounds,
		routing,
		dns,
		staticClients,
	)
}

func (s *NodeService) getOrBuildStructuralHash(ctx context.Context, nodeID uint) (string, error) {
	if s.compiler == nil {
		return "", fmt.Errorf("remote node compiler is not configured")
	}

	s.mu.RLock()
	if h, ok := s.structuralHashes[nodeID]; ok {
		s.mu.RUnlock()
		return h, nil
	}
	if snap, ok := s.snapshots[nodeID]; ok && snap != nil && snap.ConfigHash != "" {
		s.mu.RUnlock()
		return snap.ConfigHash, nil
	}
	startStructEpoch := s.structuralEpoch
	startNodeEpoch := s.nodeEpochs[nodeID]
	s.mu.RUnlock()

	flightKey := fmt.Sprintf("%d:%d:%d", nodeID, startStructEpoch, startNodeEpoch)
	ch := s.hashFlight.DoChan(flightKey, func() (any, error) {
		s.mu.RLock()
		if h, ok := s.structuralHashes[nodeID]; ok && s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.mu.RUnlock()
			return h, nil
		}
		s.mu.RUnlock()

		flightCtx, cancel := detachedFlightContext(ctx)
		defer cancel()

		var nodeInbounds []domain.Inbound
		var err error
		if s.inboundRepo != nil {
			nodeInbounds, err = s.inboundRepo.FindByNodeID(flightCtx, nodeID)
			if err != nil {
				return "", fmt.Errorf("load node %d inbounds failed: %w", nodeID, err)
			}
		}

		node, relaySources, err := s.loadNodeAndRelaySources(flightCtx, nodeID, len(nodeInbounds) > 0)
		if err != nil {
			return "", err
		}

		outbounds, routing, dns, staticClients, err := prepareNodeCompileInputs(node, nodeInbounds, relaySources)
		if err != nil {
			return "", err
		}

		structuralBytes, err := s.compiler.CompileRemoteNodeFullToJSON(nodeInbounds, outbounds, routing, dns, nil, staticClients)
		if err != nil {
			return "", fmt.Errorf("compile structural config for node %d failed: %w", nodeID, err)
		}
		hash := sha256HexBytes(structuralBytes)

		s.mu.Lock()
		if s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.structuralHashes[nodeID] = hash
		}
		s.mu.Unlock()
		return hash, nil
	})
	return waitSingleflight[string](ctx, ch)
}

func (s *NodeService) getOrBuildSnapshot(ctx context.Context, nodeID uint) (*cachedNodeSnapshot, error) {
	s.mu.RLock()
	if snap, ok := s.snapshots[nodeID]; ok {
		s.mu.RUnlock()
		return snap, nil
	}
	startGlobalEpoch := s.globalEpoch
	startStructEpoch := s.structuralEpoch
	startNodeEpoch := s.nodeEpochs[nodeID]
	s.mu.RUnlock()

	if s.compiler == nil {
		return nil, fmt.Errorf("remote node compiler is not configured")
	}

	flightKey := fmt.Sprintf("%d:%d:%d", nodeID, startGlobalEpoch, startNodeEpoch)
	ch := s.snapshotFlight.DoChan(flightKey, func() (any, error) {
		s.mu.RLock()
		if snap, ok := s.snapshots[nodeID]; ok && s.globalEpoch == startGlobalEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.mu.RUnlock()
			return snap, nil
		}
		s.mu.RUnlock()

		flightCtx, cancel := detachedFlightContext(ctx)
		defer cancel()

		var nodeInbounds []domain.Inbound
		var err error
		if s.inboundRepo != nil {
			nodeInbounds, err = s.inboundRepo.FindByNodeID(flightCtx, nodeID)
			if err != nil {
				return nil, fmt.Errorf("load node %d inbounds failed: %w", nodeID, err)
			}
		}

		var allUsers []domain.User
		if s.userRepo != nil {
			allUsers, err = s.userRepo.ListAll(flightCtx)
			if err != nil {
				return nil, fmt.Errorf("load users for node %d snapshot failed: %w", nodeID, err)
			}
		}

		node, relaySources, err := s.loadNodeAndRelaySources(flightCtx, nodeID, len(nodeInbounds) > 0)
		if err != nil {
			return nil, err
		}

		outbounds, routing, dns, staticClients, err := prepareNodeCompileInputs(node, nodeInbounds, relaySources)
		if err != nil {
			return nil, err
		}

		// ConfigHash covers structural node/inbound settings, custom node config, and static relay clients (excluding dynamic users)
		// so user mutations trigger gRPC AddUser/RemoveUser without restarting Xray.
		configHash, err := s.getOrBuildStructuralHashPreparsed(
			flightCtx,
			nodeID,
			startStructEpoch,
			startNodeEpoch,
			nodeInbounds,
			outbounds,
			routing,
			dns,
			staticClients,
		)
		if err != nil {
			return nil, err
		}

		fullConfigBytes, err := s.compiler.CompileRemoteNodeFullToJSON(nodeInbounds, outbounds, routing, dns, allUsers, staticClients)
		if err != nil {
			return nil, fmt.Errorf("compile full config for node %d failed: %w", nodeID, err)
		}
		syncUsers, err := s.compiler.BuildRemoteNodeUsers(nodeInbounds, allUsers)
		if err != nil {
			return nil, fmt.Errorf("build sync users for node %d failed: %w", nodeID, err)
		}
		usersBytes, err := json.Marshal(syncUsers)
		if err != nil {
			return nil, fmt.Errorf("marshal sync users for node %d failed: %w", nodeID, err)
		}

		snap := &cachedNodeSnapshot{
			ConfigHash:     configHash,
			FullConfigHash: sha256HexBytes(fullConfigBytes),
			UsersHash:      sha256HexBytes(usersBytes),
			ConfigJSON:     string(fullConfigBytes),
			Users:          syncUsers,
		}

		s.mu.Lock()
		if s.globalEpoch == startGlobalEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.snapshots[nodeID] = snap
		}
		if s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch {
			s.structuralHashes[nodeID] = configHash
		}
		s.mu.Unlock()

		return snap, nil
	})

	return waitSingleflight[*cachedNodeSnapshot](ctx, ch)
}
