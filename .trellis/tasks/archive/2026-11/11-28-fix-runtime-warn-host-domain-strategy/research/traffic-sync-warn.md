# Research: Issue 1 — `traffic_sync.go:343` Repeated `RemoveUser` & 258 WARN Log Spam

## 1. Call Chain Trace

1. **Scheduler Wiring (`main.go:202-204`)**:
   - `deliveryCron.NewTrafficSyncJob(xrayManager, userRepo, inboundRepo, trafficLogRepo, alertSvc, userSvc, ticketRepo, 5*time.Second)` runs every **5 seconds**.
2. **Tick Loop & Shutdown Flush (`internal/delivery/cron/traffic_sync.go:85-163`)**:
   - `Start(ctx)` starts `ticker := time.NewTicker(j.interval)` (`traffic_sync.go:86`) and calls `j.syncOnce(ctx)` on every tick (`traffic_sync.go:159-160`), plus a final flush on `ctx.Done()` (`traffic_sync.go:150-154`).
3. **Xray Traffic Stats Query (`traffic_sync.go:171`, `internal/adapter/xray/manager.go:79-81`, `internal/adapter/xray/grpc_client.go:168-224`)**:
   - `syncOnce` calls `j.xrayManager.QueryTrafficStats(ctx, true)`.
   - `GRPCClient.QueryTrafficStats` calls `StatsService.QueryStats` with `Reset_: true` (`grpc_client.go:174-181`) and filters out `value == 0` (`grpc_client.go:190`).
4. **Delta Aggregation & DB Sync (`traffic_sync.go:199-297`, `internal/adapter/repository/user_repo.go:119-209`)**:
   - Aggregates `TrafficStatTypeUser` entries (`s.Value > 0`, skipping `domain.IsUserRecentlyReset(s.Tag, 6000)` at `traffic_sync.go:206`).
   - Batch path (`traffic_sync.go:237-271`): `GORMUserRepository.BatchSyncTraffic` increments `up_bytes` / `down_bytes`, reloads `tx.Where("email IN ?", emails).Find(&updatedUsers)` (`user_repo.go:160`), and calls `j.removeInactiveUserFromXray(writeCtx, &user)` for every user in `updatedUsers` (`traffic_sync.go:267-269`).
   - Fallback path (`traffic_sync.go:272-297`): calls `AddTraffic` + `GetByEmail`, then `j.removeInactiveUserFromXray(writeCtx, user)` (`traffic_sync.go:294`).
5. **Inactive User Eviction & WARN Log (`traffic_sync.go:337-350`)**:
   - `removeInactiveUserFromXray` returns early only if `user == nil || user.IsActive() || j.xrayManager == nil` (`traffic_sync.go:338`).
   - `user.IsActive()` (`internal/domain/user.go:78-89`) is `false` when `!u.Enabled`, `u.IsTrafficExceeded()` (`TotalBytes > 0 && UpBytes+DownBytes >= TotalBytes`), or `u.IsExpired()` (`ExpireTime > 0 && nowMs > ExpireTime`).
   - Loops over **all** `t` in `user.GetInboundTagList()` (`traffic_sync.go:341`, defined at `internal/domain/user.go:37-55`) and calls `j.xrayManager.RemoveUser(ctx, t, user.Email)` (`traffic_sync.go:342`).
   - On **any** `err != nil`, logs `slog.Warn("Failed to remove inactive user from Xray", ...)` (`traffic_sync.go:343-347`).
6. **Xray Manager & gRPC Removal (`internal/adapter/xray/manager.go:60-77`, `internal/adapter/xray/grpc_client.go:139-165`)**:
   - `Manager.RemoveUser` checks `inboundRepo.GetByTag(ctx, inboundTag)` (`manager.go:62`): if `err == nil && inbound != nil`, skips `!inbound.IsLocal()` (`manager.go:63-66`) and `!domain.SupportsDynamicUser(inbound.Protocol)` (`manager.go:67-69`).
   - **Gap**: `Manager.RemoveUser` does **not** skip disabled local inbounds (`!inbound.Enabled`, even though `XrayCompiler.Compile` skips `!inb.Enabled` at `internal/adapter/xray/compiler.go:281`), and falls through to gRPC if `GetByTag` returns `domain.ErrNotFound`.
   - Calls `GRPCClient.RemoveUser` (`AlterInbound` with `RemoveUserOperation`, wrapping error at `grpc_client.go:162`).
   - `Manager.RemoveUser` only ignores `isIgnorableUserManagerError(err)` (`manager.go:27-34, 73-75`).

---

## 2. Exact Root Cause of Repeated `RemoveUser` & 258 WARN Logs

Two coupled defects produce the 258 WARN storm:

