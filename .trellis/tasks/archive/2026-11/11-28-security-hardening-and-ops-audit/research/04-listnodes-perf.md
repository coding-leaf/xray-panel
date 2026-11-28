# Finding #6 Audit: `ListNodes` Synchronous Serial Recompile Bottleneck

**Verdict**: **CONFIRMED (Severity: Medium-High; worse amplification than originally stated, with 1 minor wording correction on triggers)**  
**Scope**: Read-only verification of `internal/service/node_service.go`, `internal/service/config_service.go`, `internal/service/user_service.go`, `internal/adapter/xray/compiler.go`, `internal/domain/node.go`, `internal/delivery/http/`, `web/src/`, and test suites.

---

## 1. Executive Summary & Claim Verification

| Audit Claim | Verdict | Verified Evidence |
|---|---|---|
| `ListNodes` serially calls `getOrBuildSnapshot` per node inside a single HTTP request | **CONFIRMED** | `internal/service/node_service.go:283-294` loops `for i := range nodes` serially calling `resolveExpectedConfigHash(ctx, nodes[i].ID)` (`:265-281`) -> `getOrBuildSnapshot(ctx, nodeID)` (`:938-1035`). HTTP handler `NodeHandler.List` (`internal/delivery/http/handler_node.go:46-53`) executes synchronously under `WriteTimeout: 60s` (`internal/delivery/http/server.go:52`). |
| "每次修改全局路由" triggers `InvalidateAll()` | **PARTIALLY INACCURATE** | Local routing (`SaveRoutingConfig` -> `saveRoutingConfigLocked`, `internal/service/config_service.go:1269-1375`) and local DNS (`SaveDNSConfig`, `:1503-1515`) do **NOT** call `InvalidateAll()`. The actual `ConfigService` `InvalidateAll()` triggers are **local outbound save/delete** (`:1086`, `:1143`) and **raw config save / snapshot rollback** (`:188`). |
| "批量改用户" triggers `InvalidateAll()` | **CONFIRMED (BROADER)** | Not just batch operations — **every single user mutation** (10 sites in `UserService`, `internal/service/user_service.go:82-85`) plus **any Agent traffic batch pushing a user over quota** (`internal/service/node_service.go:826`) calls `InvalidateAll()`, wiping ALL nodes' snapshots — even though dynamic user changes **never affect `ConfigHash`** (except email rename cascading into `SubRoute.AllowedUsers`). |
| Hidden multiplier: N+1 DB/disk reads & double full compilation | **WORSE THAN STATED** | For `N` nodes on cold cache, `ListNodes` executes `1 + 3N` SQLite queries (including `N` full `users` scans and `N` redundant `nodeRepo.GetByID`), `N` `ConfigService.mu`-locked disk reads of `config.json`, **`2N`** full Xray compilations + `json.MarshalIndent`, and `N` `BuildRemoteNodeUsers` + `json.Marshal` + `3N` SHA-256 hashes — only to keep `snap.ConfigHash` and discard everything else. |
| Thundering herd under concurrent `ListNodes` + Agent heartbeats | **CONFIRMED** | `getOrBuildSnapshot` releases `s.mu` before I/O/compile and has **no `singleflight` deduplication**. Concurrent `ListNodes` polls, Telegram `/nodes`, and `HandleAgentSync` heartbeats duplicate full builds for the same `nodeID` and contend on `ConfigService.mu` + SQLite. |

---

## 2. Exact Code Path & Cost Breakdown

### 2.1 `ListNodes` -> `resolveExpectedConfigHash` -> `getOrBuildSnapshot`
- **`internal/service/node_service.go:283-294`** (`ListNodes`):
  1. `nodes, err := s.nodeRepo.ListAll(ctx)` (1 DB query loading full `domain.Node` rows, including `OutboundsJSON`, `RoutingJSON`, `DNSJSON`).
  2. Strictly serial loop `for i := range nodes`:
     - `nodes[i].RefreshOnline(now)` (`internal/domain/node.go:209-223`)
     - `nodes[i].RefreshSyncStatus(s.resolveExpectedConfigHash(ctx, nodes[i].ID))` (`internal/domain/node.go:231-245`)
