package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"

	"panel/internal/domain"
)

func (r *Runner) reconcileSyncResponse(ctx context.Context, resp *SyncResponse) (bool, error) {
	if resp.DesiredState == DesiredStateCircuitBroken {
		r.mu.Lock()
		alreadyBroken := r.circuitBroken
		r.mu.Unlock()

		if !alreadyBroken {
			if cbErr := r.cfgMgr.ApplyCircuitBreaker(ctx); cbErr != nil {
				r.setLastError(cbErr.Error())
				return false, cbErr
			}
			r.userSync.ResetBaseline(nil)
			r.mu.Lock()
			r.circuitBroken = true
			r.configHash = ""
			r.usersHash = ""
			r.fullConfigHash = ""
			r.desiredUsers = nil
			r.hasDesiredUsers = false
			r.lastXrayUptime = 0
			r.lastError = ""
			st := r.snapshotSyncStateLocked()
			r.mu.Unlock()
			r.saveSyncState(st)
			slog.Warn("Applied circuit-breaker silence config")
		} else {
			r.setLastError("")
		}
		return false, nil
	}

	if !resp.ConfigUnchanged && resp.ConfigJSON != "" {
		if applyErr := r.cfgMgr.Apply(ctx, resp.ConfigJSON); applyErr != nil {
			r.setLastError(applyErr.Error())
			return false, applyErr
		}
		newFullHash := sha256HexString(resp.ConfigJSON)
		uptime, uptimeOK := r.queryUptime(ctx)

		var baselineUsers []RemoteUser
		hasBaseline := false

		r.mu.Lock()
		r.configHash = resp.ConfigHash
		r.fullConfigHash = newFullHash
		r.circuitBroken = false
		r.lastError = ""
		if uptimeOK {
			r.lastXrayUptime = uptime
		}
		if !resp.UsersUnchanged {
			r.usersHash = resp.UsersHash
			r.desiredUsers = cloneRemoteUsers(resp.Users)
			r.hasDesiredUsers = true
			baselineUsers = cloneRemoteUsers(resp.Users)
			hasBaseline = true
		} else if r.hasDesiredUsers {
			baselineUsers = cloneRemoteUsers(r.desiredUsers)
			hasBaseline = true
		}
		st := r.snapshotSyncStateLocked()
		r.mu.Unlock()

		if hasBaseline {
			r.userSync.ResetBaseline(baselineUsers)
		}
		r.saveSyncState(st)
		slog.Info("Applied updated xray config", slog.String("config_hash", resp.ConfigHash))
		return true, nil
	}

	// ConfigUnchanged == true: persist authoritative disk config (if delivered) without reload,
	// detect Xray restarts/drift, and converge runtime via gRPC.
	persisted := false
	newFullHash := ""
	if resp.ConfigJSON != "" {
		if persistErr := r.cfgMgr.Persist(ctx, resp.ConfigJSON); persistErr != nil {
			r.setLastError(persistErr.Error())
			return false, persistErr
		}
		newFullHash = sha256HexString(resp.ConfigJSON)
		persisted = true
	} else if !resp.UsersUnchanged {
		slog.Info("Master omitted configJson on user update; keeping existing disk config")
	}

	uptime, uptimeOK := r.queryUptime(ctx)

	r.mu.Lock()
	restarted := false
	if uptimeOK {
		if r.lastXrayUptime > 0 && uptime < r.lastXrayUptime {
			restarted = true
			slog.Warn("Detected xray process restart via uptime drop",
				slog.Uint64("prev_uptime", uint64(r.lastXrayUptime)),
				slog.Uint64("curr_uptime", uint64(uptime)),
			)
		}
		r.lastXrayUptime = uptime
	}
	if persisted {
		r.fullConfigHash = newFullHash
	}
	curFullHash := r.fullConfigHash
	hasDesired := r.hasDesiredUsers
	var cachedDesired []RemoteUser
	if resp.UsersUnchanged && hasDesired {
		// r.desiredUsers is only replaced wholesale under r.mu, never mutated in place.
		cachedDesired = r.desiredUsers
	}
	r.mu.Unlock()

	var targetUsers []RemoteUser
	shouldReconcile := false
	if !resp.UsersUnchanged {
		targetUsers = resp.Users
		shouldReconcile = true
	} else if hasDesired {
		targetUsers = cachedDesired
		shouldReconcile = true
	} else if restarted {
		slog.Warn("Xray restarted without cached desired users; resetting usersHash to re-fetch from master")
		r.mu.Lock()
		changed := r.usersHash != ""
		r.usersHash = ""
		var st SyncState
		if changed {
			st = r.snapshotSyncStateLocked()
		}
		r.mu.Unlock()
		if changed {
			r.saveSyncState(st)
		}
	}

	added, removed := 0, 0
	reloaded := false
	if shouldReconcile {
		dynamicTags, staticEmails := r.extractInboundInspection()
		if _, supportsInspect := r.userSync.ctrl.(RuntimeUserInspector); !supportsInspect && restarted {
			r.userSync.ResetBaseline(nil)
		}

		var recErr error
		added, removed, recErr = r.userSync.ReconcileWithRuntime(ctx, targetUsers, dynamicTags, staticEmails)
		if recErr != nil && errors.Is(recErr, ErrInboundHandlerMissing) {
			diskHash, hashErr := r.cfgMgr.HashCurrentConfig()
			if hashErr == nil && diskHash != "" && diskHash != "missing" && curFullHash != "" && diskHash == curFullHash {
				slog.Warn("Xray inbound handler missing; reloading authoritative disk config")
				if reloadErr := r.cfgMgr.ReloadAndProbe(ctx); reloadErr != nil {
					slog.Warn("ReloadAndProbe failed during missing-handler recovery", slog.String("error", reloadErr.Error()))
				} else {
					reloaded = true
					if newUp, ok := r.queryUptime(ctx); ok {
						r.mu.Lock()
						r.lastXrayUptime = newUp
						r.mu.Unlock()
					}
					dynamicTags, staticEmails = r.extractInboundInspection()
					if _, supportsInspect := r.userSync.ctrl.(RuntimeUserInspector); !supportsInspect {
						r.userSync.ResetBaseline(nil)
					}
					added, removed, recErr = r.userSync.ReconcileWithRuntime(ctx, targetUsers, dynamicTags, staticEmails)
				}
			}
		}
		if recErr != nil {
			if errors.Is(recErr, ErrInboundHandlerMissing) {
				r.mu.Lock()
				r.configHash = ""
				r.usersHash = ""
				r.fullConfigHash = ""
				r.lastError = recErr.Error()
				st := r.snapshotSyncStateLocked()
				r.mu.Unlock()
				r.saveSyncState(st)
				return false, recErr
			}
			// Persist already succeeded (if resp.ConfigJSON != ""), so keep fullConfigHash updated on disk
			// while leaving usersHash unadvanced for retry on next tick.
			r.mu.Lock()
			r.lastError = recErr.Error()
			st := r.snapshotSyncStateLocked()
			r.mu.Unlock()
			if persisted {
				r.saveSyncState(st)
			}
			return false, recErr
		}
	}

	r.mu.Lock()
	wasBroken := r.circuitBroken
	r.circuitBroken = false
	r.lastError = ""
	stateChanged := wasBroken || persisted || !resp.UsersUnchanged
	if !resp.UsersUnchanged {
		r.usersHash = resp.UsersHash
		r.desiredUsers = cloneRemoteUsers(resp.Users)
		r.hasDesiredUsers = true
	}
	var st SyncState
	if stateChanged {
		st = r.snapshotSyncStateLocked()
	}
	r.mu.Unlock()
	if stateChanged {
		r.saveSyncState(st)
	}

	if !resp.UsersUnchanged || persisted || added > 0 || removed > 0 || reloaded {
		slog.Info("Reconciled xray users via gRPC",
			slog.Int("added", added),
			slog.Int("removed", removed),
			slog.Bool("persisted", persisted),
			slog.Bool("reloaded", reloaded),
		)
	}
	// Skip redundant ACK on pure local drift repair where neither usersHash nor diskConfigHash changed.
	return !resp.UsersUnchanged || persisted, nil
}