1. **Why `removeInactiveUserFromXray` fires repeatedly every 5 seconds**:
   - **Existing Xray connections outlive `RemoveUser`**: In Xray-core, `AlterInbound(RemoveUserOperation)` removes the user from the inbound's validator for *new* connections, but does not immediately terminate already-established TCP/WS/gRPC/mux streams. Until those connections close or time out, Xray continues accounting bytes under `user>>>email>>>traffic>>>*`, so `QueryTrafficStats(ctx, true)` keeps returning `value > 0` on every 5s tick (`grpc_client.go:190`).
   - **Also triggered after manual disable/update**: Even when `UserService.updateUser` (`internal/service/user_service.go:480-492`) or `BatchSetStatus` already removed the user from Xray, any draining connection produces `value > 0` on subsequent ticks and re-triggers `removeInactiveUserFromXray`.
   - **No in-memory eviction tracking + blind multi-inbound fan-out**: `TrafficSyncJob` has no cache/dedup of already-removed `(inbound, email)` pairs (unlike `domain.IsUserRecentlyReset` at `traffic_sync.go:206` or `agent.UserSyncer.applied` at `internal/agent/user_sync.go:39`). Moreover, Xray user traffic stats have no inbound tag, so `traffic_sync.go:341` fans out `RemoveUser` across **every** tag in `user.GetInboundTagList()` — including tags already removed on Tick 1, disabled local inbounds (`!inbound.Enabled`), and deleted inbound tags.

2. **Why every repeated `RemoveUser` emits `WARN` at `traffic_sync.go:343`**:
   - Once removed from an inbound (on Tick 1 or via `UserService`), subsequent `RemoveUser` calls return Xray error `"User <email> not found."` (confirmed in `internal/adapter/xray/xray_integration_test.go:367-372` and `internal/delivery/http/agent_e2e_test.go:2039`). Disabled/deleted inbounds return `"handler not found: <tag>"` / `"failed to get handler"` (confirmed in `internal/adapter/xray/manager_test.go:122`).
   - Unlike `UserService` (`isXrayIgnorableRemoveError` at `internal/service/user_service.go:88-99`), `agent.UserSyncer` (`isIgnorableRemoveUserError` at `internal/agent/user_sync.go:352-361`), and `.trellis/spec/backend/error-handling.md` §4.8, **`TrafficSyncJob.removeInactiveUserFromXray` (`traffic_sync.go:342-348`) and `Manager.RemoveUser` (`manager.go:73`) do not classify `"not found"` / `"not exist"` / `"handler not found"` / `"failed to get handler"` as benign/idempotent**.
   - Every 5s tick while a connection drains logs `len(localDynamicTags)` WARNs (e.g., 1 user × 2 inbounds × 129 ticks ≈ 10.75 min = 258 WARNs).

---

## 3. Audit of Other `RemoveUser` / `AddUser` Call Sites

- **`internal/service/user_service.go`**: `CreateUser` rollback (`265, 286`), `updateUser` (`405, 411, 448, 465, 481`), `deleteUserNoSave` (`568`), and `ResetSubToken` (`733, 746`) all guard with `isXrayIgnorableRemoveError(err)` (`88-99`); `CheckAndResetMonthlyTraffic` (`962`) uses `isXrayIgnorableAddUserError`. (Minor note: lines `457, 470, 490` use `_ = s.xrayManager.RemoveUser(...)` for email-change cleanup, silently ignoring errors, no WARN spam.)
- **`internal/agent/user_sync.go`**: `UserSyncer` tracks `applied` state (`39`) and ignores `"not found"`/`"not exist"`/`handler not found`/non-UserManager errors via `isIgnorableRemoveUserError` (`213-218, 352-361`). No repeated WARN spam.
- **`internal/service/node_service.go:816-831`**: Remote node traffic batch ingestion invalidates snapshot cache (`s.InvalidateAll()`) when `!u.IsActive()`, letting `agent.UserSyncer` diff on next heartbeat. No `RemoveUser` loop.
- **`internal/adapter/xray/manager.go:60-77`**: Shared by `UserService` and `TrafficSyncJob`; lacks `!inbound.Enabled` and `domain.ErrNotFound` short-circuits.

---

## 4. Existing Unit & Integration Test Coverage

- `internal/delivery/cron/traffic_sync_test.go`:
  - `TestTrafficSyncJob_BatchSync` (`190-271`): asserts 2 `RemoveUser` calls for 1 inactive user with 2 tags on 1 tick using `mockXrayManager` (always returns `nil`). No multi-tick or error-classification tests.
  - `TestTrafficSyncJob_HandlesRepoAndXrayErrorsGracefully` (`508-532`): uses `failingXrayMgr` returning `"grpc unavailable"`, checks `Start` returns `nil` and `len(removedCalls) == 1`; does not verify log level or `"not found"`/`"handler not found"` handling.
- `internal/adapter/xray/manager_test.go`:
  - `TestManager_DynamicUserShortCircuit` (`70-108`) & `TestManager_RemoteInboundShortCircuit` (`127-182`): cover non-dynamic protocols and `NodeID != 0`, but do **not** test `!inbound.Enabled` or `domain.ErrNotFound` tags.
- `internal/adapter/xray/xray_integration_test.go:367-372`: explicitly asserts `GRPCClient.RemoveUser` returns an error on duplicate `RemoveUser` against real `xray` binary (so `GRPCClient.RemoveUser` itself must stay strict).
- `internal/service/user_service_test.go:164-191, 1149-1231`: covers `isXrayIgnorableRemoveError`.

