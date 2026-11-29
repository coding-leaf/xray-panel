# 远端空入站路由修复与跨节点快捷中转互联（KISS 闭环）

## Goal & User Value

一次性解决多节点运维中两个最卡手的缺陷与体验断层：
1. **根治「远端节点 0 入站死活加不了路由」Bug**：前后端统一保证空路由规则返回空数组 `[]` 而非 `null`，彻底消除 `rules.push` 空指针崩溃，并在 0 入站与未知 `outboundTag` 场景提供清晰引导；
2. **打通全向跨节点中转基建 + 出站表单「快捷互联导入」**：补齐 `远端 A → 远端 B` 与 `ExternalHost` 的后端自动静态凭据注入与跨节点缓存失效、透出派生 REALITY `PublicKey (pbk)`，在出站表单内置「从托管节点入站一键导入」生成器（免手抄 10+ 参数与 `pbk`），并一并清扫 gRPC `serviceName` 缺失、默认 `xhttp+vision` 冲突告警、远端拓扑中转徽章失效等现存缺陷。

## Confirmed Facts (From 2-Track Audit)

详细审计报告见 [01-empty-inbound-routing-audit.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-remote-routing-and-quick-relay/research/01-empty-inbound-routing-audit.md) 与 [02-quick-relay-interconnect-audit.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-remote-routing-and-quick-relay/research/02-quick-relay-interconnect-audit.md)：