- **What `ListNodes` actually consumes**: ONLY `snap.ConfigHash` (`string`), used by `RefreshSyncStatus` to set transient `ExpectedConfigHash` and `ConfigSyncStatus` (`"synced" | "pending" | "error"`). `FullConfigHash`, `UsersHash`, `ConfigJSON`, and `Users` are completely unused by `ListNodes`, `GetNode`, `CreateNode`, `UpdateNode`, `SetNodeDesiredState`, and `ResetNodeCycleTraffic` (`node_service.go:291, 302, 421, 524, 544, 561`).
- **What `getOrBuildSnapshot` (`internal/service/node_service.go:938-1035`) actually executes per cache-missed node**:
  1. `s.inboundRepo.FindByNodeID(ctx, nodeID)` (`:951`) — **N DB queries**.
  2. `s.userRepo.ListAll(ctx)` (`:959`) — **N full `users` table scans** (identical across all nodes, and unused by `ConfigHash`).
  3. `s.nodeRepo.GetByID(ctx, nodeID)` (`:969`) — **N redundant DB queries** (row was already fetched by `nodeRepo.ListAll`).
  4. `s.localOutboundsProvider(ctx)` (`:992`) -> wired in `main.go:134` to `configSvc.ListOutbounds` -> `ConfigService.ListOutboundsByNode(ctx, 0)` (`internal/service/config_service.go:1004-1036`): **acquires `ConfigService.mu.Lock()`, reads `config.json` from disk, runs `jsonc.StripJSONC`, and unmarshals JSON `N` times**.
  5. `structuralBytes := s.compiler.CompileRemoteNodeFullToJSON(..., nil, staticClients)` (`:1003`) -> `CompileRemoteNodeFull` + `json.MarshalIndent` (`internal/adapter/xray/compiler.go:366-433`) -> `sha256` -> **`ConfigHash`** (`:1021`).
  6. `fullConfigBytes := s.compiler.CompileRemoteNodeFullToJSON(..., allUsers, staticClients)` (`:1007`) -> full `O(inbounds × users)` compilation + `json.MarshalIndent` -> `sha256` -> `FullConfigHash` (`:1022`) + `ConfigJSON` (`:1024`).
  7. `syncUsers := s.compiler.BuildRemoteNodeUsers(nodeInbounds, allUsers)` (`:1011`, `compiler.go:436-468`) -> `json.Marshal(syncUsers)` (`:1015`) -> `sha256` -> `UsersHash` (`:1023`).

### 2.2 Complete Inventory of `InvalidateAll()` & `InvalidateNode()` Callers

#### `InvalidateAll()` — 14 call sites across 3 services
| Service | File:Line | Trigger | Mutates Structural `ConfigHash`? |
|---|---|---|---|
| `ConfigService` | `config_service.go:188` | `saveAndApplyRawConfigLocked` (`SaveAndApplyRawConfig:165`, `RollbackSnapshot:143`) | **Yes** (may change Master local outbounds used for auto-relay `staticClients`) |
| `ConfigService` | `config_service.go:1086` | `SaveOutboundByNode(nodeID == 0)` (local Master outbound save) | **Yes** (affects auto-relay `staticClients`) |
| `ConfigService` | `config_service.go:1143` | `DeleteOutboundByNode(nodeID == 0)` (local Master outbound delete) | **Yes** (affects auto-relay `staticClients`) |
| `UserService` | `user_service.go:300` | `CreateUser` | **No** (users only) |
| `UserService` | `user_service.go:511` | `updateUser` (also called inside `BatchRenew`/`BatchSetStatus` loops!) | **Only if `emailChanged` mutates a remote inbound's `SubRoutesJson` via `cascadeUpdateSubRouteAllowedUsers` (`:124-164, :435`)** |
| `UserService` | `user_service.go:535` | `DeleteUser` (`cleanupUserOrphans:609-625` does NOT touch `inboundRepo`) | **No** (users only) |
| `UserService` | `user_service.go:666` | `ResetTraffic` | **No** (users only) |
| `UserService` | `user_service.go:767` | `ResetSubToken` | **No** (users only) |
| `UserService` | `user_service.go:816` | `BatchRenew` | **No** (users only) |
| `UserService` | `user_service.go:842` | `BatchResetTraffic` | **No** (users only) |
| `UserService` | `user_service.go:882` | `BatchSetStatus` | **No** (users only) |
| `UserService` | `user_service.go:917` | `BatchDelete` | **No** (users only) |
| `UserService` | `user_service.go:979` | `CheckAndResetMonthlyTraffic` (cron) | **No** (users only) |
| `NodeService` | `node_service.go:826` | `HandleAgentSync` (any user crosses quota in traffic batch) | **No** (users only) |

