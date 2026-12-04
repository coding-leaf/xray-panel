package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"panel/internal/agent"
	"panel/internal/domain"
)

func isValidRemoteLogService(service string) bool {
	return service == "xray" || service == "xray-agent"
}

func remoteLogCacheKey(nodeID uint, service string) string {
	return fmt.Sprintf("%d:%s", nodeID, service)
}

func commandDedupKey(cmdType string, nodeID uint, service string) string {
	if cmdType == domain.NodeCommandTypeLogTail {
		return fmt.Sprintf("%s:%d:%s", cmdType, nodeID, service)
	}
	return fmt.Sprintf("%s:%d", cmdType, nodeID)
}

func isActiveCommandStatus(status string) bool {
	return status == domain.NodeCommandStatusQueued || status == domain.NodeCommandStatusDispatched
}

func isTerminalCommandStatus(status string) bool {
	return status == domain.NodeCommandStatusSucceeded ||
		status == domain.NodeCommandStatusFailed ||
		status == domain.NodeCommandStatusExpired
}

func nonNilLines(lines []string) []string {
	if lines == nil {
		return []string{}
	}
	out := make([]string, len(lines))
	copy(out, lines)
	return out
}

func tailLines(lines []string, maxLines int) []string {
	if len(lines) == 0 {
		return []string{}
	}
	if maxLines <= 0 || len(lines) <= maxLines {
		out := make([]string, len(lines))
		copy(out, lines)
		return out
	}
	out := make([]string, maxLines)
	copy(out, lines[len(lines)-maxLines:])
	return out
}

func formatUnixRFC3339(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}

func generateCommandID(now time.Time) string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("cmd-%d", now.UnixNano())
	}
	return fmt.Sprintf("cmd-%d-%s", now.UnixNano(), hex.EncodeToString(buf))
}

func (s *NodeService) effectiveCommandTTLsLocked() (time.Duration, time.Duration) {
	cmdTTL := s.commandTTL
	if cmdTTL <= 0 {
		cmdTTL = defaultNodeCommandTTL
	}
	resTTL := s.commandResultTTL
	if resTTL <= 0 {
		resTTL = defaultNodeCommandResultTTL
	}
	return cmdTTL, resTTL
}

func (s *NodeService) pruneExpiredCommandsLocked(now time.Time) {
	cmdTTL, resTTL := s.effectiveCommandTTLsLocked()
	for id, rec := range s.commands {
		if rec == nil {
			delete(s.commands, id)
			continue
		}
		if isActiveCommandStatus(rec.Status) && now.Sub(rec.CreatedAt) > cmdTTL {
			rec.Status = domain.NodeCommandStatusExpired
			rec.UpdatedAt = now
			rec.Error = "command timed out waiting for agent"
			key := commandDedupKey(rec.Command.Type, rec.NodeID, rec.Command.Service)
			if s.activeCmdByKey[key] == id {
				delete(s.activeCmdByKey, key)
			}
		}
		if isTerminalCommandStatus(rec.Status) && now.Sub(rec.UpdatedAt) > resTTL {
			delete(s.commands, id)
		}
	}
	for key, id := range s.activeCmdByKey {
		rec, ok := s.commands[id]
		if !ok || rec == nil || !isActiveCommandStatus(rec.Status) {
			delete(s.activeCmdByKey, key)
		}
	}
}

func (s *NodeService) purgeNodeMemoryState(nodeID uint) {
	if s == nil || nodeID == 0 {
		return
	}
	logPrefix := fmt.Sprintf("%d:", nodeID)
	s.mu.Lock()
	s.nodeEpochs[nodeID]++
	delete(s.snapshots, nodeID)
	delete(s.structuralHashes, nodeID)
	for id, rec := range s.commands {
		if rec == nil || rec.NodeID == nodeID {
			delete(s.commands, id)
		}
	}
	for key, id := range s.activeCmdByKey {
		if _, exists := s.commands[id]; !exists {
			delete(s.activeCmdByKey, key)
		}
	}
	for cacheKey := range s.logCache {
		if strings.HasPrefix(cacheKey, logPrefix) {
			delete(s.logCache, cacheKey)
		}
	}
	delete(s.rttCache, nodeID)
	s.mu.Unlock()
}

