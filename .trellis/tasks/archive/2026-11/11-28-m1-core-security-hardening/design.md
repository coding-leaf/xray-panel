# Technical Design: M1 Core Security Hardening

## 1. Architecture & Track Ownership

M1 spans 4 cleanly modularized tracks respecting `xray-panel` layer boundaries:

| Track | Scope | Owned Files |
|---|---|---|
| **T1: Auth / JWT / TOTP + Frontend** | R1 (`TokenVersion`, TOTP anti-replay, server-side `Setup2FA`, `SettingsView.vue` token refresh) | `internal/domain/setting.go`, `internal/pkg/jwt/*`, `internal/pkg/totp/*`, `internal/service/auth_service*`, `internal/delivery/http/middleware/jwt*`, `internal/delivery/http/handler_auth*`, `internal/delivery/http/handler_ticket_test.go`, `internal/delivery/http/handler_user_test.go`, `web/src/views/SettingsView.vue`, `web/src/mock/index.ts`, `web/dist/` |
| **T2: Master `panel.env` & Initial Password** | R2 (`0600` `panel.env` + upgrade migration, CSPRNG secret, `PANEL_INIT_PASSWORD` / `0600 initial-password.txt`) | `internal/adapter/repository/sqlite_db*`, `deploy/install.sh`, `deploy/panel.service`, `README.md` |
| **T3: Agent Rate-Limit, Token Cache & CORS** | R3 + R4b (`120-M` `/api/agent/*` limiter, `NodeService` auth cache, `PANEL_CORS_ORIGINS`, `router.go` + `main.go` wiring) | `internal/service/node_service*`, `internal/config/config*`, `internal/delivery/http/router*`, `internal/delivery/http/handler_agent_test.go`, `main.go` |
| **T4: Safe Xray `config.json` / `.bak` Perms** | R4a (Shared `internal/pkg/fileperm`, Agent `config_manager.go`, Master `config_parser.go`) | `internal/pkg/fileperm/*`, `internal/agent/config_manager*`, `internal/adapter/xray/config_parser*` |

> **Integration Glue**: Track T3 (or coordinator right after landing) cleanly wires `main.go` (`config.CORSOrigins` -> `Handlers.CORSOrigins`, `xray.NewConfigManager` + `WithServiceName(cfg.ServiceName)`, `authSvc.SetInitialPasswordFile(repository.InitialPasswordFilePath(cfg.DBPath))`) and `router.go:97` (`JWTAuth` token-version validator when `handlers.Auth != nil`) so every track compiles cleanly in isolation!

---

## 2. Detailed Contracts

### 2.1 R1 — Auth / JWT / TOTP (`T1`)

1. **Domain Model (`internal/domain/setting.go`)**:
   ```go
   type AdminUser struct {
       ID           uint      `gorm:"primaryKey"`
       Username     string    `gorm:"uniqueIndex;not null"`
       PasswordHash string    `gorm:"not null"`
       TOTPSecret   string    `gorm:"default:''"`
       TOTPEnabled  bool      `gorm:"default:false"`
       TokenVersion int64     `gorm:"not null;default:0"`
       LastTOTPStep int64     `gorm:"not null;default:0"`
       CreatedAt    time.Time
       UpdatedAt    time.Time
   }
   ```
   - `default:0` guarantees zero-downtime GORM `AutoMigrate` and backward compatibility with existing active JWTs signed before M1 (missing JSON `tokenVersion` decodes as `0`) until the first password/2FA change bumps `TokenVersion` to `1`.