> **Key Finding**: **11 of 14 `InvalidateAll()` callers** mutate only dynamic users (with one scoped exception: `UpdateUser` email rename cascading into `SubRoutesJson`, where `cascadeUpdateSubRouteAllowedUsers` already returns `modified []domain.Inbound`!). Yet today all 14 wipe `s.snapshots` globally via `clear(s.snapshots)` (`node_service.go:255-263`), forcing `ListNodes` to synchronously recompile every node.

#### `InvalidateNode(nodeID)` — 8 call sites
- `config_service.go:758` (`CreateInbound`), `:797, :800` (`UpdateInbound`), `:822` (`DeleteInbound`), `:1116` (`SaveOutboundByNode`), `:1178` (`DeleteOutboundByNode`), `:1309` (`SaveRoutingConfigByNode`), `:1539` (`SaveDNSConfigByNode`).
- `node_service.go:520` (`UpdateNode` when `Host` changes).

---

## 3. Lock Discipline & Concurrency Analysis

1. **Leaf-Lock Contract (`ConfigService.mu -> NodeService.mu`)**:
   - Explicitly codified in `.trellis/spec/backend/quality-guidelines.md:275`:
     `ConfigService` calls `s.invalidateAllNodeCaches()` / `s.invalidateNodeCache(nodeID)` **while holding `ConfigService.mu`** (`config_service.go:166->188`, `:1072->1086`, `:1125->1143`, etc.).
   - `NodeService.getOrBuildSnapshot` calls `s.localOutboundsProvider(ctx)` (= `configSvc.ListOutbounds`, which acquires `ConfigService.mu.Lock()` at `config_service.go:1005`).
   - Currently safe **strictly because** `getOrBuildSnapshot` releases `s.mu.RUnlock()` at `node_service.go:946` before any repo/provider/compiler work, and only re-acquires `s.mu.Lock()` at `:1028-1032` for an O(1) map write guarded by optimistic epoch CAS (`s.globalEpoch == startGlobalEpoch && s.nodeEpochs[nodeID] == startNodeEpoch`).
   - **Hard Constraint for Any Fix**: `NodeService.mu` MUST remain a **strict leaf lock** — never held across `localOutboundsProvider`, repo queries, compiler calls, or `singleflight.Do`.
2. **Thundering Herd / Duplicate Compilation**:
   - `getOrBuildSnapshot` has **no `singleflight`**. After `InvalidateAll()`:
     - Admin `ListNodes` polls (multiple browser tabs, manual `refreshNodesNow` with `force=true`, Telegram `/nodes` at `internal/adapter/telegram/bot.go:508`) AND
     - Incoming `POST /api/agent/sync` heartbeats (`HandleAgentSync` -> `getOrBuildSnapshot` at `node_service.go:894`)
     all miss `s.snapshots[nodeID]` concurrently and compile identical snapshots in parallel, serializing on `ConfigService.mu` (`ListOutbounds`) and SQLite.
   - Note: `golang.org/x/sync v0.22.0` (`errgroup` & `singleflight`) is **already a direct dependency in `go.mod`**.

---

