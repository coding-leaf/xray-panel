# Implementation Plan: Fix traffic_sync WARN Spam, PANEL_HOST Binding, and freedom.domainStrategy Deprecation

## Ordered Execution Checklist (3 Parallelizable Tracks + Integration)

All tracks follow **Fail-Repro First** (write failing reproduction test before/alongside production fix, verify it fails before fix and passes after).

### Track 1 — `traffic_sync.go:343` WARN Spam (Backend)
1. **Fail-Repro First Tests**:
   - `internal/delivery/cron/traffic_sync_test.go`: add custom `slog.Handler` capture test simulating 3 consecutive `syncOnce` ticks where an inactive user emits non-zero stats and `RemoveUser` returns `"rpc error: code = Unknown desc = User disabled@example.com not found."` and `"handler not found: deleted-in"` (assert 0 `WARN` logs), plus a case returning `"grpc unavailable"` (assert `WARN` is still emitted).
   - `internal/adapter/xray/manager_test.go`: add tests for `Manager.RemoveUser` when `inbound.Enabled == false` and when `inboundRepo.GetByTag` returns `domain.ErrNotFound` (assert `nil` return and zero gRPC calls).
2. **Implementation**:
   - `internal/service/user_service.go`: export `IsXrayIgnorableRemoveError` and update internal references (and `internal/service/user_service_test.go` if needed).
   - `internal/delivery/cron/traffic_sync.go`: classify `RemoveUser` errors via `service.IsXrayIgnorableRemoveError` -> `slog.Debug`; keep `slog.Warn` for genuine errors.
   - `internal/adapter/xray/manager.go`: short-circuit `domain.ErrNotFound` and `!inbound.Enabled` to `return nil` in `Manager.RemoveUser`.
3. **Track Verification**:
   - `mise x -- go test -v ./internal/delivery/cron/... ./internal/adapter/xray/... ./internal/service/...`

### Track 2 — `PANEL_HOST` / `-host` Binding (Backend + Deploy + Docs)
1. **Fail-Repro First Tests**:
   - `internal/config/config_test.go`: test default `ListenHost == "127.0.0.1"`, `PANEL_HOST` env override, `-host` CLI override (`Flag > ENV > Default`), and `ListenAddr()` formatting for `""`, `"127.0.0.1"`, `"0.0.0.0"`, `"::1"`, `"[::1]"`, `"::"`, `"localhost"`, and whitespace-padded inputs.
   - `internal/delivery/http/server_test.go`: update 5 existing `NewServer` call sites to pass host, add explicit host-binding test (`"127.0.0.1"`, IPv6 `[::1]` formatting check, and bind-error verification).
2. **Implementation**:
   - `internal/config/config.go`: add `ListenHost string`, `-host` / `PANEL_HOST` (default `"127.0.0.1"`), and `ListenAddr() string` using `net.JoinHostPort` + trim + bracket normalization.
   - `internal/delivery/http/server.go`: change `NewServer(host, port string, ...)` to build `Addr` via normalized `net.JoinHostPort`.
   - `main.go`: log `host` alongside `port` at startup and pass `cfg.ListenHost, cfg.ListenPort` to `deliveryHTTP.NewServer`.
   - `deploy/panel.service`, `deploy/install.sh`, `README.md`: document `PANEL_HOST` / `-host`, `"127.0.0.1"` default, and `0.0.0.0` / `::` override for direct public access.
3. **Track Verification**:
   - `mise x -- go test -v ./internal/config/... ./internal/delivery/http/...`

