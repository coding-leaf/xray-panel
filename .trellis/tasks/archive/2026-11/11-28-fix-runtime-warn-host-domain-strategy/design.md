# Technical Design: Fix traffic_sync WARN Spam, PANEL_HOST Binding, and freedom.domainStrategy Deprecation

## 1. Architecture & Layer Boundaries

All three fixes strictly respect `xray-panel`'s layered architecture (`AGENTS.md` §2 & `.trellis/spec/backend/directory-structure.md`):

| Track | Layer(s) Touched | Files |
|---|---|---|
| **R1: Traffic Sync WARN** | `service` -> `delivery/cron`, `adapter/xray` | `internal/service/user_service.go`, `internal/delivery/cron/traffic_sync.go`, `internal/adapter/xray/manager.go`, + tests |
| **R2: PANEL_HOST Binding** | `config`, `delivery/http`, entrypoint `main.go`, `deploy/`, docs | `internal/config/config.go`, `internal/delivery/http/server.go`, `main.go`, `deploy/panel.service`, `deploy/install.sh`, `README.md`, + tests |
| **R3: Freedom Strategy** | `adapter/xray` compiler, `web/` outbounds + mock + dist | `internal/adapter/xray/compiler.go`, `web/src/views/outbounds/{types.ts, components/OutboundFormDrawer.vue, components/OutboundDetailDrawer.vue}`, `web/src/mock/storage.ts`, `web/dist/`, + tests |

The three tracks have **disjoint file ownership** (zero overlapping source files), making them safely parallelizable in implementation!

---

## 2. Detailed Contracts & Data Flow

### 2.1 R1 — Traffic Sync Idempotent Removal & Manager Short-Circuit

1. **`internal/service/user_service.go:88-99`**:
   - Rename unexported `isXrayIgnorableRemoveError` -> exported `IsXrayIgnorableRemoveError(err error) bool` (update all internal callers in `user_service.go` and `user_service_test.go`, or keep a thin call in `user_service.go` directly calling `IsXrayIgnorableRemoveError` — direct rename avoids an unnecessary wrapper under KISS).
   - Matching predicates stay identical (already proven in `UserService` and `.trellis/spec/backend/error-handling.md` §4.8):
     `"handler not found"`, `"failed to get handler"`, `"not found"`, `"not exist"`, `"not a usermanager"`, `"does not support dynamic account operations"`.
2. **`internal/delivery/cron/traffic_sync.go:337-350`**:
   - `delivery/cron` already imports `internal/service`.
   - In `removeInactiveUserFromXray`:
     ```go
     if err := j.xrayManager.RemoveUser(ctx, t, user.Email); err != nil {
         if service.IsXrayIgnorableRemoveError(err) {
             slog.Debug("Inactive user already absent from Xray inbound",
                 slog.String("inbound", t),
                 slog.String("email", user.Email),
                 slog.String("error", err.Error()),
             )
             continue
         }
         slog.Warn("Failed to remove inactive user from Xray",
             slog.String("inbound", t),
             slog.String("email", user.Email),
             slog.String("error", err.Error()),
         )
     }
     ```
3. **`internal/adapter/xray/manager.go:60-77`**:
   - Inside `Manager.RemoveUser(ctx, inboundTag, email)`:
     ```go
     if m.inboundRepo != nil {
         inbound, err := m.inboundRepo.GetByTag(ctx, inboundTag)
         if errors.Is(err, domain.ErrNotFound) {
             return nil
         }
         if err == nil && inbound != nil {
             if !inbound.IsLocal() || !inbound.Enabled || !domain.SupportsDynamicUser(inbound.Protocol) {
                 return nil
             }
         }
     }
     ```
   - Note: Only short-circuit `domain.ErrNotFound`, NOT arbitrary DB errors (if SQLite fails transiently, falling through preserves existing behavior). `GRPCClient.RemoveUser` remains strict.

### 2.2 R2 — `PANEL_HOST` / `-host` Configuration & HTTP Server Binding