## 4. Frontend Polling, Rendered Fields & Test Invariants

### 4.1 Frontend (`web/src/`)
- **Polling intervals (`web/src/composables/useActiveNode.ts:5-6, 62-73, 161-235`)**:
  - `LIST_POLL_MS = 15000` (15s): active whenever `NodesView.vue` is mounted (`NodesView.vue:754` calls `startListPolling()`) and `!document.hidden`.
  - `PENDING_SYNC_POLL_MS = 5000` (5s): active **on ANY authenticated route** whenever `activeNodeId > 0 && getNodeSyncStatus(activeNode) === 'pending'` and `!document.hidden`.
  - Also invoked on: `NodesView` mount (`:753`), tab visibility restore (`useActiveNode.ts:225-231`), switching `activeNodeId` (`:81`), and post-mutation refreshes (`NodesView.vue:705`, `RoutingView.vue:1003`).
  - Single-tab `loadNodes(false)` deduplicates via `inflightLoad` (`useActiveNode.ts:90`), but `refreshNodesNow()` passes `force = true` (`:131`), and multi-tab sessions poll independently.
- **Rendered fields from `ListNodes`**:
  - `NodesView.vue:305-330, 505-521`, `App.vue:542-574`, `NodeOpsDrawer.vue:113, 393`, `web/src/api/nodes.ts:152-177`: actively render `configSyncStatus` (`"synced" | "pending" | "error"`), `expectedConfigHash`, `lastConfigHash`, `lastSyncError`, `online`, `desiredState`, quota & traffic counters.
  - `useActiveNode.ts:66` uses `getNodeSyncStatus(activeNode.value) === 'pending'` to toggle the 5s fast-poll loop.

### 4.2 Existing Tests & Mandatory Consistency Invariants
- **`internal/service/node_service_test.go`**:
  - `TestNodeService_SyncStatus_EndToEndAndDegradedFallback` (`:915-1023`):
    - Immediately after `CreateNode` -> `GetNode` MUST return non-empty `ExpectedConfigHash` and `pending`.
    - After `HandleAgentSync` ack -> `ListNodes` MUST return `synced` and `ExpectedConfigHash == syncResp.ConfigHash`.
    - Immediately after inbound mutation + `InvalidateNode` -> `GetNode` MUST return new `ExpectedConfigHash != old` and `pending`.
    - Corrupt node (`{bad-json`) or `nil` compiler -> `ListNodes` MUST NOT return error; broken node gracefully degrades to `ExpectedConfigHash == ""` and `pending` (or preserves `error` if `LastSyncError != ""`).
  - `TestNodeService_WriteEndpoints_PopulateSyncStatus` (`:1288-1343`): `CreateNode`, `UpdateNode`, `SetNodeDesiredState`, `ResetNodeCycleTraffic` MUST synchronously populate `ExpectedConfigHash` & `ConfigSyncStatus`.
- **`internal/delivery/http/agent_e2e_test.go`** (`:1651-1697`):
  - Immediately after `POST /api/outbounds?nodeId=<id>`, `GET /api/admin/nodes` (`ListNodes`) MUST synchronously return `ConfigSyncStatus == "pending"` and updated `ExpectedConfigHash != LastConfigHash` (`:1671`).
- **`internal/service/config_service_test.go`** (`:1582-1790`):
  - `spyNodeCacheInvalidator` verifies `InvalidateNode` / `InvalidateAll` calls on `NodeCacheInvalidator`.
- Note: There is no separate `internal/delivery/http/handler_node_test.go`; HTTP `ListNodes` behavior is tested end-to-end in `agent_e2e_test.go`.

---

## 5. Fix Options & Trade-Off Evaluation

