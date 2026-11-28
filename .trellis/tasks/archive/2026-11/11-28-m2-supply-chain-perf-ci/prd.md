# M2: Agent Install Verification, ListNodes Perf, and Release CI Gate

> Parent: `.trellis/tasks/11-28-security-hardening-and-ops-audit/prd.md`

## Goal

Close the remaining 3 operational, supply-chain, performance, and CI audit findings cleanly so M1 + M2 can ship together in one cohesive release (`v2.8.2`):
1. Harden `xray-agent` installation/upgrade scripts (`deploy/install-agent.sh` and `NodeService.RenderInstallScript`) with SHA-256 checksum verification (`checksums-sha256.txt`), ELF64 architecture verification, pre-stop smoke testing (plus adding `-v`/`-version` to `cmd/agent`), and automatic rollback on failure.
2. Eliminate `ListNodes` synchronous serial recompilation and thundering-herd storms after `InvalidateAll()` by splitting structural hash caching (`InvalidateUsers()`) from full user snapshots, preloading shared inputs once, and adding bounded `errgroup` fan-out + epoch-keyed `singleflight` deduplication.
3. Harden `.github/workflows/release.yml` (and align `ci.yml`) with dynamic version fallback (`fetch-depth: 0` + `git describe`), `go-version-file: go.mod` pinning, and a pre-release test/typecheck gate before building and publishing release binaries.

## Requirements

### R1: `xray-agent` Download Integrity, ELF64/Smoke Checks & Rollback (Finding #2 — Severity: High)
- **Evidence**:
  - `deploy/install-agent.sh:73-95` and `internal/service/node_service.go:701-800` (`RenderInstallScript`) only check `! -s "$TMP_BIN"` before stopping `xray-agent.service` and overwriting `/usr/local/bin/xray-agent`.
  - `.github/workflows/release.yml:158-163` already publishes sibling `checksums-sha256.txt` (`<64-hex>  <asset-filename>`).
  - `cmd/agent/main.go:19,37-51` defines `Version` but lacks `-v`/`-version` CLI flags.
  - Cross-layer contract: `web/src/views/nodes/components/NodeTokenModal.vue:257-260` literally replaces `'NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"'` (`node_service.go:722`), and `node_service_test.go:1223-1285` locks 20 required substrings.
- **Confirmed Product Decision**:
  - Default GitHub Releases URL, explicit `AGENT_BIN_SHA256`, and explicit `AGENT_CHECKSUMS_URL` MUST be **strictly fail-closed** on checksum fetch failure, missing asset entry, or hash mismatch.
  - Custom `AGENT_BIN_URL` (without `AGENT_BIN_SHA256` or `AGENT_CHECKSUMS_URL`): attempt sibling `${AGENT_BIN_URL%/*}/checksums-sha256.txt`; if unavailable, **Warn & Continue** (print a prominent warning and proceed ONLY after passing ELF64 + arch + pre-stop smoke check).
- **Required Changes**:
  - **`cmd/agent/main.go` (+ `cmd/agent/main_test.go`)**: Add `-v` and `-version` flags printing `xray-agent <Version>` and exiting 0 (mirroring Master `internal/config/config.go`).
  - **Both `deploy/install-agent.sh` (pure LF!) and `NodeService.RenderInstallScript` (`internal/service/node_service.go`)**:
    1. Support optional `AGENT_BIN_SHA256` (64-hex) and `AGENT_CHECKSUMS_URL` env vars.
    2. Portable `compute_sha256` helper (`sha256sum` -> `shasum -a 256` -> `openssl dgst -sha256`).
    3. Checksum verification:
       - If `AGENT_BIN_SHA256` is set: validate 64-hex format and strict match downloaded file (fail-closed).
       - Else if using default GitHub Releases URL or explicit `AGENT_CHECKSUMS_URL`: download `checksums-sha256.txt`, extract exact entry matching `$2 == asset || $2 == ("*" asset)` (normalized lowercase), and strict match (fail-closed).
       - Else (custom `AGENT_BIN_URL`): try sibling `${AGENT_BIN_URL%/*}/checksums-sha256.txt`; if fetched and asset entry found -> strict match (fail-closed on mismatch); if unavailable -> print prominent warning and continue to ELF + smoke checks.
    4. **Pre-stop ELF64 & architecture check (POSIX `od`, no `file`/`xxd` dependency)**: verify bytes `0..3 == 7f454c46` (`\x7fELF`), byte `4 == 02` (ELF64), and `e_machine` LE bytes `18..19` match target arch (`3e00` for `amd64`, `b700` for `arm64`).
    5. **Pre-stop smoke test**: `chmod 0755 "${TMP_BIN}"` and run `"${TMP_BIN}" --version >/dev/null 2>&1 || "${TMP_BIN}" --help >/dev/null 2>&1` (compatible with both legacy `v2.8.1` and new `v2.8.2+` binaries) BEFORE calling `systemctl stop xray-agent`.
    6. **Backup & rollback**: if `/usr/local/bin/xray-agent` already exists, back up to temp file before `systemctl stop`; if `install` or post-restart `systemctl is-active` fails, restore the backup binary, restart `xray-agent`, log rollback warning, and exit non-zero. Clean up temp/backup files via `trap`.
    7. Preserve exact line `NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"` and all 20 existing `TestNodeService_RenderInstallScript_EnvFileAndInterval` contracts; add assertions for checksum/ELF/smoke/rollback and update `README.md:123-131`.
