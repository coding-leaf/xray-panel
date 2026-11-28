# Issue 3 Research: Repo-Wide `freedom.domainStrategy` Deprecation Warnings

## 1. Executive Summary

Using `./temp/xray.exe` (**Xray 26.10.31**) directly in `xray run -test`, we confirmed **two distinct Xray-core `[Warning]` messages** on `freedom` outbounds:

1. **`freedom.settings.domainStrategy` (Primary Bug)**:
   ```text
   [Warning] infra/conf: The "freedom.domainStrategy" setting is deprecated and will be removed. For compatibility, its value has been automatically migrated to "sockopt.domainStrategy". Please update your config before removal.
   ```
2. **`freedom` + top-level `outbound.targetStrategy` (Secondary / Legacy Bug)**:
   ```text
   [Warning] infra/conf: The "outbound.targetStrategy" setting is not supported directly by freedom and has been automatically migrated to "sockopt.domainStrategy" with no behavior change.
   ```
3. **Target Compliant Format (Verified 0 Warnings on Xray 26.10.31)**:
   Moving the strategy to `streamSettings.sockopt.domainStrategy` (and omitting both `settings.domainStrategy` and `outbound.targetStrategy` when `protocol == "freedom"`) passes `xray run -test` with **zero warnings** across `AsIs`, `UseIP`, `UseIPv4`, `UseIPv6`, `UseIPv4v6`, `UseIPv6v4`, `ForceIP`, `ForceIPv4`, `ForceIPv6`, `ForceIPv4v6`, `ForceIPv6v4`.

### Root Causes in `xray-panel`
- **Frontend generator (`web/src/views/outbounds/types.ts:330-333`)**: `buildSettingsJSON` hardcodes writing `{"domainStrategy": form.freedomDomainStrategy || "UseIPv4"}` into `settingsJson` whenever `form.protocol === "freedom"`, and `buildStreamSettingsJSON` (`:438-457`) does not write `freedomDomainStrategy` into `streamSettings.sockopt.domainStrategy`.
- **Frontend mock & summary (`web/src/mock/storage.ts:246`, `web/src/views/outbounds/types.ts:633`)**: Mock `direct` outbound uses `settingsJson: {"domainStrategy":"UseIPv4"}`, and `formatSettingsSummary` reads `s.domainStrategy` from `settingsJson` only.
- **Backend compiler (`internal/adapter/xray/compiler.go:666-742`)**: `compileOutbound` passes `ob.SettingsJSON` and `ob.TargetStrategy` through verbatim for `freedom` outbounds without normalizing legacy `settings.domainStrategy` or `outbound.TargetStrategy` into `streamSettings.sockopt.domainStrategy`.
- **Persisted legacy state**: Existing deployments may already hold `settings.domainStrategy` or `targetStrategy` on `freedom` outbounds in:
  - Master's on-disk `config.json` & `config_snapshots` table;
  - Remote nodes' `nodes.outbounds_json` column in SQLite (`internal/domain/node.go:142`).

---

## 2. Xray-Core Version & Environment Inventory

| Source | File:Line | Observed Version / Dependency | Notes |
|---|---|---|---|
| Go module | `go.mod` | No `XTLS/Xray-core` Go dependency | Panel interacts with external `xray` binary via gRPC + `xray -test` CLI |
| CI workflow | `.github/workflows/ci.yml:25` | `XRAY_VER="v25.1.30"` | Downloaded for Go unit/integration tests (`validateWithXrayCore`) |
| Local test binary | `temp/xray.exe` | `Xray 26.10.31` | Found via `FindXrayBinary()` (`internal/adapter/xray/xray_integration_test.go:49-69`) |
| Deploy scripts | `deploy/install.sh`, `deploy/install-agent.sh:69-70`, `README.md:50,135` | Host-installed `xray` / `xray.service` | No version pin or embedded `config.json` template in `deploy/` or `scripts/` |
| Default fallback outbounds | `internal/adapter/xray/compiler.go:171-182`, `internal/service/node_service.go:1477-1480`, `internal/agent/config_manager.go:407-412` | `{"tag":"direct","protocol":"freedom"}` | Clean minimal objects (no `settings.domainStrategy` or `targetStrategy`) |