- **空入站路由崩溃根因**：[outbound.go:34](file:///d:/code/Workspace/xray-panel/internal/domain/outbound.go#L34)、[config_service.go:915,1387](file:///d:/code/Workspace/xray-panel/internal/service/config_service.go#L915) 在远端节点无历史路由且 0 入站（无启用 `SubRoute`）时返回 `{"domainStrategy":"IPIfNonMatch","rules":null}`；[RoutingView.vue:1111,1290,1463](file:///d:/code/Workspace/xray-panel/web/src/views/RoutingView.vue#L1111) 未兜底 `null` 直接调用 `.push()` 抛出 `TypeError`。
- **后端中转单向断链**：[node_service.go:2379-2438](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L2379-L2438) 的 `extractStaticRelayClients` 仅读取 Master 本地出站且仅比对 `node.Host`；[config_service.go:1116,1178](file:///d:/code/Workspace/xray-panel/internal/service/config_service.go#L1116) 远端删改出站不失效落地节点缓存；[node_service.go:796-834](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L796-L834) `GetNodeDependencies` 漏检远端引用。
- **前端中转断层与现存缺陷**：[inbounds/types.ts:682-688](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/types.ts#L682-L688) 与 [InboundDetailDrawer.vue:235-255](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/components/InboundDetailDrawer.vue#L235-L255) 不展示已保存 REALITY 入站的 `PublicKey (pbk)`；`OutboundFormDrawer.vue` 无导入能力、缺随机 UUID 按钮与 gRPC `serviceName` 输入框；[outbounds/types.ts:139-141](file:///d:/code/Workspace/xray-panel/web/src/views/outbounds/types.ts#L139-L141) 默认 `xhttp + vision` 误触发 Mux 冲突告警；[topology/types.ts:91](file:///d:/code/Workspace/xray-panel/web/src/views/topology/types.ts#L91) 写死 `activeNodeId !== 0 return null` 导致远端拓扑不显示「→ 托管节点」标识。

## Locked Product Decisions

- **D1**：采用 **方案 1（KISS 闭环）** —— 零新表、零双事实源，在既有 `Outbound + SubRoute/Routing` 体系内完成「空入站路由 Bug 修复 + 全向跨节点静态中转注入 + 出站表单快捷导入生成器 + 现存缺陷清扫」。
- **Swarm 模型分级**：沿用本会话既定规则 —— 难度攻坚任务使用 `Gemini 4 Neon (High)` (`gemini-4-neon-high`)，繁杂多点适配使用 `Gemini 4 Hydrogen (High)` (`gemini-4-hydrogen-high`)。

## Requirements

### R1. 根治远端 0 入站加不了路由 Bug（前后端双保险）
- **R1.1 后端永不返回 `rules: null`**：`normalizeRoutingWithInbounds`、`ensureSubRouteRules`、`GetRoutingConfigByNode` 与 `SaveRoutingConfigByNode` 确保 `RoutingConfig.Rules` 始终为非 `nil` 空切片（`[]domain.RoutingRule{}`），JSON 恒输出 `"rules":[]`。
- **R1.2 前端防御与友好引导**（`RoutingView.vue`）：
  - `loadRouting` 将 `rules` 强制规范化为数组（`Array.isArray(routeRes?.rules) ? routeRes.rules : []`），`saveRuleInDrawer` / `confirmInjectPreset` 写入前双重兜底；
  - 远端节点且 `availableInboundTags.length === 0` 时展示温和提示条：「当前节点暂无入站，可先预配全局/出站分流规则；如需按来源入站分流请先创建入站」；
  - 保存远端路由前，若规则引用了未在当前节点出站列表（及 Balancer）中的 `outboundTag`，弹出确认提醒避免等到 Agent 下次心跳才报 `xray -test` 失败。

### R2. 后端：全向跨节点静态中转凭据注入、缓存联动与派生 REALITY 公钥
- **R2.1 泛化 `extractStaticRelayClients` 支持全托管节点中转（含 `Remote A → Remote B`）**：
  - 统一收集 Master (`nodeID = 0`) + 所有远端节点的出站来源（排除 `sourceNodeID == targetNode.ID` 自环），在 `ListNodes`、`HandleAgentSync`、以及 `ConfigService` 全部远端编译/校验/预览入口复用；
  - 端口/地址匹配同时兼容 `targetNode.Host` 与 `inb.ExternalHost`（均经 `normalizeHostForMatch` 去除 IPv6 方括号并忽略大小写）；
  - 凭据邮箱防碰撞：Master 来源保持 `"relay-auto:" + ob.Tag + "@internal"`（100% 向后兼容既有测试），远端来源采用 `relay-auto:n<sourceNodeID>:<ob.Tag>@internal`。
- **R2.2 远端出站变更跨节点缓存失效**：
  - `ConfigService.SaveOutboundByNode` 与 `DeleteOutboundByNode` 在 `nodeID > 0` 时亦调用 `invalidateAllNodeCaches()`，保证任意入口节点变更中转出站后，目标落地节点 `ConfigHash` 即时刷新下发。
- **R2.3 删节点依赖预检补查远端引用**：
  - `GetNodeDependencies` 同时扫描 Master 与其他远端节点的出站（兼容 `node.Host` 与关联入站的 `ExternalHost`），在 `NodeReferencingOutboundSummary` 中附带 `sourceNodeId` 与 `sourceNodeName`（Master 为 `"本机 Master"`）。
- **R2.4 入站接口透出派生 `realityPublicKey`**：
  - `domain.Inbound` 增加只读非持久化字段 `RealityPublicKey string`（`gorm:"-" json:"realityPublicKey,omitempty"`），`ConfigService.ListInbounds` 对 REALITY 入站通过 `crypto.DerivePublicKeyFromPrivate` 派生填充，不落库且不污染 Xray 编译配置。

### R3. 前端：出站表单「从托管节点入站快捷导入」与配套缺陷修复
- **R3.1 出站表单快捷导入（`OutboundFormDrawer.vue` & `OutboundsView.vue`）**：
  - 新建出站顶部提供紧凑的「从托管节点入站快捷导入（中转互联）」选择器：加载全站入站与节点列表，排除当前所属节点本身，仅列出可中转协议（`vless`/`vmess`/`trojan`/`shadowsocks`）并按所属节点分组展示；
  - 选定目标入站点击「一键填充」后，自动填满：`tag`（如 `relay-<node>-<tag>`）、`protocol`、`address`（`externalHost || node.host`）、`port`（`externalPort || port`）、`network` 及传输参数（`xhttp`/`ws`/`httpupgrade`/`grpc`）、`security`（REALITY `publicKey`=`realityPublicKey`/`shortId`/`serverName`/`fingerprint`/`spiderX`，TLS `serverName`/`alpn`/`fingerprint`）、`flow`，并自动生成随机 UUID / 密码（SS 复用入站方法与密码）；附清晰提示「保存后落地节点将自动注入对应中转凭据」。
- **R3.2 出站表单缺陷清扫**：
  - 为 VLESS/VMess UUID 与 Trojan 密码框增加「随机生成」按钮；
  - 补齐 `streamNetwork === 'grpc'` 时的 `grpcServiceName` 输入框；
  - 修复 `createDefaultOutboundForm()` 中 `xhttp` 携带 `vlessFlow: 'xtls-rprx-vision'` 导致抽屉一打开即误报 Mux 互斥告警的问题；
  - 修正抽屉副标题文案，在远端节点上下文准确提示「将同步至远端托管节点」。
- **R3.3 入站详情、删节点弹窗与远端拓扑修复**：
  - `InboundDetailDrawer.vue` 展示并支持一键复制后端派生的 REALITY `Public Key (pbk)`；
  - `NodeDeleteModal.vue` 中转断流预警展示来源节点名（如 `本机 Master` 或远端节点名）；
  - `topology/types.ts` 放开 `matchManagedNodeForOutbound` 支持远端节点（排除 `node.id === activeNodeId` 自环、兼容 IPv6 方括号），使远端拓扑正常显示「`→ 托管节点 xxx`」徽章；
  - `web/src/mock/index.ts` 同步对齐 `rules: []`、`realityPublicKey` 与 `sourceNodeId`/`sourceNodeName`。

## Acceptance Criteria

- **AC1（空入站路由修复）**：新装远端节点（`RoutingJSON == ""` 且 0 入站）请求 `GET /api/routing?nodeId=X` 返回 `"rules":[]`（非 `null`）；前端在 0 入站下手动添加规则与智能预设注入均成功无报错，且展示 0 入站提示与未知 `outboundTag` 保存确认。
- **AC2（跨节点自动中转与缓存联动）**：单元测试验证 `Remote A → Remote B` 与 `ExternalHost` 场景下落地节点编译结果自动包含带源节点前缀的静态凭据，远端 A 增删改出站触发落地节点 B `ConfigHash` 刷新，`Master → Remote` 原有邮箱格式 100% 兼容，`GetNodeDependencies` 能检出远端引用。
- **AC3（派生 REALITY 公钥与详情展示）**：`GET /api/inbounds` 对 REALITY 入站返回准确派生的 `realityPublicKey`，`InboundDetailDrawer` 可见且可一键复制（即使已关闭 `SubExposed`）。
- **AC4（出站快捷导入与缺陷修复）**：在 `OutboundFormDrawer` 中选择任意其他节点的入站点击一键填充后，连接/传输/安全/随机凭据全部正确回填；gRPC `serviceName` 可编辑保存；新建出站默认无虚假 Mux 冲突告警；远端节点拓扑正常渲染「`→ 托管节点`」徽章。
- **AC5（全套质量门禁）**：`cd web && mise x -- npm run typecheck && mise x -- npm run lint && mise x -- npm run build` 零错误零告警；`mise x -- go test ./...`、`mise x -- go vet ./...`、`mise x -- go build .` 全绿。

## Out of Scope

- 不新增 `RelayLink` 数据库表，不自动替用户在落地节点创建新入站或抢占端口；
- 不新增独立多步骤跨资源中转向导弹窗；
- 不改变 `Remote → Master` 本机编译链路（仍聚焦于托管节点落地中转主场景）。
