# Implementation Plan: M1 Core Security Hardening

## Ordered Parallel Tracks (Fail-Repro First)

All 4 tracks follow **Fail-Repro First** (write failing reproduction tests before production edits) and have strictly scoped file ownership.

### Track T1 — Auth / JWT / TOTP + Frontend (`SettingsView.vue` & `mock`)
1. **Fail-Repro First Tests**:
   - `internal/pkg/totp/totp_test.go`: test `ValidateWithStep` returns exact monotonic step and handles low timestamps without underflow.
   - `internal/service/auth_service_test.go`: test (a) `ChangePassword` / `Enable2FA` / `Disable2FA` increment `TokenVersion` and return fresh JWTs while old JWT version fails `ValidateTokenVersion`; (b) replaying same 6-digit TOTP code on `Login` or `Disable2FA` (including concurrent goroutines) fails with `ErrInvalid2FACode`; (c) `Setup2FA` stores server-side pending secret (TTL), `Enable2FA` rejects forged client secret / missing setup / already-enabled 2FA, and keeps pending secret on wrong passcode retry.
   - `internal/delivery/http/handler_auth_test.go` & `internal/delivery/http/middleware/jwt_test.go`: test revoked JWT returns `401`, response JSON contains fresh `"token"`, and `POST /api/auth/2fa/enable` works with `{ passcode }` only.
2. **Implementation**:
   - `internal/domain/setting.go`: add `TokenVersion int64` and `LastTOTPStep int64` to `AdminUser`.
   - `internal/pkg/jwt/jwt.go`: add `TokenVersion` to `Claims` + `GenerateTokenWithVersion`.
   - `internal/pkg/totp/totp.go`: add `ValidateWithStep` + `validateAtWithStep`.
   - `internal/service/auth_service.go`: implement `ValidateTokenVersion` (write-through cache), `totpMu` monotonic step anti-replay, server-side `pending2FA` TTL map, `Err2FAAlreadyEnabled` guard, fresh JWT return on `ChangePassword`/`Enable2FA`/`Disable2FA`, and `SetInitialPasswordFile` cleanup on `ChangePassword`.
   - `internal/delivery/http/middleware/jwt.go`: add optional `TokenVersionValidator` parameter to `JWTAuth`.
   - `internal/delivery/http/handler_auth.go`: expose `ValidateTokenVersion`, return `"token"` on `ChangePassword`/`Enable2FA`/`Disable2FA`, relax `Enable2FARequest.Secret` binding, map new domain errors to `400`.
   - Update `internal/delivery/http/handler_ticket_test.go` & `handler_user_test.go` to seed `admin` in SQLite.
   - Frontend: update `web/src/views/SettingsView.vue` (save `res.token` into `localStorage`, send `{ passcode }` to `/auth/2fa/enable`) and `web/src/mock/index.ts`; run `cd web && mise x -- npm run lint && npm run typecheck && npm run build`.

### Track T2 — Master `0600` `panel.env` & Secure Initial Password
1. **Fail-Repro First Tests**:
   - `internal/adapter/repository/sqlite_db_test.go`: test (a) fresh `InitSQLite` with unset `PANEL_INIT_PASSWORD` generates random password (NOT `"admin123"`), writes `0600` `<db_dir>/initial-password.txt` matching bcrypt hash, and does NOT log plaintext password in captured `slog`; (b) `PANEL_INIT_PASSWORD` env sets exact bcrypt hash without writing `initial-password.txt`; (c) re-opening existing DB leaves admin untouched.
2. **Implementation**:
   - `internal/adapter/repository/sqlite_db.go`: tighten `0700` dir creation, propagate `bcrypt`/`Create` errors, implement `InitialPasswordFilePath` + `PANEL_INIT_PASSWORD` / CSPRNG random `0600` file init.
   - `deploy/install.sh` (preserve pure LF!): fail-closed CSPRNG `generate_jwt_secret` (≥ 64 hex chars), `0600 /etc/xray-panel/panel.env`, `EnvironmentFile=-/etc/xray-panel/panel.env`, safe legacy inline `PANEL_JWT_SECRET` upgrade migration preserving all other `Environment=` lines, updated first-boot banner.
   - `deploy/panel.service` & `README.md`: add `EnvironmentFile=-/etc/xray-panel/panel.env`, document `PANEL_INIT_PASSWORD` / `initial-password.txt` and `PANEL_CORS_ORIGINS`.

### Track T3 — `/api/agent/*` Rate Limiter, Token Snapshot Cache, CORS & Glue Wiring
1. **Fail-Repro First Tests**:
   - `internal/delivery/http/router_protection_test.go` (or `router_test.go`): test (a) default `SetupRouter` omits `Access-Control-Allow-Origin` on cross-origin requests and blocks disallowed `OPTIONS` preflight; (b) `Handlers.CORSOrigins` echoes exact allowlisted `Origin` + `Vary: Origin` and rejects non-allowlisted origins / ignores `"*"`; (c) `/api/agent/sync` returns `429` once per-IP `120-M` limit is exceeded.
   - `internal/service/node_service_test.go`: test `AuthenticateAgent` caches valid tokens and rejects forged random tokens with 0 additional `ListAll`/`GetByTokenHash` repo calls, and immediately invalidates on `CreateNode`/`UpdateNode`/`RotateToken`/`DeleteNode`.
   - `internal/config/config_test.go`: test `PANEL_CORS_ORIGINS` / `-cors-origins` parsing, trimming, and `"*"` rejection.