2. **JWT (`internal/pkg/jwt/jwt.go` & `internal/delivery/http/middleware/jwt.go`)**:
   - `Claims` adds `TokenVersion int64 \`json:"tokenVersion,omitempty"\``.
   - Add `GenerateTokenWithVersion(username string, tokenVersion int64, secret string, expiry time.Duration) (string, error)`; keep `GenerateToken(username, secret, expiry)` calling `GenerateTokenWithVersion(username, 0, secret, expiry)` so existing tests compile unchanged.
   - Define `type TokenVersionValidator func(ctx context.Context, username string, tokenVersion int64) error` in `middleware/jwt.go`.
   - `JWTAuth(secret string, validators ...TokenVersionValidator) gin.HandlerFunc`: after `ParseToken`, invokes any non-nil validator; if it returns error, aborts `401 Unauthorized` (`{"error": "token has been revoked or is invalid"}`).
   - `AuthService.ValidateTokenVersion(ctx context.Context, username string, tokenVersion int64) error`:
     - Uses `versionMu sync.RWMutex` + `versionCache map[string]int64` (lazy-loaded on cache miss via `adminRepo.GetByUsername`, updated synchronously inside `ChangePassword`, `Enable2FA`, `Disable2FA`, and cleared/updated safely). Eliminates per-request SQLite lock contention on 6s `/service/status` polling while maintaining instantaneous revocation!
     - If `adminRepo == nil` (only in synthetic `router_test.go` / `router_spa_test.go`), fails closed (`ErrUnauthorized`) on protected routes.
   - `SetupRouter`: when `handlers.Auth != nil` and its validator is available, passes `handlers.Auth.ValidateTokenVersion` into `middleware.JWTAuth(jwtSecret, ...)`. When `handlers.Auth == nil` (existing isolated unit tests `handler_agent_test.go`, `agent_e2e_test.go`, `handler_reality_test.go`), `JWTAuth(jwtSecret)` validates signature/expiry without nil-pointer panic. Update `handler_ticket_test.go` & `handler_user_test.go` to seed `admin` in SQLite so they pass real version validation!

3. **TOTP Anti-Replay (`internal/pkg/totp/totp.go` & `internal/service/auth_service.go`)**:
   - Add `ValidateWithStep(passcode, secret string) (int64, bool)` (and internal `validateAtWithStep(passcode, secret string, nowUnix int64) (int64, bool)` for deterministic unit testing!). Guard `step > 0` before checking `step - 1` so `uint64` never underflows. Keep `Validate(passcode, secret) bool` wrapping `ValidateWithStep`.
   - In `AuthService`, add `totpMu sync.Mutex` protecting the `GetByUsername` -> `ValidateWithStep` -> `matchedStep > admin.LastTOTPStep` -> `admin.LastTOTPStep = matchedStep` -> `Update` critical section:
     - `Login`: password checked BEFORE acquiring `totpMu` / validating TOTP so bad passwords never contend or touch TOTP state. If `matchedStep <= admin.LastTOTPStep`, return `ErrInvalid2FACode`. On success, persist `LastTOTPStep = matchedStep` and sign JWT with `admin.TokenVersion`.
     - `Enable2FA`: validates against server-held pending secret, checks `ok`, sets `admin.LastTOTPStep = matchedStep`, `admin.TOTPSecret = pending.secret`, `admin.TOTPEnabled = true`, `admin.TokenVersion++`, saves DB, updates `versionCache`, deletes pending secret, returns fresh JWT `(string, error)`.
     - `Disable2FA`: verifies password first, then under `totpMu` verifies current TOTP with `matchedStep > admin.LastTOTPStep`, sets `TOTPEnabled = false`, `TOTPSecret = ""`, `LastTOTPStep = 0`, `TokenVersion++`, saves DB, updates `versionCache`, returns fresh JWT `(string, error)`.
     - `ChangePassword`: verifies old password, updates `PasswordHash`, increments `TokenVersion++`, saves DB, updates `versionCache`, removes `initialPasswordFile` if configured, returns fresh JWT `(string, error)`.

4. **Server-Side `Setup2FA` Pending Secret (`internal/service/auth_service.go`, `handler_auth.go`, `web/`)**:
   - Add `pending2FAMu sync.Mutex` + `pending2FA map[string]pendingTOTP` (`{secret string, expiresAt time.Time}`, TTL `10 * time.Minute`, lazy cleanup of expired entries).
   - `Setup2FA(ctx, username)`: loads `admin` from DB; if `admin.TOTPEnabled`, return `Err2FAAlreadyEnabled` (`400 Bad Request`). Generates secret, stores in `pending2FA[username]`, returns `(secret, otpauthURL, nil)`.
   - `Enable2FA(ctx, username, clientSecret, passcode string) (string, error)`:
     - Loads `admin`; if `admin.TOTPEnabled`, return `Err2FAAlreadyEnabled` (`400`).
     - Looks up `pending2FA[username]`; if missing or expired, return `Err2FASetupExpired` (`400`, `"2fa setup session expired or not initiated, please restart setup"`).
     - If `clientSecret != ""` and `subtle.ConstantTimeCompare` fails against `pending.secret`, reject (`ErrInvalid2FASecret` -> `400`). Always validate `passcode` against `pending.secret`.
     - On invalid `passcode`, keep `pending2FA[username]` intact so user can retry (`auth_service_test.go:143-150`).
   - `Enable2FARequest` (`handler_auth.go`): `Secret string \`json:"secret"\`` (no `binding:"required"`), `Passcode string \`json:"passcode" binding:"required"\``.
   - Handler responses for `ChangePassword`, `Enable2FA`, `Disable2FA` include `"token": newToken` alongside existing fields (`"message"`, `"totpEnabled"`).
   - Frontend `web/src/views/SettingsView.vue`:
     - `changePassword`, `confirmEnable2FA`, `confirmDisable2FA`: if `res?.token`, call `localStorage.setItem('token', res.token)`.
     - `confirmEnable2FA`: send `{ passcode: setupPasscode.value }` (no longer sending `secret`).
     - `web/src/mock/index.ts`: return mock `token` on those 3 endpoints and accept `{ passcode }` on `/auth/2fa/enable`.

