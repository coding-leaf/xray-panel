# 远端空入站节点路由添加失败全链路排查报告

## 结论定性

**明确为前后端契约 Bug，而非 Xray 或面板的合理限制。**
- **直接根因**：新装远端节点在 `RoutingJSON == ""` 且 0 入站（无启用 `SubRoute`）时，后端返回 `{"domainStrategy":"IPIfNonMatch","rules":null}`；前端 `RoutingView.vue` 未将 `rules: null` 规范化为 `[]`，导致「添加规则」与「智能预设向导」执行 `routingConfig.value.rules.push(...)` 时抛出未捕获 `TypeError: Cannot read properties of null (reading 'push')`，抽屉/弹窗直接卡死无反馈。
- **Xray 兼容性**：Xray-core 允许「仅含内部 `api` 入站、0 代理入站」配合路由规则运行（等价于内置断路器静默配置 `internal/agent/config_manager.go:389-441`），提前配置远端路由在协议与编译层面完全合法。

---

## 一、前端排查（`RoutingView.vue` 与路由加载）

1. **按钮与表单不存在“0 入站禁用”逻辑**
   - `web/src/views/RoutingView.vue:37,42,846`：「添加规则」「保存并应用」「确认并暂存」及智能预设按钮均未对 `inboundsList` 做 `:disabled` 限制。
   - `RoutingView.vue:1088-1093`：`availableOutboundTags` 在 0 自定义出站时自动补齐 `['direct', 'block']`，且支持 `__custom__`（`:648-660`）。
   - `RoutingView.vue:678-695,1095-1097`：0 入站时 `availableInboundTags` 为 `[]`，`来源入站` 默认 `""`（「全部入站 (默认不限制)」）；`saveRuleInDrawer`（`:1268-1285`）仅校验目标出站/Balancer + 至少 1 项匹配条件，不强制要求入站非空。

2. **导致「死活加不了路由」的崩溃点**
   - `RoutingView.vue:1105-1113` 拉取依赖后仅执行：
     ```ts
     routingConfig.value = routeRes || { domainStrategy: 'IPIfNonMatch', rules: [] }
     ```
     由于后端返回 `{ domainStrategy: 'IPIfNonMatch', rules: null }`（对象本身为 truthy），`routingConfig.value.rules` 被赋值为 **`null`**。
   - 模板列表（`:13,179,379`）与排序逻辑（`:1300,1335,1380`）均做了 `?.` 或 `!rules` 判空，掩盖了 `null` 状态；但新增规则的两条入口直接调用 `.push()` 且无 `try/catch`：
     - 手动添加规则：`saveRuleInDrawer`（`RoutingView.vue:1290`）`routingConfig.value.rules.push(newRule)` → 抛 `TypeError`；
     - 智能预设向导：`confirmInjectPreset`（`RoutingView.vue:1463`）`routingConfig.value.rules.push(...)` → 抛 `TypeError`。
   - **对照**：`TopologyView.vue:444,459` 与 `web/src/views/topology/composables/useTopologyGraph.ts:56` 使用了 `routing.value?.rules || []`，未触发同类问题。

3. **`/routing?nodeId=`、`/inbounds?nodeId=`、`/outbounds?nodeId=` 加载分支**
   - **路由跳转**：`web/src/router/index.ts:19-28,40-43` 将 `/routing?nodeId=X`、`/outbounds?nodeId=X` 重定向至 `/nodes/${X}?tab=routing|outbounds`，由 `NodeWorkbenchView.vue:874-897` 传入 `:node-id` 与 `:embedded="true"`；`/inbounds` 为直达路由（`router/index.ts:36`），`InboundsView.vue:226-239,354-366` 按 `query.nodeId` 过滤。
   - **接口行为（`nodeId > 0`）**：
     - `GET /api/routing?nodeId=X`（`internal/delivery/http/handler_routing.go:25-36`）：返回 `200` + `{"domainStrategy":"IPIfNonMatch","rules":null}`；
     - `GET /api/inbounds?nodeId=X`（`internal/delivery/http/handler_inbound.go:33-53`）：显式 `make([]domain.Inbound, 0)`，返回 `200 []`；
     - `GET /api/outbounds?nodeId=X`（`internal/delivery/http/handler_outbound.go:25-36` → `internal/service/node_service.go:2241-2257`）：`OutboundsJSON == ""` 时返回 `[direct, block]`；若曾保存后删空（`"[]"`）则返回 `[]`，前端 `availableOutboundTags` 仍会补齐 `direct`/`block`。
   - **Master (`nodeId = 0`) 差异**：若本机尚无 `config.json`，`GET /api/routing?nodeId=0` 与 `/api/outbounds?nodeId=0` 返回 `404`（`config_service.go:1250-1255,1018-1024`），`Promise.all` 会进入 `catch` 分支保留前端默认 `rules: []`；而远端节点读取 DB 返回 `200` 却带回 `rules: null`，反而触发崩溃。

---

## 二、后端保存、编译与 Agent 校验链路

