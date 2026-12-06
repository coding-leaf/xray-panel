package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"panel/internal/pkg/safego"
)

func commandGuardKey(cmd Command) string {
	switch cmd.Type {
	case CommandTypeGeoDataUpdate:
		return CommandTypeGeoDataUpdate
	case CommandTypeAgentUpgrade:
		return CommandTypeAgentUpgrade
	case CommandTypeProbeRTT:
		return CommandTypeProbeRTT
	case CommandTypeLogTail:
		return CommandTypeLogTail + ":" + strings.TrimSpace(cmd.Service)
	default:
		return ""
	}
}

func (r *Runner) spawnCommands(ctx context.Context, cmds []Command) {
	for _, cmd := range cmds {
		r.spawnCommand(ctx, cmd)
	}
}

func (r *Runner) spawnCommand(ctx context.Context, cmd Command) {
	cmdID := strings.TrimSpace(cmd.ID)
	if cmdID == "" {
		return
	}
	cmd.ID = cmdID
	guardKey := commandGuardKey(cmd)

	r.cmdMu.Lock()
	if r.inFlightByID == nil {
		r.inFlightByID = make(map[string]bool)
	}
	if r.inFlightByType == nil {
		r.inFlightByType = make(map[string]bool)
	}
	if r.inFlightByID[cmdID] {
		r.cmdMu.Unlock()
		return
	}
	if guardKey != "" && r.inFlightByType[guardKey] {
		r.inFlightByID[cmdID] = true
		r.cmdWG.Add(1)
		r.cmdMu.Unlock()
		go func() {
			defer func() {
				r.cmdMu.Lock()
				delete(r.inFlightByID, cmdID)
				r.cmdMu.Unlock()
				r.cmdWG.Done()
			}()
			defer safego.Recover("agent.command_reject", nil)
			if ctx.Err() != nil {
				return
			}
			r.deliverCommandResult(ctx, CommandResult{
				ID:     cmdID,
				Type:   cmd.Type,
				Status: CommandStatusFailed,
				Error:  "command already in progress",
			})
		}()
		return
	}

	r.inFlightByID[cmdID] = true
	if guardKey != "" {
		r.inFlightByType[guardKey] = true
	}
	r.cmdWG.Add(1)
	r.cmdMu.Unlock()

	go func() {
		defer func() {
			r.cmdMu.Lock()
			delete(r.inFlightByID, cmdID)
			if guardKey != "" {
				delete(r.inFlightByType, guardKey)
			}
			r.cmdMu.Unlock()
			r.cmdWG.Done()
		}()
		reported := false
		defer safego.Recover("agent.command_exec", func(rec any, _ []byte) {
			if reported || ctx.Err() != nil {
				return
			}
			r.deliverCommandResult(ctx, CommandResult{
				ID:      cmdID,
				Type:    cmd.Type,
				Service: cmd.Service,
				Status:  CommandStatusFailed,
				Error:   fmt.Sprintf("command panicked: %v", rec),
			})
		})

		res := r.executeCommand(ctx, cmd)
		if ctx.Err() != nil {
			return
		}
		// Report-before-restart invariant: deliver terminal result to Master before scheduling self restart.
		reported = true
		r.deliverCommandResult(ctx, res)
		if cmd.Type == CommandTypeAgentUpgrade && res.Status == CommandStatusSucceeded && res.RestartScheduled {
			r.mu.Lock()
			restartHook := r.onRestartScheduled
			r.mu.Unlock()
			if restartHook != nil {
				restartHook()
			}
		}
	}()
}

