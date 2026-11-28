# Deploy & CI Security Hardening Audit (Findings #2, #3, #7)

> Auditor: `aud-deploy-ci` (Read-Only)  
> Scope: Finding #2 (`install-agent.sh` & `RenderInstallScript`), Finding #3 (`install.sh` / `panel.service` & `sqlite_db.go` default admin), Finding #7 (`.github/workflows/release.yml` & CI alignment)

---

## Executive Summary

| Finding | Status | Severity | Key Verified Gap(s) | Primary Anchors |
| :--- | :--- | :--- | :--- | :--- |
| **#2** Agent binary verification | **Confirmed (+expanded)** | High | Both `deploy/install-agent.sh` **and** `NodeService.RenderInstallScript` only check `! -s` before stopping `xray-agent` and overwriting `/usr/local/bin/xray-agent` — zero SHA-256 verification, zero ELF header check, zero pre-stop smoke test, zero rollback. Also discovered **`cmd/agent/main.go` lacks `-v`/`--version` flag** (breaks naive `--version` smoke test against existing `v2.8.1` releases). | `deploy/install-agent.sh:73-95`, `internal/service/node_service.go:743-765`, `cmd/agent/main.go:37-51`, `.github/workflows/release.yml:158-163` |
| **#3** Master secret perms & default admin | **Confirmed (+extra bugs)** | High | `deploy/install.sh` writes `PANEL_JWT_SECRET` inline into `0644` `/etc/systemd/system/panel.service` (unlike Agent's `0600` `/etc/xray-agent/agent.env`), has an entropy truncation bug (`head -c 64 /dev/urandom \| tr -dc A-Za-z0-9` averages ~15.5 chars, not 32!) + weak `date +%s%N \| md5sum` fallback; `sqlite_db.go` hardcodes `admin / admin123`, ignores `bcrypt`/`db.Create` errors, and has **no `MustChangePassword` mechanism** anywhere in the codebase. | `deploy/install.sh:6,50-73,89`, `deploy/panel.service:1-27`, `internal/adapter/repository/sqlite_db.go:23,59-71`, `internal/domain/setting.go:11-19`, `internal/service/auth_service.go:25-116` |
| **#7** Release workflow hardening | **Confirmed (+CI drift)** | Medium | `.github/workflows/release.yml` hardcodes `TAG_VERSION="v2.8.1"` in **two** jobs (`build-binaries` and `build-agent-binaries`), uses floating `go-version: 'stable'` instead of `go-version-file: go.mod` (`go 1.26`), and runs **zero** `go vet`, `go test`, or `npm run typecheck` before publishing release assets. Bonus: `ci.yml` also uses `go-version: 'stable'` and stale `v2.6.7-ci` version string. | `.github/workflows/release.yml:27-33,73-93,116-134,142-172`, `.github/workflows/ci.yml:18-21,79-93`, `go.mod:3`, `mise.toml:1-3` |

---

## Finding #2: `xray-agent` Download Integrity, ELF/Smoke Validation & Rollback

### 1. Verified Code Evidence

1. **`deploy/install-agent.sh:73-95`**:
   - Line `73`: `AGENT_BIN_URL="${AGENT_BIN_URL:-https://github.com/coding-leaf/xray-panel/releases/latest/download/xray-agent-linux-${ARCH}}"`
   - Lines `74-75`: Creates `TMP_BIN="$(mktemp /tmp/xray-agent.XXXXXX)"` with `trap 'rm -f "${TMP_BIN}"' EXIT`.
   - Lines `78-85`: Downloads via `curl -fsSL --retry 3 --connect-timeout 15` or `wget -qO`.
   - Lines `87-90`: **Only checks `[[ ! -s "${TMP_BIN}" ]]`**. A 404/CDN error page (if non-empty without `-f` on wget), truncated binary, HTML captive portal, wrong-arch ELF, or tampered binary passes this check.
   - Lines `92-95`: Immediately executes `systemctl stop xray-agent` and `install -m 0755 "${TMP_BIN}" "${BIN_PATH}"` with **no backup or rollback** if replacement or restart (lines `135-150`) fails.