1. **`internal/config/config.go`**:
   - Add `ListenHost string` to `Config`.
   - Register flag in `parseConfig`:
     ```go
     fs.StringVar(&cfg.ListenHost, "host", getEnv("PANEL_HOST", "127.0.0.1"), "Panel listen host (default 127.0.0.1; use 0.0.0.0 or :: for external access)")
     ```
   - Trim whitespace on `cfg.ListenHost` and `cfg.ListenPort` (or normalize inside `ListenAddr()` and a small helper `NormalizeListenAddr(host, port string) string`):
     ```go
     func (c *Config) ListenAddr() string {
         host := strings.TrimSpace(c.ListenHost)
         if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
             host = host[1 : len(host)-1]
         }
         port := strings.TrimSpace(c.ListenPort)
         return net.JoinHostPort(host, port)
     }
     ```
   - Verified `net.JoinHostPort` cases:
     - `("127.0.0.1", "9000")` -> `"127.0.0.1:9000"`
     - `("0.0.0.0", "9000")` -> `"0.0.0.0:9000"`
     - `("::1", "9000")` -> `"[::1]:9000"`
     - `("[::1]", "9000")` -> `"[::1]:9000"`
     - `("::", "9000")` -> `"[::]:9000"`
     - `("localhost", "9000")` -> `"localhost:9000"`
     - `("", "9000")` -> `":9000"`
   - Empty `PANEL_HOST=""` env var falls back to `"127.0.0.1"` via `getEnv`; `-host ""` explicitly binds `":9000"` if a caller needs Go dual-stack wildcard from CLI.
2. **`internal/delivery/http/server.go`**:
   - Update `NewServer(host, port string, handler http.Handler, opts ...ServerOption) *Server` (cleanest signature; `internal/` only, 1 prod caller + 5 test callers).
   - Inside `NewServer`, trim `host`/`port`, strip outer `[...]` from `host`, and compute `addr := net.JoinHostPort(host, port)`.
   - `Start(ctx)` already logs `slog.Info("Panel HTTP server listening", slog.String("addr", s.httpServer.Addr))` and calls `s.httpServer.ListenAndServe()` which fails fast via `errgroup` on invalid host or bind conflict.
3. **`main.go`**:
   - Line 42-47: add `slog.String("host", cfg.ListenHost)` and `slog.String("addr", cfg.ListenAddr())` (or `host` + `port` — keeping `port` preserves existing log-key compatibility while adding `host`).
   - Line 201: `deliveryHTTP.NewServer(cfg.ListenHost, cfg.ListenPort, router, deliveryHTTP.WithShutdownTimeout(5*time.Second))`.
4. **Deploy & Docs**:
   - `deploy/panel.service`: add `# Environment="PANEL_HOST=127.0.0.1"  # 默认仅本机回环；需公网直连请改为 0.0.0.0 或 ::` right above `PANEL_PORT`.
   - `deploy/install.sh`: update L87 output to state panel listens on `http://127.0.0.1:9000` by default (recommend Nginx/Caddy reverse proxy, or configure `Environment="PANEL_HOST=0.0.0.0"` in `/etc/systemd/system/panel.service` for direct access).
   - `README.md`: update startup example, CLI/ENV parameter table (`-host` / `PANEL_HOST`, default `127.0.0.1`), and security recommendation section.

### 2.3 R3 — `freedom` Domain Strategy Migration to `streamSettings.sockopt.domainStrategy`

1. **Backend Compiler (`internal/adapter/xray/compiler.go:666-742`)**:
   - Inside `compileOutbound(ob domain.Outbound)`, extract a small cohesive helper `normalizeFreedomDomainStrategy(settingsStr string, targetStrategy string, streamSettings *XrayStreamSettings) (string, *XrayStreamSettings)`:
     - Only invoked when `strings.EqualFold(strings.TrimSpace(ob.Protocol), "freedom")`.
     - Parse `settingsStr` if non-empty JSON object:
       - If `rawDS, exists := sm["domainStrategy"]`:
         - If string, capture `legacySettingsDS = strings.TrimSpace(s)`.
         - `delete(sm, "domainStrategy")` regardless (avoid leaving empty/deprecated key).
         - Re-marshal `sm`: if `len(sm) == 0`, set `settingsStr = "{}"`, else `json.Marshal(sm)`.
     - Capture `legacyTargetDS := strings.TrimSpace(targetStrategy)`. Always set compiled `XrayOutbound.TargetStrategy = ""` for `freedom`.
     - Check existing `streamSettings.Sockopt.DomainStrategy`:
       - If already non-empty (trimmed), keep it as-is (highest precedence).
       - Else choose `resolved := firstNonEmpty(legacySettingsDS, legacyTargetDS)`.
       - If `resolved != ""`: allocate `streamSettings` and `streamSettings.Sockopt` if nil, and set `streamSettings.Sockopt.DomainStrategy = resolved`.
     - Notice: for minimal default `{"tag":"direct","protocol":"freedom"}` (no strategy anywhere), `resolved == ""` so `streamSettings` remains `nil` and `settings` remains clean (`nil` / omitted or `{}`).
   - **Precedence invariant**: `streamSettings.sockopt.domainStrategy` > `settings.domainStrategy` > `outbound.targetStrategy`.
   - **Non-freedom invariant**: When `!strings.EqualFold(ob.Protocol, "freedom")`, `TargetStrategy` and `SettingsJSON` behavior is 100% unchanged!
