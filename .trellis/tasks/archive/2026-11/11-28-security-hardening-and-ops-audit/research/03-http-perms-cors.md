# Audit Verification Report: Findings #4, #5a, and #5b (HTTP Rate Limiting, Config File Permissions, CORS)

> **Scope**: Read-only verification of Audit Findings #4 (`/api/agent/*` rate limiting & auth SQLite load), #5a (`config.json` & `.bak` file permissions on Agent and Master + `xray.service` user compatibility), and #5b (global `Access-Control-Allow-Origin: *` CORS policy).

---

## Executive Summary

| Finding | Verdict | Severity | Primary Anchor(s) | Key Nuance / Compatibility Constraint |
|---|---|---|---|---|
| **#4** `/api/agent/*` lacks rate limiting & hits SQLite per request | **CONFIRMED** | High | `internal/delivery/http/router.go:86-93`, `internal/service/node_service.go:665-683`, `internal/adapter/repository/sqlite_db.go:37-38` | `sqlDB.SetMaxOpenConns(1)` serializes all SQLite traffic. IP limiter alone still permits `N * limit` SQLite queries on random forged Bearer tokens unless paired with an in-memory valid-token cache (or auth-fail penalty). Must preserve E2E burst traffic (`~13` burst requests from `""`/`127.0.0.1` in tests) & multi-agent NAT. |
| **#5a** `config.json` (and Master `.bak`) written as `0644` | **CONFIRMED** (both Agent & Master) | High | `internal/agent/config_manager.go:142,155,339,374`, `internal/adapter/xray/config_parser.go:140,163` | **CRITICAL**: Production `xray.service` runs as non-root `User=xray, Group=xray` (or XTLS default `User=nobody`), while `panel` & `xray-agent` run as `root:root`. Blindly writing `0600 root:root` **WILL break `xray.service` (`permission denied`)**. Must resolve `xray.service` user/group and write `0640 root:<xray-group>` (or `0600 root:root` only when `xray` runs as `root`), while **always** setting `.bak` and temp files to `0600` (and `0640` / `0600` before `Rename`). |
| **#5b** Global `Access-Control-Allow-Origin: *` on all routes | **CONFIRMED** | Medium | `internal/delivery/http/router.go:42-53` | Production SPA is embedded (`embedded.go:8-17`) and served same-origin with relative `baseURL: '/api'` (`web/src/api/index.ts:4-5`); dev uses Vite proxy (`web/vite.config.ts:17-24`); `/sub` and `/api/agent/*` are consumed by non-browser clients. Wildcard `*` is unnecessary and exposes `127.0.0.1:9000` / LAN panel responses to cross-origin browser reads. |

---

## Finding #4: `/api/agent/*` Unthrottled Public Endpoints & SQLite Auth Amplification

### 1. Verified Facts (`file:line`)
- **Router comparison (`internal/delivery/http/router.go:63-93`)**:
  - Subscription endpoints (`/sub/:token`, `/sub`, `/api/sub/:token`, `/api/sub`) use `subLimiter := middleware.NewRateLimiter("60-M")` (`router.go:64,67-68,75-76`).
  - Login endpoint (`POST /api/auth/login`) uses `loginLimiter := middleware.NewRateLimiter("5-M")` (`router.go:73-74`).
  - Ticket portal claim (`POST /api/portal/claim`) uses both `portalGlobalLimiter := middleware.NewGlobalRateLimiter("120-M", "global_portal_claim")` and `portalIPLimiter := middleware.NewRateLimiter("20-M")` (`router.go:80-82`).
  - Remote agent group (`POST /api/agent/sync`, `POST /api/agent/commands/:id/result`) registers ONLY `agentGroup.Use(handlers.AgentAuth)` (`router.go:86-93`), with **no IP or global rate limiter**.
