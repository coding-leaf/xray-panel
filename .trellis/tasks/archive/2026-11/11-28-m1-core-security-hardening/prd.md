# M1: Core Security Hardening (Auth/JWT/TOTP, panel.env, Agent Rate-Limit, Config Perms & CORS)

> Parent: `.trellis/tasks/11-28-security-hardening-and-ops-audit/prd.md`

## Goal

Close all 4 high-severity security audit findings in `xray-panel` without breaking live production deployments (specifically preserving `xray.service` non-root `User=xray`/`nobody` readability, existing active `vps-jp` sessions/databases, and E2E/unit tests):
1. Revoke all prior JWTs upon password change or 2FA enable/disable (while seamlessly reissuing a fresh JWT to the active caller), block 90s TOTP code replay, and move `Setup2FA`/`Enable2FA` secret custody server-side with active-2FA overwrite protection.
2. Move `PANEL_JWT_SECRET` out of world-readable `0644` `panel.service` into `0600 /etc/xray-panel/panel.env` with safe upgrade migration and fail-closed CSPRNG generation, and eliminate hardcoded `admin / admin123` on fresh SQLite init via `PANEL_INIT_PASSWORD` + `0600` `initial-password.txt`.
3. Protect `/api/agent/*` public endpoints with per-IP rate limiting (`120-M`) and an in-memory valid-token cache so forged Bearer floods never hammer SQLite (`SetMaxOpenConns(1)`).
4. Tighten Xray `config.json` (`0640 root:<xray-group>` when `xray` is non-root, `0600` when `root`/fallback) and `.bak` (`0600`) permissions on both Agent and Master, and replace global `Access-Control-Allow-Origin: *` with strict same-origin default plus optional `PANEL_CORS_ORIGINS`.

## Requirements

### R1: JWT Revocation, TOTP Anti-Replay & Server-Side `Setup2FA` (Finding #1 — Severity: High)
- **Evidence**:
  - `internal/pkg/jwt/jwt.go:10-26`, `internal/service/auth_service.go:66-191`, `internal/domain/setting.go:11-19`, `internal/delivery/http/middleware/jwt.go:19-43`, `internal/delivery/http/router.go:96-97`, `internal/pkg/totp/totp.go:107-133`, `internal/delivery/http/handler_auth.go:57-175`, `web/src/views/SettingsView.vue:1151-1235`.
  - Extra gap confirmed: neither `Setup2FA` nor `Enable2FA` checks `admin.TOTPEnabled`, allowing a stolen JWT to silently overwrite an active 2FA secret.
- **Confirmed Product Decisions**:
  - `ChangePassword`, `Enable2FA`, and `Disable2FA` ALL increment `AdminUser.TokenVersion` (invalidating all other/leaked JWTs immediately) and return a fresh JWT in response (`"token": "<new-jwt>"`), which `SettingsView.vue` saves to `localStorage.token` so the active caller stays logged in seamlessly.
- **Required Changes**:
  - **Domain & DB (`internal/domain/setting.go`)**: Add `TokenVersion int64` (`gorm:"not null;default:0"`) and `LastTOTPStep int64` (`gorm:"not null;default:0"`) to `AdminUser`. Existing legacy tokens (no `tokenVersion` claim -> `0`) match existing migrated DB rows (`0`) cleanly until the first credential mutation bumps version to `1`.
  - **JWT Package & Middleware (`internal/pkg/jwt/jwt.go`, `internal/delivery/http/middleware/jwt.go`, `internal/delivery/http/router.go`)**:
    - Add `TokenVersion int64` (`json:"tokenVersion,omitempty"`) to `Claims` and provide `GenerateTokenWithVersion` (keeping `GenerateToken` with version `0` for backward-compatible tests/callers).
    - Add a `TokenVersionValidator` check in `JWTAuth` (wired from `AuthService` when `handlers.Auth != nil` in `SetupRouter`, backed by an in-memory write-through/lazy-loaded version cache in `AuthService` to avoid SQLite `SetMaxOpenConns(1)` contention on 6s `/service/status` polling). Reject tokens whose `claims.TokenVersion != currentVersion` (or missing admin) with `401`.
    - Update `internal/delivery/http/handler_ticket_test.go` and `internal/delivery/http/handler_user_test.go` to seed the `admin` user when wiring `Handlers.Auth`.
  - **TOTP Anti-Replay (`internal/pkg/totp/totp.go`, `internal/service/auth_service.go`)**:
    - Add `ValidateWithStep(passcode, secret string) (int64, bool)` (fixing `now < 30` `uint64` underflow guard; keeping `Validate` delegating to it).
    - Guard TOTP verify+consume in `AuthService` with a `sync.Mutex`; enforce RFC 6238 §5.2 strictly monotonic `matchedStep > admin.LastTOTPStep` on `Login` and `Disable2FA`, persisting updated `LastTOTPStep` in SQLite (survives restarts; reset `LastTOTPStep = 0` on `Disable2FA`; record `matchedStep` on `Enable2FA`).
  - **Server-Side `Setup2FA` / `Enable2FA` (`internal/service/auth_service.go`, `internal/delivery/http/handler_auth.go`, `web/src/views/SettingsView.vue`, `web/src/mock/index.ts`)**:
    - Both `Setup2FA` and `Enable2FA` reject with `Err2FAAlreadyEnabled` (`400`) when `admin.TOTPEnabled == true`.
    - `Setup2FA` stores the generated secret server-side in a mutex-protected per-username map with 10-minute TTL.
    - `Enable2FARequest.Secret` drops `binding:"required"` (optional for backward compat, never trusted as source of truth — if non-empty and mismatched with pending secret, reject; otherwise always validate against server-held pending secret). Failed passcode MUST NOT delete the pending secret so users can retry (`auth_service_test.go:143-150`); successful `Enable2FA` consumes pending secret, saves `TOTPSecret`, sets `TOTPEnabled = true`, records `LastTOTPStep`, increments `TokenVersion`, and returns fresh JWT.
    - Update `web/src/views/SettingsView.vue` to send `{ passcode }` on `/auth/2fa/enable` and persist returned `res.token` into `localStorage.token` after `changePassword`, `confirmEnable2FA`, and `confirmDisable2FA`; update `web/src/mock/index.ts` accordingly and rebuild `web/dist/`.
