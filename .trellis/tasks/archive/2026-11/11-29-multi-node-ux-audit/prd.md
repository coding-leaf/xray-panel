# M1：多节点 UX 止血闭环（删节点依赖与级联清理、入站全节点默认可见、节点抽屉补齐与审计日志防蒸发）

## Goal & User Value

彻底消除当前多节点运维中最反直觉的「盲区与陷阱」，让运维者在管理多台托管节点时：
1. **看得见**：在「入站网关」默认一眼看到全站所有节点的入站，不再因顶栏 `activeNodeId` 隐式过滤而漏看或误判「幽灵规则」；在「节点管理」卡片与运维抽屉中直接看到每个节点绑定的入站与独立配置状态；
2. **删得清**：删除托管节点前先展示完整依赖明细（关联入站、中转断流预警、节点专属配置清空提醒），支持一键级联删除（节点 + 关联入站 + 自动清理用户 `InboundTags` 死标签）或跳转手动处理；
3. **不丢上下文**：修复节点抽屉静默篡改全局 `activeNodeId` 的副作用、修复切到远端节点时「审计日志」入口蒸发的问题，并明确标注远端出站/路由/DNS 为独立配置（不继承本机）。

本任务为多节点 UX 重构的 **M1（止血闭环）**；侧边栏收敛为 6 入口与「节点工作台化（含 Master）」将在子任务 [11-29-multi-node-ux-m2-workbench](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-multi-node-ux-m2-workbench/prd.md)（M2）实施。

## Background & Confirmed Facts

基于三路只读审计（[01-navigation-and-node-context.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-multi-node-ux-audit/research/01-navigation-and-node-context.md)、[02-config-pages-audit.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-multi-node-ux-audit/research/02-config-pages-audit.md)、[03-backend-contracts-and-coupling.md](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-multi-node-ux-audit/research/03-backend-contracts-and-coupling.md)）：

