# Research Report: Finding #1 — JWT Invalidation, TOTP Anti-Replay & Server-Side Setup2FA

**Verification Status**: **CONFIRMED** across all 3 sub-claims (plus 1 related hardening gap discovered in `Setup2FA`/`Enable2FA` overwrite protection).  
**Scope**: Read-only code audit of backend auth/JWT/TOTP/HTTP middleware/repository/tests and frontend auth/settings flows.

---

## 1. Executive Summary & Claim-by-Claim Verification

| Sub-Claim | Verdict | Core Root Cause & Exact Anchors |
|---|---|---|
| **(1a) Password change / 2FA reset leaves old 7-day JWTs valid** | **CONFIRMED** | `jwt.Claims` (`internal/pkg/jwt/jwt.go:10-13`) only carries `username` + `RegisteredClaims` (`ExpiresAt`, `IssuedAt`, `Subject`). `AuthService.Login` (`internal/service/auth_service.go:74`) issues 7-day tokens without `TokenVersion`. `middleware.JWTAuth` (`internal/delivery/http/middleware/jwt.go:19-43`) only checks HMAC signature + expiry and never queries `AdminUser` or a version store. `AdminUser` (`internal/domain/setting.go:11-19`) has no `TokenVersion` column, and `ChangePassword` (`auth_service.go:90-116`), `Enable2FA` (`:137-159`), and `Disable2FA` (`:161-191`) never revoke prior tokens. |
| **(1b) TOTP codes are replayable within the 90s (`±1` step) window** | **CONFIRMED** | `totp.Validate` (`internal/pkg/totp/totp.go:107-133`) checks `currentStep-1`, `currentStep`, `currentStep+1` (`defaultPeriod = 30`, `totp.go:18,122`) and returns only `bool` without returning the matched step or recording consumed steps. Callers `AuthService.Login` (`auth_service.go:66`), `Enable2FA` (`:138`), and `Disable2FA` (`:175`) perform no replay check. Note: `/api/auth/login` has `5-M` per-IP rate limiting (`internal/delivery/http/router.go:73-74`), allowing up to 5 replays/min per IP (or more across IPs). |
| **(1c) `Setup2FA` secret is not server-held; `Enable2FA` trusts client `secret`** | **CONFIRMED** | `AuthService.Setup2FA` (`internal/service/auth_service.go:126-135`) generates a TOTP key and returns `(secret, url)` without persisting it server-side. `Enable2FARequest` (`internal/delivery/http/handler_auth.go:109-112`) requires client `secret`, and `AuthService.Enable2FA` (`auth_service.go:137-159`) validates `passcode` against the client-supplied `secret` and saves it directly to `admin.TOTPSecret` (`:147`). Furthermore, neither `Setup2FA` nor `Enable2FA` checks `if admin.TOTPEnabled`, allowing a holder of a valid JWT to overwrite an already-enabled 2FA secret without knowing the password or current 2FA code. |

---

## 2. Detailed Evidence & Codebase Analysis

### 2.1 Sub-claim (1a): JWT Lifecycle, Validation & Revocation Surface

1. **Token Claims & Signing (`internal/pkg/jwt/jwt.go`)**:
   - `Claims` (`internal/pkg/jwt/jwt.go:10-13`) contains only `Username string` (`json:"username"`) and `jwtlib.RegisteredClaims`.
   - `GenerateToken` (`internal/pkg/jwt/jwt.go:15-26`) sets `ExpiresAt`, `IssuedAt`, `Subject`, signed with HS256.
   - `AuthService.Login` (`internal/service/auth_service.go:74`) passes `7 * 24 * time.Hour` (7 days).
2. **Stateless Middleware (`internal/delivery/http/middleware/jwt.go`)**:
   - `JWTAuth(secret string)` (`internal/delivery/http/middleware/jwt.go:19-43`) parses the Bearer token via `paneljwt.ParseToken(tokenString, secret)` (`:34`), sets `c.Set("username", claims.Username)` (`:40`), and invokes `c.Next()`.
   - Wired in `SetupRouter` (`internal/delivery/http/router.go:96-97`): `authGroup.Use(middleware.JWTAuth(jwtSecret))`.
   - It does not access `adminRepo`, `AuthService`, or any token-version validator.