> **Compatibility note**: `streamSettings.sockopt.domainStrategy` (including `AsIs`, `UseIP*`, `ForceIP*`, `UseIPv4v6`, `UseIPv6v4`, `ForceIPv4v6`, `ForceIPv6v4`) is the standard Xray-core configuration location across v24/v25 (`v25.1.30` in CI) and v26 (`26.10.31` locally), while `freedom.settings.domainStrategy` triggers deprecation warnings in Xray 26.x. CI will continue to pass on `v25.1.30` and Xray 26.x will stop emitting deprecation warnings.

---

## 3. Complete Classification of Repository Matches

Searches covered all tracked/source files excluding generated `web/dist/**` and `.trellis/tasks/**`. (`internal/protocol/` and `internal/sub/` had **0** matches for `strategy` / `AsIs` / `UseIP*` / `ForceIP*` / `freedom`.)

### Category A — Affected `freedom` Outbound `domainStrategy` / `targetStrategy` (Must Fix)

#### Frontend & Mock
| File:Line | Symbol / Context | Current Behavior / Issue |
|---|---|---|
| `web/src/views/outbounds/types.ts:14` | `OutboundFormState.freedomDomainStrategy` | Form field holding strategy for `freedom` |
| `web/src/views/outbounds/types.ts:126` | `createDefaultOutboundForm()` | Defaults `freedomDomainStrategy: 'UseIPv4'` |
| `web/src/views/outbounds/types.ts:212-214` | `populateOutboundForm()` | Strips `domainStrategy` from `restSockopt` when `ob.protocol === 'freedom'` (prevents stale `rawSockopt` carry-over, good, keep/adapt) |
| `web/src/views/outbounds/types.ts:223-229` | `populateOutboundForm()` | Reads `s.domainStrategy \|\| str.sockopt?.domainStrategy \|\| (ob.targetStrategy !== 'AsIs' ? ob.targetStrategy : '') \|\| 'UseIPv4'` (note: should prefer `str.sockopt?.domainStrategy` first once migrated) |
| `web/src/views/outbounds/types.ts:330-333` | `buildSettingsJSON()` | **Generates deprecated `{"domainStrategy": form.freedomDomainStrategy \|\| 'UseIPv4'}` in `settingsJson`** |
| `web/src/views/outbounds/types.ts:438-457` | `buildStreamSettingsJSON()` | Writes `sockopt` for `freedom`, but does **not** emit `sockopt.domainStrategy` from `form.freedomDomainStrategy` |
| `web/src/views/outbounds/types.ts:539-542` | `sanitizeOutboundPayload()` | Clears `targetStrategy` to `""` when `form.protocol === 'freedom'` (already correct for preventing `targetStrategy` on freedom) |
| `web/src/views/outbounds/types.ts:633` | `formatSettingsSummary()` | Reads `s.domainStrategy` only from `settingsJson`; after moving to `sockopt.domainStrategy`, summary will miss strategy unless updated to also check `streamSettings.sockopt.domainStrategy` |
| `web/src/views/outbounds/components/OutboundFormDrawer.vue:48-76` | Freedom section card | Label says `域名解析策略 (domainStrategy)` (consider clarifying `sockopt.domainStrategy` or keeping clear UI label), options `UseIP`, `UseIPv4`, `UseIPv6`, `UseIPv4v6`, `UseIPv6v4`, `ForceIP`, `ForceIPv4`, `ForceIPv6`, `ForceIPv4v6`, `ForceIPv6v4`, `AsIs` |
| `web/src/views/outbounds/components/OutboundDetailDrawer.vue:36-41,248-253` | Detail drawer | Currently displays `outbound.targetStrategy`; does not explicitly surface `freedom`'s `streamSettings.sockopt.domainStrategy` in structured summary (only in raw JSON) |
| `web/src/mock/storage.ts:241-248` | Demo `direct` outbound | `protocol: 'freedom'`, `settingsJson: JSON.stringify({ domainStrategy: 'UseIPv4' })`, `streamSettings: '{}'` |

