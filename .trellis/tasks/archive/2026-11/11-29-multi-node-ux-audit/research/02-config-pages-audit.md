# 02. 前端 UX 与页面信息架构审计报告 (Multi-Node UX & Page IA Audit)

> 审计视角：真实运维用户完成核心业务（Job-to-be-Done）视角  
> 源码基线：`web/src/` (Vue 3 + Tailwind) 与 `internal/service/`

---

## 1. 五大高频运维任务全链路操作追踪 (JTBD Friction Analysis)

### 任务 A：新增远端托管节点并配好入站给用户用
- **当前操作路径（4 次跨级切页 + 1 次顶栏隐式切换）**：
  1. 侧边栏「节点管理」([web/src/App.vue:696](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L696)) $\to$ 点击「新增节点」填表保存，执行 Agent 安装脚本并等待在线；
  2. 运维直觉寻找「为此节点新增入站」，但 `NodesView` 与 `NodeOpsDrawer` 均无任何入站入口；
  3. 必须在顶栏下拉框手动切换至新节点 `activeNodeId`（若遗漏，下步直接落入 Master）；
  4. 侧边栏切换至「入站网关」([web/src/App.vue:692](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L692)) $\to$ 「添加新入站」([web/src/views/InboundsView.vue:50](file:///d:/code/Workspace/xray-panel/web/src/views/InboundsView.vue#L50))；入站抽屉默认绑定当前顶栏节点 ([web/src/views/inbounds/components/InboundFormDrawer.vue:1687](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/components/InboundFormDrawer.vue#L1687))；
  5. 侧边栏切换至「用户与订阅」([web/src/App.vue:695](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L695)) $\to$ 编辑目标用户 $\to$ 勾选新节点入站授权并保存 ([web/src/views/users/components/UserFormDrawer.vue:173](file:///d:/code/Workspace/xray-panel/web/src/views/users/components/UserFormDrawer.vue#L173))。
- **信息盲区**：节点生命周期与代理配置完全割裂，节点抽屉不透出业务能力；全站无新增节点后的「下一步配置引导」。

### 任务 B：配置中转链路（例如入口 `vps-jp` 中转到落地 `TR-1`）
- **当前操作路径（5 个独立页面跳转 + 2 次顶栏切换 + 手工抄录 IP/端口）**：
  1. 切至「节点管理」查看 `TR-1` 公网 IP/Host ([web/src/views/NodesView.vue:95](file:///d:/code/Workspace/xray-panel/web/src/views/NodesView.vue#L95))；
  2. 顶栏切换至 `TR-1` $\to$ 进入「入站网关」核对或创建中转落地入站（端口、协议、UUID/密码），勾选「仅内部中转」([web/src/views/inbounds/components/InboundFormDrawer.vue:89](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/components/InboundFormDrawer.vue#L89))；
  3. 顶栏切换至 `vps-jp` $\to$ 进入「出站出口」([web/src/App.vue:693](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L693)) $\to$ 「添加新出站」手工填入 `TR-1` 的 IP、端口和凭证；
  4. 进入「路由分流」([web/src/App.vue:694](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L694))，创建分流规则将流量指向该出站 tag；
  5. 进入「线路与拓扑」([web/src/App.vue:702](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L702)) 查看链式识别状态。
- **信息盲区**：无节点间拓扑连线能力，中转出站靠前端弱字符串匹配 `ob.settings.address == node.host` ([web/src/views/topology/types.ts:112](file:///d:/code/Workspace/xray-panel/web/src/views/topology/types.ts#L112))；无向导式中转装配。

### 任务 C：排查并删除废弃托管节点（引发本次重构的直接触发点）
- **当前操作路径与致命断层**：
  1. 用户在「节点管理」点击删除节点 `TR-1` ([web/src/views/nodes/composables/useNodes.ts:218](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/composables/useNodes.ts#L218))；
  2. 后端 409 拦截，前端弹出通用报错：「仍存在关联的入站规则，请先在「入站网关」中解绑或删除对应入站」([web/src/views/nodes/composables/useNodes.ts:228-231](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/composables/useNodes.ts#L228-L231))，**未展示任何具体入站 Tag、端口或数量**；
  3. 用户点击侧边栏「入站网关」，此时顶栏默认停留在 Master (`activeNodeId = 0`)；
  4. **致命陷阱**：入站列表默认过滤 `(ib.nodeId || 0) !== activeNodeId.value` ([web/src/views/inbounds/composables/useInboundList.ts:257](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/composables/useInboundList.ts#L257)) 且 `showAllNodes` 默认为 `false` ([useInboundList.ts:244](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/composables/useInboundList.ts#L244))。用户在列表中**一条 TR-1 的入站都看不到**，误以为系统出现幽灵 Bug；
  5. 用户必须发现微小的「查看全部节点」按钮 ([web/src/views/InboundsView.vue:72-89](file:///d:/code/Workspace/xray-panel/web/src/views/InboundsView.vue#L72-L89)) 或手动切顶栏到 `TR-1` 才能找到并删除关联入站；
  6. 删除后返回节点管理，再次点击删除才成功；但指向该节点的出站、遗留节点路由/DNS 规则无任何感知清理。

### 任务 D：为单节点定制出站 / 路由 / DNS 并查看生效配置与日志
- **当前操作路径（5 个侧边栏页面跳转）**：
  1. 顶栏切换至目标节点 $\to$ 分别进入「出站出口」([OutboundsView.vue:75](file:///d:/code/Workspace/xray-panel/web/src/views/OutboundsView.vue#L75))、「路由分流」([RoutingView.vue:1063](file:///d:/code/Workspace/xray-panel/web/src/views/RoutingView.vue#L1063))、「DNS 设置」([DNSView.vue:257](file:///d:/code/Workspace/xray-panel/web/src/views/DNSView.vue#L257)) 填写入参；
  2. 查验生效配置：切至「配置编辑」([ConfigView.vue:200](file:///d:/code/Workspace/xray-panel/web/src/views/ConfigView.vue#L200))，整页强制只读预览 ([ConfigView.vue:210](file:///d:/code/Workspace/xray-panel/web/src/views/ConfigView.vue#L210))；或回到「节点管理」打开 `NodeOpsDrawer` Tab 3 ([NodeOpsDrawer.vue:819](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/components/NodeOpsDrawer.vue#L819))；
  3. 查验实时日志：切至「运行日志」([LogsView.vue:3](file:///d:/code/Workspace/xray-panel/web/src/views/LogsView.vue#L3)) 发送指令拉取；或在 `NodeOpsDrawer` Tab 2 发送指令拉取 ([NodeOpsDrawer.vue:777](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/components/NodeOpsDrawer.vue#L777))。
- **信息盲区**：用户无法直观辨识哪些规则继承自 Master、哪些是节点专属覆盖；页面与 Drawer 存在 1:1 双重冗余实现。

### 任务 E：对比与总览多台节点的入站、流量与运行状态
- **当前操作路径**：
  1. 首页「运行监控」([DashboardView.vue:1-479](file:///d:/code/Workspace/xray-panel/web/src/views/DashboardView.vue#L1-L479)) 为全局单机架构遗留，**完全没有远端节点状态与流量指标**（`nodeScoped: false`）；
  2. 节点状态看「节点管理」([NodesView.vue:38-85](file:///d:/code/Workspace/xray-panel/web/src/views/NodesView.vue#L38-L85))，但此处**排除了 Master 本机**（ID 0 不在列表），且看不到任何绑定的入站信息；
  3. 节点入站分布必须去「入站网关」点击「查看全部节点」；
  4. 拓扑图 ([TopologyView.vue:382](file:///d:/code/Workspace/xray-panel/web/src/views/TopologyView.vue#L382)) 仅展示当前单个节点的入出站管道，无全局跨节点拓扑。

---

## 2. 逐页 IA 缺陷与概念重叠审计 (Page-by-Page Audit)

| 页面 / 组件 | 路由 / 引用 | 核心职责 | 当前多节点 IA 致命缺陷与事实锚点 |
| :--- | :--- | :--- | :--- |
| **DashboardView** | `/` | 运行监控 | **完全脱节**：只监控 Master Xray 与本机系统资源，没有任何远端节点卡片或集群汇总 ([web/src/views/DashboardView.vue:8-26](file:///d:/code/Workspace/xray-panel/web/src/views/DashboardView.vue#L8-L26))。 |
| **NodesView** | `/nodes` | 节点管理 | **割裂且残缺**：排除 Master ([NodesView.vue:46](file:///d:/code/Workspace/xray-panel/web/src/views/NodesView.vue#L46))；只管机器不管服务，列表无入站/出站数；删除 409 吞掉详情 ([useNodes.ts:228](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/composables/useNodes.ts#L228))。 |
| **NodeOpsDrawer** | 节点抽屉 | 节点运维 | **功能割裂与孤岛**：拥有状态、日志、配置预览、GeoData 四个 Tab ([NodeOpsDrawer.vue:578](file:///d:/code/Workspace/xray-panel/web/src/views/nodes/components/NodeOpsDrawer.vue#L578))，与全站日志/配置页面高度重复，但偏偏缺了核心的入站列表。 |
| **InboundsView** | `/inbounds` | 入站网关 | **暗箱过滤陷阱**：默认过滤当前顶栏节点 ([useInboundList.ts:257](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/composables/useInboundList.ts#L257))，切顶栏自动重置 `showAllNodes=false` ([useInboundList.ts:377](file:///d:/code/Workspace/xray-panel/web/src/views/inbounds/composables/useInboundList.ts#L377))，导致找不着入站。 |
| **OutboundsView** | `/outbounds` | 出站出口 | **无全览模式**：完全依赖 `activeNodeId` ([OutboundsView.vue:75](file:///d:/code/Workspace/xray-panel/web/src/views/OutboundsView.vue#L75))，不支持跨节点查看出站；中转配置靠盲填 IP。 |
| **RoutingView** | `/routing` | 路由分流 | **层级错配**：作为高频平级侧边栏，实际多数节点复用全局规则；缺少「继承/独立」标识 ([RoutingView.vue:1063](file:///d:/code/Workspace/xray-panel/web/src/views/RoutingView.vue#L1063))。 |
| **DNSView** | `/dns` | DNS 设置 | **层级错配**：与 Routing 同质化，作为顶级导航过于臃肿 ([DNSView.vue:257](file:///d:/code/Workspace/xray-panel/web/src/views/DNSView.vue#L257))。 |
| **ConfigView** | `/config` | 配置编辑 | **伪编辑页面**：远端节点下全量只读 ([ConfigView.vue:210](file:///d:/code/Workspace/xray-panel/web/src/views/ConfigView.vue#L210))，与 `NodeOpsDrawer` Tab 3 几乎 100% 重复。 |
| **LogsView** | `/logs` | 运行日志 | **双模撕裂**：代码内 `v-if="isRemoteNode"` 分裂为完全不同的指令轮询 UI ([LogsView.vue:3](file:///d:/code/Workspace/xray-panel/web/src/views/LogsView.vue#L3))，与 `NodeOpsDrawer` Tab 2 重复。 |
| **TopologyView** | `/topology` | 线路拓扑 | **单机假拓扑**：强制加 `?nodeId=` 查单机入出站 ([TopologyView.vue:382](file:///d:/code/Workspace/xray-panel/web/src/views/TopologyView.vue#L382))，无法展现集群级流量中转全貌。 |
| **UsersView** | `/users` | 用户订阅 | **全局孤岛**：唯一在表单内标注入站所属节点的页面 ([UserFormDrawer.vue:173](file:///d:/code/Workspace/xray-panel/web/src/views/users/components/UserFormDrawer.vue#L173))，但与节点管理无直接反向索引。 |

---

## 3. 核心矛盾根源总结 (The Three IA Architectural Conflicts)

1. **「节点基础设施」与「节点承载的代理规则」被物理隔离**：用户在节点管理看不到该节点的入站与出站；配置入站出站时又必须先在顶栏选节点，割裂感极强。
2. **顶栏上下文状态与全局页面心智冲突**：顶栏 `activeNodeId` 影响了入站、出站、路由、DNS、配置、日志、拓扑 7 个页面，却不影响仪表盘与节点管理；用户在不同页面间切换时经常丢失「我当前在改哪台节点」的心理模型。
3. **侧边栏过度扁平膨胀（11 个一级入口）**：[web/src/App.vue:684-714](file:///d:/code/Workspace/xray-panel/web/src/App.vue#L684-L714) 平铺了 11 个入口，把节点配置拆散在 5 个平级路由中，导致运维一个节点需要反复横跳。

---

## 4. 页面合并与重组候选方案对比 (Candidate IA Proposals)

### 方案 A：【节点工作台化 + 路由/配置沉降】(Node-Centric Hub) — 推荐方案
- **架构重组**：
  - 将「节点管理」升级为「多节点工作台 (Nodes Hub)」：卡片/表格内纳入 Master (ID 0) 与所有远端节点；每个节点直接透出 **入站列表标签、出站数、在线心跳、流量统计**。
  - 点击节点展开/进入该节点的「节点工作台 Drawer/Subpage」，内聚该节点的：**状态运维、入站网关、出站与中转、专属路由/DNS、只读配置预览、实时日志**。
  - 侧边栏从 11 个精简至 6 个核心导航：
    - `运行监控`（支持集群概览）
    - `节点与接入`（整合节点管理与节点详情工作台）
    - `全局入站总览`（默认全部节点平铺，按节点分组折叠）
    - `用户与订阅`
    - `线路与集群拓扑`
    - `全局规则与设置`（整合 Master 路由、DNS、系统设置）
  - 彻底将只读的 `/config` 远端预览与 `/logs` 远端指令拉取收拢进节点工作台。
- **优缺点与改动面**：
  - **优点**：彻底根除跨 5 个页面横跳的痛苦；删除节点时原地展示关联入站并支持一键解绑/级联删除；符合现代多节点集群控制台心智（如 Proxmox/K8s/1Panel）。
  - **改动面**：中等偏大。需将 `InboundsView`、`NodeOpsDrawer`、`OutboundsView` 的子组件组装为节点工作台 Tab。

### 方案 B：【双模显式分离：集群舰队总览 vs 单节点配置空间】(Fleet vs Node Context)
- **架构重组**：
  - 顶部导航明确区分两个模式：`[集群全局概览 (Fleet Mode)]` 与 `[单节点空间 (Node Scoped)]`。
  - 在集群模式下：入站网关始终为 `showAllNodes = true`；出站/路由均展示全局模板；仪表盘聚合所有节点吞吐。
  - 切换顶栏进入单节点空间后，侧边栏动态收敛为该节点的「入站、出站、路由、日志」，并在顶栏提供醒目的 `[退出当前节点返回集群]` 面包屑指示。
- **优缺点与改动面**：
  - **优点**：心智边界极其清晰，绝不会再发生「在节点页面误以为改了全局」或「在入站页面漏看其他节点」。
  - **改动面**：较大。需改造 Vue Router 动态侧边栏与顶栏上下文层级。

### 方案 C：【渐进式就地重构 (In-Place Fix & Low Blast Radius)】— 稳健过渡方案
- **架构重组**：
  - 保留既有 11 个侧边栏路由结构不变，就地解决三大痛点：
    1. **节点管理改造**：在 `NodesView` 表格增加「关联入站」列；在 `NodeOpsDrawer` 中补齐「入站规则」Tab（支持查看/新增/删除该节点入站）；
    2. **删除节点闭环**：捕获 409 异常后，弹窗明确列出具体关联入站，并提供「一键解绑并迁移至本机」与「级联删除入站」二次确认按钮；
    3. **入站网关改造**：`showAllNodes` 默认改为 `true`（按节点 Tab 或分组折叠展示），彻底杜绝隐藏过滤盲区。
- **优缺点与改动面**：
  - **优点**：改动面最小，零破坏性路由变更，风险极低，可作为即时修复发布。
  - **缺点**：仍保留 11 个扁平侧边栏，页面跳转碎片化痛点只缓解未根除。

---

## 5. 审计结论与推荐落地路线

建议采取 **「方案 C（快速止血交付） $\to$ 方案 A（体验终态重构）」** 的双阶段演进：
1. **MVP (Phase 1)**：实施方案 C，解决删除节点 409 盲区、入站全节点默认可见、以及 `NodeOpsDrawer` 补充节点专属入站卡片；
2. **Next (Phase 2)**：实施方案 A，完成侧边栏大收敛与「多节点工作台」内聚，彻底终结多节点运维割裂。