3. **Domain & SQLite Schema (`internal/domain/setting.go`, `internal/adapter/repository/`)**:
   - `domain.AdminUser` (`internal/domain/setting.go:11-19`) fields: `ID`, `Username`, `PasswordHash`, `TOTPSecret`, `TOTPEnabled`, `CreatedAt`, `UpdatedAt`.
   - `InitSQLite` (`internal/adapter/repository/sqlite_db.go:42-57`) runs `db.AutoMigrate(..., &domain.AdminUser{}, ...)` (`:51`). Adding `TokenVersion uint` (or `int64`, `gorm:"not null;default:0"` / `default:1`) will auto-migrate cleanly on existing SQLite DBs without manual SQL.
   - `GORMAdminRepository` (`internal/adapter/repository/setting_repo.go:50-73`) exposes `GetByUsername`, `Update` (`Save(admin)`), and `Create`.
   - Note SQLite concurrency (`internal/adapter/repository/sqlite_db.go:27-38`): `sqlDB.SetMaxOpenConns(1)` with WAL mode. Every HTTP request hitting DB directly serializes on the single SQLite connection, whereas an in-memory write-through/lazy-loaded version cache in `AuthService` (protected by `sync.RWMutex`) avoids DB contention on frequent polling (`App.vue:840` polls `/service/status` every 6s; `NodesView` polls `/admin/nodes`).
4. **Credential-Mutation Paths**:
   - `ChangePassword` (`internal/service/auth_service.go:90-116`, `internal/delivery/http/handler_auth.go:57-80`): updates `PasswordHash` and returns `{"message": "password updated successfully"}` (`handler_auth.go:79`). No version bump, no new token returned.
   - `Enable2FA` (`auth_service.go:137-159`, `handler_auth.go:114-137`): sets `TOTPSecret`, `TOTPEnabled = true`, returns `{"message": "2fa enabled successfully", "totpEnabled": true}`.
   - `Disable2FA` (`auth_service.go:161-191`, `handler_auth.go:144-175`): clears `TOTPSecret`, `TOTPEnabled = false`, returns `{"message": "2fa disabled successfully", "totpEnabled": false}`.
   - Note: There is no separate `Reset2FA` method; resetting 2FA is performed via `Disable2FA` followed by `Setup2FA` + `Enable2FA`.
5. **Frontend Impact (`web/src/`)**:
   - `web/src/api/index.ts:9-28`: attaches `localStorage.getItem('token')` (`:10-12`); on any `401`, removes `token` and executes `window.location.href = '/login'` (`:20-25`).
   - `web/src/App.vue:839-840`: runs `setInterval(pollCoreStatus, 6000)` on authenticated layout.
   - `web/src/views/SettingsView.vue:1151-1170` (`changePassword`): posts to `/auth/change-password`, shows success toast, clears inputs, and stays on `/settings`. **If the backend invalidates the caller's current JWT without issuing a replacement token (or having frontend explicitly log out), `App.vue`'s 6-second `pollCoreStatus` will hit `401` and unexpectedly hard-redirect the user to `/login` seconds later.**
   - Same applies to `confirmDisable2FA` (`SettingsView.vue:1210-1235`) and `confirmEnable2FA` (`SettingsView.vue:1189-1208`) if they bump `TokenVersion`.
6. **Existing Test Wiring & Blast Radius (CRITICAL)**:
   - Tests that wire `SetupRouter` with `Handlers.Auth == nil` and NO seeded `AdminUser` row in SQLite:
     - `internal/delivery/http/handler_agent_test.go:55-71` (uses `middleware.GenerateToken("admin", jwtSecret, time.Hour)`)
     - `internal/delivery/http/agent_e2e_test.go:185-199, 598-611, 995-1013, 1483-1501, 2112-2126` (uses `middleware.GenerateToken("admin", jwtSecret, time.Hour)`)
     - `internal/delivery/http/handler_reality_test.go:90-95` (uses `middleware.GenerateToken("admin", jwtSecret, time.Hour)`, no DB)
   - Tests that wire `Handlers.Auth != nil` with SQLite `AutoMigrate(..., &domain.AdminUser{})` **but do NOT insert an `AdminUser` row** AND forge JWTs via `jwt.MapClaims{"sub":"admin","username":"admin","exp":...}` (no `tokenVersion` claim):
     - `internal/delivery/http/handler_ticket_test.go:39-54, 70-73, 160-163`
     - `internal/delivery/http/handler_user_test.go:39-54, 70-75`
   - Tests with `service.NewAuthService(nil, "secret")` (only hit static/404 routes):
     - `internal/delivery/http/router_test.go:29-31`
     - `internal/delivery/http/router_spa_test.go:18-21`
   - **Implication**: If `JWTAuth` checks `AdminUser` existence & `TokenVersion` in DB when a validator/authSvc is wired, `handler_ticket_test.go` and `handler_user_test.go` MUST be updated to seed the `admin` user (and include matching `tokenVersion`, or align default `TokenVersion = 0` / `1` with `GenerateToken`), and `SetupRouter` should handle `handlers.Auth == nil` (or expose an explicit optional validator parameter/hook) gracefully without breaking `handler_agent_test.go`, `agent_e2e_test.go`, and `handler_reality_test.go` (or update those tests too).

