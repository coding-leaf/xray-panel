# 技术设计方案：远端空入站路由修复与跨节点快捷中转互联

## 1. 后端设计 (Go)

### 1.1 根治 `GET /api/routing?nodeId=X` 返回 `"rules": null`
- 在 `internal/service/config_service.go` 中：
  - `normalizeRoutingWithInbounds`（`:908-936`）将 `cleanRules := make([]domain.RoutingRule, 0, len(routing.Rules))` 显式初始化为非 `nil` 空切片；
  - `ensureSubRouteRules`（`:1365-1445`）将 `reconciled := make([]domain.RoutingRule, 0, len(routing.Rules))` 显式初始化为非 `nil` 空切片；
  - `GetRoutingConfigByNode` / `SaveRoutingConfigByNode` 在返回和序列化前兜底保证 `cfg.Rules != nil`。

### 1.2 全向跨节点静态中转凭据注入 (`Master → Remote` & `Remote A → Remote B`)
1. **来源结构**（`internal/service/node_service.go`）：
   ```go
   type RelayOutboundSource struct {
       SourceNodeID   uint
       SourceNodeName string
       Outbound       domain.Outbound
   }
   ```
   - 新增辅助函数 `collectAllRelayOutboundSources(localOutbounds []domain.Outbound, allNodes []domain.Node) []RelayOutboundSource`：
     - 将 Master 的 `localOutbounds` 封装为 `SourceNodeID: 0, SourceNodeName: "本机 Master"`；
     - 遍历 `allNodes`，解析每个节点非空的 `OutboundsJSON`，封装为 `SourceNodeID: n.ID, SourceNodeName: n.Name`。
2. **泛化匹配逻辑 `extractStaticRelayClientsFromSources(targetNode *domain.Node, targetInbounds []domain.Inbound, sources []RelayOutboundSource)`**：
   - 保留原签名 `extractStaticRelayClients(node, nodeInbounds, localOutbounds)` 作为向后兼容薄封装（内部包装为 `SourceNodeID: 0` 调用新函数，确保既有单测零破坏）；
   - 跳过 `src.SourceNodeID == targetNode.ID`（防自身出站匹配自身入站造成自环）；
   - 地址匹配：同时比对 `normalizeHostForMatch(targetNode.Host)` 与 `normalizeHostForMatch(inb.ExternalHost)`（任一非空匹配即命中）；
   - 端口匹配：保持 `ep.Port == inb.Port || (inb.ExternalPort > 0 && ep.Port == inb.ExternalPort)`；
   - 凭据邮箱防碰撞：
     - `src.SourceNodeID == 0` → `"relay-auto:" + ob.Tag + "@internal"`（严格保持既有契约）；
     - `src.SourceNodeID > 0` → `fmt.Sprintf("relay-auto:n%d:%s@internal", src.SourceNodeID, ob.Tag)`。
3. **统一接线点（避免 N+1 查询）**：
   - `NodeService.ListNodes`：已有 `nodes` 全量切片，直接用 `collectAllRelayOutboundSources(localOutbounds, nodes)` 构造一次共享列表传入各节点并发哈希计算；
   - `NodeService.getOrBuildStructuralHash` / `getOrBuildSnapshot`（单节点同步/构建路径）：一次性 `s.nodeRepo.ListAll(ctx)` 结合 `localOutbounds` 构造 `sources`；
   - `ConfigService` 5 处远端编译校验/预览（`SaveOutboundByNode`、`DeleteOutboundByNode`、`SaveRoutingConfigByNode`、`SaveDNSConfigByNode`、`GetNodeCompiledConfigRaw`）：通过 `s.nodeRepo.ListAll(ctx)` + `readLocalOutboundsBestEffortLocked` 构造 `sources`（注意 `SaveOutboundByNode`/`DeleteOutboundByNode` 校验新出站列表时，把当前节点的 `OutboundsJSON` 替换为新候选列表，虽不会匹配自身但保持状态一致）。
4. **跨节点缓存失效**：
   - `ConfigService.SaveOutboundByNode` 与 `DeleteOutboundByNode`：无论 `nodeID == 0` 还是 `nodeID > 0`，保存成功后统一调用 `s.invalidateAllNodeCaches()`（与 Master 路径一致，零遗漏刷新任意受影响的落地节点 `ConfigHash`）。
5. **删节点依赖预检补全远端引用**（`internal/domain/node.go`, `internal/service/node_service.go`）：
   - `NodeReferencingOutboundSummary` 补充：
     ```go
     SourceNodeID   uint   `json:"sourceNodeId"`
     SourceNodeName string `json:"sourceNodeName,omitempty"`
     ```
   - `GetNodeDependencies(ctx, id)`：收集 `allNodes` 与 `localOutbounds` 构造 `sources`，排除 `src.SourceNodeID == id`，同时比对 `targetNode.Host` 与 `boundInbounds` 中非空的 `ExternalHost`，返回所有可能断流的 Master 及远端中转出站。

### 1.3 入站接口透出派生 `realityPublicKey`
- `internal/domain/inbound.go` 新增非持久化字段：
  ```go
  RealityPublicKey string `gorm:"-" json:"realityPublicKey,omitempty"`
  ```
- `internal/service/config_service.go` 的 `ListInbounds`：
  - 新增纯辅助函数 `deriveInboundRealityPublicKey(streamSettingsJSON string) string`：解析 `streamSettings.security == "reality"` 与 `streamSettings.realitySettings.privateKey`，调用 `crypto.DerivePublicKeyFromPrivate(priv)`（已有 `internal/pkg/crypto/reality.go:50`），失败时静默忽略返回 `""`（不阻断列表查询）。