- **删节点 409 盲区**：[node_service.go:752-763](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L752-L763) 仅通过 `CountInbounds > 0` 返回 409 且不含入站明细；[useNodes.ts:228-231](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/composables/useNodes.ts#L228-L231) 覆盖为静态文案吞掉数量；[node_repo.go:128-145](file:///d:/code/Workspace/xray-panel/internal/adapter/repository/node_repo.go#L128-L145) 删除节点会连带清空同行的 `OutboundsJSON`/`RoutingJSON`/`DNSJSON`，且未检测指向该节点 `Host` 的本机中转出站（[node_service.go:2150-2258](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L2150-L2258)）与 `users.inbound_tags` 残留。
- **入站隐式过滤陷阱**：[handler_inbound.go:33-53](file:///d:/code/Workspace/xray-panel/internal/delivery/http/handler_inbound.go#L33-L53) 原生返回全站入站，但 [useInboundList.ts:244,257,377](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/composables/useInboundList.ts#L244) 默认 `showAllNodes = false` 隐藏非当前顶栏节点的入站，且切换 `activeNodeId` 会将其强制复位为 `false`。
- **节点视图割裂与副作用**：[node.go:107-153](file:///d:/code/Workspace/xray-panel/internal/domain/node.go#L107-L153) 与 `GET /admin/nodes` 未返回 `inboundCount` 和自定义配置标记（尽管 `ListNodes` 内部已预加载 `inboundsByNode`）；[NodeOpsDrawer.vue:578,806,849](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/components/NodeOpsDrawer.vue#L578) 缺少关联入站管理 Tab，且点击跳转日志/配置会直接调用 `setActiveNode()` 造成全站上下文漂移。
- **远端配置心智落差与审计日志蒸发**：远端 `Outbound`/`Routing`/`DNS` 完全独立且不继承 Master（[node_service.go:2101-2117](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L2101-L2117)、[config_service.go:897-936](file:///d:/code/Workspace/xray-panel/internal/service/config_service.go#L897-L936)、[compiler.go:126-150](file:///d:/code/Workspace/xray-panel/internal/adapter/xray/compiler.go#L126-L150)），界面缺少独立性提示；[LogsView.vue:3](file:///d:/code/Workspace/xray-panel/web/src/views/LogsView.vue#L3) 在远端节点下直接隐藏全站唯一的「审计日志」入口。

## Locked Product Decisions

- **D1**：采用方向 A「节点工作台化 + 侧边栏大幅收敛」，分 **M1（本任务，止血闭环）→ M2（工作台与 6 入口收敛）** 两期落地。
- **D2**：M2 终态收敛为 6 个一级入口并取消顶栏全局切换器（详见 M2 stub PRD）。
- **D3**：删节点弹窗采用 **选项 3A** —— 展示完整依赖与风险预警，提供 **「一键级联删除（节点 + 关联入站 + 自动清理用户 `inbound_tags`/`inbound_tag` 残留）」+「跳转查看逐条处理」**，不提供「一键批量迁回本机 Master」（规避主控端口与证书冲突）。

## Requirements

### R1. 后端：节点摘要字段与删节点依赖预检 / 级联删除 API
- **R1.1 节点列表摘要字段**：`GET /admin/nodes` 与 `GET /admin/nodes/:id` 返回中补充非持久化摘要字段：`inboundCount`（关联入站数量）、`hasCustomOutbounds`、`hasCustomRouting`、`hasCustomDNS`（布尔值，基于非空有效自定义配置计算，零破坏性兼容）。
- **R1.2 删节点依赖预检接口**：新增 `GET /admin/nodes/:id/dependencies`，返回：
  - `canDelete`（无关联入站时为 `true`）
  - `boundInbounds`（关联入站精简列表：`id`, `tag`, `remark`, `protocol`, `port`, `enabled`, `subExposed`）
  - `referencingOutbounds`（Master 本机出站中目标地址匹配该节点 `Host` 的中转出站列表：`tag`, `protocol`, `targetAddress`, `targetPort`）
  - `hasCustomOutbounds`、`hasCustomRouting`、`hasCustomDNS`
- **R1.3 级联删除扩展与向后兼容**：
  - `DELETE /admin/nodes/:id` 无 `action` 参数时保持原有 `409 Conflict` 行为不变，但错误信息包含具体冲突入站数量与 Tag 列表摘要；
  - 支持 `DELETE /admin/nodes/:id?action=cascade`：在同一数据库事务内原子删除该节点所有关联入站、清理 `users` 表中指向这些已删入站 Tag 的 `inbound_tags` / `inbound_tag` 残留引用、删除 `node_traffic_batches` / `node_traffic_dailies` 及该节点本身；事务成功后失效鉴权缓存、清理节点内存状态，并按需使受影响用户的订阅/远端下发缓存失效。非法 `action` 参数返回 `400 Bad Request`。
  - 前端 `web/src/mock/index.ts` 同步补齐 `/admin/nodes/:id/dependencies` 与 `action=cascade` 及节点摘要字段的 Mock 行为。

### R2. 前端：删节点智能依赖弹窗（闭环替代 `window.confirm`）
- 点击节点删除按钮时不再直接弹原生 `confirm()`，改为打开结构化「删除节点确认弹窗」，自动请求 `GET /admin/nodes/:id/dependencies`：
  - 无关联入站且无风险项：简洁展示确认信息后直接删除；
  - 存在关联入站：清晰列出每条关联入站（名称/Tag、协议、端口、公开/中转标签），提供：
    1. **去处理入站**按钮（跳转 `/inbounds?nodeId=<id>` 并精准定位该节点入站，不篡改全局 `activeNodeId`）；
    2. **一键级联删除**高危操作区：需用户显式勾选确认「我已知晓将同时永久删除以上 N 条入站并清理用户授权标签」后方可点击，调用 `DELETE /admin/nodes/:id?action=cascade`；
  - 若存在 `referencingOutbounds`：显著黄色预警卡片，列出可能断流的本机中转出站 Tag；
  - 若存在 `hasCustomOutbounds / Routing / DNS`：提示该节点独立配置将随节点一并清空。

### R3. 前端：「入站网关」默认全节点平铺 + 显式节点筛选（彻底消除隐式隐藏）
- `InboundsView.vue` / `useInboundList.ts` 默认展示**全站所有节点**的入站，替换掉默认 `showAllNodes = false` 的暗箱过滤；
- 将筛选栏的「查看全部节点」小开关升级为**显式节点筛选下拉**（`全部节点` / `本机 Master (0)` / 各远端节点，含对应入站计数）；
- 支持通过 URL query `?nodeId=<id>` 初始化筛选该节点入站（供删节点弹窗及节点列表直达），且不再在切换顶栏 `activeNodeId` 时静默覆盖用户的「全部节点」筛选状态；
- 在「全部节点」视图下点击「添加新入站」时，默认归属节点跟随当前筛选节点（若为全部节点则沿用 `activeNodeId` 并在表单顶部清晰高亮归属节点选择框）。

### R4. 前端：「节点管理」透出关联摘要 + `NodeOpsDrawer` 补齐「关联入站」Tab 并消除全局状态污染
- `NodesView.vue` 表格/卡片直观展示每个节点的 **关联入站数**（点击可直接打开该节点抽屉的「入站」Tab 或跳转入站页筛选）与 **独立配置徽标**（如 `独立出站` / `独立路由` / `独立DNS`）；
- `NodeOpsDrawer.vue` 新增 **「关联入站」Tab**，直接展示该节点名下所有入站，支持原地查看、新建（预填 `nodeId = node.id`）、编辑、删除该节点入站，删除后实时刷新节点列表摘要；
- 修复 `NodeOpsDrawer.vue` 中跳转日志（`/logs?nodeId=`）与相关操作静默修改全局 `activeNodeId` 的问题：`/logs` 优先读取路由 query `nodeId` 作为页内查看目标，不再覆盖 `localStorage` 中的全局 `activeNodeId`。

### R5. 前端：修复远端节点下「审计日志」蒸发 + 远端独立配置明确标注
- `LogsView.vue` 在远端节点模式下**保留「面板审计日志」Tab**（始终可切换到全局操作审计日志，不再被 `v-if="isRemoteNode"` 隐藏）；
- `OutboundsView.vue`、`RoutingView.vue`、`DNSView.vue` 在选中远端节点且自定义配置为空（或页面顶部说明条）时，清晰提示「远端节点采用**独立配置，不继承主控 Master**（留空使用 Xray 默认回退行为）」，消除继承误解。

## Acceptance Criteria

- **AC1（后端契约与事务一致性）**：
  - `GET /admin/nodes` 与 `GET /admin/nodes/:id` 返回准确的 `inboundCount`、`hasCustomOutbounds`、`hasCustomRouting`、`hasCustomDNS`；
  - `GET /admin/nodes/:id/dependencies` 准确返回绑定入站明细、匹配该节点 `Host` 的本机中转出站、及自定义配置布尔标记；
  - `DELETE /admin/nodes/:id` 无参在有关联入站时仍返回 `409` 且报错包含冲突入站信息；`DELETE /admin/nodes/:id?action=cascade` 事务内原子删除节点、绑定入站并清理 `users.inbound_tags`/`inbound_tag` 中对应标签，未受影响用户的其他标签与权限完好无损；非法 `action` 返回 `400`。
- **AC2（删节点弹窗闭环）**：
  - 删除含关联入站的节点时，弹窗列出全部关联入站，用户可点击「去处理入站」直达该节点筛选视图，或在勾选二次确认后成功执行「一键级联删除」，节点与入站同步消失且无残留。
  - 若本机存在指向该节点 `Host` 的中转出站，弹窗明确显示断流预警与出站 Tag。
- **AC3（入站默认全节点可见）**：
  - 打开 `/inbounds` 默认展示所有节点的入站（含 Master 与所有远端节点），即使新建了非当前顶栏节点的入站，保存后也立即可见不「蒸发」；显式选择节点筛选器可精准过滤，且通过 `/inbounds?nodeId=X` 可直接定位目标节点入站。
- **AC4（节点抽屉与无状态污染）**：
  - 节点列表显示每个节点的入站数量与独立配置徽标；`NodeOpsDrawer` 的「关联入站」Tab 支持查看、新建、编辑、删除该节点入站；
  - 从 `NodeOpsDrawer` 跳转查看某节点日志后返回其他页面，全局 `activeNodeId` 保持原有值不被静默篡改。
- **AC5（审计日志与远端独立提示）**：
  - 顶栏选中任意远端节点打开 `/logs` 时，依然可以看到并切换查看「审计日志」；
  - 远端节点查看 `/outbounds`、`/routing`、`/dns` 时清晰展示「独立配置，不继承 Master」说明。
- **AC6（全套质量门禁）**：
  - `mise x -- go test ./...` 全绿（含新增的单测与 HTTP 集成测试）；
  - `mise x -- go vet ./...` 零告警；
  - `mise x -- go build .` 构建成功；
  - `cd web && mise x -- npm run build` 零报错。

## Out of Scope (Deferred to M2)

以下能力已记录在子任务 [11-29-multi-node-ux-m2-workbench](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-multi-node-ux-m2-workbench/prd.md)，不在 M1 中修改：
- 侧边栏从 11 个收敛为 6 个一级入口及旧路由重定向；
- 彻底移除顶栏全局节点切换器；
- 将 Master 本机（ID 0）纳入统一「节点工作台 (`/nodes/:id`)」全页 Tab 视图；
- 首页 `/` 集群多节点监控卡片与跨节点全网拓扑图重构；
- 「审计日志」最终迁入「系统与审计 (`/settings`)」独立 Tab。