---

### 2.2 Sub-claim (1b): TOTP Replay Within 90s Window

1. **Current Implementation (`internal/pkg/totp/totp.go`)**:
   - `Validate(passcode, secret string) bool` (`totp.go:107-133`) computes `currentStep := uint64(now / defaultPeriod)` (`:119`) and checks `{currentStep - 1, currentStep, currentStep + 1}` (`:122`).
   - Returns `true` on match without exposing which `step` matched, and holds no state.
   - Minor boundary note: `currentStep - 1` at `totp.go:122` would underflow `uint64` if `now < 30` (only theoretical for synthetic epoch-0 tests).
2. **All Callers**:
   - `AuthService.Login` (`internal/service/auth_service.go:65-72`)
   - `AuthService.Enable2FA` (`internal/service/auth_service.go:137-140`)
   - `AuthService.Disable2FA` (`internal/service/auth_service.go:175-177`)
3. **Replay Storage & Concurrency Analysis**:
   - **RFC 6238 §5.2 monotonic step check**: Returning `(step int64, ok bool)` from a new helper (e.g. `totp.ValidateWithStep` while keeping `totp.Validate` for compatibility) and requiring `matchedStep > lastTOTPStep` prevents both exact-step replay AND backward-step replay (`T` then `T-1`) within the 90s window.
   - **Memory vs DB (`LastTOTPStep int64` on `domain.AdminUser`)**:
     - *In-memory map (`map[string]int64` under `sync.Mutex`)*: Zero DB migration, fast, bounded by admin count, but cleared on panel restart (reopening a ≤90s replay window across restarts).
     - *DB column `LastTOTPStep int64` + mutex / atomic conditional update*: Survives panel restarts; must synchronize check-and-consume under a `sync.Mutex` in `AuthService` (and/or `WHERE username = ? AND last_totp_step < ?`) to eliminate TOCTOU race conditions on concurrent `Login` requests with the same passcode.
   - **Cross-operation edge cases**:
     - On `Enable2FA` success, recording `admin.LastTOTPStep = matchedStep` prevents the activation passcode from being immediately replayed on `Login` or `Disable2FA`.
     - On `Disable2FA` success, resetting `admin.LastTOTPStep = 0` ensures future re-enrollment is clean.
     - Note UX consequence: If an admin logs in with 2FA and within the same 30s step goes to Settings to `Disable2FA`, they must wait for the next 30s TOTP code (standard RFC 6238 behavior).
     - Password check happens *before* TOTP check in both `Login` (`auth_service.go:57-72`) and `Disable2FA` (`:167-177`), and invalid passcodes do not advance `LastTOTPStep`, so unauthenticated attackers cannot DoS/burn valid TOTP steps.

---

### 2.3 Sub-claim (1c): Server-Side Pending Secret for `Setup2FA` / `Enable2FA`

1. **Current Implementation**:
   - `AuthService.Setup2FA` (`internal/service/auth_service.go:126-135`): statelessly generates and returns `(secret, otpauthUrl)`.
   - `AuthHandler.Enable2FA` (`internal/delivery/http/handler_auth.go:109-137`): binds `Enable2FARequest` (`Secret string \`json:"secret" binding:"required"\``, `Passcode string \`json:"passcode" binding:"required"\``) and forwards client `req.Secret` to `authSvc.Enable2FA`.
   - `AuthService.Enable2FA` (`internal/service/auth_service.go:137-159`): validates `totp.Validate(passcode, secret)` against client `secret` and writes `admin.TOTPSecret = secret` (`:147`), `admin.TOTPEnabled = true` (`:148`).
   - **Missing already-enabled guard**: Neither `Setup2FA` nor `Enable2FA` checks `if admin.TOTPEnabled`. With a stolen JWT, an attacker can call `POST /api/auth/2fa/enable` with a self-chosen `secret` and overwrite the victim's active 2FA secret without passing `Disable2FA` (which requires password + current TOTP).
2. **Frontend & Mock Contract (`web/src/`)**:
   - `SettingsView.vue:1175`: `await api.get('/auth/2fa/setup')` -> displays `res.otpauthUrl` QR code & `res.secret`.
   - `SettingsView.vue:1196-1199`: `await api.post('/auth/2fa/enable', { secret: totpSetupData.value.secret, passcode: setupPasscode.value })`.
   - `web/src/mock/index.ts:1090-1102`: handles `/auth/2fa/setup` and `/auth/2fa/enable`.