| Option | Description | Consistency & Tests | Performance Impact | KISS / Lock Risk | Verdict |
|---|---|---|---|---|---|
| **A. Bounded Fan-Out + Epoch-Keyed `singleflight` + Batch Preload** | Keep full `getOrBuildSnapshot`, add epoch-keyed `singleflight.Group`, fan out cache-missed nodes in `ListNodes` via `errgroup.SetLimit(min(GOMAXPROCS, 8))`, preload `allInbounds`/`allUsers`/`localOutbounds` once per `ListNodes` call. | 100% exact & synchronous; all tests pass untouched. | Reduces cold `ListNodes` I/O from `1+3N` DB + `N` disk reads to `3` DB + `1` disk read, parallelizes compile, eliminates thundering herd. Still runs full user compile on user edits. | Low risk; uses `golang.org/x/sync` already in `go.mod`; preserves leaf lock. | **Good baseline**, stronger when combined with C. |
| **B. Return Stale Cached `ExpectedConfigHash` + Async Warm-Up** | Preserve previous `ConfigHash` across invalidation, return immediately in `ListNodes`, rebuild asynchronously in background goroutine. | **FAILS** `agent_e2e_test.go:1671`, `node_service_test.go:973`, and UI immediate "待同步" badge / 5s fast-poll trigger after remote config edits. | Fastest HTTP latency on structural invalidation. | Adds goroutine lifecycle tracking (graceful shutdown) + stale-UI race window. | **REJECT** (violates synchronous consistency invariants). |
| **C. Separate Structural Hash Cache (`structuralHashes`) + User-Only Invalidation (`InvalidateUsers`)** | Cache `structuralHashes map[uint]string` separately from full `snapshots`. `resolveExpectedConfigHash` compiles **only** `structuralBytes` (`users=nil`, 0 user DB scans, 0 `BuildRemoteNodeUsers`, 0 full-user JSON marshal). User mutations + quota-exceeded call `InvalidateUsers()` (clears `snapshots`, keeps `structuralHashes` warm!); `UpdateUser` email-rename calls `InvalidateNode(inb.NodeID)` for any `modified` remote inbound from `cascadeUpdateSubRouteAllowedUsers`. | 100% byte-for-byte exact `ConfigHash` (same `CompileRemoteNodeFullToJSON(..., nil, staticClients)`), 100% preserves SSOT (`snapshots` still invalidated for Agent `HandleAgentSync`). | **Eliminates 100% of `ListNodes` recompiles after user mutations/batch edits/quota-exceeded (11/14 callers)** -> O(N) pure memory hits! On structural `InvalidateAll()`, halves compile work & eliminates `O(N×U)` user JSON serialization. | Small, clean addition to `NodeService` (remember `purgeNodeMemoryState(id)` at `node_service.go:636` deletes `structuralHashes[id]`). Requires adding `InvalidateUsers()` to `NodeCacheInvalidator` (only 1 test spy `spyNodeCacheInvalidator` in `config_service_test.go:1582`). | **HIGHEST LEVERAGE** — ideal when paired with A! |

### Recommended Design: **Hybrid (Option C + Option A)**
1. **Split structural hash cache from full user snapshot cache** in `NodeService`:
   - Add `structuralEpoch uint64` and `structuralHashes map[uint]string` (cleaned in `purgeNodeMemoryState(id)` at `node_service.go:636`).
   - `InvalidateNode(nodeID)`: increments `nodeEpochs[nodeID]`, deletes `snapshots[nodeID]` AND `structuralHashes[nodeID]`.
   - `InvalidateAll()` (structural global invalidation — `ConfigService` raw/rollback/local-outbound): increments `globalEpoch` & `structuralEpoch`, clears BOTH `snapshots` and `structuralHashes`.
   - `InvalidateUsers()` (user-only global invalidation — `UserService` + `HandleAgentSync:826`): increments `globalEpoch` and clears ONLY `snapshots` (leaving `structuralHashes` intact!).
   - In `UserService.updateUser` (`user_service.go:435`), capture `modified, err := s.cascadeUpdateSubRouteAllowedUsers(...)` and call `s.nodeCacheInv.InvalidateNode(inb.NodeID)` for each modified remote inbound (`inb.NodeID != 0`), then `s.invalidateUserCache()` (`InvalidateUsers()`).