func (r *Runner) queryUptime(ctx context.Context) (uint32, bool) {
	r.mu.Lock()
	prov := r.uptimeProv
	r.mu.Unlock()
	if prov == nil {
		return 0, false
	}
	uptime, err := prov.GetSysUptime(ctx)
	if err != nil {
		slog.Warn("Failed to query xray sys uptime", slog.String("error", err.Error()))
		return 0, false
	}
	return uptime, true
}

func (r *Runner) extractInboundInspection() ([]string, map[string]struct{}) {
	metas, err := r.cfgMgr.InspectConfigInbounds()
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("Failed to inspect on-disk xray config inbounds", slog.String("error", err.Error()))
		}
		return nil, nil
	}
	var dynamicTags []string
	staticEmails := make(map[string]struct{})
	for _, meta := range metas {
		if meta.Tag != "" && meta.Tag != "api" && domain.SupportsDynamicUser(meta.Protocol) {
			dynamicTags = append(dynamicTags, meta.Tag)
		}
		for _, em := range meta.StaticEmails {
			staticEmails[em] = struct{}{}
		}
	}
	return dynamicTags, staticEmails
}

func sha256HexString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func cloneRemoteUsers(users []RemoteUser) []RemoteUser {
	if users == nil {
		return nil
	}
	out := make([]RemoteUser, len(users))
	copy(out, users)
	return out
}