2. **`internal/service/node_service.go:701-800` (`NodeService.RenderInstallScript`) — Duplicate Gap**:
   - Line `743`: Uses the identical default `AGENT_BIN_URL`.
   - Lines `744-765`: Contains the **exact same** unverified download -> `[ ! -s "$TMP_BIN" ]` -> `systemctl stop xray-agent` -> `install -m 0755 "$TMP_BIN" /usr/local/bin/xray-agent` sequence.
   - Line `722`: Uses `NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"` — **cross-layer contract**: `web/src/views/nodes/components/NodeTokenModal.vue:257-260` performs exact string replacement on `'NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"'`, so this line MUST remain verbatim.
   - Line `796`: Runs `systemctl enable --now xray-agent` (whereas `deploy/install-agent.sh:134-135` runs `systemctl enable` + `systemctl restart` + health check).
3. **Existing Tests & Consumers**:
   - `internal/service/node_service_test.go:154-160`: Asserts master URL presence and no plaintext token leak.
   - `internal/service/node_service_test.go:1223-1285` (`TestNodeService_RenderInstallScript_EnvFileAndInterval`): Asserts 20 exact substrings (including `AGENT_BIN_URL`, default GitHub release URL, `curl -fsSL`, `wget -qO`, `install -m 0755 "$TMP_BIN" /usr/local/bin/xray-agent`, `/etc/xray-agent/agent.env`, `0600`, `EnvironmentFile=/etc/xray-agent/agent.env`, `--interval 60s`, `XRAY_AGENT_ENV_EOF`, `XRAY_AGENT_SERVICE_EOF`) and forbids bare `<<EOF` and `--token` in `ExecStart`.
   - `web/src/views/nodes/components/NodeTokenModal.vue:207-208,246-261`:
     - One-line install command fetches `https://raw.githubusercontent.com/coding-leaf/xray-panel/master/deploy/install-agent.sh` and pipes into `sudo MASTER_URL=... AGENT_TOKEN=... bash`.
     - Expandable full script displays `GET /api/admin/nodes/:id/install-script` (`internal/delivery/http/handler_node.go:205` -> `RenderInstallScript`).
   - `README.md:105-131`: Documents both one-line install and custom `AGENT_BIN_URL` override (`README.md:123-127`).
4. **Release Checksum Asset Format (`.github/workflows/release.yml:158-163`)**:
   - Command: `cd release-assets && sha256sum * > checksums-sha256.txt`
   - Filename: **`checksums-sha256.txt`** (sibling of `xray-agent-linux-amd64` and `xray-agent-linux-arm64` under `/releases/latest/download/` or `/releases/download/<tag>/`).
   - Line format: `<64-hex-lowercase>  <asset-filename>` (two spaces, bare filename, e.g. `<sha256>  xray-agent-linux-amd64`).
   - Exact asset extraction regex/awk: match `$2 == asset || $2 == ("*" asset)` so both GNU text-mode (`  `) and binary-mode (` *`) formats parse cleanly without prefix collision.
5. **Critical Discovery — `cmd/agent/main.go` Has No `-v` / `--version` Flag**:
   - `cmd/agent/main.go:19` defines `var Version = "v2.8.1"` (injected via `-X 'main.Version=...'` at `release.yml:133`), **but lines `37-51` do NOT register `-v` or `-version` flags** (unlike master `internal/config/config.go:47-48,73-76`).
   - Therefore, running `"${TMP_BIN}" --version` against any currently published `xray-agent` (`v2.8.1`) will fail with `flag provided but not defined: -version` (exit code 2)!

### 2. Edge Cases & Remediation Blueprint

