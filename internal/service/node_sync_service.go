package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"panel/internal/domain"
)

// SetNodeDesiredState manually updates a node's desired state and records reason as "manual".
func (s *NodeService) SetNodeDesiredState(ctx context.Context, id uint, desiredState string) (*domain.Node, error) {
	state := strings.TrimSpace(desiredState)
	if !domain.IsValidNodeState(state) {
		return nil, fmt.Errorf("%w: unsupported desiredState %q", domain.ErrInvalidInput, state)
	}

	if err := s.nodeRepo.UpdateAutoState(ctx, id, state, domain.AutoReasonManual); err != nil {
		return nil, err
	}

	updated, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	updated.RefreshComputed(time.Now())
	updated.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, updated.ID))
	return updated, nil
}

// ResetNodeCycleTraffic zeros a node's cycle counters and restores active state if auto-degraded.
func (s *NodeService) ResetNodeCycleTraffic(ctx context.Context, id uint) (*domain.Node, error) {
	if s.nodeRepo == nil {
		return nil, fmt.Errorf("node repository is not configured")
	}
	if err := s.nodeRepo.ResetCycleTraffic(ctx, id, 0, true); err != nil {
		return nil, err
	}
	node, err := s.nodeRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	node.RefreshComputed(time.Now())
	node.RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, node.ID))
	return node, nil
}

// CheckAndResetMonthlyTraffic checks all nodes against their billing reset day and resets cycle counters when due.
func (s *NodeService) CheckAndResetMonthlyTraffic(ctx context.Context) error {
	return s.CheckAndResetMonthlyTrafficAt(ctx, time.Now())
}

// CheckAndResetMonthlyTrafficAt executes monthly billing cycle resets relative to the provided timestamp.
func (s *NodeService) CheckAndResetMonthlyTrafficAt(ctx context.Context, now time.Time) error {
	if s.nodeRepo == nil {
		return nil
	}

	today := now.Day()
	currentYearMonth := now.Year()*100 + int(now.Month())
	lastDayOfMonth := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()

	nodes, err := s.nodeRepo.ListAll(ctx)
	if err != nil {
		return err
	}

	var errs []error
	for _, n := range nodes {
		if n.BillingResetDay <= 0 {
			continue
		}
		effectiveResetDay := n.BillingResetDay
		if effectiveResetDay > lastDayOfMonth {
			effectiveResetDay = lastDayOfMonth
		}
		if today >= effectiveResetDay && n.LastResetMonth != currentYearMonth {
			oldState := n.DesiredState
			wasAutoDegraded := domain.IsAutoQuotaStateReason(n.AutoStateReason) && oldState != domain.NodeStateActive
			if err := s.nodeRepo.ResetCycleTraffic(ctx, n.ID, currentYearMonth, true); err != nil {
				errs = append(errs, fmt.Errorf("reset node %d cycle traffic failed: %w", n.ID, err))
				continue
			}
			if wasAutoDegraded {
				updated, getErr := s.nodeRepo.GetByID(ctx, n.ID)
				if getErr == nil && updated != nil {
					updated.RefreshComputed(now)
					s.notifyStateChange(ctx, updated, oldState, updated.DesiredState, "monthly_reset_recovered")
				}
			}
		}
	}
	return errors.Join(errs...)
}

func (s *NodeService) notifyStateChange(ctx context.Context, node *domain.Node, oldState, newState, reason string) {
	if s.stateNotifier == nil || node == nil {
		return
	}
	s.stateNotifier(ctx, node, oldState, newState, reason)
}