---

## 5. Concrete Fix Options & Trade-offs

### Option A (Recommended — Minimal, Zero-State, KISS)
1. **Reuse `IsXrayIgnorableRemoveError` in `traffic_sync.go`** (aligns with `.trellis/spec/backend/error-handling.md` §4.8 and `.trellis/spec/guides/code-reuse-thinking-guide.md`):
   - Export `service.IsXrayIgnorableRemoveError(err error) bool` (from `internal/service/user_service.go:88-99`; `cron` already imports `service`).
   - In `TrafficSyncJob.removeInactiveUserFromXray` (`traffic_sync.go:342-348`): if `service.IsXrayIgnorableRemoveError(err)` is true, log at `slog.Debug` (or ignore) instead of `slog.Warn`. Keep `slog.Warn` only for genuine failures (e.g. `grpc unavailable`, timeouts).
2. **Short-circuit disabled/missing inbounds in `xray.Manager.RemoveUser`** (`internal/adapter/xray/manager.go:61-71`):
   - If `inboundRepo.GetByTag` returns `inbound != nil && !inbound.Enabled`, return `nil` (compiler omits disabled inbounds from Xray runtime).
   - If `inboundRepo.GetByTag` returns `errors.Is(err, domain.ErrNotFound)` (deleted inbound still in `user.InboundTags`), return `nil` instead of calling gRPC to fail with `handler not found`.
   - Keep `GRPCClient.RemoveUser` untouched so `xray_integration_test.go` stays valid.
- **Pros**: Zero in-memory state; immune to stale cache bugs on re-enable (`UpdateUser` / `BatchSetStatus`), quota reset (`ResetTraffic` / `CheckAndResetMonthlyTraffic`), Xray restart, or panel restart; 100% eliminates the 258 WARN logs.
- **Cons**: While an inactive user's open connection drains, `TrafficSyncJob` still issues localhost `RemoveUser` RPCs every 5s (which Xray rejects and `cron` treats as benign `Debug`). Negligible overhead for normal panel scale.

### Option B (Option A + Per-`(tag, email)` Removal Suppression Cache in `TrafficSyncJob`)
- Add Option A (still required for Tick 1 when `UserService` already removed the user or inbound is disabled), **plus** an in-memory map `removedInactive map[string]struct{}` (keyed by `tag + "\x00" + email`) in `TrafficSyncJob`, recording entries when `RemoveUser` returns `nil` or `IsXrayIgnorableRemoveError`.
- **Edge cases & required invalidation**:
  - *Re-enabling / quota top-up / renewal*: Must clear `email` from `removedInactive` not only when `syncOnce` observes `user.IsActive() == true`, **and also** via explicit invalidation hook from `UserService` (`UpdateUser`, `BatchSetStatus`, `ResetTraffic`, `BatchRenew`, `CheckAndResetMonthlyTraffic`), otherwise a re-enabled user who hits quota on their first 5s tick would stay un-evicted! (Note: `user.UpdatedAt` cannot be used as a version key because `BatchSyncTraffic` updates `updated_at` on every tick at `user_repo.go:152`.)
  - *Transient gRPC errors*: Must NOT cache on non-ignorable errors so next tick retries and warns.
  - *Xray restart while panel runs*: Safe because `config.json` excludes inactive users (`internal/adapter/xray/protocol_adapter.go:32`).
- **Pros**: Also eliminates repeated localhost gRPC calls during long connection drains.
- **Cons**: Cross-layer cache invalidation surface (`service` -> `cron`/`domain`); violates KISS unless gRPC call volume is an observed bottleneck.

### Recommended Fail-Repro First Test Cases
1. `internal/delivery/cron/traffic_sync_test.go`:
   - Capture `slog` output with a custom `slog.Handler` (restoring `slog.Default()` via `t.Cleanup`).
   - Simulate 3 consecutive `syncOnce` ticks where an inactive user (`Enabled: false` or over-quota) keeps reporting non-zero stats and `RemoveUser` returns `"rpc error: code = Unknown desc = User disabled@example.com not found."` and `"handler not found: deleted-in"`:
     - **Before fix**: emits WARN logs on every tick; **After fix**: 0 WARN logs.
   - Simulate `RemoveUser` returning `"grpc unavailable"`: verify `WARN` IS still emitted.
2. `internal/adapter/xray/manager_test.go`:
   - Test `Manager.RemoveUser` with `Enabled: false` local inbound and `ErrNotFound` inbound tag (with `nil` `grpcClient` or spy `fakeLocalHandlerServer`): verify short-circuit without calling gRPC.

---

## Discovered `.trellis/spec/` Paths (for `implement.jsonl` / `check.jsonl`)
- `.trellis/spec/backend/index.md`
- `.trellis/spec/backend/error-handling.md`
- `.trellis/spec/backend/logging-guidelines.md`
- `.trellis/spec/backend/quality-guidelines.md`
- `.trellis/spec/guides/code-reuse-thinking-guide.md`
- `.trellis/spec/guides/cross-layer-thinking-guide.md`