| Edge Case | Risk if Mishandled | Recommended Handling |
| :--- | :--- | :--- |
| **Default vs. Custom `AGENT_BIN_URL`** | Custom mirrors (`README.md:124`) may host only the binary without sibling `checksums-sha256.txt`, or rename the file. Silently skipping checksums on default URL would allow MITM/tampering. | 1. Introduce optional `AGENT_BIN_SHA256` (pinned 64-hex) and `AGENT_CHECKSUMS_URL` (explicit checksums file URL).<br>2. If `AGENT_BIN_SHA256` is set -> **mandatory strict match** (ignore remote checksums file).<br>3. Else if using the default GitHub Releases URL (or explicit `AGENT_CHECKSUMS_URL`) -> fetch sibling `checksums-sha256.txt` and **fail-closed** on fetch failure, missing entry, or hash mismatch.<br>4. Else (custom `AGENT_BIN_URL` without `AGENT_BIN_SHA256`/`AGENT_CHECKSUMS_URL`) -> try sibling `${AGENT_BIN_URL%/*}/checksums-sha256.txt`; if unavailable, **decision point**: fail-closed unless `ALLOW_UNVERIFIED_AGENT_BIN=1` (recommended) OR warn & continue after ELF+smoke check. |
| **`sha256sum` vs `shasum` portability** | Minimal Linux/BSD images may lack `sha256sum`. | Helper `compute_sha256()`: prefer `sha256sum`, fallback `shasum -a 256`, fallback `openssl dgst -sha256`; fail-closed if none available when verification is active. |
| **ELF Magic & Architecture Check** | `file`/`xxd` often missing on minimal VPS; wrong-arch binary crashes after `systemctl stop`. | Use POSIX `od`: verify bytes `0..3` == `7f454c46` (`\x7fELF`), byte `4` == `02` (ELF64), and bytes `18..19` (`e_machine` LE) == `3e00` (`amd64`) or `b700` (`arm64`) **before** `systemctl stop`. |
| **Pre-Stop Smoke Test (`--version` vs `-h`)** | Calling `--version` alone breaks existing `v2.8.1` binaries on GitHub Releases! | 1. Add `-v` / `-version` flag to `cmd/agent/main.go` (mirroring `internal/config/config.go:47-48,73-76`, printing `xray-agent <Version>` and exiting 0).<br>2. In both `deploy/install-agent.sh` and `RenderInstallScript`, `chmod 0755 "${TMP_BIN}"` and run `"${TMP_BIN}" --version >/dev/null 2>&1 \|\| "${TMP_BIN}" --help >/dev/null 2>&1` (Go `flag.ExitOnError` exits `0` on `-h`/`--help`, working on **both** legacy `v2.8.1` and new `v2.8.2+` binaries) **before** `systemctl stop xray-agent`. |
| **Backup & Rollback** | If `install` or `systemctl restart` fails after stopping old agent, node loses remote management permanently. | Before `systemctl stop`, if `${BIN_PATH}` exists, copy to `BACKUP_BIN="$(mktemp /tmp/xray-agent-backup.XXXXXX)"` (cleaned up on EXIT). On `install` failure or post-restart `systemctl is-active` failure, restore `install -m 0755 "${BACKUP_BIN}" "${BIN_PATH}"`, `systemctl restart xray-agent.service`, log rollback warning, and exit non-zero. |
| **Script Parity** | Fixing only `deploy/install-agent.sh` leaves `RenderInstallScript` vulnerable. | Apply identical checksum + ELF + smoke-test + rollback logic to **both** `deploy/install-agent.sh` and `internal/service/node_service.go:RenderInstallScript`, preserving `NodeTokenModal.vue:258` placeholder & updating `node_service_test.go` + `README.md:123-131`. |

---

## Finding #3: Master `panel.service` Secret Permissions, Weak Secret Fallback & Hardcoded `admin / admin123`

### 1. Verified Code Evidence

#### A. `PANEL_JWT_SECRET` in `0644` `panel.service` & Weak Entropy/Fallback
1. **`deploy/install.sh:6,50-73`**:
   - Line `6`: Uses `set -e` (not `set -euo pipefail`).
   - Line `51`:
     ```bash
     RANDOM_SECRET=$(head -c 64 /dev/urandom 2>/dev/null | tr -dc A-Za-z0-9 | head -c 32 || date +%s%N | md5sum | head -c 32)
     ```
     - **Verified Bug #1 (Weak Fallback)**: Falls back to `date +%s%N | md5sum | head -c 32` — timestamp-based MD5, trivial to brute-force offline.
     - **Verified Bug #2 (Severe Entropy Truncation)**: `head -c 64 /dev/urandom` reads only 64 raw bytes; filtering to `[A-Za-z0-9]` keeps `62/256 ≈ 24.2%` of bytes, yielding **~15.5 characters on average** (not 32!), and `head -c 32` still exits `0`!
   - Lines `52-71`: Writes `Environment="PANEL_JWT_SECRET=${RANDOM_SECRET}"` directly into `/etc/systemd/system/panel.service` under default umask (`0644`, world-readable by any local user).
   - Line `50`: `if [[ ! -f "${SERVICE_FILE}" ]]; then` — on upgrades (triggered by `deploy.sh:25-26` and `deploy.ps1:16,20`, which `scp` `panel` + `deploy/install.sh` to `/tmp/` and run `sudo bash install.sh`), existing VPS units are never migrated!
