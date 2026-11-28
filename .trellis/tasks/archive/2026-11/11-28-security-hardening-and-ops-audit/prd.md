# Security Hardening and Ops Audit (Parent Roadmap)

## Goal

Remediate 7 verified security, operational, performance, and CI audit findings across two focused milestones so high-severity security fixes ship cleanly first without a monolithic diff.

## Milestones

1. **M1 (Active — P0): [11-28-m1-core-security-hardening](../11-28-m1-core-security-hardening/prd.md)**
   - Finding #1: JWT `TokenVersion` revocation, TOTP monotonic step anti-replay, server-side `Setup2FA` pending secret & already-enabled overwrite guard.
   - Finding #3: `0600` `/etc/xray-panel/panel.env` with safe upgrade migration, CSPRNG secret generation (removing short/weak fallbacks), and `PANEL_INIT_PASSWORD` / `0600` `initial-password.txt` replacing hardcoded `admin123`.
   - Finding #4: `/api/agent/*` per-IP rate limiter (`120-M`) + `NodeService` valid-token in-memory cache eliminating SQLite hammering.
   - Finding #5: Safe Xray `config.json` (`0640 root:<xray-group>` / `0600`) & `.bak` (`0600`) permissions on both Agent and Master, plus strict same-origin default CORS with optional `PANEL_CORS_ORIGINS`.
2. **M2 (Planned — P1, `--no-start`): [11-28-m2-supply-chain-perf-ci](../11-28-m2-supply-chain-perf-ci/prd.md)**
   - Finding #2: `deploy/install-agent.sh` & `NodeService.RenderInstallScript` SHA-256 (`checksums-sha256.txt`) + ELF + pre-stop smoke check + rollback (plus `cmd/agent` `-v`/`-version` flag).
   - Finding #6: `NodeService` `InvalidateUsers()` split + `ListNodes` preloaded bounded-concurrency `errgroup` + `singleflight` dedup.
   - Finding #7: `.github/workflows/release.yml` (and `ci.yml` alignment) dynamic tag fallback, `go-version-file: go.mod`, and pre-release test/typecheck gate.

## Shared Research Artifacts

- `research/01-auth-jwt-totp.md`
- `research/02-deploy-and-ci.md`
- `research/03-http-perms-cors.md`
- `research/04-listnodes-perf.md`
