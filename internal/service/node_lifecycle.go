package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"runtime"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"panel/internal/domain"
	"panel/internal/pkg/safego"
)

func (s *NodeService) ListNodes(ctx context.Context) ([]domain.Node, error) {
	s.mu.RLock()
	preloadStructEpoch := s.structuralEpoch
	var preloadNodeEpochs map[uint]uint64
	if len(s.nodeEpochs) > 0 {
		preloadNodeEpochs = make(map[uint]uint64, len(s.nodeEpochs))
		for k, v := range s.nodeEpochs {
			preloadNodeEpochs[k] = v
		}
	}
	s.mu.RUnlock()

	nodes, err := s.nodeRepo.ListAll(ctx)
	if err != nil {
		return nil, err
	}

	hashes := make([]string, len(nodes))
	var missed []int
	if s.compiler != nil && len(nodes) > 0 {
		s.mu.RLock()
		for i := range nodes {
			nodeID := nodes[i].ID
			if h, ok := s.structuralHashes[nodeID]; ok {
				hashes[i] = h
				continue
			}
			if snap, ok := s.snapshots[nodeID]; ok && snap != nil && snap.ConfigHash != "" {
				hashes[i] = snap.ConfigHash
				continue
			}
			missed = append(missed, i)
		}
		s.mu.RUnlock()
	}

	var inboundsByNode map[uint][]domain.Inbound
	var inboundsErr error
	if len(nodes) > 0 && s.inboundRepo != nil {
		allInbounds, err := s.inboundRepo.ListAll(ctx)
		if err != nil {
			inboundsErr = err
			slog.Warn("Failed to preload inbounds for node list",
				slog.String("error", err.Error()),
			)
		} else {
			inboundsByNode = make(map[uint][]domain.Inbound, len(nodes))
			for _, inb := range allInbounds {
				if inb.NodeID != 0 {
					inboundsByNode[inb.NodeID] = append(inboundsByNode[inb.NodeID], inb)
				}
			}
		}
	}

	if len(missed) > 0 {
		var localOutbounds []domain.Outbound
		var localOutboundsErr error
		if s.localOutboundsProvider != nil {
			localOutbounds, localOutboundsErr = s.localOutboundsProvider(ctx)
			if errors.Is(localOutboundsErr, domain.ErrNotFound) {
				localOutboundsErr = nil
				localOutbounds = nil
			}
		}
		if localOutboundsErr != nil {
			slog.Warn("Failed to preload local outbounds for node list",
				slog.String("error", localOutboundsErr.Error()),
			)
		} else if inboundsErr == nil {
			relaySources := collectAllRelayOutboundSources(localOutbounds, nodes)
			var g errgroup.Group
			g.SetLimit(max(1, min(runtime.GOMAXPROCS(0), 8)))
			for _, idx := range missed {
				idx := idx
				g.Go(func() error {
					return safego.RunErr("node-structural-hash", func() error {
						node := &nodes[idx]
						h, err := s.getOrBuildStructuralHashWithInputs(
							ctx,
							node,
							inboundsByNode[node.ID],
							relaySources,
							preloadStructEpoch,
							preloadNodeEpochs[node.ID],
						)
						if err != nil {
							slog.Warn("Failed to resolve expected config hash for node",
								slog.Uint64("node_id", uint64(node.ID)),
								slog.String("error", err.Error()),
							)
							return nil
						}
						hashes[idx] = h
						return nil
					})
				})
			}
			if err := g.Wait(); err != nil {
				slog.Warn("Failed to resolve expected config hashes for nodes",
					slog.String("error", err.Error()),
				)
			}
		}
	}

	now := time.Now()
	for i := range nodes {
		nodes[i].RefreshOnline(now)
		nodes[i].RefreshSyncStatus(hashes[i])
		nodes[i].PopulateConfigFlags()
		if inboundsByNode != nil {
			nodes[i].InboundCount = len(inboundsByNode[nodes[i].ID])
		}
	}
	return nodes, nil
}