- **Existing RateLimiter implementation (`internal/delivery/http/middleware/limiter.go:139-317`)**:
  - `NewRateLimiter(rateFormatted)` (`limiter.go:288-302`) wraps `shardedIPRateLimiter` (`16` FNV-1a shards, `maxShardEntries = 4096` per shard = 65,536 total IPs max, `limiterEntryTTL = 10 * time.Minute`).
  - Eviction: lazy TTL sweep every 256 calls per shard when `len(shard.limiters) > 50` (`limiter.go:203-206`), plus oldest-entry eviction when reaching `maxShardEntries` (`limiter.go:213-218`). Bounded memory, zero background goroutine leaks.
  - `parseRate` (`limiter.go:225-248`): `"N-M"` configures `rate.NewLimiter(N/60.0, N)` (burst = `N`, refill = `N/60` req/s).
  - `GetRealClientIP` (`limiter.go:254-286`): honors `CF-Connecting-IP` -> `X-Real-IP` -> `X-Forwarded-For` ONLY when `RemoteAddr` is empty or in `trustedProxyNets` (default `127.0.0.1/8`, `::1/128`); otherwise uses raw socket IP, preventing header spoofing.
- **Agent Authentication Path (`internal/delivery/http/middleware_agent.go:17-51`, `internal/service/node_service.go:665-683`, `internal/adapter/repository/node_repo.go:159-169`)**:
  - `AgentAuth` rejects missing/malformed `Authorization: Bearer <token>` headers in-memory (`middleware_agent.go:23-32`).
  - For any syntactically valid `Bearer <anything>`, `AgentAuth` calls `nodeSvc.AuthenticateAgent(ctx, token)` (`middleware_agent.go:34`).
  - `AuthenticateAgent` (`node_service.go:665-683`) computes `HashNodeToken(token)` (SHA-256) and calls `s.nodeRepo.GetByTokenHash(ctx, hash)` **on every request** — there is **no** in-memory token cache (positive or negative).
  - `GORMNodeRepository.GetByTokenHash` (`node_repo.go:159-169`) executes `SELECT ... WHERE token_hash = ? LIMIT 1` (`token_hash` has `uniqueIndex`, `internal/domain/node.go:112`).
- **SQLite Contention Amplification (`internal/adapter/repository/sqlite_db.go:27-38`)**:
  - `InitSQLite` sets `sqlDB.SetMaxOpenConns(1)` and `sqlDB.SetMaxIdleConns(1)` (`sqlite_db.go:37-38`).
  - Consequently, every unauthenticated `POST /api/agent/sync` or `POST /api/agent/commands/:id/result` with a forged `Bearer` token competes for the **single** database connection against admin APIs, `TrafficSyncJob` (5s tick, `main.go:204`), subscription exports, and legitimate agent heartbeats.

### 2. Traffic & Test Compatibility Constraints
- **Legitimate Agent Traffic**:
  - Default heartbeat interval is `60s` (`cmd/agent/main.go:47`, `internal/agent/runner.go:18`), configurable down to e.g. `1s` in tests (`internal/agent/runner_test.go:243`).
  - `POST /api/agent/commands/:id/result` is sent asynchronously only upon admin-triggered `log_tail` or `geodata_update` commands (`internal/agent/runner.go:658-673`).
  - **Multi-agent NAT scenario**: If e.g. 20–50 agents share a single NAT egress IP (or corporate/CDN proxy without forwarded headers), steady rate is 20–50 req/min (`< 1 req/s`), with synchronized startup bursts up to `N` requests.
- **Existing Tests**:
  - `internal/delivery/http/handler_agent_test.go:180-295`: `TestNodeAndAgentHTTP_EndToEnd` shares a single `router` and `doJSONReq` (`RemoteAddr == ""`, which hashes to a single bucket `""`). It executes ~13 `/api/agent/sync` requests back-to-back in milliseconds, including 6 concurrent goroutines (`lines 249-266`), plus `TestNodeCommandsHTTP_OwnershipAuthAndLifecycle` (`lines 386+`).
  - `internal/delivery/http/agent_e2e_test.go`: each test function (`lines 199, 611, 1013, 1501, 2126`) initializes a fresh `SetupRouter` and makes ~3–10 requests via `httptest.NewServer` (`127.0.0.1`).