2. **`deploy/panel.service:1-27`**:
   - Template unit file has no `EnvironmentFile=` directive and only commented `Environment=` examples (does not even show `PANEL_JWT_SECRET`).
3. **`main.go:85-103` & `internal/config/config.go:61`**:
   - `config.go:61` reads `PANEL_JWT_SECRET` (fallback `JWT_SECRET`, default `""`).
   - `main.go:86-103`: If empty, loads `jwt_secret` from SQLite `settings` or generates 32 random bytes (`crypto/rand`, 64 hex chars) and persists to SQLite. Keeping `PANEL_JWT_SECRET` in a `0600` env file is still superior for production because it separates the signing key from `panel.db` backups/dumps.

#### B. Hardcoded `admin / admin123` & Absence of `MustChangePassword`
1. **`internal/adapter/repository/sqlite_db.go:23,59-71`**:
   - Line `23`: `os.MkdirAll(dir, 0755)` (directory permissions `0755` on manual runs; `deploy/install.sh:27` tightens `DATA_DIR` to `700`).
   - Lines `59-71`:
     ```go
     var count int64
     db.Model(&domain.AdminUser{}).Count(&count)
     if count == 0 {
         hash, _ := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
         defaultAdmin := &domain.AdminUser{
             Username:     "admin",
             PasswordHash: string(hash),
             CreatedAt:    time.Now(),
             UpdatedAt:    time.Now(),
         }
         db.Create(defaultAdmin)
     }
     ```
   - **Verified Extra Bugs**: Both `bcrypt.GenerateFromPassword` error (line `63`) and `db.Create(defaultAdmin)` error (line `70`) are silently ignored (violates `AGENTS.md` §3).
2. **`MustChangePassword` Today**: **Does NOT exist anywhere in the codebase** (`rg -n "MustChange|must_change"` = 0 matches).
   - `internal/domain/setting.go:11-19`: `AdminUser` has only `ID`, `Username`, `PasswordHash`, `TOTPSecret`, `TOTPEnabled`, `CreatedAt`, `UpdatedAt`.
   - `internal/service/auth_service.go:25-29,48-116` & `internal/delivery/http/handler_auth.go:45-49,89-92`: Return only `token`, `username`, `totpEnabled`.
3. **Test & Frontend Impact Audit**:
   - **Go Tests relying on `admin123`**: **ZERO (0)!**
     - `internal/service/auth_service_test.go:40-135` and `internal/delivery/http/handler_auth_test.go:21-125` use `mockAdminRepo` with custom passwords (`"correct-password"`, `"old-password"`).
     - `internal/adapter/repository/sqlite_db_test.go:9-67` calls `InitSQLite(dbPath)` and only checks SQLite pragmas + `MaxOpenConnections == 1`.
     - 12+ other test call sites invoke `repository.InitSQLite(dbPath)` (`node_repo_test.go:17`, `bot_test.go:1289`, `traffic_sync_test.go:608`, `handler_agent_test.go:26`, `agent_e2e_test.go:156,567,961,1450,1823,2082`, `config_service_test.go:1592,1748,1794`) — none authenticate with `admin123`.
     - *Warning*: Making `InitSQLite` fail when `PANEL_INIT_PASSWORD` is unset **would break all 13+ `InitSQLite` test call sites** unless guarded or auto-generated!
   - **Frontend (`web/src/views/LoginView.vue:158-167,241-245` & `web/src/mock/index.ts:62-67`)**:
     - `fillDemoAccount` sets `password.value = 'admin123'`, strictly gated behind `<div v-if="isDemo">` (`isMockMode()`), where `web/src/mock/index.ts:62-67` returns a mock JWT without checking credentials. Production login is unaffected.
   - **Docs & Spec references**:
     - `deploy/install.sh:89`: prints `初始默认账户: admin / admin123`.
     - `README.md:197`: states `初始管理员账户为 admin / admin123`.
     - `.trellis/spec/backend/database-guidelines.md:23`: documents `库为空时自动创建 admin / admin123`.
   - **Logging Spec Constraint (`.trellis/spec/backend/logging-guidelines.md:118`)**:
     - **Hard red line**: `"新增日志时不得把 secret、Token、密码、提件码明文写入属性值。"`
     - Also `journalctl -u panel` is persistent and often readable by `adm`/`systemd-journal` groups. Therefore, any auto-generated initial password **MUST NOT be logged via `slog.*`**!