func (s *NodeService) GetNode(ctx context.Context, id uint) (*domain.Node, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	node.RefreshOnline(time.Now())
	node.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, node.ID))
	node.PopulateConfigFlags()
	if s.inboundRepo != nil {
		count, err := s.nodeRepo.CountInbounds(ctx, node.ID)
		if err != nil {
			slog.Warn("Failed to count inbounds for node",
				slog.Uint64("node_id", uint64(node.ID)),
				slog.String("error", err.Error()),
			)
		} else {
			node.InboundCount = int(count)
		}
	}
	return node, nil
}

func validateNodeQuotaFields(node *domain.Node) error {
	if node.TrafficLimitBytes < 0 {
		return fmt.Errorf("%w: trafficLimitBytes must be >= 0", domain.ErrInvalidInput)
	}
	if node.BillingResetDay < 0 || node.BillingResetDay > 31 {
		return fmt.Errorf("%w: billingResetDay must be between 0 and 31", domain.ErrInvalidInput)
	}
	mode := strings.TrimSpace(node.TrafficCountMode)
	if mode == "" {
		mode = domain.TrafficCountModeBoth
	}
	if !domain.IsValidTrafficCountMode(mode) {
		return fmt.Errorf("%w: unsupported trafficCountMode %q", domain.ErrInvalidInput, node.TrafficCountMode)
	}
	node.TrafficCountMode = mode

	if math.IsNaN(node.TrafficMultiplier) || math.IsInf(node.TrafficMultiplier, 0) || node.TrafficMultiplier <= 0 {
		return fmt.Errorf("%w: trafficMultiplier must be > 0", domain.ErrInvalidInput)
	}
	if node.WarnThresholdPct <= 0 || node.DrainThresholdPct <= 0 || node.BreakThresholdPct <= 0 ||
		node.WarnThresholdPct > node.DrainThresholdPct ||
		node.DrainThresholdPct > node.BreakThresholdPct ||
		node.BreakThresholdPct > 100 {
		return fmt.Errorf("%w: thresholds must satisfy 0 < warn <= drain <= break <= 100", domain.ErrInvalidInput)
	}
	return nil
}

func (s *NodeService) CreateNode(ctx context.Context, dto domain.CreateNodeDTO) (*domain.CreateNodeResponse, error) {
	name := strings.TrimSpace(dto.Name)
	host := strings.TrimSpace(dto.Host)
	if name == "" || host == "" {
		return nil, fmt.Errorf("%w: name and host are required", domain.ErrInvalidInput)
	}

	desiredState := strings.TrimSpace(dto.DesiredState)
	if desiredState == "" {
		desiredState = domain.NodeStateActive
	}
	if !domain.IsValidNodeState(desiredState) {
		return nil, fmt.Errorf("%w: unsupported desiredState %q", domain.ErrInvalidInput, desiredState)
	}

	enabled := true
	if dto.Enabled != nil {
		enabled = *dto.Enabled
	}
	directSubEnabled := true
	if dto.DirectSubEnabled != nil {
		directSubEnabled = *dto.DirectSubEnabled
	}

	var limitBytes int64
	if dto.TrafficLimitBytes != nil {
		limitBytes = *dto.TrafficLimitBytes
	}
	var resetDay int
	if dto.BillingResetDay != nil {
		resetDay = *dto.BillingResetDay
	}
	countMode := strings.TrimSpace(dto.TrafficCountMode)
	if countMode == "" {
		countMode = domain.TrafficCountModeBoth
	}
	multiplier := 1.0
	if dto.TrafficMultiplier != nil {
		multiplier = *dto.TrafficMultiplier
	}
	warnPct := domain.DefaultWarnThresholdPct
	if dto.WarnThresholdPct != nil {
		warnPct = *dto.WarnThresholdPct
	}
	drainPct := domain.DefaultDrainThresholdPct
	if dto.DrainThresholdPct != nil {
		drainPct = *dto.DrainThresholdPct
	}
	breakPct := domain.DefaultBreakThresholdPct
	if dto.BreakThresholdPct != nil {
		breakPct = *dto.BreakThresholdPct
	}

	plain, hash, prefix, err := generateNodeToken()
	if err != nil {
		return nil, err
	}

	now := time.Now()
	node := &domain.Node{
		Name:              name,
		Host:              host,
		Region:            strings.TrimSpace(dto.Region),
		TokenHash:         hash,
		TokenPrefix:       prefix,
		Enabled:           enabled,
		DirectSubEnabled:  &directSubEnabled,
		DesiredState:      desiredState,
		Remark:            strings.TrimSpace(dto.Remark),
		TrafficLimitBytes: limitBytes,
		BillingResetDay:   resetDay,
		TrafficCountMode:  countMode,
		TrafficMultiplier: multiplier,
		WarnThresholdPct:  warnPct,
		DrainThresholdPct: drainPct,
		BreakThresholdPct: breakPct,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := validateNodeQuotaFields(node); err != nil {
		return nil, err
	}

	if err := s.nodeRepo.Create(ctx, node); err != nil {
		return nil, fmt.Errorf("create node failed: %w", err)
	}
	s.invalidateAuthCache()
	node.RefreshComputed(now)
	node.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, node.ID))

	return &domain.CreateNodeResponse{
		Node:  *node,
		Token: plain,
	}, nil
}