2. **Lightweight structural-only resolution in `resolveExpectedConfigHash` / `ListNodes`**:
   - Fast path under `s.mu.RLock()`: check `s.structuralHashes[nodeID]` (or `s.snapshots[nodeID].ConfigHash`). When warm (including after any user mutation!), `ListNodes` does **0 extra DB queries, 0 disk reads, 0 compilations, 0 goroutines**.
   - On cache miss(es) in `ListNodes`:
     - Preload shared inputs **once outside `s.mu`**: `localOutbounds` (1 call to `localOutboundsProvider(ctx)` -> 1 `ConfigService.mu` lock) and `allInbounds` (1 `inboundRepo.ListAll(ctx)` grouped by `NodeID`), reusing already-fetched `&nodes[i]` (0 `GetByID`, 0 `userRepo.ListAll`).
     - Fan out missed nodes via `errgroup.Group` with `g.SetLimit(min(runtime.GOMAXPROCS(0), 8))` (bounded concurrency; goroutines return `nil` on single-node error after `slog.Warn`, preserving degraded fallback invariant).
     - Each node computes only `CompileRemoteNodeFullToJSON(nodeInbounds, outbounds, routing, dns, nil, staticClients)` -> `sha256HexBytes` -> caches into `s.structuralHashes[nodeID]` guarded by `(structuralEpoch, nodeEpochs[nodeID])`.
3. **Epoch-keyed `singleflight.Group` for both `getOrBuildSnapshot` and `getOrBuildStructuralHash`**:
   - Flight key `fmt.Sprintf("%d:%d:%d", nodeID, epoch, nodeEpoch)` — **never touched inside `s.mu`**, zero deadlock risk, automatically isolates post-invalidation callers from pre-invalidation flights!
   - Use `DoChan` + `context.WithoutCancel(ctx)` with a bounded timeout (e.g., `30s`) inside the flight while each caller `select`s on `<-ch` vs `<-ctx.Done()`, preventing one canceled HTTP request from failing a concurrent Agent heartbeat.
   - Inside `getOrBuildSnapshot`, reuse cached `structuralHashes[nodeID]` when valid (avoiding compiling `structuralBytes` twice when `ListNodes` already computed it!) and populate `structuralHashes[nodeID]` when building a full snapshot.
4. **Verification Tests to Add**:
   - `TestNodeService_ListNodes_UserInvalidationKeepsStructuralCacheWarm`: verify `InvalidateUsers()` invalidates `HandleAgentSync` full snapshot (`UsersHash`/`FullConfigHash`), while `ListNodes` triggers **0** `CompileRemoteNodeFullToJSON` calls!
   - `TestNodeService_ListNodes_EmailRenameCascadeInvalidatesAffectedRemoteNode`: verify `UserService.UpdateUser` renaming email referenced in a remote inbound's `SubRoutesJson` invalidates that node's `ExpectedConfigHash`.
   - `TestNodeService_ListNodes_ColdCacheSingleflightAndBoundedConcurrency`: counting compiler mock + concurrent `ListNodes` + `HandleAgentSync` under `CGO_ENABLED=1 mise x -- go test -race ./internal/service/...`, asserting 1 compile per node (no thundering herd) and 1 `localOutboundsProvider` call per `ListNodes`.

---

## 6. Discovered `.trellis/spec/` Paths (for `implement.jsonl` / `check.jsonl`)

- `.trellis/spec/backend/index.md`
- `.trellis/spec/backend/quality-guidelines.md` (notably §1 Concurrency Safety, §2 KISS, §11 `ConfigService.mu`, §12 `ConfigService.mu -> NodeService.mu` leaf lock & `normalizeNodeRouting` SSOT, §13 write-endpoint `RefreshSyncStatus` & `DeleteNode` memory cleanup, §14 `NodeRepository` KISS, §15 `cachedNodeSnapshot` two-level hash SSOT)
- `.trellis/spec/backend/database-guidelines.md`
- `.trellis/spec/backend/error-handling.md`
- `.trellis/spec/frontend/index.md` (reference only — no frontend changes required)