### 3. Remediation Design Recommendations
1. **Layer 1 — Per-IP Rate Limiter on `agentGroup` (before `AgentAuth`)**:
   - Add `agentLimiter := middleware.NewRateLimiter("120-M")` (or `"180-M"`) before `handlers.AgentAuth` in `internal/delivery/http/router.go:87-88`.
   - `"120-M"` gives burst=120 and steady=2 req/s per IP:
     - **0 impact** on `handler_agent_test.go` (~13 burst requests) and `agent_e2e_test.go`.
     - **0 impact** on up to ~100 NATed agents at 60s sync intervals, even during simultaneous restarts.
     - Reuses `middleware.NewRateLimiter` with zero new dependencies.
2. **Layer 2 — In-Memory Auth Cache in `NodeService.AuthenticateAgent` (Critical against random-token DoS)**:
   - **Why a `tokenHash`-keyed negative cache is insufficient**: An attacker forging random tokens (`Bearer <random1>`, `Bearer <random2>`, ...) generates 100% cache misses in a `tokenHash`-keyed negative cache and still hits SQLite up to `120 * attacker_IPs` req/min.
   - **Recommended approach — Valid-Token Snapshot Map + Short TTL / Event Invalidation**:
     - `NodeService` already holds per-node state in memory (`mu sync.RWMutex`, `snapshots`, `nodeEpochs`, `node_service.go:148-156`) and panels manage a small number of nodes (typically 1–100).
     - Maintain `authCache map[string]cachedNodeAuth` (`tokenHash -> {ID, Enabled}`) with `authCacheLoadedAt time.Time` (TTL e.g. `15s`–`30s`) protected by `s.mu` (or a dedicated `authMu sync.RWMutex`), refreshed via `s.nodeRepo.ListAll(ctx)` (coalesced under lock/singleflight).
     - **Immediate invalidation** (set `authCacheDirty = true` or update entry directly) in `CreateNode`, `UpdateNode`, `RotateToken`, and `DeleteNode` (`node_service.go:380-663`) so token rotation, node disabling (`Enabled=false` -> `403`), and deletion (`401`) take effect **instantaneously** with zero staleness.
     - **Result**: Both valid polling agents AND forged/random Bearer token floods resolve in `O(1)` memory with **zero SQLite queries** (falling back to DB refresh at most once per TTL or when invalidated).
     - *Optional defense-in-depth*: If someone still prefers DB-per-unknown-hash (e.g., to pass tests that call `nodeRepo.Create` directly without `NodeService`, though currently none call `AuthenticateAgent` that way — verified via `rg "nodeRepo\.Create"`), pair a positive cache (`tokenHash -> node`) with a strict **per-IP auth-failure limiter** (e.g., `10-M` triggered only on `401` inside `AgentAuth`, returning `429` before `AuthenticateAgent` on repeat invalid tokens from that IP) AND/OR negative cache. Even better: a TTL-bounded `ListAll` cache with a 1-second miss-refresh cooldown handles both direct DB inserts in tests and random-token floods!

---

## Finding #5a: `config.json` & `.bak` File Permissions (`0644` Exposes Secrets)