#### Backend Compiler & Tests
| File:Line | Symbol / Context | Current Behavior / Issue |
|---|---|---|
| `internal/adapter/xray/compiler.go:666-742` | `XrayCompiler.compileOutbound()` | Passes `ob.SettingsJSON` (which may have `{"domainStrategy":...}`) and `ob.TargetStrategy` through unchanged for `freedom`; does not normalize legacy `freedom` `settings.domainStrategy` or `targetStrategy` into `streamSettings.sockopt.domainStrategy` |
| `internal/adapter/xray/compiler_test.go:1954-1999` | `TestXrayCompiler_PreferIPv4v6Strategies` | Tests `freedom` with `SettingsJSON: {"domainStrategy":"UseIPv4v6"}` and `{"domainStrategy":"UseIPv6v4"}` and calls `validateWithXrayCore`; asserts `jsonStr` contains `"domainStrategy": "UseIPv4v6"` / `"UseIPv6v4"` |
| `internal/adapter/xray/compiler_test.go:2215-2219` | `TestXrayCompiler_CompileRemoteNodeFull` | Uses `{Tag: "ipv6", Protocol: "freedom", TargetStrategy: "UseIPv6"}` (produces Xray 26+ warning on `targetStrategy` for freedom if compiled un-migrated) |
| `internal/service/config_service_test.go:1180,1231` | `TestConfigService_SaveConfigQuietly_SingleReadAndListAll` | Fixture JSONC has `{"tag": "direct", "protocol": "freedom", "targetStrategy": "UseIPv4v6"}` and asserts `compiler.outbounds[0].TargetStrategy == "UseIPv4v6"` on `capturingCompiler` mock |

#### Project Docs / Specs Referencing `freedom.settings.domainStrategy`
| File:Line | Context |
|---|---|
| `.trellis/spec/frontend/quality-guidelines.md:98` | Mentions `` `freedom.settings.domainStrategy` `` in spec prose (spec update needed in Phase 3 after implementation) |
| `.trellis/workspace/coding-leaf/journal-1.md:712` | Historical session log entry (keep untouched) |

---

### Category B — Non-Freedom `targetStrategy` & `sockopt.domainStrategy` (Must NOT Be Broken)

| File:Line | Type | Notes |
|---|---|---|
| `internal/domain/outbound.go:7` | `Outbound.TargetStrategy` | Top-level `targetStrategy` for proxy outbounds (`trojan`, `vless`, `vmess`, `shadowsocks`, `socks`, `http`, `wireguard`) |
| `internal/adapter/xray/schema.go:173` | `XraySockopt.DomainStrategy` | `streamSettings.sockopt.domainStrategy` — **the target canonical field** for `freedom` and socket-level resolution on proxy outbounds |
| `internal/adapter/xray/schema.go:204` | `XrayOutbound.TargetStrategy` | Top-level `targetStrategy` on `XrayOutbound`; valid on non-freedom outbounds (verified clean on `trojan` in Xray 26.10.31) |
| `internal/adapter/xray/compiler.go:737` | `compileOutbound` | Sets `TargetStrategy: strings.TrimSpace(ob.TargetStrategy)` (valid for non-freedom; should be cleared/migrated only when `freedom`) |
| `internal/service/config_service.go:855,888` | `rawOutboundItem` / `parseOutboundsList` | Preserves `targetStrategy` across config read/write |
| `internal/adapter/xray/compiler_test.go:1676,1678,1745,1770,1968-1978` | `TestXrayCompiler_OutboundMuxAndSchemaAlignment`, `TestXrayCompiler_PreferIPv4v6Strategies` | Tests `trojan` outbound `TargetStrategy` and `sockopt.DomainStrategy` |
| `internal/service/config_service_test.go:507,575-576,591` | `TestConfigService_OutboundMuxAndSchemaAlignment_RoundTrip` | Tests `trojan` outbound `targetStrategy: "UseIPv4"` and `sockopt` |
| `web/src/views/outbounds/types.ts:5,51,62,163,174,548,655-656` | Non-freedom `targetStrategy` UI state & payload | Only rendered when `form.protocol !== 'freedom'` (`OutboundFormDrawer.vue:654-680`) |
| `web/src/views/outbounds/components/OutboundFormDrawer.vue:654-680` | `targetStrategy` `<select>` | Already guarded by `v-if="form.protocol !== 'freedom'"` |