### 2.2 R2 — Master `panel.env` & Initial Password (`T2`)

1. **`deploy/install.sh` & `deploy/panel.service`**:
   - Add `CONF_DIR="/etc/xray-panel"` and `ENV_FILE="${CONF_DIR}/panel.env"`.
   - CSPRNG helper `generate_jwt_secret()`:
     - Try `openssl rand -hex 32` -> fallback `od -An -tx1 -N32 /dev/urandom | tr -d ' \n'` -> fallback `python3 -c 'import secrets; print(secrets.token_hex(32))'`.
     - Enforce `[[ ${#secret} -ge 64 ]]`; else print error and `exit 1`. Zero `date | md5sum` fallback!
   - Fresh install (`! -f "${SERVICE_FILE}"`):
     - `mkdir -p "${CONF_DIR}" && chmod 750 "${CONF_DIR}"`.
     - If `! -f "${ENV_FILE}"`, generate secret and write `PANEL_JWT_SECRET=${RANDOM_SECRET}` under `umask 077` + `chmod 600 "${ENV_FILE}"`.
     - Write `${SERVICE_FILE}` with `EnvironmentFile=-/etc/xray-panel/panel.env` (no inline `PANEL_JWT_SECRET`) and `chmod 644 "${SERVICE_FILE}"`.
   - Existing unit upgrade migration (`-f "${SERVICE_FILE}"`):
     - Check for uncommented inline `Environment=...PANEL_JWT_SECRET=...` in `${SERVICE_FILE}`.
     - If found: extract exact secret value (handling optional quotes), ensure `${CONF_DIR}` (`0750`), write/merge into `${ENV_FILE}` (`0600`) if `PANEL_JWT_SECRET=` not already present in `${ENV_FILE}`, rewrite `${SERVICE_FILE}` via temp file stripping only the inline `PANEL_JWT_SECRET` line and adding `EnvironmentFile=-/etc/xray-panel/panel.env` under `[Service]` if absent (preserving every other `Environment=` line like `PANEL_HOST`/`PANEL_PORT`), then `chmod 644 "${SERVICE_FILE}"`.
     - If `${ENV_FILE}` already exists, enforce `chmod 600 "${ENV_FILE}"`.
   - Update `install.sh` final banner: replace `admin / admin123` with `首次初始化默认管理员为 admin，随机初始密码见: /usr/local/xray-panel/data/initial-password.txt（查看: sudo cat ...，改密后自动删除；亦可首次启动前通过 PANEL_INIT_PASSWORD 指定）`.
   - Update `deploy/panel.service` to include `EnvironmentFile=-/etc/xray-panel/panel.env`.

2. **`internal/adapter/repository/sqlite_db.go`**:
   - Tighten `os.MkdirAll(dir, 0700)` (skip when `dir == "."` or memory DB).
   - Export `InitialPasswordFilePath(dbPath string) string` (returns `""` for `:memory:` / `file::memory:` SQLite DSNs, otherwise `filepath.Join(filepath.Dir(dbPath), "initial-password.txt")`).
   - When `count == 0`:
     - Read `initPass := strings.TrimSpace(os.Getenv("PANEL_INIT_PASSWORD"))`.
     - If `initPass == ""`: generate 20-char CSPRNG password (`crypto/rand` over unambiguous alnum/base64url alphabet, returning error on `rand.Read` failure).
     - Hash with `bcrypt.GenerateFromPassword([]byte(initPass), bcrypt.DefaultCost)` -> return error if non-nil!
     - `if err := db.Create(defaultAdmin).Error; err != nil { return nil, fmt.Errorf(...) }`.
     - If generated (not from env) and `passFile := InitialPasswordFilePath(dbPath); passFile != ""`: write `initPass + "\n"` atomically/exclusively with `0600` (`os.WriteFile` + `os.Chmod(passFile, 0600)` or `os.OpenFile(..., 0600)`), and log ONLY `slog.Warn("Default admin initialized with generated random password; read file and change password immediately", slog.String("username", "admin"), slog.String("password_file", passFile))` (ZERO plaintext password in logs!).