### 1. Verified Facts (`file:line`)
- **Agent config writer (`internal/agent/config_manager.go`)**:
  - `validateAndWriteLocked` (`line 142`): writes temporary config file (`config.tmp.json`) with **`0o644`** (`writeFileAtomicSync(tmpPath, []byte(configJSON), 0o644)`) **before** running `xray run -test -c <tmpPath>` (`line 146`) and `os.Rename(tmpPath, m.cfg.ConfigPath)` (`line 165`).
  - `validateAndWriteLocked` (`line 155`): writes backup `config.json.bak` with **`0o600`** (`writeFileAtomicSync(bakPath, existing, 0o600)`).
  - `rollbackLocked` (`line 339`): restores `config.json` from `.bak` with **`0o644`** (`writeFileAtomicSync(m.cfg.ConfigPath, bakData, 0o644)`).
  - `writeFileAtomicSync` (`lines 358-375`): explicitly calls `os.Chmod(path, perm)` (`line 374`), overwriting any prior stricter mode (`0640`/`0600`) back to `0644` on every apply/persist/rollback.
  - Contrast with other Agent state files: `quota_store.go:176` (`0o600`), `spool.go:94` (`0o600`), `deploy/install-agent.sh:107` (`agent.env` `0600`), `internal/service/node_service.go:775` (`agent.env` `0600`).
  - Note: `internal/agent/geodata_updater.go:180,195,225` and `internal/pkg/geodata/downloader.go:105,133` use `0o644` for `geoip.dat` / `geosite.dat`; these are public GeoIP/GeoSite routing rules (non-secret) that non-root `xray` must read, so `0644` there is appropriate.
- **Master config writer (`internal/adapter/xray/config_parser.go` & `internal/service/config_service.go`)**:
  - `ConfigService` delegates all `config.json` writes (`config_service.go:176,282`) and `adapter/xray/manager.go:93` delegates to `(*xray.ConfigManager).WriteConfig` (`internal/adapter/xray/config_parser.go:115-170`).
  - `ConfigManager.WriteConfig` (`config_parser.go:140`): writes `config.json.bak` with **`0644`** (`_ = os.WriteFile(backupPath, oldRaw, 0644)`) — **even the `.bak` on Master is world-readable!**
  - `ConfigManager.WriteConfig` (`config_parser.go:144,163`): creates temp file via `os.CreateTemp(dir, ".xray_config_*.tmp")` (default `0600`), then explicitly weakens it to **`0644`** (`_ = os.Chmod(tmpPath, 0644)`) at `line 163` before `os.Rename(tmpPath, c.configPath)` (`line 164`).
  - `ConfigManager.ValidateConfig` (`config_parser.go:83`): creates temp validation file via `os.CreateTemp("", "xray_test_*.json")` in OS temp dir (mode `0600` on Linux, safe if `xray` runs as `root` or `panel` executes `xray -test` as `root`).