---

### Category C — `routing.domainStrategy` (Must NOT Be Broken)

All of these configure Xray `routing.domainStrategy` (`IPIfNonMatch`, `AsIs`, `IPOnDemand`):
- `internal/domain/outbound.go:33` (`RoutingConfig.DomainStrategy`)
- `internal/adapter/xray/schema.go:230` (`XrayRoutingConfig.DomainStrategy`)
- `internal/adapter/xray/compiler.go:187-190,261` (`compileRoutingConfig`, defaults to `"IPIfNonMatch"`)
- `internal/service/config_service.go:322,909-911,1288-1290` (`saveConfigQuietlyLocked`, `normalizeRoutingWithInbounds`, `SaveRoutingConfigByNode`)
- `web/src/views/RoutingView.vue:56-65,979,1006,1071`
- `web/src/mock/storage.ts:336`
- Tests: `internal/adapter/xray/compiler_test.go:170,301,1149,1543,1688,2223`, `internal/service/config_service_test.go:187,219,279,535,816,839,877,900,1183,1234,1260,1682`, `internal/adapter/repository/node_repo_test.go:436`, `internal/delivery/http/agent_e2e_test.go:980,1110,1469`

---

### Category D — `dns.queryStrategy` & Other Non-Freedom `freedom` References (Must NOT Be Confused)

- **DNS `queryStrategy` (`UseIP`, `UseIPv4`, `UseIPv6`)**:
  - `internal/domain/dns.go:6`, `internal/adapter/xray/schema.go:237`, `internal/adapter/xray/compiler.go:134-136,145`, `internal/service/config_service.go:962-964`, `web/src/views/DNSView.vue:60-62,245,263`, `web/src/mock/storage.ts:374`, and tests (`compiler_test.go:194,1322,1412,1982,2234,2289`, `config_service_test.go:848,902,1191,1237,1691,1701`, `node_repo_test.go:437`, `agent_e2e_test.go:1124,1245`).
- **Clean `freedom` references (no `settings.domainStrategy` / `targetStrategy`)**:
  - `internal/adapter/xray/compiler.go:171-175` (auto-added `direct` freedom outbound)
  - `internal/service/node_service.go:1478` (default `parseNodeOutbounds` fallback)
  - `internal/agent/config_manager.go:407-412` (`buildSilenceConfigJSON` circuit-breaker config)
  - `internal/domain/inbound_test.go:57` (asserts `freedom` is rejected as an inbound protocol)
  - `web/src/views/outbounds/components/OutboundTable.vue:55`, `web/src/views/topology/components/OutboundNodeCard.vue:144,160`, `web/src/views/topology/components/TopologyPoolsView.vue:386,413,425`, `web/src/views/topology/composables/useTopologyGraph.ts:452`, `web/src/views/topology/types.ts:96`
  - `docs/ARCHITECTURE_AND_LOGIC.md:27`

---

## 4. Persistence & Existing Deployment Lifecycle Analysis

1. **Master local node**:
   - Runtime truth for outbounds is the on-disk `config.json` (read via `readParsedSectionsLocked` / `listOutboundsLocked` in `internal/service/config_service.go:968-1036`).
   - On every panel startup, `main.go:133-136` runs `configSvc.SyncFromFile(bgCtx)` followed by `configSvc.RecompileAndApply(bgCtx, "面板启动自动同步与编译配置")`.
   - `RecompileAndApply` calls `XrayCompiler.CompileToJSON` -> `compileOutbound` -> writes `config.json` -> reloads Xray.