### 2.3 R3 — `/api/agent/*` Rate Limiting & Token Snapshot Cache (`T3`)

1. **`internal/delivery/http/router.go`**:
   - In `agentGroup`: add `agentLimiter := middleware.NewRateLimiter("120-M")` BEFORE `handlers.AgentAuth`.
2. **`internal/service/node_service.go`**:
   - Add dedicated `authCacheMu sync.RWMutex`, `authCache map[string]cachedNodeAuth` (`{node domain.Node}` or `{id uint, enabled bool, node domain.Node}`), `authCacheAt time.Time`, `authCacheDirty bool`, `authCacheTTL = 30 * time.Second`.
   - In `AuthenticateAgent(ctx, rawToken)`:
     - Compute `hash := domain.HashNodeToken(strings.TrimSpace(rawToken))`.
     - Fast read-lock check: if `!authCacheDirty && authCache != nil && time.Since(authCacheAt) < authCacheTTL`:
       - Hit -> return copy of cached `domain.Node` (check `Enabled` -> `ErrNodeDisabled` -> `403`).
       - Miss -> return `ErrInvalidAgentToken` (`401`) with **ZERO SQLite queries**!
     - Slow write-lock refresh (double-checked under `authCacheMu.Lock()`): call `s.nodeRepo.ListAll(ctx)`, rebuild `map[string]domain.Node` keyed by `n.TokenHash`, set `authCacheAt = time.Now()`, `authCacheDirty = false`, then look up `hash`.
     - Note: Call `s.invalidateAuthCache()` in `CreateNode`, `UpdateNode`, `RotateToken`, and `DeleteNode` (never holding `s.mu` while acquiring `authCacheMu` or keeping `authCacheMu` as a pure leaf lock!).
     - Edge case for direct-repo tests: if a unit test inserts a node directly via `nodeRepo.Create` without calling `NodeService.CreateNode`, `authCache == nil` initially triggers a fresh load! Only if a test inserts *after* a prior `AuthenticateAgent` call within 30s would it see stale cache — checked in research (`03-http-perms-cors.md:62`): zero tests do that, and `NodeService` tests all go through `CreateNode`/`RotateToken`!

### 2.4 R4 — Safe Xray `config.json` Permissions (`T4`) & Strict Same-Origin CORS (`T3`)

