# Fix traffic_sync WARN Spam, PANEL_HOST Binding, and freedom.domainStrategy Deprecation

## Goal

Resolve three production operational defects in `xray-panel` with minimal, KISS-compliant, well-tested changes:
1. Stop repeated `WARN` log storms from `traffic_sync.go:343` when evicting inactive users whose existing Xray connections are still draining.
2. Bind the panel HTTP server to `127.0.0.1` by default and expose configurable `PANEL_HOST` / `-host` binding to eliminate unintended public exposure of port `9000`.
3. Migrate `freedom` outbound domain resolution strategy from deprecated `settings.domainStrategy` (and unsupported `outbound.targetStrategy`) to `streamSettings.sockopt.domainStrategy` across compiler, frontend, mocks, and tests, achieving zero warnings on Xray-core 26.x while retaining CI compatibility with Xray-core `v25.1.30`.

## Requirements

### R1: Eliminate `traffic_sync.go:343` Repeated `RemoveUser` WARN Spam (Severity: High)
- **Evidence**:
  - `TrafficSyncJob.syncOnce` (`internal/delivery/cron/traffic_sync.go:159-171,267-269,294`) polls `QueryTrafficStats(ctx, true)` every 5 seconds (`main.go:202`).
  - Xray-core `AlterInbound(RemoveUserOperation)` only blocks new handshakes and does not terminate already-established TCP/WS/gRPC/mux connections. Inactive users (`!user.IsActive()` at `internal/domain/user.go:78-89` — disabled, expired, or over-quota) keep reporting `value > 0` while connections drain, causing `removeInactiveUserFromXray` (`internal/delivery/cron/traffic_sync.go:337-350`) to re-invoke `RemoveUser` every 5s across every tag in `user.GetInboundTagList()`.
  - Subsequent calls return `"User <email> not found."` (`internal/adapter/xray/xray_integration_test.go:367-372`) or `"handler not found: <tag>"` for disabled/deleted inbounds (`internal/adapter/xray/manager_test.go:122`).
  - Unlike `UserService` (`internal/service/user_service.go:88-99`), `agent.UserSyncer` (`internal/agent/user_sync.go:352-361`), and `.trellis/spec/backend/error-handling.md` §4.8, `traffic_sync.go:342-348` logs `slog.Warn` on every non-nil error and `xray.Manager.RemoveUser` (`internal/adapter/xray/manager.go:60-77`) does not short-circuit `!inbound.Enabled` or `domain.ErrNotFound`.
- **Required Changes**:
  - Export `service.IsXrayIgnorableRemoveError(err error) bool` from `internal/service/user_service.go:88-99` (preserving existing `UserService` callers).
  - In `TrafficSyncJob.removeInactiveUserFromXray` (`internal/delivery/cron/traffic_sync.go:337-350`), when `service.IsXrayIgnorableRemoveError(err)` is true, log at `slog.Debug` instead of `slog.Warn`; retain `slog.Warn` for real errors (e.g. `grpc unavailable`, timeouts, connection errors).
  - In `xray.Manager.RemoveUser` (`internal/adapter/xray/manager.go:60-77`), short-circuit and return `nil` when `inboundRepo.GetByTag` returns `inbound != nil && !inbound.Enabled` (matches compiler omission at `internal/adapter/xray/compiler.go:281`) or `errors.Is(err, domain.ErrNotFound)`.
  - Keep `GRPCClient.RemoveUser` (`internal/adapter/xray/grpc_client.go:139-165`) strict so `xray_integration_test.go:367-372` remains valid.
- **Detail Reference**: `research/traffic-sync-warn.md`.

### R2: Secure-by-Default `PANEL_HOST` / `-host` HTTP Listen Binding (Severity: High)
- **Evidence**:
  - `internal/config/config.go:12,47` defines only `ListenPort` (`-port` / `PANEL_PORT`, default `"9000"`); `internal/delivery/http/server.go:37-41` hardcodes `addr := fmt.Sprintf(":%s", port)` (dual-stack wildcard `0.0.0.0`/`[::]`).
  - `deploy/nginx-sample.conf:70-73`, `internal/delivery/http/router.go:36`, `internal/config/config.go:48,56`, and `web/vite.config.ts:21` assume loopback `127.0.0.1`, while `scripts/vps_audit.sh:224-230` flags `0.0.0.0`/`*:` listeners as high-risk exposure.
  - `deploy/install.sh:50` preserves existing `/etc/systemd/system/panel.service` on upgrade; `deploy/install.sh:87` currently prints `http://<你的服务器IP>:9000`.