2. **Implementation**:
   - `internal/config/config.go`: add `CORSOrigins []string` (`-cors-origins` / `PANEL_CORS_ORIGINS`).
   - `internal/service/node_service.go`: add `authCacheMu`-protected valid-token snapshot cache + write-path invalidation.
   - `internal/delivery/http/router.go`: replace global `ACAO: *` with strict same-origin + optional `Handlers.CORSOrigins`; add `middleware.NewRateLimiter("120-M")` on `agentGroup` before `handlers.AgentAuth`; wire `handlers.Auth.ValidateTokenVersion` into `middleware.JWTAuth` when `handlers.Auth != nil`.
   - `main.go`: wire `CORSOrigins: cfg.CORSOrigins`, `xrayConfigMgr.SetServiceName(cfg.ServiceName)`, and `authSvc.SetInitialPasswordFile(repository.InitialPasswordFilePath(cfg.DBPath))`.

### Track T4 — Safe Xray `config.json` / `.bak` Permissions (Agent & Master)
1. **Fail-Repro First Tests**:
   - `internal/pkg/fileperm/fileperm_test.go`: test Linux resolver logic with mocked hooks (`User=xray Group=xray` -> `0640 root:xray`, `User=nobody` -> `0640 root:nogroup`, `User=root` -> `0600 root:root`, non-root `euid != 0` -> `0600`, `systemctl` failure with existing non-root group -> preserves group at `0640`).
   - `internal/agent/config_manager_test.go` & `internal/adapter/xray/config_parser_test.go` (or existing test file): verify `.bak`, pre-validation temp file, `config.json`, and rollback file never retain `0644` world-readable mode (on Linux/Unix assert `mode & 0o007 == 0`, `.bak` == `0o600`).
2. **Implementation**:
   - `internal/pkg/fileperm/{fileperm.go,fileperm_linux.go,fileperm_other.go}`: shared least-privilege ownership/mode resolver & applier.
   - `internal/agent/config_manager.go`: write `tmpPath` as `0o600` before `xray -test`; apply `fileperm` right before `os.Rename` and in `rollbackLocked`.
   - `internal/adapter/xray/config_parser.go`: add `SetServiceName`, change `.bak` from `0644` to `0600`, and apply `fileperm` before `os.Rename` instead of `0644`.

### Final Integration, Quality Gates & Phase 3 Spec Updates
1. Run full quality gates:
   ```powershell
   mise x -- go test ./...
   $env:CGO_ENABLED='1'; mise x -- go test -race ./internal/service/... ./internal/delivery/http/... ./internal/agent/... ./internal/adapter/xray/... ./internal/adapter/repository/... ./internal/pkg/... ./internal/config/...
   mise x -- go vet ./...
   mise x -- go build .
   mise x -- go build ./cmd/agent
   cd web ; mise x -- npm run lint ; mise x -- npm run typecheck ; mise x -- npm run build
   ```
2. Run independent 3-pass code review (`code-reviewer` against `check.jsonl`).
3. Update `.trellis/spec/` in Phase 3:
   - `.trellis/spec/backend/database-guidelines.md`: update default admin init section (`PANEL_INIT_PASSWORD` + `0600 initial-password.txt`, `AdminUser.TokenVersion` / `LastTOTPStep`).
   - `.trellis/spec/backend/quality-guidelines.md` & `error-handling.md`: record JWT `TokenVersion`, TOTP anti-replay, `PANEL_CORS_ORIGINS`, `/api/agent/*` rate-limit/cache, and `fileperm` `0640`/`0600` contracts.
   - `.trellis/spec/frontend/api-and-dataflow.md`: record seamless JWT rotation on `ChangePassword`/`Enable2FA`/`Disable2FA` and server-held `Setup2FA` secret flow.

## Risky Files & Rollback Points
- `internal/delivery/http/router.go` & `main.go`: coordinate cleanly across T1 & T3 (T1 stays isolated on `auth` + `web/` while T3 owns `router.go` + `main.go` integration, or land T1 first then T3).
- `deploy/install.sh`: test bash syntax (`bash -n deploy/install.sh` if bash available / careful awk/sed check) and verify pure LF line endings (`0 CRLF`).
- `internal/pkg/fileperm/`: ensure `chown` errors never silently leave `0600 root:root` when `xray` runs non-root; log clearly and handle non-root unit tests cleanly.
- Do NOT touch pre-existing unrelated dirty `.agent/` / `.trellis/` / `AGENTS.md` files.