1. **Shared Permission Helper (`internal/pkg/fileperm/`)**:
   - `fileperm.go` (platform-neutral API + `fileperm_linux.go` (`//go:build linux`) + `fileperm_other.go` (`//go:build !linux`)):
     ```go
     type TargetOwnership struct {
         Mode     os.FileMode // 0640 or 0600
         Chown    bool
         UID      int
         GID      int
     }
     // ResolveXrayConfigTarget resolves least-privilege mode & ownership for Xray config.json.
     // Always safe for non-root xray.service (e.g., User=xray Group=xray -> 0640 root:xray;
     // User=nobody -> 0640 root:nogroup; User=root or non-root caller / non-Linux -> 0600).
     func ResolveXrayConfigTarget(configPath, serviceName string) TargetOwnership
     func ApplyOwnership(path string, target TargetOwnership) error
     ```
   - Linux resolution order (with testable package-level function hooks `lookupServiceUserGroup`, `lookupGroupID`, `lookupUserPrimaryGID`, `statOwner`, `geteuid`):
     1. If `geteuid() != 0`: return `{Mode: 0o600}` (non-root user/test cannot `chown`).
     2. Query systemd (`systemctl show -p User -p Group --value <serviceName>` with 2s timeout):
        - If succeeded and `user == "" || user == "root"`: xray runs as root -> `{Mode: 0o600, Chown: true, UID: 0, GID: 0}`!
        - If succeeded and non-root `user != ""`: resolve GID (prefer explicit `group` via `user.LookupGroup`, else primary GID of `user` via `user.Lookup`). Return `{Mode: 0o640, Chown: true, UID: 0, GID: gid}`!
     3. If `systemctl` fails (non-systemd container / unit test as root):
        - Check `statOwner(configPath)`: if existing file has `gid != 0`, return `{Mode: 0o640, Chown: true, UID: 0, GID: gid}`; if `uid != 0 && gid == 0`, return `{Mode: 0o600, Chown: true, UID: uid, GID: 0}`.
        - Otherwise if `user.LookupGroup("xray")` succeeds -> `{Mode: 0o640, Chown: true, UID: 0, GID: xrayGID}`; else `{Mode: 0o600}` + `slog.Warn`.
   - **Master (`internal/adapter/xray/config_parser.go`)**:
     - Add `serviceName string` field on `ConfigManager` (default `"xray"`) + `SetServiceName(name string)` (preserving `NewConfigManager(configPath, xrayBinPath)` signature for all existing callers/tests!).
     - Line 140 (`.bak`): change `0644` -> `0600` (and `os.Chmod(backupPath, 0600)` so existing `0644` `.bak` gets tightened on next write!).
     - Line 163 (temp file before `os.Rename`): apply `fileperm.ResolveXrayConfigTarget(c.configPath, c.serviceName)` + `fileperm.ApplyOwnership(tmpPath, target)` instead of hardcoded `os.Chmod(tmpPath, 0644)`!
   - **Agent (`internal/agent/config_manager.go`)**:
     - Line 142 (`tmpPath` before `xray run -test`): write with `0o600` (not `0o644`).
     - Line 155 (`.bak`): keep `0o600`.
     - Right before `os.Rename(tmpPath, m.cfg.ConfigPath)` (line 165) AND inside `rollbackLocked` (line 339): resolve via `fileperm.ResolveXrayConfigTarget(m.cfg.ConfigPath, m.cfg.ServiceName)` and apply ownership + mode (`0640` or `0600`) instead of `0o644`!

2. **CORS (`internal/config/config.go`, `internal/delivery/http/router.go`, `main.go`)**:
   - Add `CORSOrigins []string` to `config.Config`, parsed from `-cors-origins` / `PANEL_CORS_ORIGINS` (comma-separated, trimmed, trailing `/` stripped, wildcard `"*"` rejected/ignored).
   - Add `CORSOrigins []string` field to `deliveryHTTP.Handlers` (optional — empty by default, zero breaking change across all 8 test files!).
   - In `SetupRouter`:
     - Build exact allowlist map from `handlers.CORSOrigins`.
     - Replace unconditional `Access-Control-Allow-Origin: *` middleware:
       - Always add `Vary: Origin` when `Origin` header is present and allowlist is non-empty (or on matched origins).
       - If `origin := c.GetHeader("Origin"); origin != "" && allowlist[origin]`: set `Access-Control-Allow-Origin: origin`, `Vary: Origin`, `Access-Control-Allow-Headers`, `Access-Control-Allow-Methods`; if `OPTIONS`, abort `204`.
       - If `OPTIONS` with non-allowlisted `Origin`: do NOT set `Access-Control-Allow-Origin`, abort `204` (or `403` — `204` without `ACAO` is standard and browsers block the preflight cleanly; `403` for disallowed `Origin` on `OPTIONS` is even more explicit — let's return `403` on preflight `OPTIONS` when `Origin != ""` and not allowlisted, and omit `ACAO` on normal requests so same-origin requests without preflight are never affected!).
   - Wire `CORSOrigins: cfg.CORSOrigins` in `main.go:197`, and document `-cors-origins` / `PANEL_CORS_ORIGINS` in `README.md`.

---

## 3. Compatibility & Rollback Notes

- **Live `vps-jp` Upgrade**:
  - `AdminUser.TokenVersion` defaults to `0` -> active admin JWT continues working until next password/2FA change.
  - Existing DB already has `admin` -> `InitSQLite` does NOT touch password or create `initial-password.txt`.
  - `deploy/install.sh` automatically migrates existing inline `PANEL_JWT_SECRET` from `/etc/systemd/system/panel.service` into `0600 /etc/xray-panel/panel.env` without changing the secret or breaking `cloudflared`/sessions!
  - On Master restart (`main.go:138` `RecompileAndApply`), `/usr/local/etc/xray/config.json` automatically tightens from `0644 root:root` to `0640 root:xray` and `.bak` to `0600 root:root`, keeping `xray.service` (`User=xray, Group=xray`) 100% readable!
  - Remote Agents will tighten their own `config.json` once `xray-agent` is upgraded (can roll out together with M2 if desired, or right after M1).