- **Key Product Decision (Confirmed by User)**:
  - Default `ListenHost` MUST be **`"127.0.0.1"`** (secure-by-default loopback binding). Existing reverse-proxied deployments automatically stop exposing port `9000` publicly upon binary upgrade; direct public IP access requires explicit `PANEL_HOST=0.0.0.0` (IPv4) or `PANEL_HOST=::` (dual-stack) / `-host`.
- **Required Changes**:
  - Add `ListenHost string` to `config.Config` (`internal/config/config.go:11-27`) bound to `-host` CLI flag and `PANEL_HOST` env var with default `"127.0.0.1"` and strict `CLI Flag > ENV > Default` precedence.
  - Add `(c *Config) ListenAddr() string` using `net.JoinHostPort` with `strings.TrimSpace` and outer IPv6 bracket stripping (`"[::1]"` -> `"::1"` -> `"[::1]:9000"`); do not reject hostnames like `"localhost"` with `net.ParseIP`.
  - Update `deliveryHTTP.NewServer` (`internal/delivery/http/server.go:37-41`), its call site in `main.go:201`, startup logs in `main.go:42-47` (include `host`/`addr`), and all 5 calls in `internal/delivery/http/server_test.go:36,90,130,222,253`.
  - Update `deploy/panel.service:17`, `deploy/install.sh:50-87` (reflect `127.0.0.1:9000` default and document reverse proxy or `PANEL_HOST=0.0.0.0` override), and `README.md:73,78-90,195-198`.
- **Detail Reference**: `research/panel-host-binding.md`.

### R3: Migrate `freedom` Domain Strategy to `streamSettings.sockopt.domainStrategy` (Severity: Medium)
- **Evidence**:
  - Verified directly on `./temp/xray.exe` (Xray `26.10.31`) and cross-checked against CI `XRAY_VER="v25.1.30"` (`.github/workflows/ci.yml:25`):
    - `freedom.settings.domainStrategy` emits deprecation warning and auto-migrates to `sockopt.domainStrategy`.
    - `freedom` with top-level `outbound.targetStrategy` emits unsupported warning and auto-migrates to `sockopt.domainStrategy`.
    - Placing strategy in `streamSettings.sockopt.domainStrategy` (and omitting `settings.domainStrategy` and `outbound.targetStrategy` on `freedom`) passes `xray run -test` with **0 warnings** across all `AsIs` / `UseIP*` / `ForceIP*` / `UseIPv4v6` / `ForceIPv6v4` values and remains compatible with `v25.1.30`.
  - Frontend `web/src/views/outbounds/types.ts:330-333` writes `settings.domainStrategy`, `:438-457` omits `sockopt.domainStrategy`, `:633` reads summary only from `settingsJson`; `web/src/mock/storage.ts:241-248` uses legacy `settingsJson.domainStrategy`; `internal/adapter/xray/compiler.go:666-742` passes legacy `freedom` fields through unchanged.
- **Required Changes**:
  - **Backend Compiler (`internal/adapter/xray/compiler.go:666-742`)**: When `strings.EqualFold(ob.Protocol, "freedom")`:
    - Parse `settings` JSON; if `domainStrategy` exists, extract its trimmed string value and delete the key (preserving any other fields such as `redirect` or `userLevel`; marshal back to `"{}"` if empty).
    - Extract trimmed `ob.TargetStrategy` and clear `TargetStrategy` (`""`) on the compiled `XrayOutbound`.
    - Resolve effective strategy with precedence: existing non-empty `streamSettings.sockopt.domainStrategy` > legacy `settings.domainStrategy` > legacy `ob.TargetStrategy`. If non-empty and `streamSettings.Sockopt.DomainStrategy == ""`, materialize `streamSettings.Sockopt.DomainStrategy`. If no strategy was configured anywhere (e.g., default minimal `{"tag":"direct","protocol":"freedom"}`), leave `streamSettings` untouched (`nil`).
    - Transparently auto-heals both Master on-disk `config.json` (on startup `main.go:136` `RecompileAndApply`) and remote SQLite `nodes.outbounds_json` (via `ConfigHash` change triggering agent pull).
  - **Frontend (`web/src/views/outbounds/` & `web/src/mock/storage.ts`)**:
    - `web/src/views/outbounds/types.ts`: `populateOutboundForm` (`:212-229`) reads `str.sockopt?.domainStrategy || s.domainStrategy || (ob.targetStrategy && ob.targetStrategy !== 'AsIs' ? ob.targetStrategy : '') || 'UseIPv4'`; `buildSettingsJSON` (`:330-333`) returns `'{}'` for `freedom`; `buildStreamSettingsJSON` (`:438-457`) sets `sockopt.domainStrategy = form.freedomDomainStrategy || 'UseIPv4'` for `freedom`; `formatSettingsSummary` (`:626-666`) reads `getOutboundStreamInfo(ob).sockopt?.domainStrategy || s.domainStrategy`.
    - `web/src/views/outbounds/components/OutboundFormDrawer.vue:48-76`: align label/hint to `sockopt.domainStrategy`.
    - `web/src/views/outbounds/components/OutboundDetailDrawer.vue:36-41,248-253`: display `freedom`'s `streamSettings.sockopt.domainStrategy` in structured detail view.
    - `web/src/mock/storage.ts:241-248`: move mock `direct` outbound strategy from `settingsJson` to `streamSettings.sockopt.domainStrategy`.
    - Rebuild `web/dist` via `cd web && mise x -- npm run build`.
  - **Tests**: Update `internal/adapter/xray/compiler_test.go:1954-1999,2215-2219` and add regression tests verifying 0 Xray deprecation/migration warnings on `freedom` while preserving non-freedom `targetStrategy`, `routing.domainStrategy`, and `dns.queryStrategy`.