2. **Remote nodes (`xray-agent`)**:
   - Outbounds are persisted as a JSON array in SQLite `nodes.outbounds_json` (`internal/domain/node.go:142`).
   - `NodeService.getOrBuildNodeSnapshot` (`internal/service/node_service.go:973-1026`) parses `node.OutboundsJSON` and compiles it with `s.compiler.CompileRemoteNodeFullToJSON`, computing `ConfigHash` from the compiled JSON.
   - `ConfigService.SaveOutboundByNode` (`internal/service/config_service.go:1067-1118`) validates with `CompileRemoteNodeFullToJSON` and persists `node.OutboundsJSON` to SQLite.
   - When the compiled output of `freedom` outbounds changes from `settings.domainStrategy` / `targetStrategy` to `streamSettings.sockopt.domainStrategy`, `ConfigHash` automatically changes, causing connected `xray-agent` instances to pull and apply the clean `config.json` on their next sync without requiring a manual SQLite migration script.

---

## 5. Concrete Fix Options & Recommendations

### Option 1 (Recommended): End-to-End Frontend Emission Update + Compiler Transparent Normalization

1. **Backend — `XrayCompiler.compileOutbound` (`internal/adapter/xray/compiler.go:666-742`)**:
   - When `strings.EqualFold(ob.Protocol, "freedom")`:
     - Parse `settingsStr` as `map[string]interface{}`; if `ds, ok := sm["domainStrategy"].(string)` exists:
       - Extract `strings.TrimSpace(ds)` and **`delete(sm, "domainStrategy")`** (preserving any other fields like `redirect` or `userLevel` in `settings`). Re-marshal `settingsStr` (or `"{}"` if empty).
     - Extract `targetStrat := strings.TrimSpace(ob.TargetStrategy)` and clear `TargetStrategy = ""` on the compiled `XrayOutbound` (because Xray 26+ warns on `outbound.targetStrategy` for `freedom`).
     - Resolve effective strategy with precedence: existing `streamSettings.sockopt.domainStrategy` (non-empty) > legacy `settings.domainStrategy` > legacy `ob.TargetStrategy` (ignoring `"AsIs"`? Wait: `"AsIs"` is valid in `sockopt.domainStrategy` too, though omitting `"AsIs"` or keeping explicit `"AsIs"` both produce 0 warnings in Xray 26.10.31; keeping explicit non-empty value if set in `settings.domainStrategy` or `targetStrategy` preserves exact legacy intent, or omitting `"AsIs"` if preferred — verify `"AsIs"` behavior).
     - If resolved strategy != `""` and `streamSettings.Sockopt.DomainStrategy == ""`: ensure `streamSettings != nil` and `streamSettings.Sockopt != nil`, and set `streamSettings.Sockopt.DomainStrategy = resolvedStrategy`.
   - **Why at `compileOutbound`**:
     - Automatically heals **both** Master `config.json` (on startup `main.go:136` `RecompileAndApply` and every config write) **and** Remote Nodes (`NodeService` + `SaveOutboundByNode`) even if legacy `settingsJson.domainStrategy` or `targetStrategy` sits in existing `config.json` or SQLite `nodes.outbounds_json`!
     - Does not alter `parseOutboundsList` raw read behavior unexpectedly for mock tests like `TestConfigService_SaveConfigQuietly_SingleReadAndListAll` (`config_service_test.go:1180,1231`), unless we also choose to normalize on `SaveOutboundByNode` / `parseOutboundsList`.
   - *(Optional enhancement)*: Also normalize in `ConfigService.SaveOutboundByNode` before persisting to `config.json` / `nodes.outbounds_json` so persisted JSON stays canonical on save. (If done in `parseOutboundsList`, update `config_service_test.go:1231` accordingly.)