### Track 3 — `freedom.domainStrategy` Deprecation (Backend Compiler + Frontend + Embedded Dist)
1. **Fail-Repro First Tests**:
   - `internal/adapter/xray/compiler_test.go`:
     - Add regression tests verifying:
       1. Legacy `freedom` outbound with `SettingsJSON: {"domainStrategy":"UseIPv4","redirect":"127.0.0.1:80"}` compiles to `streamSettings.sockopt.domainStrategy == "UseIPv4"`, `settings` preserves `"redirect"` without `"domainStrategy"`, `targetStrategy == ""`, and `xray run -test` outputs **0** `freedom.domainStrategy` / `targetStrategy` warnings (when `xray` binary is available).
       2. Legacy `freedom` outbound with `TargetStrategy: "UseIPv6"` migrates to `streamSettings.sockopt.domainStrategy == "UseIPv6"` with `targetStrategy == ""` and 0 Xray warnings.
       3. Precedence: existing `streamSettings.sockopt.domainStrategy` wins over legacy `settings.domainStrategy` and `targetStrategy`.
       4. Default minimal `{"tag":"direct","protocol":"freedom"}` stays minimal without empty `streamSettings`; non-freedom `trojan` `targetStrategy`, `routing.domainStrategy`, and `dns.queryStrategy` remain untouched.
     - Update `TestXrayCompiler_PreferIPv4v6Strategies` (`:1954-1999`) and `TestXrayCompiler_CompileRemoteNodeFull` (`:2215-2219`) to assert the canonical `streamSettings.sockopt.domainStrategy` output.
2. **Implementation**:
   - `internal/adapter/xray/compiler.go`: add `normalizeFreedomDomainStrategy` in `compileOutbound` for `strings.EqualFold(ob.Protocol, "freedom")`.
   - `web/src/views/outbounds/types.ts`: update `populateOutboundForm`, `buildSettingsJSON`, `buildStreamSettingsJSON`, and `formatSettingsSummary`.
   - `web/src/views/outbounds/components/OutboundFormDrawer.vue` & `OutboundDetailDrawer.vue`: align label/hint and structured detail display for `freedom` `sockopt.domainStrategy`.
   - `web/src/mock/storage.ts`: move mock `direct` outbound `domainStrategy` to `streamSettings.sockopt.domainStrategy`.
   - Rebuild embedded frontend: `cd web && mise x -- npm run build`.
3. **Track Verification**:
   - `mise x -- go test -v ./internal/adapter/xray/... ./internal/service/...`
   - `cd web && mise x -- npm run build`

### Final Integration, Quality Gates & Phase 3 Spec Updates
1. Run full quality gates:
   ```powershell
   mise x -- go test ./...
   mise x -- go vet ./...
   mise x -- go build .
   cd web ; mise x -- npm run build
   ```
2. Run cross-check review (`trellis-check` or Swarm verifier against `check.jsonl` and uncommitted diff).
3. Update `.trellis/spec/` via `trellis-update-spec`:
   - `.trellis/spec/frontend/quality-guidelines.md:98`: update `freedom.settings.domainStrategy` -> `freedom.streamSettings.sockopt.domainStrategy`.
   - `.trellis/spec/backend/logging-guidelines.md`: record `host` startup log field and benign `RemoveUser` `Debug` classification if relevant.
   - `.trellis/spec/backend/error-handling.md`: note `TrafficSyncJob` reuse of `service.IsXrayIgnorableRemoveError` and `Manager.RemoveUser` disabled/missing inbound short-circuit.

## Risky Files & Rollback Points
- `internal/adapter/xray/compiler.go`: carefully preserve all other `settings` keys on `freedom` (`redirect`, `userLevel`) and never alter non-freedom outbounds (`trojan`, `vless`, etc.), `routing.domainStrategy`, or `dns.queryStrategy`.
- `internal/delivery/http/server_test.go`: watch `TestServer_BindError` (`net.Listen("tcp", ":0")`) on Windows so bind conflict matches the same host (`"127.0.0.1"`).
- `web/dist/`: generated by `npm run build` and embedded via `embedded.go`; verify `git diff --stat` includes updated `web/dist/` only if `web/dist/` is tracked in git (check `.gitignore` before assuming).
- Do NOT touch pre-existing dirty `.trellis/` / `.agent/` files outside this task.