- **Detail Reference**: `research/freedom-domain-strategy.md`.

## Out of Scope

- Adding an in-memory eviction suppression map / cross-layer invalidation hook in `TrafficSyncJob` (rejected under KISS; zero-state `IsXrayIgnorableRemoveError` + disabled/missing inbound short-circuit eliminates all WARN spam without stale-cache risks).
- Modifying `GRPCClient.RemoveUser` error semantics.
- Modifying `routing.domainStrategy`, `dns.queryStrategy`, or non-freedom proxy `outbound.targetStrategy` (`trojan`, `vless`, `vmess`, `shadowsocks`, `socks`, `http`, `wireguard`).
- Writing standalone SQLite schema migrations (compiler normalization auto-heals Master `config.json` and remote `nodes.outbounds_json` runtime output).
- Modifying unrelated pre-existing dirty `.trellis/` / `.agent/` files in the git working tree.

## Acceptance Criteria

- [ ] **AC-R1.1**: Multi-tick `TrafficSyncJob` test simulating an inactive user with draining traffic and Xray returning `"User <email> not found."` and `"handler not found: <tag>"` emits **0 `WARN`** logs (logged at `Debug` only).
- [ ] **AC-R1.2**: `TrafficSyncJob` test simulating a real gRPC failure (e.g. `"grpc unavailable"`) still emits `WARN`.
- [ ] **AC-R1.3**: `xray.Manager.RemoveUser` returns `nil` without invoking gRPC when the inbound is disabled (`!inbound.Enabled`) or deleted (`domain.ErrNotFound`), while `internal/adapter/xray/xray_integration_test.go` passes unchanged.
- [ ] **AC-R2.1**: `config.Load` defaults `ListenHost` to `"127.0.0.1"`, supports `PANEL_HOST` env override and `-host` CLI flag override (`Flag > ENV > Default`), and `ListenAddr()` formats `"127.0.0.1"`, `"0.0.0.0"`, `"::1"`, `"[::1]"`, `"::"`, `"localhost"`, `""`, and whitespace-padded values via `net.JoinHostPort`.
- [ ] **AC-R2.2**: `deliveryHTTP.NewServer` binds the configured host/port, fails fast on bind conflict/invalid address, and `main.go` logs the effective listen host/address at startup.
- [ ] **AC-R2.3**: `deploy/panel.service`, `deploy/install.sh`, and `README.md` accurately document the `"127.0.0.1"` default and `PANEL_HOST=0.0.0.0` / `::` override.
- [ ] **AC-R3.1**: `XrayCompiler.CompileToJSON` and `CompileRemoteNodeFullToJSON` migrate legacy `freedom` `settings.domainStrategy` (preserving unrelated `settings` keys like `redirect`) and `freedom` `targetStrategy` into `streamSettings.sockopt.domainStrategy`, clearing `settings.domainStrategy` and `outbound.targetStrategy`, and producing **0 warnings** under `xray run -test` (Xray 26.x) while remaining valid on CI `v25.1.30`.
- [ ] **AC-R3.2**: Default auto-added `{"tag":"direct","protocol":"freedom"}`, non-freedom proxy `targetStrategy` (`trojan`, etc.), `routing.domainStrategy`, and `dns.queryStrategy` remain unchanged.
- [ ] **AC-R3.3**: Frontend `web/src/views/outbounds/` and `web/src/mock/storage.ts` write/read/display `freedom` strategy under `streamSettings.sockopt.domainStrategy` (with legacy fallback on read), write `'{}'` to `settingsJson`, and `web/dist` is rebuilt cleanly.
- [ ] **AC-Gate**: All project quality gates pass: `mise x -- go test ./...`, `mise x -- go vet ./...`, `mise x -- go build .`, and `cd web && mise x -- npm run build`.