func (r *Runner) executeCommand(ctx context.Context, cmd Command) CommandResult {
	switch cmd.Type {
	case CommandTypeLogTail:
		r.mu.Lock()
		collector := r.logCollector
		r.mu.Unlock()

		res := CommandResult{
			ID:              cmd.ID,
			Type:            cmd.Type,
			Service:         cmd.Service,
			CollectedAtUnix: time.Now().Unix(),
		}
		if collector == nil {
			res.Status = CommandStatusFailed
			res.Error = "log collector not configured"
			return res
		}
		lines, err := collector.Collect(ctx, cmd.Service, cmd.Lines)
		if err != nil {
			res.Status = CommandStatusFailed
			res.Error = err.Error()
			return res
		}
		res.Status = CommandStatusSucceeded
		res.Lines = lines
		return res

	case CommandTypeGeoDataUpdate:
		r.mu.Lock()
		updater := r.geoUpdater
		r.mu.Unlock()

		start := time.Now()
		res := CommandResult{
			ID:   cmd.ID,
			Type: cmd.Type,
		}
		if updater == nil {
			res.Status = CommandStatusFailed
			res.Error = "geodata updater not configured"
		} else {
			geoipSize, geositeSize, err := updater.Update(ctx)
			res.GeoIPSize = geoipSize
			res.GeoSiteSize = geositeSize
			if err != nil {
				res.Status = CommandStatusFailed
				res.Error = err.Error()
			} else {
				res.Status = CommandStatusSucceeded
			}
		}
		res.DurationMs = time.Since(start).Milliseconds()
		res.UpdatedAtUnix = time.Now().Unix()
		return res

	case CommandTypeAgentUpgrade:
		r.mu.Lock()
		updater := r.selfUpdater
		prevVersion := r.agentVersion
		r.mu.Unlock()

		start := time.Now()
		res := CommandResult{
			ID:              cmd.ID,
			Type:            cmd.Type,
			PreviousVersion: prevVersion,
		}
		if updater == nil {
			res.Status = CommandStatusFailed
			res.Error = "self updater not configured"
		} else {
			outcome, err := updater.Upgrade(ctx, UpgradeParams{
				DownloadURL:    cmd.DownloadURL,
				ChecksumsURL:   cmd.ChecksumsURL,
				ExpectedSHA256: cmd.ExpectedSHA256,
				TargetVersion:  cmd.TargetVersion,
			})
			if err != nil {
				res.Status = CommandStatusFailed
				res.Error = err.Error()
			} else if outcome != nil {
				res.Status = CommandStatusSucceeded
				if outcome.PreviousVersion != "" {
					res.PreviousVersion = outcome.PreviousVersion
				}
				res.NewVersion = outcome.NewVersion
				res.AppliedSHA256 = outcome.AppliedSHA256
				res.RestartScheduled = outcome.RestartScheduled
			} else {
				res.Status = CommandStatusSucceeded
			}
		}
		res.DurationMs = time.Since(start).Milliseconds()
		res.UpdatedAtUnix = time.Now().Unix()
		return res

	case CommandTypeProbeRTT:
		r.mu.Lock()
		prober := r.rttProber
		r.mu.Unlock()
		if prober == nil {
			prober = NewRTTProber()
		}

		start := time.Now()
		probeCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		results := prober.ProbeTargets(probeCtx, cmd.ProbeTargets)
		cancel()
		if results == nil {
			results = make([]OutboundProbeResult, 0)
		}
		return CommandResult{
			ID:              cmd.ID,
			Type:            cmd.Type,
			Status:          CommandStatusSucceeded,
			ProbeResults:    results,
			DurationMs:      time.Since(start).Milliseconds(),
			CollectedAtUnix: time.Now().Unix(),
		}

	default:
		return CommandResult{
			ID:     cmd.ID,
			Type:   cmd.Type,
			Status: CommandStatusFailed,
			Error:  "unsupported command type: " + cmd.Type,
		}
	}
}

func (r *Runner) deliverCommandResult(ctx context.Context, res CommandResult) {
	reportCtx, cancel := context.WithTimeout(ctx, defaultHTTPTimeout)
	defer cancel()

	if err := r.client.ReportCommandResult(reportCtx, &res); err != nil {
		if ctx.Err() != nil {
			return
		}
		slog.Warn("Failed to report command result immediately, queuing for next sync",
			slog.String("command_id", res.ID),
			slog.String("type", res.Type),
			slog.String("error", err.Error()),
		)
		r.enqueuePendingResult(res)
	}
}

func (r *Runner) enqueuePendingResult(res CommandResult) {
	r.cmdMu.Lock()
	defer r.cmdMu.Unlock()
	for i := range r.pendingResults {
		if r.pendingResults[i].ID == res.ID {
			r.pendingResults[i] = res
			return
		}
	}
	if len(r.pendingResults) >= maxPendingCommandResults {
		copy(r.pendingResults, r.pendingResults[1:])
		r.pendingResults[len(r.pendingResults)-1] = res
		return
	}
	r.pendingResults = append(r.pendingResults, res)
}

func (r *Runner) snapshotPendingResults() []CommandResult {
	r.cmdMu.Lock()
	defer r.cmdMu.Unlock()
	if len(r.pendingResults) == 0 {
		return nil
	}
	out := make([]CommandResult, len(r.pendingResults))
	copy(out, r.pendingResults)
	return out
}

func (r *Runner) ackPendingResults(acked []CommandResult) {
	if len(acked) == 0 {
		return
	}
	ackedIDs := make(map[string]struct{}, len(acked))
	for _, res := range acked {
		ackedIDs[res.ID] = struct{}{}
	}
	r.cmdMu.Lock()
	defer r.cmdMu.Unlock()
	if len(r.pendingResults) == 0 {
		return
	}
	remaining := r.pendingResults[:0]
	for _, res := range r.pendingResults {
		if _, ok := ackedIDs[res.ID]; !ok {
			remaining = append(remaining, res)
		}
	}
	if len(remaining) == 0 {
		r.pendingResults = nil
	} else {
		r.pendingResults = remaining
	}
}