- **Detail Reference**: `../11-28-security-hardening-and-ops-audit/research/01-auth-jwt-totp.md`.

### R2: Master `0600` `panel.env`, CSPRNG Secret Generation & Secure Initial Password (Finding #3 — Severity: High)
- **Evidence**:
  - `deploy/install.sh:6,50-73,89`, `deploy/panel.service:1-27`, `internal/adapter/repository/sqlite_db.go:23,59-71`, `README.md:197`, `.trellis/spec/backend/logging-guidelines.md:118`.
  - Extra bugs confirmed: `install.sh:51` `head -c 64 /dev/urandom | tr -dc A-Za-z0-9` averages only ~15.5 chars and falls back to weak `date +%s%N | md5sum`; `sqlite_db.go:63,70` silently ignores `bcrypt.GenerateFromPassword` and `db.Create` errors.
- **Confirmed Product Decision**:
  - Support `PANEL_INIT_PASSWORD` env var on empty DB; when unset, generate a CSPRNG random strong password (≥ 16 chars), write it to `0600` `<db_dir>/initial-password.txt` (auto-deleted upon `ChangePassword`), and log ONLY the file path (NEVER plaintext password in `slog`). Existing initialized DBs are completely untouched.
- **Required Changes**:
  - **`deploy/install.sh` & `deploy/panel.service`**:
    - Generate `PANEL_JWT_SECRET` via fail-closed CSPRNG (`openssl rand -hex 32` -> POSIX `od -An -tx1 -N32 /dev/urandom | tr -d ' \n'` -> `python3` `secrets.token_hex(32)`), validating length ≥ 64 hex chars (fail with `exit 1` if unavailable; remove `date | md5sum` fallback completely).
    - Store `PANEL_JWT_SECRET` in `0600 /etc/xray-panel/panel.env` (dir `0750 /etc/xray-panel`) and configure `EnvironmentFile=-/etc/xray-panel/panel.env` in `panel.service`.
    - **Safe upgrade migration**: When `/etc/systemd/system/panel.service` already exists with an inline `Environment=...PANEL_JWT_SECRET=...` line, extract the existing secret into `0600 /etc/xray-panel/panel.env` and atomically rewrite `panel.service` replacing only that secret line with `EnvironmentFile=-/etc/xray-panel/panel.env`, preserving all other custom `Environment=` lines (e.g. `PANEL_HOST`, `PANEL_PORT`) and active JWT sessions.
    - Replace `admin / admin123` output at `deploy/install.sh:89` with instructions pointing to `sudo cat /usr/local/xray-panel/data/initial-password.txt` (or `PANEL_INIT_PASSWORD`). Keep pure LF line endings.
  - **`internal/adapter/repository/sqlite_db.go` & `internal/service/auth_service.go` & `main.go`**:
    - Propagate errors from `bcrypt.GenerateFromPassword` and `db.Create` (zero swallowed errors); tighten `os.MkdirAll(dir, 0700)` for DB directory creation.
    - Export `InitialPasswordFilePath(dbPath string) string` (`filepath.Join(filepath.Dir(dbPath), "initial-password.txt")`). On `count == 0`, check trimmed `PANEL_INIT_PASSWORD`: if non-empty, use it without writing disk file; if empty, generate 20-char CSPRNG password, write `0600` `initial-password.txt` (skipping file write for `:memory:` / `file::memory:` SQLite paths), and log ONLY `slog.Warn("Initialized default admin with generated random password; read and remove file after first login", slog.String("path", filePath))`.
    - Wire `AuthService` with the initial password file path (via setter/option so existing test constructors stay clean) so `ChangePassword` best-effort removes `initial-password.txt`.
    - Update `README.md:197` to reflect the new initial password & `panel.env` flow.