- **Detail Reference**: `../11-28-security-hardening-and-ops-audit/research/02-deploy-and-ci.md`.

### R2: Eliminate `ListNodes` Sync Serial Recompile & Thundering Herd (Finding #6 — Severity: Medium-High)
- **Evidence**:
  - `NodeService.ListNodes` (`internal/service/node_service.go:283-294`) serially calls `resolveExpectedConfigHash` (`:265-281`) -> `getOrBuildSnapshot` (`:938-1035`) only for `snap.ConfigHash`, triggering `1+3N` SQLite queries, `N` `ConfigService.mu`-locked disk reads, and `2N` full Xray compilations with no `singleflight`.
  - 11 of 14 `InvalidateAll()` callers (`UserService` 10 sites + `NodeService.HandleAgentSync:826`) mutate only dynamic users and never affect structural `ConfigHash` (except `UserService.updateUser` email rename cascading into `SubRoutesJson` via `cascadeUpdateSubRouteAllowedUsers`, which already returns `modified []domain.Inbound`).
  - Hard invariants: `ConfigService.mu -> NodeService.mu` strict leaf lock (`.trellis/spec/backend/quality-guidelines.md:275`), synchronous exact `ExpectedConfigHash` (`agent_e2e_test.go:1671`, `node_service_test.go:973`), and graceful per-node degraded fallback on corrupt JSON or `nil` compiler.
- **Required Changes**:
  - **Separate Structural Hash Cache & User-Only Invalidation (`internal/service/node_service.go`, `internal/service/user_service.go`, `internal/service/config_service.go`)**:
    - Add `structuralEpoch uint64` and `structuralHashes map[uint]string` to `NodeService` (cleaned in `purgeNodeMemoryState`).
    - Add `InvalidateUsers()` to `NodeCacheInvalidator` (increments `globalEpoch`, clears ONLY `snapshots`, leaving `structuralHashes` intact).
    - Keep `InvalidateAll()` for structural global mutations (`ConfigService`: `saveAndApplyRawConfigLocked`, `SaveOutboundByNode(0)`, `DeleteOutboundByNode(0)` — increments both `globalEpoch` and `structuralEpoch`, clears both caches).
    - Keep `InvalidateNode(nodeID)` clearing both `snapshots[nodeID]` and `structuralHashes[nodeID]` + incrementing `nodeEpochs[nodeID]`.
    - Switch all 10 `UserService` user-mutation sites and `NodeService.HandleAgentSync:826` to `InvalidateUsers()`; in `UserService.updateUser` (`user_service.go:435`), call `InvalidateNode(inb.NodeID)` for each modified remote inbound returned by `cascadeUpdateSubRouteAllowedUsers` before `InvalidateUsers()`.
    - Update `spyNodeCacheInvalidator` in `internal/service/config_service_test.go:1582`.
  - **Batch Preload, Bounded Fan-Out & Epoch-Keyed `singleflight` (`internal/service/node_service.go`)**:
    - Fast path in `resolveExpectedConfigHash` / `ListNodes`: read `structuralHashes[nodeID]` (or `snapshots[nodeID].ConfigHash`) under `s.mu.RLock()`. Warm path performs 0 extra DB queries, 0 disk reads, 0 compilations.
    - On structural cache miss(es) in `ListNodes`: preload `localOutbounds` (1 call to `localOutboundsProvider(ctx)`) and `allInbounds` (1 `inboundRepo.ListAll(ctx)` grouped by `NodeID`) **once outside `s.mu`**, reuse already-fetched `&nodes[i]`, and fan out missed nodes via `errgroup.Group` with `SetLimit(min(runtime.GOMAXPROCS(0), 8))` (returning `nil` on single-node compile errors after `slog.Warn` to preserve degraded fallback).
    - Add epoch-keyed `singleflight.Group` (`fmt.Sprintf("%d:%d:%d", nodeID, epoch, nodeEpoch)`, never invoked while holding `s.mu`) using `DoChan` + `context.WithoutCancel(ctx)` with bounded 30s timeout for both `getOrBuildStructuralHash` and `getOrBuildSnapshot`. Reuse cached `structuralHashes[nodeID]` inside `getOrBuildSnapshot` when valid, and populate `structuralHashes[nodeID]` when building a full snapshot.
- **Detail Reference**: `../11-28-security-hardening-and-ops-audit/research/04-listnodes-perf.md`.