func (s *NodeService) UpdateNode(ctx context.Context, id uint, dto domain.UpdateNodeDTO) (*domain.Node, error) {
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}

	// Normalize legacy zero values before applying partial quota updates.
	node.TrafficCountMode = node.EffectiveTrafficCountMode()
	node.TrafficMultiplier = node.EffectiveMultiplier()
	node.WarnThresholdPct, node.DrainThresholdPct, node.BreakThresholdPct = node.EffectiveThresholds()

	if dto.Name != nil {
		name := strings.TrimSpace(*dto.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: name cannot be empty", domain.ErrInvalidInput)
		}
		node.Name = name
	}
	prevHost := node.Host
	if dto.Host != nil {
		host := strings.TrimSpace(*dto.Host)
		if host == "" {
			return nil, fmt.Errorf("%w: host cannot be empty", domain.ErrInvalidInput)
		}
		node.Host = host
	}
	if dto.Region != nil {
		node.Region = strings.TrimSpace(*dto.Region)
	}
	if dto.Enabled != nil {
		node.Enabled = *dto.Enabled
	}
	if dto.DirectSubEnabled != nil {
		v := *dto.DirectSubEnabled
		node.DirectSubEnabled = &v
	} else if node.DirectSubEnabled == nil {
		v := true
		node.DirectSubEnabled = &v
	}
	if dto.DesiredState != nil {
		state := strings.TrimSpace(*dto.DesiredState)
		if !domain.IsValidNodeState(state) {
			return nil, fmt.Errorf("%w: unsupported desiredState %q", domain.ErrInvalidInput, state)
		}
		if state != node.DesiredState {
			node.DesiredState = state
			if state == domain.NodeStateActive {
				node.AutoStateReason = ""
			} else {
				node.AutoStateReason = domain.AutoReasonManual
			}
		}
	}
	if dto.Remark != nil {
		node.Remark = strings.TrimSpace(*dto.Remark)
	}
	if dto.TrafficLimitBytes != nil {
		node.TrafficLimitBytes = *dto.TrafficLimitBytes
	}
	if dto.BillingResetDay != nil {
		node.BillingResetDay = *dto.BillingResetDay
	}
	if dto.TrafficCountMode != nil {
		mode := strings.TrimSpace(*dto.TrafficCountMode)
		if mode == "" {
			return nil, fmt.Errorf("%w: trafficCountMode cannot be empty", domain.ErrInvalidInput)
		}
		node.TrafficCountMode = mode
	}
	if dto.TrafficMultiplier != nil {
		node.TrafficMultiplier = *dto.TrafficMultiplier
	}
	if dto.WarnThresholdPct != nil {
		node.WarnThresholdPct = *dto.WarnThresholdPct
	}
	if dto.DrainThresholdPct != nil {
		node.DrainThresholdPct = *dto.DrainThresholdPct
	}
	if dto.BreakThresholdPct != nil {
		node.BreakThresholdPct = *dto.BreakThresholdPct
	}

	if err := validateNodeQuotaFields(node); err != nil {
		return nil, err
	}
	node.UpdatedAt = time.Now()

	if err := s.nodeRepo.Update(ctx, node); err != nil {
		return nil, fmt.Errorf("update node failed: %w", err)
	}
	s.invalidateAuthCache()
	if !strings.EqualFold(strings.TrimSpace(prevHost), strings.TrimSpace(node.Host)) {
		s.InvalidateNode(id)
	}

	node.RefreshComputed(time.Now())
	node.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, node.ID))
	return node, nil
}