// HandleAgentSync processes agent heartbeat metrics, idempotent traffic batches, and hash-short-circuited sync payloads.
func (s *NodeService) HandleAgentSync(ctx context.Context, nodeID uint, req *domain.AgentSyncRequest) (*domain.AgentSyncResponse, error) {
	if req == nil {
		req = &domain.AgentSyncRequest{}
	}

	node, err := s.nodeRepo.GetByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	if !node.Enabled {
		return nil, domain.ErrForbidden
	}

	if req.TrafficBatch != nil && strings.TrimSpace(req.TrafficBatch.BatchID) != "" {
		date := time.Now().Format("2006-01-02")
		applied, affectedUsers, err := s.nodeRepo.ApplyNodeTrafficBatch(ctx, nodeID, req.TrafficBatch, date)
		if err != nil {
			return nil, fmt.Errorf("apply node traffic batch failed: %w", err)
		}
		if applied {
			for _, u := range affectedUsers {
				if !u.IsActive() {
					// A user crossed quota on this batch; invalidate user snapshots immediately so this response drops them
					// without wiping cached structural hashes.
					s.InvalidateUsers()
					break
				}
			}
		}
	}

	now := time.Now()
	if err := s.nodeRepo.UpdateHeartbeat(ctx, nodeID, req, now); err != nil {
		return nil, fmt.Errorf("update node heartbeat failed: %w", err)
	}
	if strings.TrimSpace(req.LastError) != "" {
		slog.Warn("Remote node agent reported sync error",
			slog.Uint64("node_id", uint64(nodeID)),
			slog.String("last_error", req.LastError),
		)
	}
	for i := range req.CommandResults {
		res := req.CommandResults[i]
		if reportErr := s.ReportAgentCommandResult(ctx, nodeID, &res); reportErr != nil && !errors.Is(reportErr, domain.ErrNotFound) {
			slog.Warn("Failed to record agent fallback command result",
				slog.Uint64("node_id", uint64(nodeID)),
				slog.String("command_id", res.ID),
				slog.String("error", reportErr.Error()),
			)
		}
	}

	// Re-read latest node after batch & heartbeat increments so quota evaluation sees updated cycle counters.
	latestNode, err := s.nodeRepo.GetByID(ctx, nodeID)
	if err != nil {
		return nil, err
	}
	latestNode.RefreshComputed(now)

	oldState := latestNode.DesiredState
	if oldState == "" {
		oldState = domain.NodeStateActive
	}
	desiredState := oldState
	usedBytes := latestNode.CycleUsedBytes
	_, drainPct, breakPct := latestNode.EffectiveThresholds()

	if latestNode.TrafficLimitBytes > 0 && latestNode.AutoStateReason != domain.AutoReasonManual {
		switch {
		case domain.ReachedQuotaThreshold(usedBytes, latestNode.TrafficLimitBytes, breakPct):
			if oldState != domain.NodeStateCircuitBroken {
				if err := s.nodeRepo.UpdateAutoState(ctx, nodeID, domain.NodeStateCircuitBroken, domain.AutoReasonBreakQuota); err != nil {
					return nil, fmt.Errorf("update node auto break state failed: %w", err)
				}
				desiredState = domain.NodeStateCircuitBroken
				latestNode.DesiredState = desiredState
				latestNode.AutoStateReason = domain.AutoReasonBreakQuota
				s.notifyStateChange(ctx, latestNode, oldState, desiredState, domain.AutoReasonBreakQuota)
			}
		case domain.ReachedQuotaThreshold(usedBytes, latestNode.TrafficLimitBytes, drainPct):
			if oldState == domain.NodeStateActive {
				if err := s.nodeRepo.UpdateAutoState(ctx, nodeID, domain.NodeStateDraining, domain.AutoReasonDrainQuota); err != nil {
					return nil, fmt.Errorf("update node auto drain state failed: %w", err)
				}
				desiredState = domain.NodeStateDraining
				latestNode.DesiredState = desiredState
				latestNode.AutoStateReason = domain.AutoReasonDrainQuota
				s.notifyStateChange(ctx, latestNode, oldState, desiredState, domain.AutoReasonDrainQuota)
			}
		}
	}

	snap, err := s.getOrBuildSnapshot(ctx, nodeID)
	if err != nil {
		return nil, err
	}

	if s.onlineIPReporter != nil && (req.HostMetrics != nil || len(req.OnlineUsers) > 0) {
		allowedEmails := make(map[string]struct{}, len(snap.Users))
		for _, u := range snap.Users {
			if email := strings.TrimSpace(u.Email); email != "" {
				allowedEmails[email] = struct{}{}
			}
		}
		validated := make(map[string][]string, len(req.OnlineUsers))
		for _, item := range req.OnlineUsers {
			email := strings.TrimSpace(item.Email)
			if email == "" || strings.HasPrefix(email, "relay-auto:") {
				continue
			}
			if _, ok := allowedEmails[email]; !ok {
				slog.Warn("Dropped unauthorized online IP report from remote node",
					slog.Uint64("node_id", uint64(nodeID)),
					slog.String("email", email),
				)
				continue
			}
			if len(item.IPs) > 0 {
				validated[email] = item.IPs
			}
		}
		s.onlineIPReporter.ReportRemoteNodeOnlineIPs(nodeID, validated, domain.RemoteOnlineIPTTL(s.syncIntervalSec))
	}

	configUnchanged := req.ConfigHash != "" && req.ConfigHash == snap.ConfigHash
	usersUnchanged := req.UsersHash != "" && req.UsersHash == snap.UsersHash
	diskConfigStale := req.DiskConfigHash != "" && req.DiskConfigHash != snap.FullConfigHash

	cycleMonth := latestNode.LastResetMonth
	if cycleMonth <= 0 {
		cycleMonth = now.Year()*100 + int(now.Month())
	}

	resp := &domain.AgentSyncResponse{
		OK:              true,
		DesiredState:    desiredState,
		SyncIntervalSec: s.syncIntervalSec,
		ConfigHash:      snap.ConfigHash,
		UsersHash:       snap.UsersHash,
		ConfigUnchanged: configUnchanged,
		UsersUnchanged:  usersUnchanged,
		QuotaPolicy: &domain.AgentQuotaPolicy{
			TrafficLimitBytes: latestNode.TrafficLimitBytes,
			BreakThresholdPct: breakPct,
			CountMode:         latestNode.EffectiveTrafficCountMode(),
			Multiplier:        latestNode.EffectiveMultiplier(),
			CycleUsedBytes:    usedBytes,
			CycleMonth:        cycleMonth,
		},
	}
	if !configUnchanged || diskConfigStale {
		resp.ConfigJSON = snap.ConfigJSON
	}
	if !usersUnchanged {
		resp.Users = snap.Users
	}
	s.mu.Lock()
	resp.Commands = s.popPendingCommandsLocked(nodeID, s.nowLocked())
	s.mu.Unlock()

	return resp, nil
}
