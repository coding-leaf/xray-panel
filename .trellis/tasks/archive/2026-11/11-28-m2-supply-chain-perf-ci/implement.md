# Implementation Plan: M2 Agent Install Verification, ListNodes Perf, and Release CI Gate

## Ordered Parallel Tracks (Fail-Repro First)

### Track M2-T1 — Agent Install Verification & `cmd/agent` `-v` Flag
1. **Fail-Repro First Tests**:
   - `cmd/agent/main_test.go`: test `-v` and `-version` output `xray-agent <Version>` cleanly with exit 0.
   - `internal/service/node_service_test.go`: extend `TestNodeService_RenderInstallScript_EnvFileAndInterval` (or add sibling test) verifying `checksums-sha256.txt`, `AGENT_BIN_SHA256`, `AGENT_CHECKSUMS_URL`, ELF64 arch verification (`7f454c46`), pre-stop smoke test (`--version` / `--help`), rollback logic, and preserved `NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"`.
2. **Implementation**:
   - `cmd/agent/main.go`: add `-v` / `-version` flag support.
   - `deploy/install-agent.sh` (pure LF!) & `NodeService.RenderInstallScript` (`internal/service/node_service.go` — touch ONLY `RenderInstallScript`!): implement checksum verification (strict fail-closed on default URL / `AGENT_BIN_SHA256` / `AGENT_CHECKSUMS_URL`; Warn & Continue on custom `AGENT_BIN_URL` when sibling checksums unavailable), POSIX `od` ELF64 + arch check, pre-stop smoke test (`--version || --help`), and backup/rollback.
   - `README.md`: document `AGENT_BIN_SHA256` and `AGENT_CHECKSUMS_URL` options.
3. **Verification**:
   - `mise x -- go test -v ./cmd/agent/... -run Test` & `mise x -- go test -v ./internal/service/... -run RenderInstallScript`
   - Verify `deploy/install-agent.sh` has `0 CR` bytes, passes `bash -n`, and run Git Bash functional tests against fake ELF/non-ELF/checksum-match/checksum-mismatch/custom-URL-warn cases!

### Track M2-T2 — `ListNodes` Structural Cache, `InvalidateUsers()` & `singleflight`
1. **Fail-Repro First Tests** (`internal/service/node_service_perf_test.go` — NEW file, zero conflict with M2-T1!):
   - `TestNodeService_ListNodes_UserInvalidationKeepsStructuralCacheWarm`: warm `ListNodes` -> call `InvalidateUsers()` (and via `UserService` mutation) -> `ListNodes` executes **0** `CompileRemoteNodeFullToJSON` calls while `HandleAgentSync` rebuilds fresh `UsersHash`.
   - `TestNodeService_ListNodes_EmailRenameCascadeInvalidatesAffectedRemoteNode`: `UserService.UpdateUser` renaming email referenced in remote inbound `SubRoutesJson` invalidates that node's `ExpectedConfigHash`.
   - `TestNodeService_ListNodes_ColdCacheSingleflightAndBoundedConcurrency`: counting compiler + counting `localOutboundsProvider` + concurrent `ListNodes` & `HandleAgentSync` under `-race` -> asserts 1 `localOutboundsProvider` call per `ListNodes`, 1 structural compile per node (no thundering herd), and preserved degraded fallback on corrupt node.
2. **Implementation**:
   - `internal/service/config_service.go` & `internal/service/config_service_test.go`: add `InvalidateUsers()` to `NodeCacheInvalidator` and `spyNodeCacheInvalidator`.
   - `internal/service/user_service.go`: use `InvalidateUsers()` on user mutations, and in `updateUser` call `InvalidateNode(inb.NodeID)` for modified remote inbounds from `cascadeUpdateSubRouteAllowedUsers`.
   - `internal/service/node_service.go` (do NOT touch `RenderInstallScript`!): implement `structuralHashes`, `structuralEpoch`, `InvalidateUsers()`, `ListNodes` preload + `errgroup.SetLimit` + `hashFlight`/`snapshotFlight` (`DoChan` + `context.WithoutCancel`), `HandleAgentSync:826` -> `InvalidateUsers()`, and `purgeNodeMemoryState` cleanup.
3. **Verification**:
   - `mise x -- go test -v ./internal/service/... ./internal/delivery/http/...`
   - `CGO_ENABLED=1 mise x -- go test -race -count=1 ./internal/service/... ./internal/delivery/http/...`

### Track M2-T3 — `.github/workflows/release.yml` & `ci.yml` Hardening
1. **Implementation**:
   - `.github/workflows/release.yml`: add `workflow_dispatch.inputs.version`, add `test` job (`fetch-depth: 0`, `go-version-file: go.mod`, Xray `v25.1.30`, `go vet ./...`, `go test -race ./...`, dynamic `outputs.version`), add `npm run typecheck` to `build-frontend`, wire `needs` & `go-version-file: go.mod` & `-trimpath` on build jobs, remove all hardcoded `TAG_VERSION="v2.8.1"`.
   - `.github/workflows/ci.yml`: switch `go-version: 'stable'` -> `go-version-file: go.mod`, replace stale `v2.6.7-ci` with dynamic version.
2. **Verification**:
   - Validate both YAML files with Python `yaml.safe_load` and verify zero hardcoded `v2.8.1` / `v2.6.7-ci` / `go-version: 'stable'` remain in `.github/workflows/{release,ci}.yml`.

### Final Integration, Quality Gates & Phase 3 Spec Updates
1. Land all 3 tracks cleanly into main workspace and run full quality gates:
   ```powershell
   mise x -- go test ./...
   $env:CGO_ENABLED='1'; mise x -- go test -race ./internal/service/... ./internal/delivery/http/... ./cmd/agent/...
   mise x -- go vet ./...
   mise x -- go build .
   mise x -- go build ./cmd/agent
   ```
2. Run independent 3-pass review (`m2-reviewer` against `check.jsonl`).
3. Update `.trellis/spec/backend/quality-guidelines.md` (and `backend/index.md` if needed) with `InvalidateUsers()` / `structuralHashes` / `singleflight` and Agent install script checksum/ELF/rollback contracts.