2. **Frontend (`web/src/views/outbounds/` & `web/src/mock/storage.ts`)**:
   - `web/src/views/outbounds/types.ts`:
     - `populateOutboundForm` (`:212-229`): keep stripping `domainStrategy` from `restSockopt` for `freedom`; resolve `freedomDomainStrategy` as:
       `str.sockopt?.domainStrategy || s.domainStrategy || (ob.targetStrategy && ob.targetStrategy !== 'AsIs' ? ob.targetStrategy : '') || 'UseIPv4'`.
     - `buildSettingsJSON` (`:330-333`): for `form.protocol === 'freedom'`, return `'{}'` (stop writing `settings.domainStrategy`).
     - `buildStreamSettingsJSON` (`:438-457`): for `form.protocol === 'freedom'`, set `sockopt.domainStrategy = form.freedomDomainStrategy || 'UseIPv4'` before evaluating `hasSockopt`.
     - `formatSettingsSummary` (`:626-666`): for `ob.protocol === 'freedom'`, read `const ds = getOutboundStreamInfo(ob).sockopt?.domainStrategy || s.domainStrategy;` so table cards continue displaying `解析策略：UseIPv4` (or fallback).
   - `web/src/views/outbounds/components/OutboundFormDrawer.vue:48-76`: update hint/label to reflect `sockopt.domainStrategy` clearly.
   - `web/src/views/outbounds/components/OutboundDetailDrawer.vue:36-41,248-253`: display `sockopt.domainStrategy` for `freedom` outbounds cleanly in the structured summary.
   - `web/src/mock/storage.ts:241-248`: update mock `direct` outbound from `settingsJson: '{"domainStrategy":"UseIPv4"}'` to `settingsJson: '{}'`, `streamSettings: JSON.stringify({ sockopt: { domainStrategy: 'UseIPv4' } })`.
   - Rebuild `web/dist/` (`cd web && mise x -- npm run build`) so Go `embed` bundles the new frontend.

---

## 3. Compatibility, Migration & Rollback Notes

- **R1 Rollback**: Pure log-level classification + disabled/deleted inbound guard; zero schema or persistence change. Safe instant rollback.
- **R2 Breaking Change Mitigation**: Defaulting `ListenHost` to `"127.0.0.1"` is an explicit user-approved security hardening change. Direct-IP `:9000` operators simply add `Environment="PANEL_HOST=0.0.0.0"` (or `::`) in `/etc/systemd/system/panel.service` and restart `panel`. Documented prominently in `deploy/panel.service`, `deploy/install.sh`, and `README.md`.
- **R3 Zero-Downtime Auto-Migration**:
  - Master local node: on panel startup (`main.go:136`), `SyncFromFile` + `RecompileAndApply` compiles existing `config.json` through `compileOutbound` and writes out the clean `streamSettings.sockopt.domainStrategy` format automatically.
  - Remote agent nodes: `NodeService.getOrBuildNodeSnapshot` compiles `nodes.outbounds_json` through `CompileRemoteNodeFullToJSON` -> `compileOutbound`; the resulting `ConfigHash` change causes connected agents to fetch and apply the warning-free config automatically.
  - Xray version compatibility: `streamSettings.sockopt.domainStrategy` is valid on both CI `v25.1.30` and local `26.10.31` (0 warnings).
  - Note on `internal/service/config_service_test.go:1180,1231`: `TestConfigService_SaveConfigQuietly_SingleReadAndListAll` tests `parseOutboundsList` feeding a capturing mock compiler; because migration lives in `XrayCompiler.compileOutbound`, existing `config_service_test.go` raw-parse expectations stay green without churn!