### R3: Harden `.github/workflows/release.yml` & Align `ci.yml` (Finding #7 — Severity: Medium)
- **Evidence**:
  - `.github/workflows/release.yml:88,131` hardcode `TAG_VERSION="v2.8.1"`; `:76,119` (and `ci.yml:20,81`) use floating `go-version: 'stable'` instead of `go.mod` (`1.26`); `release.yml` has zero pre-release `go vet`, `go test`, or `npm run typecheck` gate; `ci.yml:93` has stale `v2.6.7-ci`.
- **Required Changes**:
  - **`.github/workflows/release.yml`**:
    - Add optional `workflow_dispatch.inputs.version` string input.
    - Add a `test` job (`actions/checkout@v4` with `fetch-depth: 0`, `actions/setup-go@v5` with `go-version-file: go.mod`, install `Xray-core v25.1.30` mirroring `ci.yml`, run `go vet ./...` and `go test -race ./...`) that resolves and exports `outputs.version` (`refs/tags/v*` -> `github.ref_name`; else `inputs.version`; else `git describe --tags --always` fallback `v<web/package.json>-dev`).
    - In `build-frontend`: run `npm run typecheck` before `npm run build`.
    - Gate `build-binaries` (`needs: [test, build-frontend]`, `go-version-file: go.mod`, add `-trimpath`, use `needs.test.outputs.version`) and `build-agent-binaries` (`needs: [test]`, `go-version-file: go.mod`, use `needs.test.outputs.version`). Remove all hardcoded `TAG_VERSION="v2.8.1"` fallbacks while preserving `main.Version` ldflags contract.
  - **`.github/workflows/ci.yml`**:
    - Replace `go-version: 'stable'` with `go-version-file: go.mod` in `test` and `build` jobs; replace stale `v2.6.7-ci` (`:93`) with dynamic version (e.g. `git describe --tags --always` + `-ci` or `dev-ci`).
- **Detail Reference**: `../11-28-security-hardening-and-ops-audit/research/02-deploy-and-ci.md`.

## Out of Scope

- Returning stale cached `ExpectedConfigHash` with async background warm-up (rejected because it breaks synchronous consistency tests `agent_e2e_test.go:1671` and UI pending badge).
- Rewriting `NodeTokenModal.vue` placeholder format (`NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"` must remain verbatim).
- Changing Node.js version in unrelated `deploy-demo.yml`.
- Modifying unrelated pre-existing dirty `.agent/` / `.trellis/` / `AGENTS.md` files.

## Acceptance Criteria

- [ ] **AC-1.1**: `cmd/agent` supports `-v` and `-version` printing `xray-agent <Version>` and exiting 0 (unit-tested).
- [ ] **AC-1.2**: Both `deploy/install-agent.sh` (pure LF, passes `bash -n`) and `NodeService.RenderInstallScript` verify SHA-256 (strict fail-closed on default URL / `AGENT_BIN_SHA256` / `AGENT_CHECKSUMS_URL`; Warn & Continue on custom `AGENT_BIN_URL` when sibling checksums unavailable), ELF64 + arch header, pre-stop smoke test (`--version || --help`), and rollback on `install` or restart failure; all existing `NodeService` & `NodeTokenModal` placeholder contracts remain intact.
- [ ] **AC-2.1**: After `InvalidateUsers()` (including `UserService` mutations and `HandleAgentSync` quota breach), `ListNodes` triggers **0** `CompileRemoteNodeFullToJSON` calls while `HandleAgentSync` still rebuilds fresh `UsersHash`/`FullConfigHash`.
- [ ] **AC-2.2**: `UserService.UpdateUser` email rename cascading into a remote inbound's `SubRoutesJson` invalidates that node's `ExpectedConfigHash`.
- [ ] **AC-2.3**: Cold-cache `ListNodes` across multiple nodes executes 1 `localOutboundsProvider` call and 1 `inboundRepo.ListAll` call (bounded `errgroup`), concurrent `ListNodes` + `HandleAgentSync` deduplicates via epoch-keyed `singleflight` (1 compile per node, 0 data races under `-race`), and corrupt-JSON / `nil`-compiler degraded fallback stays green.
- [ ] **AC-3.1**: `.github/workflows/release.yml` contains zero hardcoded version fallback strings, pins `go-version-file: go.mod` across all Go jobs (aligned in `ci.yml`), runs `npm run typecheck` + `go vet ./...` + `go test -race ./...` (with Xray binary) before building/publishing release assets, and validates cleanly as YAML.
- [ ] **AC-Gate**: All project quality gates pass: `mise x -- go test ./...`, `CGO_ENABLED=1 mise x -- go test -race ./internal/service/... ./internal/delivery/http/... ./cmd/agent/...`, `mise x -- go vet ./...`, `mise x -- go build .`, `mise x -- go build ./cmd/agent`.