- **Detail Reference**: `../11-28-security-hardening-and-ops-audit/research/02-deploy-and-ci.md`.

### R3: `/api/agent/*` IP Rate Limiting & Valid-Token Snapshot Cache (Finding #4 — Severity: High)
- **Evidence**:
  - `internal/delivery/http/router.go:86-93` has no rate limiter on `/api/agent/sync` and `/api/agent/commands/:id/result`; `internal/service/node_service.go:665-683` queries SQLite (`SetMaxOpenConns(1)` at `sqlite_db.go:37-38`) on every syntactically valid `Bearer` token.
- **Required Changes**:
  - Mount `middleware.NewRateLimiter("120-M")` on `agentGroup` BEFORE `handlers.AgentAuth` in `internal/delivery/http/router.go:86-93` (safe for NATed clusters up to ~100 agents and all burst E2E tests).
  - Add an in-memory valid-token cache (`tokenHash -> cachedNodeAuth`) in `NodeService.AuthenticateAgent` (`internal/service/node_service.go`) with short TTL (e.g. `30s`) plus immediate invalidation on `CreateNode`, `UpdateNode`, `RotateToken`, and `DeleteNode` (preserving `Enabled=false` -> `403` and deleted/rotated -> `401` instantaneously, with 0 SQLite queries on random forged Bearer floods).
- **Detail Reference**: `../11-28-security-hardening-and-ops-audit/research/03-http-perms-cors.md`.

### R4: Safe Xray `config.json` / `.bak` Permissions & Strict Same-Origin CORS (Finding #5 — Severity: High/Medium)
- **Evidence**:
  - Agent `internal/agent/config_manager.go:142,155,339,374` writes `tmpPath` and `config.json` as `0644`; Master `internal/adapter/xray/config_parser.go:140,163` writes BOTH `.bak` and `config.json` as `0644`.
  - **Live constraint (`vps-jp`)**: `panel` and `xray-agent` run as `root:root`, while `xray.service` runs as `User=xray, Group=xray` (and standard XTLS defaults to `User=nobody`). Naive `0600 root:root` breaks `xray.service` with `permission denied`.
  - `internal/delivery/http/router.go:42-53` applies global `Access-Control-Allow-Origin: *` across all endpoints even though production SPA is embedded same-origin and dev uses Vite proxy.
- **Required Changes**:
  - **Shared Config File Permission Helper (`internal/pkg/fileperm/`)**:
    - `.bak` backup files and pre-validation temp files (`config.tmp.json` / `.xray_config_*.tmp`) MUST ALWAYS be written with **`0600`**.
    - For production `config.json` (both Agent `config_manager.go` and Master `config_parser.go`, passing `cfg.ServiceName` from `main.go:77`):
      - On Linux as `root` (`os.Geteuid() == 0`): resolve `xray.service` identity via `systemctl show -p User -p Group --value <serviceName>` (or existing non-root `configPath` owner/group fallback). If `xray` runs as a non-root user/group, `os.Chown(tmpPath, 0, targetGID)` and set mode **`0640`** (`rw-r-----`, root writes, xray group reads, world blocked). If `xray` runs as `root` (or non-root process / non-Linux), set mode **`0600`**. If `systemctl` fails while running as `root` and existing file is `root:root`, avoid blindly breaking unknown non-root xray by checking existing file mode/group or falling back safely with a clear `slog.Warn`.
      - Keep `geoip.dat` / `geosite.dat` at `0644` (public non-secret files).
  - **Strict Same-Origin CORS + Optional Allowlist (`internal/config/config.go`, `internal/delivery/http/router.go`, `main.go`)**:
    - Remove unconditional `Access-Control-Allow-Origin: *` from `SetupRouter`. Default to strict same-origin (omit `Access-Control-Allow-Origin` when no allowlist is configured).
    - Add optional `CORSOrigins []string` (`-cors-origins` / `PANEL_CORS_ORIGINS`, comma-separated exact origins, ignoring `"*"`) in `config.Config`, wired via optional `Handlers.CORSOrigins` field (preserving all 8 existing `SetupRouter` test call sites without signature churn). When an incoming `Origin` matches the allowlist, echo exact `Origin` + `Vary: Origin`, `Access-Control-Allow-Headers`, `Access-Control-Allow-Methods`, and handle `OPTIONS` preflight cleanly; reject/omit `ACAO` for non-allowlisted origins.