func (s *NodeService) DeleteNode(ctx context.Context, id uint) error {
	_, err := s.DeleteNodeWithAction(ctx, id, "")
	return err
}

// DeleteNodeWithAction deletes a managed node. When action is empty it rejects deletion with ErrNodeHasInbounds (409)
// if bound inbounds exist; when action == "cascade" it atomically removes bound inbounds and user tag references.
func (s *NodeService) DeleteNodeWithAction(ctx context.Context, id uint, action string) ([]string, error) {
	act := strings.TrimSpace(action)
	switch act {
	case "":
		if _, err := s.nodeRepo.GetByID(ctx, id); err != nil {
			return nil, err
		}
		count, err := s.nodeRepo.CountInbounds(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("count bound inbounds failed: %w", err)
		}
		if count > 0 {
			if s.inboundRepo != nil {
				if inbounds, inbErr := s.inboundRepo.FindByNodeID(ctx, id); inbErr == nil && len(inbounds) > 0 {
					tags := make([]string, 0, len(inbounds))
					for _, inb := range inbounds {
						if tag := strings.TrimSpace(inb.Tag); tag != "" {
							tags = append(tags, tag)
						}
					}
					if len(tags) > 0 {
						return nil, fmt.Errorf("%w: node %d still has %d bound inbound(s): [%s]", domain.ErrNodeHasInbounds, id, count, strings.Join(tags, ", "))
					}
				}
			}
			return nil, fmt.Errorf("%w: node %d still has %d bound inbound(s)", domain.ErrNodeHasInbounds, id, count)
		}

		if err := s.nodeRepo.Delete(ctx, id); err != nil {
			return nil, err
		}
		s.invalidateAuthCache()
		s.purgeNodeMemoryState(id)
		if s.onlineIPReporter != nil {
			s.onlineIPReporter.RemoveNodeOnlineIPs(id)
		}
		s.InvalidateAll()
		return []string{}, nil

	case "cascade":
		if _, err := s.nodeRepo.GetByID(ctx, id); err != nil {
			return nil, err
		}
		deletedTags, err := s.nodeRepo.DeleteCascade(ctx, id)
		if err != nil {
			return nil, err
		}
		if deletedTags == nil {
			deletedTags = []string{}
		}
		s.invalidateAuthCache()
		s.purgeNodeMemoryState(id)
		if s.onlineIPReporter != nil {
			s.onlineIPReporter.RemoveNodeOnlineIPs(id)
		}
		s.InvalidateAll()
		if len(deletedTags) > 0 {
			s.InvalidateUsers()
		}
		return deletedTags, nil

	default:
		return nil, fmt.Errorf("%w: unsupported delete action %q", domain.ErrInvalidInput, act)
	}
}
