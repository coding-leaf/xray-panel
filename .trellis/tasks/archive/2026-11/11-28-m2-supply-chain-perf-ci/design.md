# Technical Design: M2 Agent Install Verification, ListNodes Perf, and Release CI Gate

## 1. Architecture & Parallel Track Ownership

| Track | Scope | Owned Files (100% Disjoint Hunks) |
|---|---|---|
| **M2-T1: Agent Install Integrity & `-v` Flag** | R1 (Finding #2) | `cmd/agent/main.go`, `cmd/agent/main_test.go`, `deploy/install-agent.sh`, `README.md`, `RenderInstallScript` in `internal/service/node_service.go` & `TestNodeService_RenderInstallScript_*` in `internal/service/node_service_test.go` |
| **M2-T2: `ListNodes` Structural Hash + Concurrency** | R2 (Finding #6) | `internal/service/node_service.go` (cache/invalidation/`ListNodes`/`getOrBuildSnapshot` only — NOT `RenderInstallScript`), `internal/service/node_service_perf_test.go` (NEW), `internal/service/user_service.go`, `internal/service/config_service.go`, `internal/service/config_service_test.go` |
| **M2-T3: Release & CI Workflows** | R3 (Finding #7) | `.github/workflows/release.yml`, `.github/workflows/ci.yml` |

---

## 2. Detailed Contracts

### 2.1 R1 — `cmd/agent` `-v` Flag & Install Script Verification (`M2-T1`)

1. **`cmd/agent/main.go`**:
   - Extract minimal flag-parsing helper (e.g. `parseAgentFlags(args []string, stdout io.Writer) (agentConfig, bool, error)` or flag wiring testable without `os.Exit` inside `main`) registering `-v` and `-version` bool flags:
     - When set: `fmt.Fprintf(out, "xray-agent %s\n", Version)` and exit `0`.
2. **Unified Verification & Rollback Pipeline (`deploy/install-agent.sh` & `NodeService.RenderInstallScript`)**:
   - Constants / env vars:
     - `DEFAULT_AGENT_BIN_URL="https://github.com/coding-leaf/xray-panel/releases/latest/download/xray-agent-linux-${ARCH}"`
     - `AGENT_BIN_URL="${AGENT_BIN_URL:-${DEFAULT_AGENT_BIN_URL}}"`
     - `AGENT_BIN_SHA256="${AGENT_BIN_SHA256:-}"`
     - `AGENT_CHECKSUMS_URL="${AGENT_CHECKSUMS_URL:-}"`
     - `ASSET_NAME="xray-agent-linux-${ARCH}"` (or basename of `AGENT_BIN_URL` stripped of query string for custom URLs, falling back to `xray-agent-linux-${ARCH}`).
   - Helper `compute_sha256(file)`:
     1. `command -v sha256sum` -> `sha256sum "$1" | awk '{print tolower($1)}'`
     2. `command -v shasum` -> `shasum -a 256 "$1" | awk '{print tolower($1)}'`
     3. `command -v openssl` -> `openssl dgst -sha256 "$1" | awk '{print tolower($NF)}'`
     4. Else return non-zero.
   - Helper `verify_elf64_arch(file, arch)`:
     - Use POSIX `od -An -tx1 -N20 "$file" | tr -d ' \n'` (lowercase 40 hex chars = first 20 bytes):
       - Bytes 0..3 (chars 1..8) MUST equal `7f454c46` (`\x7fELF`).
       - Byte 4 (chars 9..10) MUST equal `02` (ELF64).
       - Bytes 18..19 (chars 37..40, `e_machine` little-endian):
         - `amd64` -> `3e00`
         - `arm64` -> `b700`
     - Fail-closed with clear error if mismatch (catches HTML error pages, truncated downloads, and wrong-architecture binaries BEFORE `systemctl stop`).
   - Checksum flow:
     - **Case 1 (`AGENT_BIN_SHA256` non-empty)**: normalize lowercase, validate `^[0-9a-f]{64}$`, compute actual SHA-256, fail-closed on mismatch.
     - **Case 2 (`AGENT_BIN_URL == DEFAULT_AGENT_BIN_URL` OR `AGENT_CHECKSUMS_URL` non-empty)**:
       - `CHECKSUMS_URL="${AGENT_CHECKSUMS_URL:-${AGENT_BIN_URL%/*}/checksums-sha256.txt}"`
       - Download to `TMP_SUMS`; extract expected hash via `awk -v a="$ASSET_NAME" '$2 == a || $2 == ("*" a) { print tolower($1); exit }' "$TMP_SUMS"`; **fail-closed** if download fails, entry missing/invalid, or actual != expected.
     - **Case 3 (custom `AGENT_BIN_URL` without `AGENT_BIN_SHA256` / `AGENT_CHECKSUMS_URL`)**:
       - Best-effort fetch `${AGENT_BIN_URL%/*}/checksums-sha256.txt` (try exact URL basename, then `xray-agent-linux-${ARCH}`).
       - If downloaded AND matching entry found: **strict match** (fail-closed on mismatch!).
       - If unavailable or no entry found: print prominent `[WARN]` message explaining SHA-256 verification was skipped for custom `AGENT_BIN_URL` (recommend setting `AGENT_BIN_SHA256`), and continue to ELF64 + smoke checks.
   - Pre-stop smoke test:
     - `chmod 0755 "${TMP_BIN}"`
     - `"${TMP_BIN}" --version >/dev/null 2>&1 || "${TMP_BIN}" --help >/dev/null 2>&1` (fail-closed BEFORE `systemctl stop`).
   - Atomic backup & rollback:
     - If `[ -f "${BIN_PATH}" ]`, `BACKUP_BIN="$(mktemp /tmp/xray-agent-backup.XXXXXX)"` and `cp -p "${BIN_PATH}" "${BACKUP_BIN}"` (cleaned in `trap`).
     - Stop `xray-agent`, `install -m 0755 "${TMP_BIN}" "${BIN_PATH}"` (if `install` fails -> restore `${BACKUP_BIN}`, restart `xray-agent`, exit 1).
     - After writing `agent.env` & systemd unit and running `systemctl enable` + `systemctl restart xray-agent` (note: keep `systemctl enable --now` / `restart` so existing upgraded units actually restart with the new binary!), verify `systemctl is-active --quiet xray-agent.service`: if inactive and `${BACKUP_BIN}` exists -> restore `${BACKUP_BIN}` to `${BIN_PATH}`, `systemctl restart xray-agent.service || true`, print rollback error, exit 1.
   - **Cross-Layer Contract Guard**: Keep `NODE_TOKEN="${NODE_TOKEN:-<YOUR_NODE_TOKEN>}"` verbatim in `RenderInstallScript` (`NodeTokenModal.vue:258`), keep `XRAY_AGENT_ENV_EOF` / `XRAY_AGENT_SERVICE_EOF`, keep `0600` `/etc/xray-agent/agent.env`, and keep all 20 existing `node_service_test.go` assertions passing!

### 2.2 R2 — `ListNodes` Structural Hash Cache, `InvalidateUsers()` & `singleflight` (`M2-T2`)

1. **`NodeCacheInvalidator` Interface (`internal/service/config_service.go` / `user_service.go`)**:
   ```go
   type NodeCacheInvalidator interface {
       InvalidateNode(nodeID uint)
       InvalidateAll()
       InvalidateUsers()
   }
   ```
   - `ConfigService`: keeps calling `InvalidateAll()` on structural global mutations (`saveAndApplyRawConfigLocked`, `SaveOutboundByNode(0)`, `DeleteOutboundByNode(0)`) and `InvalidateNode(nodeID)` on per-node mutations.
   - `UserService`: switches `invalidateNodeCache()` to call `s.nodeCacheInv.InvalidateUsers()` across all 10 user-mutation paths. In `updateUser` when `emailChanged`, loops over `modified` inbounds returned by `cascadeUpdateSubRouteAllowedUsers` and calls `s.nodeCacheInv.InvalidateNode(inb.NodeID)` for each `inb.NodeID != 0`!
   - `NodeService.HandleAgentSync:826`: calls `s.InvalidateUsers()` instead of `s.InvalidateAll()` when traffic batch triggers user quota breach!

2. **Two-Tier Cache & Leaf-Lock Discipline (`internal/service/node_service.go`)**:
   - New fields on `NodeService`:
     - Under `s.mu` (strict leaf lock, NEVER held during I/O, DB, `localOutboundsProvider`, compile, or `singleflight.Do`):
       - `structuralEpoch uint64`
       - `structuralHashes map[uint]string`
     - Outside `s.mu`:
       - `snapshotFlight singleflight.Group`
       - `hashFlight singleflight.Group`
   - Invalidation semantics:
     - `InvalidateNode(nodeID)`: `s.nodeEpochs[nodeID]++`, `delete(s.snapshots, nodeID)`, `delete(s.structuralHashes, nodeID)`.
     - `InvalidateAll()`: `s.globalEpoch++`, `s.structuralEpoch++`, `clear(s.snapshots)`, `clear(s.structuralHashes)`.
     - `InvalidateUsers()`: `s.globalEpoch++`, `clear(s.snapshots)` (**keeps `s.structuralHashes` warm!**).
     - `purgeNodeMemoryState(id)`: also `delete(s.structuralHashes, id)`.
   - `ListNodes(ctx)`:
     1. Fetch `nodes, err := s.nodeRepo.ListAll(ctx)`.
     2. Under `s.mu.RLock()`, inspect `s.structuralHashes[n.ID]` (fallback `s.snapshots[n.ID].ConfigHash`) and capture `(startStructEpoch, nodeEpochs[n.ID])` for missed node indices.
     3. If 0 misses -> pure O(N) memory path! Populate `RefreshOnline` + `RefreshSyncStatus` and return immediately!
     4. If ≥1 misses and `s.compiler != nil`:
        - Preload `localOutbounds` once via `s.localOutboundsProvider(ctx)` (1 `ConfigService.mu` lock; on error degrade gracefully as today).
        - Preload `allInbounds` once via `s.inboundRepo.ListAll(ctx)` and group into `inboundsByNode map[uint][]domain.Inbound`.
        - Fan out missed nodes via `errgroup.Group` with `g.SetLimit(max(1, min(runtime.GOMAXPROCS(0), 8)))`.
        - Each goroutine computes `s.getOrBuildStructuralHashWithInputs(ctx, &nodes[idx], inboundsByNode[nodes[idx].ID], localOutbounds)` using `hashFlight.DoChan(fmt.Sprintf("%d:%d:%d", nodeID, structEpoch, nodeEpoch), ...)` with `context.WithoutCancel(ctx)` + `30 * time.Second` timeout, storing the hash into `s.structuralHashes[nodeID]` via epoch CAS (`s.structuralEpoch == startStructEpoch && s.nodeEpochs[nodeID] == startNodeEpoch`), and degrades cleanly to `""` on error (`slog.Warn`, returning `nil` to `errgroup`).
   - `resolveExpectedConfigHash(ctx, nodeID)` (used by `GetNode`, `CreateNode`, `UpdateNode`, etc.):
     - Uses `getOrBuildStructuralHash(ctx, nodeID)` (structural-only compile, no `userRepo.ListAll`, protected by `hashFlight`).
   - `getOrBuildSnapshot(ctx, nodeID)`:
     - Wrapped in `snapshotFlight.DoChan(fmt.Sprintf("%d:%d:%d", nodeID, globalEpoch, nodeEpoch), ...)` with `context.WithoutCancel(ctx)` + `30 * time.Second` timeout while caller `select`s on `<-ctx.Done()`.
     - Reuses cached `s.structuralHashes[nodeID]` (matching `structuralEpoch` & `nodeEpoch`) to skip compiling `structuralBytes` a second time; otherwise compiles `structuralBytes` once and populates `s.structuralHashes[nodeID]` atomically under CAS alongside `s.snapshots[nodeID]`.

### 2.3 R3 — `.github/workflows/release.yml` & `ci.yml` (`M2-T3`)

- `release.yml`:
  - `on.workflow_dispatch.inputs.version` (optional string).
  - New `test` job:
    - `actions/checkout@v4` (`fetch-depth: 0`)
    - `actions/setup-go@v5` (`go-version-file: go.mod`, `cache: true`)
    - Install `Xray-core v25.1.30` into `./bin/xray` (`$GITHUB_PATH`, mirroring `ci.yml:23-30`)
    - `go vet ./...` and `go test -race ./...`
    - Step `resolve-version` -> `outputs.version`:
      - If `refs/tags/v*` -> `${GITHUB_REF_NAME}`
      - Else if `inputs.version != ""` -> `${INPUT_VERSION}`
      - Else `git describe --tags --always` (or `v$(node -p "require('./web/package.json').version")-dev` fallback)
  - `build-frontend`: add `npm run typecheck` before `npm run build`.
  - `build-binaries`: `needs: [test, build-frontend]`, `go-version-file: go.mod`, `-trimpath`, `TAG_VERSION="${{ needs.test.outputs.version }}"`.
  - `build-agent-binaries`: `needs: [test]`, `go-version-file: go.mod`, `TAG_VERSION="${{ needs.test.outputs.version }}"`.
  - Keep `publish-release` (`needs: [build-binaries, build-agent-binaries]`, `if: startsWith(github.ref, 'refs/tags/v')`) and `checksums-sha256.txt` generation unchanged!
- `ci.yml`:
  - Replace `go-version: 'stable'` with `go-version-file: go.mod` in `test` and `build` jobs; replace stale `v2.6.7-ci` (`:93`) with dynamic version (`git describe --tags --always 2>/dev/null || echo dev`-ci).