2. **Frontend — `web/src/views/outbounds/` & `web/src/mock/storage.ts`**:
   - `web/src/views/outbounds/types.ts`:
     - `populateOutboundForm` (`:223-229`): Read `str.sockopt?.domainStrategy || s.domainStrategy || (ob.targetStrategy && ob.targetStrategy !== 'AsIs' ? ob.targetStrategy : '') || 'UseIPv4'` (preferring canonical `sockopt.domainStrategy` first). Already deletes `restSockopt.domainStrategy` (`:212-214`) so `rawSockopt` stays clean.
     - `buildSettingsJSON` (`:330-333`): For `form.protocol === 'freedom'`, return `'{}'` (stop writing deprecated `settings.domainStrategy`).
     - `buildStreamSettingsJSON` (`:438-457`): When `form.protocol === 'freedom'`, set `sockopt.domainStrategy = form.freedomDomainStrategy || 'UseIPv4'` before checking `hasSockopt`!
     - `formatSettingsSummary` (`:626-666`): For `ob.protocol === 'freedom'`, read strategy from `getOutboundStreamInfo(ob).sockopt?.domainStrategy || s.domainStrategy` so the table/card summary still shows `解析策略：UseIPv4` instead of `默认系统策略`.
   - `web/src/views/outbounds/components/OutboundFormDrawer.vue:48-76`:
     - Update Field label/hint if helpful (e.g., `域名解析策略 (sockopt.domainStrategy)` or keep `域名解析策略 (domainStrategy)` with clear hint).
   - `web/src/views/outbounds/components/OutboundDetailDrawer.vue`:
     - Optionally display `sockopt.domainStrategy` for `freedom` (or in the Sockopt section) so the detail drawer doesn't hide it.
   - `web/src/mock/storage.ts:241-248`:
     - Move `domainStrategy: 'UseIPv4'` on mock `direct` outbound from `settingsJson: '{}'` to `streamSettings: JSON.stringify({ sockopt: { domainStrategy: 'UseIPv4' } })`.
   - Rebuild `web/dist/` via `cd web && mise x -- npm run build` so `embedded.go` embeds updated assets.

3. **Tests & Specs**:
   - Update `internal/adapter/xray/compiler_test.go`:
     - `TestXrayCompiler_PreferIPv4v6Strategies` (`:1954-1999`): Assert `freedom` compiled output has `streamSettings.sockopt.domainStrategy` set (`UseIPv4v6`, `UseIPv6v4`), `settings` has NO `domainStrategy`, `targetStrategy` is empty, and `validateWithXrayCore` succeeds with no warnings.
     - Add explicit regression tests (Fail-Repro First) verifying:
       1. Legacy `freedom` with `SettingsJSON: {"domainStrategy":"UseIPv4"}` (and optional extra setting like `redirect`) migrates `domainStrategy` to `streamSettings.sockopt.domainStrategy`, removes `settings.domainStrategy`, and passes `xray run -test` with **zero** deprecation warnings.
       2. Legacy `freedom` with `TargetStrategy: "UseIPv6"` migrates to `streamSettings.sockopt.domainStrategy`, clears `TargetStrategy`, and passes `xray run -test` with **zero** warnings.
       3. Non-freedom outbounds (`trojan`, `vless`, etc.) keep `TargetStrategy` intact and `routing.domainStrategy` / `dns.queryStrategy` remain untouched.
   - Update `.trellis/spec/frontend/quality-guidelines.md:98` in Phase 3 to document `freedom.streamSettings.sockopt.domainStrategy` instead of `freedom.settings.domainStrategy`.

### Option 2 (Not Recommended): Frontend-Only Change
- Updating only `web/src/views/outbounds/` would fix newly created/edited outbounds, **but** existing Master `config.json` files and existing SQLite `nodes.outbounds_json` rows would continue emitting Xray deprecation warnings indefinitely until manually re-saved in the UI. Therefore Option 1 (Frontend + Compiler normalization) is strictly superior and minimal.

---

## 6. Discovered `.trellis/spec/` Paths

For `implement.jsonl` / `check.jsonl` curation:
- `.trellis/spec/backend/index.md`
- `.trellis/spec/backend/directory-structure.md`
- `.trellis/spec/backend/error-handling.md`
- `.trellis/spec/backend/quality-guidelines.md`
- `.trellis/spec/backend/logging-guidelines.md`
- `.trellis/spec/backend/database-guidelines.md`
- `.trellis/spec/frontend/index.md`
- `.trellis/spec/frontend/directory-structure.md`
- `.trellis/spec/frontend/components-and-routing.md`
- `.trellis/spec/frontend/api-and-dataflow.md`
- `.trellis/spec/frontend/quality-guidelines.md`
- `.trellis/spec/guides/index.md`
- `.trellis/spec/guides/cross-layer-thinking-guide.md`
- `.trellis/spec/guides/code-reuse-thinking-guide.md`