- **Detail Reference**: `../11-28-security-hardening-and-ops-audit/research/03-http-perms-cors.md`.

## Out of Scope (Deferred to M2)

- Finding #2 (`deploy/install-agent.sh` & `RenderInstallScript` SHA-256/ELF/smoke verification & `cmd/agent` `-v` flag).
- Finding #6 (`NodeService` `ListNodes` `InvalidateUsers()` / `errgroup` / `singleflight` optimization).
- Finding #7 (`.github/workflows/release.yml` & `ci.yml` version fallback, Go pinning, and pre-release test gate).
- Full-stack `MustChangePassword` forced-redirect login wall (user selected Option A: `PANEL_INIT_PASSWORD` + `0600 initial-password.txt`).
- Modifying unrelated pre-existing dirty `.agent/` / `.trellis/` / `AGENTS.md` files in git working tree.

## Acceptance Criteria

- [ ] **AC-1.1**: Changing password, enabling 2FA, or disabling 2FA increments `AdminUser.TokenVersion`, immediately causing previously issued JWTs to fail `JWTAuth` with `401`, while returning a valid new JWT whose claims carry the updated `tokenVersion` (and `SettingsView.vue` saves it to `localStorage.token`).
- [ ] **AC-1.2**: Reusing the same 6-digit TOTP passcode within the 90s window (or an older step `<= LastTOTPStep`) is rejected on `Login` and `Disable2FA`, including across concurrent requests and after `AuthService` recreation (persisted `LastTOTPStep`).
- [ ] **AC-1.3**: `Setup2FA` stores the pending secret server-side with TTL; `Enable2FA` ignores/rejects mismatched client-supplied secrets, retains pending secret after a wrong passcode retry, and both `Setup2FA`/`Enable2FA` reject with `400` if 2FA is already enabled.
- [ ] **AC-2.1**: `deploy/install.sh` generates a ≥ 64-hex-char CSPRNG `PANEL_JWT_SECRET` (no `date|md5sum`, no truncated `head -c 64`), writes `0600 /etc/xray-panel/panel.env`, uses `EnvironmentFile=-/etc/xray-panel/panel.env`, and migrates legacy inline `PANEL_JWT_SECRET` in existing `panel.service` without losing other `Environment=` lines or active sessions.
- [ ] **AC-2.2**: `InitSQLite` propagates `bcrypt`/`Create` errors, uses `PANEL_INIT_PASSWORD` when set, otherwise generates a CSPRNG random password written to `0600 <db_dir>/initial-password.txt` without logging plaintext password; `ChangePassword` deletes `initial-password.txt`; existing non-empty DBs are untouched.
- [ ] **AC-3.1**: `/api/agent/sync` and `/api/agent/commands/:id/result` enforce per-IP `120-M` rate limiting (`429` beyond burst/rate) without regressing `handler_agent_test.go` or `agent_e2e_test.go`.
- [ ] **AC-3.2**: `NodeService.AuthenticateAgent` serves valid & forged Bearer tokens from an in-memory snapshot cache (0 SQLite queries per forged random token after warm-up) and immediately reflects `CreateNode`/`UpdateNode`/`RotateToken`/`DeleteNode` changes.
- [ ] **AC-4.1**: Agent (`config_manager.go`) and Master (`config_parser.go`) write `.bak` and pre-validation temp files with `0600`, and write production `config.json` with `0640 root:<xray-group>` when `xray` runs non-root or `0600` when `root`/non-root-dev/Windows (verified via unit tests with mocked resolver + permission assertions).
- [ ] **AC-4.2**: `SetupRouter` does NOT emit `Access-Control-Allow-Origin: *` by default; when `PANEL_CORS_ORIGINS` is configured, only exact allowlisted origins receive `Access-Control-Allow-Origin: <origin>` and `Vary: Origin`.
- [ ] **AC-Gate**: All quality gates pass: `mise x -- go test ./...`, `CGO_ENABLED=1 mise x -- go test -race` on modified packages, `mise x -- go vet ./...`, `mise x -- go build .`, `mise x -- go build ./cmd/agent`, and `cd web && mise x -- npm run lint && mise x -- npm run typecheck && mise x -- npm run build`.