// RequestNodeLogs returns cached remote logs when valid, or enqueues/reuses an async log_tail command immediately.
func (s *NodeService) RequestNodeLogs(
	ctx context.Context,
	nodeID uint,
	svcName string,
	lines int,
	forceRefresh bool,
) (*RemoteNodeLogsResponse, error) {
	if nodeID == 0 {
		return nil, fmt.Errorf("%w: nodeId must be > 0", domain.ErrInvalidInput)
	}
	svc := strings.TrimSpace(svcName)
	if svc == "" {
		svc = "xray"
	}
	if !isValidRemoteLogService(svc) {
		return nil, fmt.Errorf("%w: unsupported log service %q (allowed: xray, xray-agent)", domain.ErrInvalidInput, svc)
	}
	if lines <= 0 {
		lines = 100
	}
	if lines > 1000 {
		lines = 1000
	}

	if _, err := s.nodeRepo.GetByID(ctx, nodeID); err != nil {
		return nil, err
	}

	cacheKey := remoteLogCacheKey(nodeID, svc)
	dedupKey := commandDedupKey(domain.NodeCommandTypeLogTail, nodeID, svc)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	if !forceRefresh {
		if cached, ok := s.logCache[cacheKey]; ok && now.Sub(cached.CachedAt) <= defaultRemoteLogCacheTTL && cached.RequestedLines >= lines {
			return &RemoteNodeLogsResponse{
				NodeID:      nodeID,
				Service:     svc,
				Lines:       tailLines(cached.Lines, lines),
				Cached:      true,
				Pending:     false,
				CollectedAt: formatUnixRFC3339(cached.CollectedAtUnix),
				Error:       cached.Error,
			}, nil
		}
	}

	if activeID, ok := s.activeCmdByKey[dedupKey]; ok {
		if rec, exists := s.commands[activeID]; exists && isActiveCommandStatus(rec.Status) {
			if rec.Status == domain.NodeCommandStatusQueued && rec.Command.Lines < lines {
				rec.Command.Lines = lines
				rec.UpdatedAt = now
			}
			return &RemoteNodeLogsResponse{
				NodeID:    nodeID,
				Service:   svc,
				Lines:     []string{},
				Cached:    false,
				Pending:   true,
				CommandID: rec.ID,
				Status:    rec.Status,
			}, nil
		}
	}

	s.cmdSeq++
	cmdID := generateCommandID(now)
	rec := &nodeCommandRecord{
		Seq:    s.cmdSeq,
		ID:     cmdID,
		NodeID: nodeID,
		Command: domain.AgentCommand{
			ID:      cmdID,
			Type:    domain.NodeCommandTypeLogTail,
			Service: svc,
			Lines:   lines,
		},
		Status:    domain.NodeCommandStatusQueued,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.commands[cmdID] = rec
	s.activeCmdByKey[dedupKey] = cmdID

	return &RemoteNodeLogsResponse{
		NodeID:    nodeID,
		Service:   svc,
		Lines:     []string{},
		Cached:    false,
		Pending:   true,
		CommandID: rec.ID,
		Status:    rec.Status,
	}, nil
}

// RequestNodeGeoUpdate enqueues or reuses an async geodata_update command for a remote node and returns immediately.
func (s *NodeService) RequestNodeGeoUpdate(ctx context.Context, nodeID uint) (*RemoteGeoUpdateResponse, error) {
	if nodeID == 0 {
		return nil, fmt.Errorf("%w: nodeId must be > 0", domain.ErrInvalidInput)
	}
	if _, err := s.nodeRepo.GetByID(ctx, nodeID); err != nil {
		return nil, err
	}

	dedupKey := commandDedupKey(domain.NodeCommandTypeGeoDataUpdate, nodeID, "")

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	if activeID, ok := s.activeCmdByKey[dedupKey]; ok {
		if rec, exists := s.commands[activeID]; exists && isActiveCommandStatus(rec.Status) {
			return &RemoteGeoUpdateResponse{
				NodeID:    nodeID,
				Pending:   true,
				CommandID: rec.ID,
				Status:    rec.Status,
			}, nil
		}
	}

	s.cmdSeq++
	cmdID := generateCommandID(now)
	rec := &nodeCommandRecord{
		Seq:    s.cmdSeq,
		ID:     cmdID,
		NodeID: nodeID,
		Command: domain.AgentCommand{
			ID:   cmdID,
			Type: domain.NodeCommandTypeGeoDataUpdate,
		},
		Status:    domain.NodeCommandStatusQueued,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.commands[cmdID] = rec
	s.activeCmdByKey[dedupKey] = cmdID

	return &RemoteGeoUpdateResponse{
		NodeID:    nodeID,
		Pending:   true,
		CommandID: rec.ID,
		Status:    rec.Status,
	}, nil
}

func cloneProbeResults(src []domain.OutboundProbeResult) []domain.OutboundProbeResult {
	if len(src) == 0 {
		return make([]domain.OutboundProbeResult, 0)
	}
	out := make([]domain.OutboundProbeResult, len(src))
	copy(out, src)
	return out
}

// TriggerAgentUpgrade validates optional OTA overrides and enqueues/reuses a deduped agent_upgrade command.
func (s *NodeService) TriggerAgentUpgrade(ctx context.Context, nodeID uint, req domain.AgentUpgradeRequest) (*domain.AgentUpgradeResponse, error) {
	if nodeID == 0 {
		return nil, fmt.Errorf("%w: nodeId must be > 0 for remote agent upgrade", domain.ErrInvalidInput)
	}
	downloadURL := strings.TrimSpace(req.DownloadURL)
	if downloadURL != "" {
		if err := agent.ValidateUpgradeHTTPSURL(downloadURL); err != nil {
			return nil, fmt.Errorf("%w: downloadUrl %v", domain.ErrInvalidInput, err)
		}
	}
	checksumsURL := strings.TrimSpace(req.ChecksumsURL)
	if checksumsURL != "" {
		if err := agent.ValidateUpgradeHTTPSURL(checksumsURL); err != nil {
			return nil, fmt.Errorf("%w: checksumsUrl %v", domain.ErrInvalidInput, err)
		}
	}
	expectedSHA := strings.ToLower(strings.TrimSpace(req.ExpectedSHA256))
	if expectedSHA != "" && !agent.IsValidSHA256Hex(expectedSHA) {
		return nil, fmt.Errorf("%w: expectedSha256 must be a 64-character hex string", domain.ErrInvalidInput)
	}
	targetVersion := strings.TrimSpace(req.TargetVersion)

	if _, err := s.nodeRepo.GetByID(ctx, nodeID); err != nil {
		return nil, err
	}

	dedupKey := commandDedupKey(domain.NodeCommandTypeAgentUpgrade, nodeID, "")

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	if activeID, ok := s.activeCmdByKey[dedupKey]; ok {
		if rec, exists := s.commands[activeID]; exists && isActiveCommandStatus(rec.Status) {
			return &domain.AgentUpgradeResponse{
				NodeID:    nodeID,
				CommandID: rec.ID,
				Status:    rec.Status,
				Message:   "已有 Agent 升级任务正在执行，已复用当前任务",
			}, nil
		}
	}

	s.cmdSeq++
	cmdID := generateCommandID(now)
	rec := &nodeCommandRecord{
		Seq:    s.cmdSeq,
		ID:     cmdID,
		NodeID: nodeID,
		Command: domain.AgentCommand{
			ID:             cmdID,
			Type:           domain.NodeCommandTypeAgentUpgrade,
			DownloadURL:    downloadURL,
			ChecksumsURL:   checksumsURL,
			ExpectedSHA256: expectedSHA,
			TargetVersion:  targetVersion,
		},
		Status:    domain.NodeCommandStatusQueued,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.commands[cmdID] = rec
	s.activeCmdByKey[dedupKey] = cmdID

	return &domain.AgentUpgradeResponse{
		NodeID:    nodeID,
		CommandID: rec.ID,
		Status:    rec.Status,
		Message:   "Agent OTA 升级指令已入队，等待节点心跳拉取",
	}, nil
}

// GetNodeOutboundRTT returns cached outbound RTT results and any active probe_rtt command status for nodeID (0=Master).
func (s *NodeService) GetNodeOutboundRTT(ctx context.Context, nodeID uint) (*domain.NodeOutboundRTTResponse, error) {
	if nodeID > 0 {
		if _, err := s.nodeRepo.GetByID(ctx, nodeID); err != nil {
			return nil, err
		}
	}

	dedupKey := commandDedupKey(domain.NodeCommandTypeProbeRTT, nodeID, "")

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	results := make([]domain.OutboundProbeResult, 0)
	probedAt := ""
	hasCached := false
	if cached, ok := s.rttCache[nodeID]; ok && cached != nil {
		results = cloneProbeResults(cached.Results)
		probedAt = cached.ProbedAt.UTC().Format(time.RFC3339)
		hasCached = true
	}

	if activeID, ok := s.activeCmdByKey[dedupKey]; ok {
		if rec, exists := s.commands[activeID]; exists && isActiveCommandStatus(rec.Status) {
			return &domain.NodeOutboundRTTResponse{
				NodeID:    nodeID,
				Cached:    hasCached,
				Pending:   true,
				CommandID: rec.ID,
				Status:    rec.Status,
				ProbedAt:  probedAt,
				Results:   results,
			}, nil
		}
	}

	status := ""
	if hasCached {
		status = domain.NodeCommandStatusSucceeded
	}
	return &domain.NodeOutboundRTTResponse{
		NodeID:    nodeID,
		Cached:    hasCached,
		Pending:   false,
		CommandID: "",
		Status:    status,
		ProbedAt:  probedAt,
		Results:   results,
	}, nil
}

// TriggerNodeOutboundProbe synchronously probes Master (nodeID==0) outbounds,
// or enqueues/reuses an async probe_rtt command for a remote managed node (nodeID>0).
func (s *NodeService) TriggerNodeOutboundProbe(ctx context.Context, nodeID uint) (*domain.NodeOutboundRTTResponse, error) {
	targets, err := s.ExtractNodeOutboundProbeTargets(ctx, nodeID)
	if err != nil {
		return nil, err
	}

	// Master (nodeID == 0): probe synchronously outside s.mu with 10s total budget.
	if nodeID == 0 {
		agentTargets := make([]agent.OutboundProbeTarget, 0, len(targets))
		for _, t := range targets {
			agentTargets = append(agentTargets, agent.OutboundProbeTarget{
				Tag:        t.Tag,
				Protocol:   t.Protocol,
				Address:    t.Address,
				Port:       t.Port,
				Security:   t.Security,
				ServerName: t.ServerName,
			})
		}

		prober := s.rttProber
		if prober == nil {
			prober = agent.NewRTTProber()
		}
		probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		rawResults := prober.ProbeTargets(probeCtx, agentTargets)
		cancel()

		results := make([]domain.OutboundProbeResult, 0, len(rawResults))
		for _, r := range rawResults {
			results = append(results, domain.OutboundProbeResult{
				Tag:      r.Tag,
				Protocol: r.Protocol,
				Address:  r.Address,
				Port:     r.Port,
				Security: r.Security,
				OK:       r.OK,
				TCPRttMs: r.TCPRttMs,
				TLSRttMs: r.TLSRttMs,
				Error:    r.Error,
				ProbedAt: r.ProbedAt,
			})
		}

		s.mu.Lock()
		now := s.nowLocked()
		s.rttCache[0] = &cachedOutboundRTT{
			Results:  cloneProbeResults(results),
			ProbedAt: now,
		}
		s.mu.Unlock()

		return &domain.NodeOutboundRTTResponse{
			NodeID:    0,
			Cached:    false,
			Pending:   false,
			CommandID: "",
			Status:    domain.NodeCommandStatusSucceeded,
			ProbedAt:  now.UTC().Format(time.RFC3339),
			Results:   results,
		}, nil
	}

	// Remote node (nodeID > 0) with zero proxy/relay outbound targets: cache empty immediately.
	if len(targets) == 0 {
		s.mu.Lock()
		now := s.nowLocked()
		s.rttCache[nodeID] = &cachedOutboundRTT{
			Results:  make([]domain.OutboundProbeResult, 0),
			ProbedAt: now,
		}
		s.mu.Unlock()

		return &domain.NodeOutboundRTTResponse{
			NodeID:    nodeID,
			Cached:    false,
			Pending:   false,
			CommandID: "",
			Status:    domain.NodeCommandStatusSucceeded,
			ProbedAt:  now.UTC().Format(time.RFC3339),
			Results:   make([]domain.OutboundProbeResult, 0),
		}, nil
	}

	dedupKey := commandDedupKey(domain.NodeCommandTypeProbeRTT, nodeID, "")

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	cachedResults := make([]domain.OutboundProbeResult, 0)
	cachedProbedAt := ""
	if cached, ok := s.rttCache[nodeID]; ok && cached != nil {
		cachedResults = cloneProbeResults(cached.Results)
		cachedProbedAt = cached.ProbedAt.UTC().Format(time.RFC3339)
	}

	if activeID, ok := s.activeCmdByKey[dedupKey]; ok {
		if rec, exists := s.commands[activeID]; exists && isActiveCommandStatus(rec.Status) {
			return &domain.NodeOutboundRTTResponse{
				NodeID:    nodeID,
				Cached:    false,
				Pending:   true,
				CommandID: rec.ID,
				Status:    rec.Status,
				ProbedAt:  cachedProbedAt,
				Results:   cachedResults,
			}, nil
		}
	}

	s.cmdSeq++
	cmdID := generateCommandID(now)
	rec := &nodeCommandRecord{
		Seq:    s.cmdSeq,
		ID:     cmdID,
		NodeID: nodeID,
		Command: domain.AgentCommand{
			ID:           cmdID,
			Type:         domain.NodeCommandTypeProbeRTT,
			ProbeTargets: targets,
		},
		Status:    domain.NodeCommandStatusQueued,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.commands[cmdID] = rec
	s.activeCmdByKey[dedupKey] = cmdID

	return &domain.NodeOutboundRTTResponse{
		NodeID:    nodeID,
		Cached:    false,
		Pending:   true,
		CommandID: rec.ID,
		Status:    rec.Status,
		ProbedAt:  cachedProbedAt,
		Results:   cachedResults,
	}, nil
}

func (s *NodeService) popPendingCommandsLocked(nodeID uint, now time.Time) []domain.AgentCommand {
	s.pruneExpiredCommandsLocked(now)

	var pending []*nodeCommandRecord
	for _, rec := range s.commands {
		if rec != nil && rec.NodeID == nodeID && rec.Status == domain.NodeCommandStatusQueued {
			pending = append(pending, rec)
		}
	}
	if len(pending) == 0 {
		return nil
	}

	sort.Slice(pending, func(i, j int) bool {
		if pending[i].CreatedAt.Equal(pending[j].CreatedAt) {
			return pending[i].Seq < pending[j].Seq
		}
		return pending[i].CreatedAt.Before(pending[j].CreatedAt)
	})

	cmds := make([]domain.AgentCommand, 0, len(pending))
	for _, rec := range pending {
		rec.Status = domain.NodeCommandStatusDispatched
		rec.UpdatedAt = now
		cmds = append(cmds, rec.Command)
	}
	return cmds
}

// ReportAgentCommandResult records the terminal execution result reported by an authenticated node agent.
func (s *NodeService) ReportAgentCommandResult(_ context.Context, nodeID uint, res *domain.AgentCommandResult) error {
	if nodeID == 0 || res == nil || strings.TrimSpace(res.ID) == "" {
		return fmt.Errorf("%w: valid nodeId and command id are required", domain.ErrInvalidInput)
	}
	cmdID := strings.TrimSpace(res.ID)

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.nowLocked()
	s.pruneExpiredCommandsLocked(now)

	rec, ok := s.commands[cmdID]
	if !ok || rec == nil || rec.NodeID != nodeID {
		return domain.ErrNotFound
	}
	if isTerminalCommandStatus(rec.Status) {
		return nil
	}

	status := strings.TrimSpace(res.Status)
	if status != domain.NodeCommandStatusSucceeded && status != domain.NodeCommandStatusFailed {
		status = domain.NodeCommandStatusFailed
	}

	rec.Status = status
	rec.Error = res.Error
	rec.UpdatedAt = now

	dedupKey := commandDedupKey(rec.Command.Type, rec.NodeID, rec.Command.Service)
	if s.activeCmdByKey[dedupKey] == rec.ID {
		delete(s.activeCmdByKey, dedupKey)
	}

	if status == domain.NodeCommandStatusSucceeded {
		switch rec.Command.Type {
		case domain.NodeCommandTypeLogTail:
			svc := strings.TrimSpace(res.Service)
			if svc == "" {
				svc = rec.Command.Service
			}
			collectedAt := res.CollectedAtUnix
			if collectedAt <= 0 {
				collectedAt = now.Unix()
			}
			linesCopy := nonNilLines(res.Lines)
			rec.LogResult = &NodeLogCommandResult{
				Service:     svc,
				Lines:       linesCopy,
				CollectedAt: formatUnixRFC3339(collectedAt),
			}
			if isValidRemoteLogService(svc) {
				reqLines := rec.Command.Lines
				if reqLines <= 0 {
					reqLines = len(linesCopy)
				}
				s.logCache[remoteLogCacheKey(nodeID, svc)] = &cachedRemoteLog{
					Service:         svc,
					Lines:           nonNilLines(linesCopy),
					RequestedLines:  reqLines,
					Error:           "",
					CollectedAtUnix: collectedAt,
					CachedAt:        now,
				}
			}
		case domain.NodeCommandTypeGeoDataUpdate:
			updatedAt := res.UpdatedAtUnix
			if updatedAt <= 0 {
				updatedAt = now.Unix()
			}
			rec.GeoResult = &NodeGeoCommandResult{
				GeoIPSize:   res.GeoIPSize,
				GeoSiteSize: res.GeoSiteSize,
				DurationMs:  res.DurationMs,
				UpdatedAt:   formatUnixRFC3339(updatedAt),
			}
		case domain.NodeCommandTypeAgentUpgrade:
			rec.PreviousVersion = res.PreviousVersion
			rec.NewVersion = res.NewVersion
			rec.AppliedSHA256 = res.AppliedSHA256
			rec.RestartScheduled = res.RestartScheduled
		case domain.NodeCommandTypeProbeRTT:
			copied := cloneProbeResults(res.ProbeResults)
			rec.ProbeResults = copied
			s.rttCache[nodeID] = &cachedOutboundRTT{
				Results:  cloneProbeResults(copied),
				ProbedAt: now,
			}
		}
	} else if rec.Command.Type == domain.NodeCommandTypeAgentUpgrade && res.PreviousVersion != "" {
		rec.PreviousVersion = res.PreviousVersion
	}

	return nil
}

// GetNodeCommandStatus returns a read-only snapshot of an async node command scoped strictly to nodeID.
func (s *NodeService) GetNodeCommandStatus(_ context.Context, nodeID uint, commandID string) (*NodeCommandSnapshot, error) {
	if nodeID == 0 || strings.TrimSpace(commandID) == "" {
		return nil, fmt.Errorf("%w: valid nodeId and commandId are required", domain.ErrInvalidInput)
	}
	cmdID := strings.TrimSpace(commandID)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.pruneExpiredCommandsLocked(s.nowLocked())

	rec, ok := s.commands[cmdID]
	if !ok || rec == nil || rec.NodeID != nodeID {
		return nil, domain.ErrNotFound
	}

	snap := &NodeCommandSnapshot{
		ID:        rec.ID,
		NodeID:    rec.NodeID,
		Type:      rec.Command.Type,
		Status:    rec.Status,
		CreatedAt: rec.CreatedAt,
		UpdatedAt: rec.UpdatedAt,
		Error:     rec.Error,
	}
	if rec.LogResult != nil {
		snap.LogResult = &NodeLogCommandResult{
			Service:     rec.LogResult.Service,
			Lines:       nonNilLines(rec.LogResult.Lines),
			CollectedAt: rec.LogResult.CollectedAt,
		}
	}
	if rec.GeoResult != nil {
		geoCopy := *rec.GeoResult
		snap.GeoResult = &geoCopy
	}
	snap.PreviousVersion = rec.PreviousVersion
	snap.NewVersion = rec.NewVersion
	snap.AppliedSHA256 = rec.AppliedSHA256
	snap.RestartScheduled = rec.RestartScheduled
	if rec.Command.Type == domain.NodeCommandTypeProbeRTT && rec.Status == domain.NodeCommandStatusSucceeded {
		snap.ProbeResults = cloneProbeResults(rec.ProbeResults)
	}
	return snap, nil
}
