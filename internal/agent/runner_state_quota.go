package agent

import (
	"context"
	"log/slog"
)

func (r *Runner) syncQuotaStoreOnline(resp *SyncResponse) {
	r.mu.Lock()
	qs := r.quotaStore
	r.mu.Unlock()
	if qs == nil || resp == nil {
		return
	}
	masterBroken := resp.DesiredState == DesiredStateCircuitBroken
	if resp.QuotaPolicy != nil {
		if err := qs.UpdatePolicy(*resp.QuotaPolicy, masterBroken); err != nil {
			slog.Warn("Failed to persist quota policy", slog.String("error", err.Error()))
		}
		return
	}
	if !masterBroken {
		if err := qs.ClearBroken(); err != nil {
			slog.Warn("Failed to clear local circuit-broken state", slog.String("error", err.Error()))
		}
	}
}

func (r *Runner) handleOfflineQuota(ctx context.Context, hostMetrics HostMetrics, freshTraffic *TrafficBatch) {
	r.mu.Lock()
	qs := r.quotaStore
	alreadyBroken := r.circuitBroken
	r.mu.Unlock()

	if qs == nil {
		return
	}

	up, down := hostMetrics.NicUpDelta, hostMetrics.NicDownDelta
	if up <= 0 && down <= 0 && freshTraffic != nil {
		up, down = sumTrafficBatch(freshTraffic)
	}

	_, shouldBreak, err := qs.RecordOfflineUsage(up, down)
	if err != nil {
		slog.Warn("Failed to record offline quota usage", slog.String("error", err.Error()))
		shouldBreak = qs.ShouldBreak()
	}

	if shouldBreak && !alreadyBroken {
		if cbErr := r.cfgMgr.ApplyCircuitBreaker(ctx); cbErr != nil {
			slog.Error("Failed to apply autonomous circuit breaker", slog.String("error", cbErr.Error()))
			r.setLastError(cbErr.Error())
			return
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
		st := r.snapshotSyncStateLocked()
		r.mu.Unlock()
		r.saveSyncState(st)
		if markErr := qs.MarkBroken(); markErr != nil {
			slog.Warn("Failed to persist local circuit-broken state", slog.String("error", markErr.Error()))
		}
		slog.Warn("Applied autonomous offline circuit-breaker silence config")
	}
}

func (r *Runner) restoreStartupState() {
	r.mu.Lock()
	qs := r.quotaStore
	ss := r.syncState
	r.mu.Unlock()

	if qs != nil && qs.State().LocalCircuitBroken {
		r.mu.Lock()
		r.circuitBroken = true
		r.configHash = ""
		r.usersHash = ""
		r.fullConfigHash = ""
		r.desiredUsers = nil
		r.hasDesiredUsers = false
		r.lastXrayUptime = 0
		r.mu.Unlock()
		r.userSync.ResetBaseline(nil)
		return
	}

	if ss == nil {
		return
	}
	st, ok, err := ss.Load()
	if err != nil {
		slog.Warn("Failed to load persisted sync state", slog.String("error", err.Error()))
		return
	}
	if !ok {
		return
	}
	if st.CircuitBroken {
		r.mu.Lock()
		r.circuitBroken = true
		r.configHash = ""
		r.usersHash = ""
		r.fullConfigHash = ""
		r.desiredUsers = nil
		r.hasDesiredUsers = false
		r.lastXrayUptime = 0
		r.mu.Unlock()
		r.userSync.ResetBaseline(nil)
		return
	}
	if st.FullConfigHash == "" || st.ConfigHash == "" {
		return
	}

	diskHash, hashErr := r.cfgMgr.HashCurrentConfig()
	if hashErr != nil || diskHash != st.FullConfigHash {
		return
	}

	r.mu.Lock()
	r.configHash = st.ConfigHash
	r.usersHash = st.UsersHash
	r.fullConfigHash = st.FullConfigHash
	r.desiredUsers = cloneRemoteUsers(st.DesiredUsers)
	r.hasDesiredUsers = st.HasDesiredUsers || st.UsersHash != ""
	r.circuitBroken = false
	r.mu.Unlock()

	r.userSync.ResetBaseline(st.DesiredUsers)
	slog.Info("Restored agent sync state from disk",
		slog.String("config_hash", st.ConfigHash),
		slog.String("users_hash", st.UsersHash),
	)
}

func (r *Runner) snapshotSyncStateLocked() SyncState {
	return SyncState{
		ConfigHash:      r.configHash,
		UsersHash:       r.usersHash,
		FullConfigHash:  r.fullConfigHash,
		DesiredUsers:    cloneRemoteUsers(r.desiredUsers),
		HasDesiredUsers: r.hasDesiredUsers,
		CircuitBroken:   r.circuitBroken,
	}
}

func (r *Runner) saveSyncState(st SyncState) {
	r.mu.Lock()
	ss := r.syncState
	r.mu.Unlock()
	if ss == nil {
		return
	}
	if err := ss.Save(st); err != nil {
		slog.Warn("Failed to persist sync state", slog.String("error", err.Error()))
	}
}

func sumTrafficBatch(batch *TrafficBatch) (up, down int64) {
	if batch == nil {
		return 0, 0
	}
	if len(batch.Inbounds) > 0 {
		for _, ib := range batch.Inbounds {
			up += ib.UpBytes
			down += ib.DownBytes
		}
		return up, down
	}
	for _, u := range batch.Users {
		up += u.UpBytes
		down += u.DownBytes
	}
	return up, down
}