1. **产生 `"rules": null` 的精确根因**
   - `internal/domain/outbound.go:32-35`：`RoutingConfig.Rules` 定义为 ``Rules []RoutingRule `json:"rules"` ``（无 `omitempty`），Go `nil` 切片必序列化为 `null`。
   - `ConfigService.GetRoutingConfigByNode`（`internal/service/config_service.go:1224-1246`）与 `getRoutingConfigLocked`（`:1248-1267`）均调用 `normalizeNodeRouting`（`:897-906`）→ `normalizeRoutingWithInbounds`（`:908-936`）→ `ensureSubRouteRules`（`:1365-1445`）。
   - `normalizeRoutingWithInbounds`（`:915,931`）与 `ensureSubRouteRules`（`:1387,1408`）均声明零值切片 `var cleanRules []domain.RoutingRule`、`var reconciled []domain.RoutingRule`。
   - **为何仅「入站为空」必现**：当节点有入站且启用了 `SubRoute` 时，`:1441` 的 `append` 使 `routing.Rules` 变为非空切片；而新装 Agent 既无历史规则又 0 入站（无 `SubRoute`），`routing.Rules` 恒为 `nil`，导致序列化返回 `"rules": null`。

2. **保存与编译链路（`SaveRoutingConfigByNode` → `XrayCompiler`）**
   - `RoutingHandler.Save`（`handler_routing.go:38-57`）→ `ConfigService.SaveRoutingConfigByNode`（`config_service.go:1273-1311`）：
     1. `loadRemoteNodeStateLocked`（`:1581-1623`）从 DB 读取节点与入站（0 入站时 `nodeInbounds = []`）；
     2. `ensureSubRouteRules`（`:1291`）在 0 入站时无动作；
     3. `readLocalOutboundsBestEffortLocked`（`:1570-1579`）在 Master 无配置文件时忽略 `domain.ErrNotFound` 返回 `nil, nil`（仅当 Master 存在损坏配置时报错）；
     4. `extractStaticRelayClients`（`node_service.go:2379-2382`）在 `len(nodeInbounds) == 0` 时直接返回 `nil`；
     5. `validateRemoteNodeConfig` → `XrayCompiler.CompileRemoteNodeFullToJSON`（`config_service.go:1625-1637`、`internal/adapter/xray/compiler.go:366-433`）。
   - `CompileRemoteNodeFull`（`compiler.go:366-417`）在 0 业务入站时：
     - 仍调用 `appendAPIInbound(cfg, 8080)`（`:407`）生成 `"api"`（`dokodemo-door`, `127.0.0.1:8080`），`cfg.Inbounds` 非空；
     - `compileOutbounds`（`:409,153-184`）兜底补齐 `direct` (`freedom`) 与 `block` (`blackhole`)；
     - `compileRoutingConfig`（`:414,186-264`）输出 Layer 1 `api -> api` 规则 + Layer 2 用户规则（静默过滤 `api` 规则、无目标或无匹配条件的规则 `:206,211,247`）。

3. **Agent 下发与 `xray run -test` 校验行为**
   - `NodeService.HandleAgentSync`（`node_service.go:1419-1455`）生成配置推送给 Agent；`Runner.reconcileSyncResponse`（`internal/agent/runner.go:332-336`）调用 `ConfigManager.Apply` → `validateAndWriteLocked`（`internal/agent/config_manager.go:138-152`），执行 `xray run -test -c <tmpPath>`。
   - **0 代理入站 + 合法路由规则**：`xray run -test` **可通过**（仅含 `api` 入站、无空数组异常）。
   - **潜在校验失败/异步报错风险（Master 侧未拦截）**：
     - `SaveRoutingConfigByNode` **不校验**规则的 `outboundTag` / `balancerTag` 是否存在于节点 `outbounds`，也**不在 Master 执行 `xray -test`**。若引用了未创建的 `outboundTag`（如 `warp-out`）或缺失 GeoData，保存接口仍返回 HTTP 200，直到下次心跳 Agent 执行 `xray run -test` 失败并返回 `xray config test failed: ... (<stderr>)`（`config_manager.go:151`），通过 `req.LastError`（`runner.go:334`、`node_service.go:1362-1366`）异步反映到节点状态；
     - 若规则引用了尚未创建的 `inboundTag`，Xray 通常允许启动但规则在入站创建前不生效。

---

## 三、修复与体验改进建议

1. **后端（根治 `"rules": null`）**：在 `normalizeRoutingWithInbounds`（`config_service.go:915`）、`ensureSubRouteRules`（`:1387`）及 `SaveRoutingConfigByNode` 序列化前确保 `Rules` 初始化为 `[]domain.RoutingRule{}`（非 `nil`）。
2. **前端（防御与提示）**：
   - `RoutingView.vue:1111` 规范化 `rules: Array.isArray(routeRes?.rules) ? routeRes.rules : []`，`saveRuleInDrawer`/`confirmInjectPreset` `.push` 前兜底初始化数组；
   - 当 `isEffectiveRemoteNode && availableInboundTags.length === 0` 时展示提示：「当前节点暂无入站，可先预配全局/出站规则；如需按入站标签分流请先创建入站」；保存前若存在 `isKnownOutbound(rule.outboundTag) === false` 给出二次确认提示，避免等到 Agent 心跳才暴露 `xray -test` 失败。

---

## 四、已检查的 `.trellis/spec/` 规范索引

- `.trellis/spec/frontend/index.md`
- `.trellis/spec/backend/index.md`