---

## 2. 前端设计 (Vue 3 + TypeScript)

### 2.1 `OutboundFormDrawer.vue`「从托管节点入站快捷导入」与缺陷修复
- **Props 扩展**：`OutboundFormDrawer.vue` 接收 `currentNodeId?: number`（由 `OutboundsView.vue` 传入 `:current-node-id="effectiveNodeId"`）。
- **导入面板**（仅在 `!isEditing` 新建态展示于表单顶部，可一键收起）：
  - 打开抽屉时调用 `api.get('/inbounds')` 结合 `useActiveNode().nodesList` 构建可选入站清单，按所属节点分组（`0 = 本机 Master` + 远端节点），过滤掉 `(inb.nodeId || 0) === (props.currentNodeId ?? 0)`（不中转自身）与非代理入站协议（仅保留 `vless`/`vmess`/`trojan`/`shadowsocks`）；
  - 选定入站并点击「一键填充」：
    - `tag`：自动生成 `relay-${slug(nodeName)}-${inb.tag}`（清理空白）；
    - `protocol`：`vless` / `vmess` / `trojan` / `shadowsocks`；
    - `address`：`inb.externalHost?.trim() || targetNodeHost`（若 Master 且 `externalHost` 为空则提示用户补填公网域名/IP）；
    - `port`：`inb.externalPort > 0 ? inb.externalPort : inb.port`；
    - 凭据：VLESS/VMess 自动 `crypto.randomUUID()`，Trojan 自动生成 24 位随机密码，Shadowsocks 从入站 `settingsJson` 读取 `method` + `password`；
    - `network` & 传输参数：解析 `inb.streamSettings` 填充 `tcp`/`ws`/`grpc`/`httpupgrade`/`xhttp` 对应的 `path`/`host`/`mode`/`grpcServiceName`；
    - `security`：REALITY 填充 `realityPublicKey`（来自 `inb.realityPublicKey`）、`realityShortId`（取 `shortIds[0]`）、`realityServerName`（取 `serverNames[0]`）、`realityFingerprint`（默认 `chrome`）、`realitySpiderX`；TLS 填充 `tlsServerName`/`tlsAlpn`/`tlsFingerprint`；
    - `vlessFlow`：仅在 `vless` + `tcp` + (`reality`/`tls`) 且入站配置了 `vision` 时设为 `xtls-rprx-vision`，否则置 `''`；
    - Toast 提示已填充，并说明「保存后落地节点将自动注入该中转凭据（若目标为 Master 本机，请确保对应用户已授权）」。
- **配套修复**：
  - UUID / Password 输入栏旁增加「随机生成」按钮；
  - 补齐 `streamNetwork === 'grpc'` 下的 `grpcServiceName` 输入框；
  - `web/src/views/outbounds/types.ts`：`createDefaultOutboundForm()` 将 `vlessFlow` 默认改为 `''`（匹配默认 `xhttp` 传输层，消除虚假 Mux 互斥告警）；
  - 根据 `currentNodeId > 0` 动态显示副标题（「保存后将通过 Agent 同步至对应远端节点」）。

### 2.2 `RoutingView.vue` 空入站修复与防御
- `loadRouting`：`routingConfig.value = { domainStrategy: routeRes?.domainStrategy || 'IPIfNonMatch', domainMatcher: routeRes?.domainMatcher, rules: Array.isArray(routeRes?.rules) ? routeRes.rules : [], balancers: Array.isArray(routeRes?.balancers) ? routeRes.balancers : undefined }`；
- `saveRuleInDrawer` 与 `confirmInjectPreset` 执行 `.push` 前确保 `if (!Array.isArray(routingConfig.value.rules)) routingConfig.value.rules = []`；
- 远端节点且 `availableInboundTags.length === 0` 时展示温和提示条；
- `saveRouting` 保存远端路由前，检查是否有规则的 `outboundTag` 不在 `availableOutboundTags` 且无 `balancerTag`，若有则弹出 `confirm` 提示具体未知出站标签（允许用户取消或确认继续）。

### 2.3 入站详情、删节点弹窗与拓扑适配
- `web/src/views/inbounds/types.ts`：`InboundItem` 新增 `realityPublicKey?: string`；
- `web/src/views/inbounds/components/InboundDetailDrawer.vue`：在 REALITY 区块展示 `Public Key (pbk)`（有值时渲染等宽代码块 + 复制按钮，无值时显示 `-`）；
- `web/src/views/topology/types.ts`：`matchManagedNodeForOutbound` 移除 `if (activeNodeId !== 0) return null`，改为跳过 `node.id === activeNodeId`，并对 `targetAddress` 与 `node.host` 统一去除 IPv6 方括号 `[...]` 与大小写归一；
- `web/src/api/nodes.ts` & `web/src/views/nodes/components/NodeDeleteModal.vue`：`NodeReferencingOutboundSummary` 补充 `sourceNodeId?: number; sourceNodeName?: string`，删节点预警卡片展示来源节点名称；
- `web/src/mock/index.ts`：同步对齐。

---

## 3. 兼容性与回滚

- `Master → Remote` 自动凭据邮箱格式严格不变，零破坏既有 Agent 配置哈希与测试；
- 所有新增字段（`realityPublicKey`、`sourceNodeId`、`sourceNodeName`）均为纯增量可选字段，100% 向后兼容，可无损回滚。