3. **Server-Side Pending Secret Lifecycle & Edge Cases**:
   - Store pending secret server-side per `username` with a TTL (e.g., 10 minutes) in `AuthService` (bounded in-memory map `pending2FA map[string]pendingSecret` guarded by `sync.Mutex`, or DB columns if persistence across restart is desired — in-memory TTL map is KISS and avoids writing unconfirmed secrets to SQLite).
   - **Retry on wrong passcode**: Existing unit test `TestAuthService_2FALifecycle` (`internal/service/auth_service_test.go:137-153`) calls `Setup2FA`, then calls `Enable2FA` with `"000000"` (`:143`, expects `ErrInvalid2FACode`), and then calls `Enable2FA` with `validCode` (`:150`, expects success). Therefore, failed passcode validation MUST NOT delete the pending secret; only successful `Enable2FA` (or a subsequent `Setup2FA` call / TTL expiration) should consume/replace it.
   - **Backward compatibility**: Dropping `binding:"required"` from `Enable2FARequest.Secret` (making `secret` optional in JSON and ignored in favor of the server-stored pending secret, or rejecting if a non-empty `secret` does not match the server-held pending secret) keeps existing clients/scripts working while closing the trust boundary.

---

## 3. User-Owned Product / UX / API-Contract Decisions Required

Before implementation (`design.md` / `task.py start`), the following product/API decisions should be confirmed with the user:

1. **Session UX on `ChangePassword` (and `Disable2FA` / `Enable2FA`)**:
   - **Option A (Recommended — Seamless current session, kick all others)**: `ChangePassword` (and `Disable2FA` / `Enable2FA` if included) increments `TokenVersion`, generates and returns a fresh `token` in the JSON response (`{"message": "...", "token": "<new-jwt>"}`), and `SettingsView.vue` updates `localStorage.setItem('token', res.token)`. Current browser stays logged in smoothly while all stolen/other-device JWTs immediately get `401`.
   - **Option B (Force re-login everywhere)**: Backend returns only `{"message": "..."}` and revokes all tokens; `SettingsView.vue` immediately removes `localStorage.token`/`username` and navigates to `/login` so the user re-authenticates cleanly (avoiding the jarring 6-second delayed `401` redirect from `App.vue:840`).
2. **Which auth mutations bump `TokenVersion`?**
   - Definitely `ChangePassword` and `Disable2FA` (weakening auth factor / resetting 2FA).
   - Also `Enable2FA`? Bumping on `Enable2FA` too guarantees any pre-2FA leaked session cannot bypass the newly enabled 2FA requirement (with Option A issuing a fresh post-2FA token to the current session, this is zero-friction).
3. **`Enable2FA` API Contract (`POST /api/auth/2fa/enable`)**:
   - **Option A (Recommended — Backward-compatible)**: Remove `binding:"required"` from `Enable2FARequest.Secret`; backend always uses the server-held pending secret for `username` (and optionally rejects with `400` if client supplies a non-empty `secret` that doesn't match the pending secret, or simply ignores `req.Secret`). Update `SettingsView.vue` to only send `{ passcode }`.
   - **Option B (Strict breaking change)**: Remove `secret` from `Enable2FARequest` completely and require `{ passcode }` only.
4. **`Enable2FA` / `Setup2FA` when `TOTPEnabled == true`**:
   - Should `Setup2FA` and `Enable2FA` return `400 Bad Request` (`2fa is already enabled`) when `admin.TOTPEnabled` is already `true` (requiring `Disable2FA` with password + current TOTP first)? *(Recommended: Yes — closes JWT-only 2FA takeover).*
5. **TOTP Anti-Replay & Pending-Secret Storage**:
   - **TOTP Anti-Replay**: Persist `LastTOTPStep int64` on `domain.AdminUser` (survives restarts + mutex/CAS race-safe) vs in-memory map (lost on restart). *(Recommended: DB `LastTOTPStep` + `AuthService` mutex).*
   - **Pending 2FA Secret**: In-memory per-username map with 10-minute TTL (simple, no unconfirmed secret on disk) vs DB columns. *(Recommended: In-memory map with TTL).*

---

## 4. Discovered `.trellis/spec/` Paths for `implement.jsonl` / `check.jsonl`

- `D:/code/Workspace/xray-panel/.trellis/spec/backend/index.md`
- `D:/code/Workspace/xray-panel/.trellis/spec/backend/database-guidelines.md`
- `D:/code/Workspace/xray-panel/.trellis/spec/backend/error-handling.md`
- `D:/code/Workspace/xray-panel/.trellis/spec/backend/quality-guidelines.md`
- `D:/code/Workspace/xray-panel/.trellis/spec/frontend/index.md`
- `D:/code/Workspace/xray-panel/.trellis/spec/frontend/api-and-dataflow.md`