- **Sensitive Contents Confirmed**:
  - Both Master and Agent `config.json` contain REALITY `privateKey`, relay outbound credentials (UUIDs/passwords), Shadowsocks keys, and all active user UUIDs/passwords. Any local unprivileged user on the host can read `/usr/local/etc/xray/config.json` (and Master's `config.json.bak`) under `0644`.

### 2. CRITICAL COMPATIBILITY ANALYSIS (`xray.service` Non-Root Execution)
- **Service Execution Identities (verified from repo + live-fact #19)**:
  - Master `panel.service`: `User=root` (`deploy/panel.service:9`, `deploy/install.sh:61`).
  - Agent `xray-agent.service`: no `User=` specified -> runs as `root` (`deploy/install-agent.sh:121-126`, `internal/service/node_service.go:783-788`).
  - Local/Remote `xray.service`: installed externally (`README.md:136`, `deploy/install-agent.sh:70`). Verified on production `vps-jp` (board #19):
    - `xray.service` runs as **`User=xray`, `Group=xray`** (and XTLS's official `install-release.sh` defaults to **`User=nobody`**).
    - `/usr/local/etc/xray/config.json` is currently `0644 root:root`.
- **Failure Mode of Naive Fix**:
  - If `WriteConfig` (Master) or `ConfigManager.Apply`/`Persist`/`rollbackLocked` (Agent) blindly sets `config.json` to `0600 root:root`:
    - `xray.service` (running as `xray` or `nobody`) gets **`open /usr/local/etc/xray/config.json: permission denied`** on `systemctl restart xray` / `reload-or-restart xray`!
    - Note: On `xray-agent`, `xray run -test -c tmpPath` runs inside `xray-agent` (as `root`), so the pre-write `xray -test` would **pass**, then `os.Rename` puts `0600 root:root` in place, then `systemctl reload-or-restart xray` fails (or on Master `xray.service` crashes on restart)!

### 3. Safe Remediation Matrix & Recommended Design
1. **`.bak` files & temp validation files — ALWAYS `0600 root:root`**:
   - Neither `config.json.bak` nor `config.tmp.json` (during `xray -test` executed by `root`) is ever read by the unprivileged `xray.service` daemon!
   - Fix `internal/adapter/xray/config_parser.go:140` (`0644` -> `0600`) and `internal/agent/config_manager.go:142` (`0o644` -> `0o600` during `xray run -test`, then adjust mode/group right before `os.Rename` if needed).
2. **Production `config.json` — Dynamic Runtime Identity Resolution (Linux-only helper via `//go:build linux` or `runtime.GOOS == "linux"`):**:
   - Resolve target `(uid, gid, mode)` for `configPath` before finalizing the temp file (before `os.Rename`):
     - **Step 1 (Existing file non-root ownership check)**: `os.Stat(configPath)` -> if file exists and its `Uid != 0` or `Gid != 0` (e.g., admin intentionally `chown`ed it to `root:xray` or `xray:xray`), record that `(uid, gid)`.
     - **Step 2 (Query systemd unit `serviceName`)**: When running as `root` (`os.Geteuid() == 0`) on Linux, query `systemctl show -p User -p Group --value <serviceName>` (can be cached or fast-pathed; note `serviceName` is already configured on both Master `cfg.ServiceName` / `SystemdSupervisor` and Agent `ConfigManagerConfig.ServiceName`!).
       - Note: Master `xray.NewConfigManager(cfg.XrayConfigPath, cfg.XrayBinPath)` (`main.go:77`) currently does NOT receive `cfg.ServiceName` (`"xray"`), so pass `serviceName` (default `"xray"`) to `xray.NewConfigManager` (via `WithServiceName` or optional parameter so existing callers/tests don't break!).
     - **Step 3 (Ownership & Mode Decision)**:
       - **Case A: `xray.service` resolved to non-root user `<U>` (e.g., `xray` or `nobody`)**:
         - Resolve target `GID`: if `Group` is non-empty, `user.LookupGroup(group)` -> `gid`; else `user.Lookup(user)` -> primary `u.Gid` (e.g., `xray` -> `xray`, `nobody` -> `nogroup`/`nobody`).
         - Set file ownership to **`root:<gid>`** (`os.Chown(tmpPath, 0, gid)`) and mode to **`0o640`** (`rw-r-----`).
         - *Why `0640 root:<xray-gid>` over `0600 <xray-uid>:<xray-gid>`?* `0640 root:<gid>` prevents a compromised `xray` process from modifying `config.json` on disk (only `root` can write), while letting `xray` read it and blocking all other local users (`0`).
         - *Special note on `User=nobody`*: On Debian/Ubuntu, `nobody`'s primary group is `nogroup`. Other unrelated daemons using `nobody` could read `0640 root:nogroup`, whereas `0600 nobody:nogroup` ALSO lets `nobody` read it. Either way, unprivileged shell users (UID >= 1000) cannot read `0640 root:nogroup`! Still, `0640 root:<gid>` is standard and safe against normal local users; if the existing file was `0600 <xray-uid>:<xray-gid>`, preserving `uid` with `0600` or `0640 root:<gid>` both work.
       - **Case B: `systemctl show` succeeded AND `User=` is empty or `"root"`**:
         - `xray.service` runs as `root` -> write **`0o600`** owned by `root:root`.
       - **Case C: Fallback when `systemctl` is unavailable (e.g. non-systemd container / unit test) or user lookup fails**:
         - If `os.Geteuid() != 0` (non-root test/dev) or non-Linux (Windows): write **`0o600`** (no `chown`).
         - If `os.Geteuid() == 0` and existing `config.json` has `Uid != 0` or `Gid != 0`: preserve `(uid, gid)` with `0o640` (or `0o600` if `Uid != 0 && Gid == 0`).
         - If `os.Geteuid() == 0`, `systemctl` failed, and no non-root owner on existing file: check `user.Lookup("xray")` as heuristic? Caution: if `xray.service` actually runs as `nobody` in a container without `systemctl`, `0600 root:root` would break it; only if `systemctl` is completely absent AND `configPath` already existed as `0644 root:root` would that ambiguity arise. Documenting this fallback clearly (e.g., if `systemctl` fails while running as root and `configPath` exists with `0644`, check `xray` / `nobody` or log a warning if `0600` fallback is used) avoids silent breakage.
   - **Step 4 — Check `config_manager_test.go` and `config_manager_test.go` (adapter)**:
     - On Linux/Windows tests running as non-root (or `euid != 0`), tests run `0o600` cleanly. Add dedicated unit tests verifying `.bak` is `0o600`, `tmpPath` is `0o600` during test, and `config.json` receives `0o600` (when root/non-root without xray group) or `0o640` when target group is resolved (mocking/abstracting the resolver function so tests don't require real `systemd` or `root`!).
   - **Also check `deploy/install.sh` & `deploy/install-agent.sh`?**:
     - Neither script writes `/usr/local/etc/xray/config.json` directly, though `panel` / `xray-agent` will fix permissions automatically on the next config write/sync/startup (`configSvc.RecompileAndApply` runs at Master startup `main.go:138`).

---

## Finding #5b: Global `Access-Control-Allow-Origin: *` CORS Policy

### 1. Verified Facts (`file:line`)
- **Router middleware (`internal/delivery/http/router.go:42-53`)**:
  - `SetupRouter` installs an unconditional global CORS middleware (`r.Use(...)` at `line 43`) before all route groups:
    - `Access-Control-Allow-Origin: *` (`line 44`)
    - `Access-Control-Allow-Headers: Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With, X-Request-ID` (`line 45`)
    - `Access-Control-Allow-Methods: POST, OPTIONS, GET, PUT, DELETE` (`line 46`)
    - `OPTIONS` returns `204` (`lines 48-51`).
  - This covers ALL endpoints: `/api/*` admin JWT routes (`router.go:96-199`), `/api/auth/login` (`line 74`), `/api/portal/claim` (`line 82`), `/api/agent/*` (`lines 86-93`), `/sub*` (`lines 67-68,75-76`), and static SPA assets (`lines 203-242`).
- **Frontend & Client Architecture (Confirmed Same-Origin / Non-Browser)**:
  - **Production SPA**: `embedded.go:8-17` embeds `web/dist` into the `panel` binary, served via `r.NoRoute` (`router.go:203-242`) from the exact same origin as `/api/*`.
  - **Axios client (`web/src/api/index.ts:4-5`)**: uses relative `baseURL: '/api'` (same-origin).
  - **Portal (`web/src/views/PortalClaimView.vue:380`)**: calls `api.post('/portal/claim', { code })` via the same relative `/api` client.
  - **Dev server (`web/vite.config.ts:17-24`)**: proxies `/api` to `http://127.0.0.1:9000` (`changeOrigin: true`), so browser requests in dev are also same-origin (`http://localhost:5173/api/...`).
  - **Subscriptions (`/sub*`) & Agents (`/api/agent/*`)**: consumed by non-browser proxy clients (`v2rayN`, Clash/Mihomo, Sing-Box, `curl`) and Go `http.Client` (`internal/agent/client.go`), neither of which uses browser CORS.
- **`PUBLIC_URL` (`internal/config/config.go:24,65`)**:
  - Defaults to `"http://127.0.0.1:9000"` and is currently only passed to `telegram.NewBotHandler(..., cfg.PublicURL)` (`main.go:157`).
- **`SetupRouter` Call Sites**:
  - `main.go:197` plus 8 test files (`router_test.go:31`, `router_spa_test.go:21`, `router_protection_test.go:94`, `handler_agent_test.go:70`, `handler_reality_test.go:94`, `handler_ticket_test.go:73,163`, `handler_user_test.go:75`, `agent_e2e_test.go:199,611,1013,1501,2126`).

### 2. Security Impact
- Although admin endpoints use `Authorization: Bearer <jwt>` (not cookies) and `Access-Control-Allow-Credentials` is not set, `Access-Control-Allow-Origin: *` still weakens browser Same-Origin Policy (SOP):
  - Any third-party webpage visited by an operator can issue cross-origin `fetch()` requests to `http://127.0.0.1:9000/api/...` (default panel bind `config.go:50,56`) or a LAN panel IP and **read response bodies** (e.g., `/api/portal/claim`, `/sub/:token` if token leaked/guessed, error responses, or authenticated endpoints if a token is supplied).
  - Removing `*` eliminates arbitrary cross-origin response reading without affecting any legitimate workflow.

### 3. Remediation Design Recommendations
1. **Default Strict Same-Origin (No `Access-Control-Allow-Origin` header by default)**:
   - Remove unconditional `Access-Control-Allow-Origin: *` from `SetupRouter` (`router.go:44`).
   - Same-origin production SPA, Vite dev proxy, `/sub*` proxy clients, and `xray-agent` all continue working with **zero configuration**.
2. **Optional Explicit Origin Allowlist (`PANEL_CORS_ORIGINS` / `-cors-origins`)**:
   - Add `CORSOrigins []string` (or `string` comma-separated from `PANEL_CORS_ORIGINS` / `--cors-origins` in `internal/config/config.go`, default empty) for deployments hosting a separate frontend origin.
   - To preserve backwards compatibility with the 8 existing test call sites of `SetupRouter(handlers, jwtSecret, staticFS)` (`router.go:33`), either:
     - Add an optional `CORSOrigins []string` field on `Handlers` (`router.go:13-31`) — zero signature change across all 8 test files! — OR add `SetupRouterWithOptions(...)` while keeping `SetupRouter` delegating with default strict same-origin.
   - When `Origin` header is present:
     - Normalize `origin` (`scheme://host[:port]`, reject `*`).
     - Only if `origin` is in the configured allowlist: set `Access-Control-Allow-Origin: <exact matched origin>`, `Vary: Origin`, `Access-Control-Allow-Headers`, `Access-Control-Allow-Methods`.
     - If `Origin` is absent or not allowlisted: do NOT set `Access-Control-Allow-Origin`; for `OPTIONS` preflight with a disallowed `Origin`, return `403 Forbidden` (or `204` without `ACAO` so browsers block the preflight).
   - **Do NOT auto-allow `PUBLIC_URL` if it equals the default `http://127.0.0.1:9000`**, because any malicious website could spoof a request from `http://127.0.0.1:9000`? Wait: browsers cannot spoof `Origin`, so `Origin: http://127.0.0.1:9000` would only come from `127.0.0.1:9000` (which is already same-origin when accessing `127.0.0.1:9000`!). However, keeping CORS default-off unless `PANEL_CORS_ORIGINS` is explicitly set is simpler, follows least privilege, and avoids confusion when the panel is behind Nginx HTTPS while `PUBLIC_URL` was left at default.

---

## Discovered `.trellis/spec/` Paths (for `implement.jsonl` / `check.jsonl`)

- `.trellis/spec/backend/index.md`
- `.trellis/spec/backend/directory-structure.md`
- `.trellis/spec/backend/database-guidelines.md`
- `.trellis/spec/backend/error-handling.md`
- `.trellis/spec/backend/quality-guidelines.md`
- `.trellis/spec/backend/logging-guidelines.md`
- `.trellis/spec/frontend/index.md`
- `.trellis/spec/frontend/api-and-dataflow.md`
- `.trellis/spec/guides/review-3pass-guide.md`
- `.trellis/spec/guides/cross-layer-thinking-guide.md`