### 2. Directory Convention & Existing VPS Migration Plan (`panel.env`)

- **Recommended Path**: `/etc/xray-panel/panel.env` (`CONF_DIR="/etc/xray-panel"`, dir mode `0750`, file mode `0600`) — mirrors Linux FHS and `deploy/install-agent.sh:15,17,98-112` (`/etc/xray-agent/agent.env`), and cleanly separates secrets from `/usr/local/xray-panel`.
  - *(Alternative: `/usr/local/xray-panel/data/panel.env` under `chmod 700` `DATA_DIR`; less idiomatic than `/etc/xray-panel/panel.env`, and `panel.env` shouldn't live inside `data/` if users back up `data/`.)*
- **Secret Generation (`deploy/install.sh`)**:
  - Replace line `51` with a fail-closed CSPRNG helper:
    1. `openssl rand -hex 32` (256-bit / 64 hex chars)
    2. Fallback: `od -An -tx1 -N32 /dev/urandom | tr -d ' \n'` (POSIX, exact 32 bytes = 64 hex chars)
    3. Fallback: `python3 -c 'import secrets; print(secrets.token_hex(32))'`
    4. Validate `[[ "${#RANDOM_SECRET}" -ge 64 ]]` else fail-closed (`exit 1`) — **never** `date | md5sum`.
- **Safe Existing VPS Upgrade Migration (Zero Session Loss, Preserves User Overrides)**:
  - `deploy/panel.service` & fresh `deploy/install.sh`: write `EnvironmentFile=-/etc/xray-panel/panel.env` (note `-` prefix so manual runs without the file never fail) and `chmod 0644 "${SERVICE_FILE}"`.
  - On upgrade when `${SERVICE_FILE}` already exists:
    1. Detect inline `Environment=...PANEL_JWT_SECRET=...` in `${SERVICE_FILE}`.
    2. If found:
       - Extract the exact existing secret value (preserving active admin JWT sessions!).
       - Create `/etc/xray-panel` (`0750`) and write/merge `PANEL_JWT_SECRET=<extracted>` into `/etc/xray-panel/panel.env` under `umask 077` + `chmod 0600`.
       - Rewrite `${SERVICE_FILE}` via temp file + atomic `mv`: strip **only** the inline `PANEL_JWT_SECRET` `Environment=` line, and insert `EnvironmentFile=-/etc/xray-panel/panel.env` under `[Service]` if not already present — **preserving** all other custom user lines (`PANEL_HOST=0.0.0.0`, `PANEL_PORT`, etc.).
       - `chmod 0644 "${SERVICE_FILE}"`.
    3. If not found: do NOT clobber `${SERVICE_FILE}` (user may rely on SQLite `jwt_secret` or custom config); if `${ENV_FILE}` already exists, enforce `chmod 0600 "${ENV_FILE}"`.

### 3. Default Admin Password Options & Trade-Offs (User Decision Needed)

| Option | Behavior on Fresh Boot (`AdminUser` count == 0) | Security | Test & Install UX Impact | Scope |
| :--- | :--- | :--- | :--- | :--- |
| **Option A (Recommended)**<br>`PANEL_INIT_PASSWORD` env + CSPRNG random fallback to `0600` file | If `PANEL_INIT_PASSWORD` is set (≥ 8 chars), hash & use it. Otherwise generate CSPRNG 16–20 char password, persist bcrypt hash, write to `0600` `<db_dir>/initial-password.txt` (auto-deleted upon first `ChangePassword`), and log **only the file path** via `slog.Warn` (obeys `logging-guidelines.md:118`!). `deploy/install.sh` displays the one-time password on root's TTY (or tells root to `cat` & delete the `0600` file). | High — eliminates universal `admin123`, zero secret in `journald`/slog | **Zero Go test breakage**; smooth VPS install & local `./panel` start; minor doc update (`README.md:197`, `install.sh:89`, `database-guidelines.md:23`) | Small (Go backend + `install.sh` + docs) |
| **Option B (Defense-in-Depth add-on to A)**<br>Add `MustChangePassword bool` enforcement | Same as Option A, **plus** add `MustChangePassword bool` column on `AdminUser` (true when auto-generated), return `mustChangePassword` in `Login` / `/api/admin/me`, block other admin APIs or force-redirect frontend to password change screen until `ChangePassword` clears it. | Highest — enforces credential rotation even if operator ignores initial warning | **API contract & UI change** (requires user sign-off per `AGENTS.md` §3: `AdminUser`, `AuthService`, `AuthHandler`, middleware, Vue router/views, `web/src/mock/index.ts`) | Medium-Large (Full-stack) |
| **Option C (Strict Fail-Closed)**<br>Require `PANEL_INIT_PASSWORD` env; refuse to start if unset | Refuse boot on empty DB unless `PANEL_INIT_PASSWORD` is explicitly provided; `deploy/install.sh` generates one and passes it via env once. | High (no password file on disk) | **Breaks 13+ existing `InitSQLite` unit tests** unless signature/helper is split (`InitSQLite` vs `EnsureDefaultAdmin`), and breaks quick manual `./panel` runs (`README.md:73`) | Medium (Test + CLI UX friction) |

---

## Finding #7: `.github/workflows/release.yml` Dynamic Version, Go Version Pinning & Pre-Release Test Gate

### 1. Verified Code Evidence

1. **Hardcoded `TAG_VERSION="v2.8.1"` Fallback (2 sites in `release.yml`, plus stale string in `ci.yml`)**:
   - `.github/workflows/release.yml:86-89` (`build-binaries`):
     ```bash
     TAG_VERSION="${{ github.ref_name }}"
     if [ -z "$TAG_VERSION" ] || [ "$TAG_VERSION" = "master" ] || [ "$TAG_VERSION" = "main" ]; then
       TAG_VERSION="v2.8.1"
     fi
     ```
   - `.github/workflows/release.yml:129-132` (`build-agent-binaries`): Exact same hardcoded `TAG_VERSION="v2.8.1"`.
   - **Bonus drift in `.github/workflows/ci.yml:93`**: Hardcodes `-X 'main.Version=v2.6.7-ci'` (stale; repo is on `v2.8.1`).
   - Current version sources verified: `git tag --sort=-v:refname` -> `v2.8.1`; `main.go:32` -> `v2.8.1`; `cmd/agent/main.go:19` -> `v2.8.1`; `web/package.json:3` -> `"2.8.1"`; `README.md:4` -> `v2.8.1`.
   - **Checkout depth trap**: `release.yml:65,114` uses `actions/checkout@v4` with default `fetch-depth: 1`, which **omits historical git tags**! Any `git describe --tags` command requires `fetch-depth: 0` (or `git fetch --tags`).
2. **Unpinned `go-version: 'stable'` (2 sites in `release.yml` + 2 sites in `ci.yml`)**:
   - `.github/workflows/release.yml:74-77` (`build-binaries`): `actions/setup-go@v5` with `go-version: 'stable'`.
   - `.github/workflows/release.yml:117-120` (`build-agent-binaries`): `actions/setup-go@v5` with `go-version: 'stable'`.
   - `.github/workflows/ci.yml:18-21` (`test`) & `ci.yml:79-82` (`build`): Also use `go-version: 'stable'`.
   - `go.mod:3` specifies `go 1.26` (local `mise.toml:2` pins `go = "1.26"`, local Go is `go1.26.8`).
   - `actions/setup-go@v5` natively supports `go-version-file: go.mod` (must omit `go-version`). With `go 1.26` in `go.mod`, it pins to the latest `1.26.x` minor line and prevents silent jumps to `1.27+`.
   - *(Bonus note: `mise.toml:3` uses `node = "22"` while `ci.yml:61`, `release.yml:23`, `deploy-demo.yml:22` use `node-version: 20` — harmless today since `web/package.json` builds on both, but worth aligning if desired.)*
3. **Missing Pre-Release Test Gate in `release.yml`**:
   - Current DAG (`release.yml:13-172`):
     - `build-frontend` (`npm ci` + `npm run build` — **skips `npm run typecheck`**!)
     - `build-binaries` (`needs: build-frontend`)
     - `build-agent-binaries` (**no `needs` at all**)
     - `publish-release` (`needs: [build-binaries, build-agent-binaries]`, `if: startsWith(github.ref, 'refs/tags/v')`)
   - Because `ci.yml:3-7` only triggers on `push.branches: [master, main]` and `pull_request`, pushing a release tag (`refs/tags/v*`) runs `release.yml` **without running `go vet`, `go test`, or `npm run typecheck`**!
4. **CI Runtime / `xray` Binary Dependency Verification**:
   - Verified `internal/adapter/xray/xray_integration_test.go:141-143`: calls `FindXrayBinary()`, and if missing, executes `t.Skip("xray binary not found, skipping integration test")`.
   - Verified `internal/adapter/xray/compiler_test.go:81-86`: `runXrayCoreValidation` calls `FindXrayBinary()` and returns `"", false` (skips `xray run -test`) when absent.
   - `ci.yml:23-30` installs `Xray-core` `v25.1.30` into `./bin/xray` (`$GITHUB_PATH`) so both `compiler_test.go` config validation and `xray_integration_test.go` real gRPC integration tests execute instead of skipping!
   - **Recommendation for `release.yml`**: Mirror `ci.yml:10-37` in a `test` job inside `release.yml` (installing `Xray-core` `v25.1.30`, running `go vet ./...` and `go test -race ./...`) **AND** add `npm run typecheck` inside `build-frontend` before `npm run build`.

### 2. Concrete Remediation Blueprint for `release.yml` (and `ci.yml` alignment)

1. **Optional `workflow_dispatch` input + centralized version resolution**:
   ```yaml
   on:
     push:
       tags:
         - 'v*'
     workflow_dispatch:
       inputs:
         version:
           description: 'Optional version override (e.g. v2.8.2-rc1); defaults to latest git tag'
           required: false
           type: string
   ```
   Resolve `version` once (e.g. in `test` or a lightweight `resolve-meta` step with `fetch-depth: 0`) and export as job output `needs.test.outputs.version`:
   - If `startsWith(github.ref, 'refs/tags/v')`: `github.ref_name`
   - Else if `inputs.version != ''`: `inputs.version`
   - Else: `git describe --tags --abbrev=0 2>/dev/null || echo "v$(node -p "require('./web/package.json').version")-dev"` (or `git describe --tags --always` so non-tag dispatches clearly show commit distance like `v2.8.1-3-g1a2b3c4`!).
   - Also replace hardcoded `v2.6.7-ci` in `ci.yml:93` with dynamic `git describe --tags --always` (or `v$(node -p ...)-ci`).
2. **Pin Go to `go.mod`**:
   - Replace `go-version: 'stable'` with `go-version-file: go.mod` in `release.yml` (`test`, `build-binaries`, `build-agent-binaries`) and optionally in `ci.yml` (`test`, `build`) for consistency.
3. **Add Pre-Release Gate**:
   - `build-frontend`: add `npm run typecheck` before `npm run build` (`release.yml:30-31`).
   - Add `test` job (`go-version-file: go.mod`, install `Xray-core` `v25.1.30` like `ci.yml:23-30`, run `go vet ./...`, `go test -race ./...`).
   - Set `build-binaries`: `needs: [test, build-frontend]` and `build-agent-binaries`: `needs: [test]`.
   - Bonus hygiene: add `-trimpath` to `build-binaries` (matching `build-agent-binaries:133`) and keep `main.Version` ldflags contract (`AGENTS.md` / `.trellis/spec/backend/index.md:44`).

---

## Discovered `.trellis/spec/` Paths (for `implement.jsonl` / `check.jsonl`)

- `.trellis/spec/backend/index.md` (Version Source of Truth contract & `main.Version` ldflags rule)
- `.trellis/spec/backend/database-guidelines.md` (SQLite init & default admin documentation — needs update if Finding #3 changes default password)
- `.trellis/spec/backend/logging-guidelines.md` (Line `118`: strict red line against logging plaintext passwords/secrets in `slog`)
- `.trellis/spec/backend/error-handling.md` (Explicit error propagation — relevant to `sqlite_db.go:63,70` ignored errors)
- `.trellis/spec/backend/quality-guidelines.md` (KISS & security/test gates)
- `.trellis/spec/guides/cross-layer-thinking-guide.md` (`RenderInstallScript` <-> `NodeTokenModal.vue:258` placeholder contract; optional `MustChangePassword` cross-layer contract)
