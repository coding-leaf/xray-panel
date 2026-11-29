# 后端多节点契约、数据模型与耦合关系审计报告

## 1. 核心模型与配置隔离矩阵 (Isolation & Storage Matrix)

当前后端仅有一张统一物理节点表 `nodes`，面板自身作为宿主 Master 节点 (`NodeID == 0`)，受管远端节点为 `NodeID > 0`。各子系统在存储、编译与运行时的隔离机制如下：

| 领域模块 / 表结构 | 存储载体与关联键 | 隔离范式 | 行为与边界说明 | 代码与契约锚点 |
| :--- | :--- | :--- | :--- | :--- |
| **Node (节点)** | `nodes` 表 (`id`) | 独立实体 | Master (`NodeID == 0`) 无物理表记录；远端节点存主机地址、状态、流量周期与配置字段。 | [node.go:107-153](file:///d:/code/Workspace/xray-panel/internal/domain/node.go#L107-L153) |
| **Inbound (入站)** | `inbounds` 表 (`node_id`) | **按节点物理隔离** | `node_id = 0` 本机执行，`node_id > 0` Agent 拉取；**Tag 具全局唯一索引** (`uniqueIndex`)。 | [inbound.go:9-36](file:///d:/code/Workspace/xray-panel/internal/domain/inbound.go#L9-L36) |
| **Outbound (出站)** | 本机 `config.json` / 远端 `nodes.outbounds_json` | **独立覆盖 (无继承)** | 无独立表。远端为空时不继承本机，回退为 `direct+block` 兜底；非空则完全独立。 | [node_service.go:2101-2117](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L2101-L2117) |
| **Routing (路由)** | 本机 `config.json` / 远端 `nodes.routing_json` | **独立覆盖 + 动态注入** | 无独立表。远端为空仅保留 `api` 规则；不继承本机。自动注入该节点 Inbound 的 SubRoute。 | [config_service.go:897-936](file:///d:/code/Workspace/xray-panel/internal/service/config_service.go#L897-L936) |
| **DNS (域名解析)** | 本机 `config.json` / 远端 `nodes.dns_json` | **独立覆盖 (无继承)** | 无独立表。远端为空时不向 Xray 输出 DNS 块（走系统解析），不继承本机 DNS。 | [compiler.go:126-150](file:///d:/code/Workspace/xray-panel/internal/adapter/xray/compiler.go#L126-L150) |
| **User (用户与鉴权)** | `users` 表 (`inbound_tags`) | **全局共享** | 用户全站统一，通过 `InboundTags` (逗号分隔) 引用 Inbound Tag，间接与节点建立授权。 | [user.go:9-34](file:///d:/code/Workspace/xray-panel/internal/domain/user.go#L9-L34) |
| **Traffic (流量统计)** | `traffic_logs` / `node_traffic_dailies` | **分层隔离与聚合** | 用户流量全局累计；`node_traffic_dailies` 与 `node_traffic_batches` 按 `node_id` 严格隔离。 | [node_repo.go:183-320](file:///d:/code/Workspace/xray-panel/internal/adapter/repository/node_repo.go#L183-L320) |
| **Command & Log** | 内存队列 (`commands`, `logCache`) | **按节点运行时隔离** | Master 读写本机磁盘日志；远端通过异步 Agent 命令轮询与内存缓存 (TTL 180s)。 | [node_service.go:1769-1794](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L1769-L1794) |
| **ConfigSnapshot** | `config_snapshots` 表 | **仅 Master 本机** | 无 `node_id` 列，仅对 Master 本机配置做版本归档与回滚，远端节点不支持快照。 | [config_snapshot.go:8-19](file:///d:/code/Workspace/xray-panel/internal/domain/config_snapshot.go#L8-L19) |
| **Relay (中转联动)** | 跨节点动态依赖 | **隐式配对** | Master 出站若指向 `node.Host:port`，编译时自动注入 `StaticInboundClient` 凭据。 | [node_service.go:2150-2258](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L2150-L2258) |

---

## 2. 节点生命周期与耦合依赖审计 (Coupling & Lifecycle)

### 2.1 删节点 (`DeleteNode`) 检查与漏查清单
- **已做检查与清理**：
  1. 节点存在性校验（`nodeRepo.GetByID`，不存在报 404）[[node_service.go:753](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L753)]。
  2. 关联入站计数拦截：`nodeRepo.CountInbounds(ctx, id)`，若 `count > 0` 立即终止并返回 `ErrNodeHasInbounds` (409 Conflict) [[node_service.go:757-763](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L757-L763)]。
  3. 事务删除节点流量记录：清空 `node_traffic_batches` 与 `node_traffic_dailies` [[node_repo.go:128-145](file:///d:/code/Workspace/xray-panel/internal/adapter/repository/node_repo.go#L128-L145)]。
  4. 内存与缓存清理：失效 Token 鉴权缓存，清理 `commands`、`logCache`、`snapshots` 与 `structuralHashes` [[node_service.go:768-769](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L768-L769), [node_service.go:1769-1794](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L1769-L1794)]。
- **漏查与弱耦合盲区**：
  1. **错误提示吞噬明细**：409 仅返回 `node X still has Y bound inbound(s)`，未返回被卡住的 Inbound Tag/Port/Remark 列表，导致用户在前端无从得知具体关联入站 [[node_service.go:762](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L762)]。
  2. **节点专属配置直接物理蒸发**：`OutboundsJSON`、`RoutingJSON`、`DNSJSON` 存在 `nodes` 表同行，节点删除时被无警告级联物理删除，无导出或挽回机制 [[node_repo.go:136](file:///d:/code/Workspace/xray-panel/internal/adapter/repository/node_repo.go#L136)]。
  3. **本机中转出站形成孤儿断路 (Zombie Outbounds)**：未检查本机 Outbound 的 `address` 是否指向该节点 `node.Host`。删节点后本机中转出站即刻静默断流 [[node_service.go:2150-2258](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L2150-L2258)]。
  4. **用户 `InboundTags` 残留僵尸标签**：若入站被用户手工删除或解绑，`User.InboundTags` 不做清理，残留死标签 [[config_service.go:809-826](file:///d:/code/Workspace/xray-panel/internal/service/config_service.go#L809-L826)]。
  5. **缺乏级联与解绑参数**：`DELETE /admin/nodes/:id` 不支持 `?cascade=true` 或 `?rebind_to=0`，导致每次必须手动去入站列表翻查并处理。

### 2.2 节点列表接口 (`GET /admin/nodes`) 字段缺口
- **当前返回**：`domain.Node` 全量字段（`json:"-"` 隐藏了 `TokenHash`、`OutboundsJSON`、`RoutingJSON`、`DNSJSON`）[[node.go:107-153](file:///d:/code/Workspace/xray-panel/internal/domain/node.go#L107-L153)]。
- **关键缺失字段**：
  - **无入站关联摘要**：不包含 `inboundCount`、`inboundTags`，前端无法在节点卡片上直接感知该节点是否绑定了入站。
  - **无覆盖状态标识**：因 JSON 忽略了自定义配置字段，前端无法获知该节点是否配置了专属出站 (`hasCustomOutbounds`)、路由 (`hasCustomRouting`) 或 DNS (`hasCustomDNS`)。
  - *注：`ListNodes` 内部为计算配置哈希已预加载了 `inboundsByNode`，扩展上述字段在后端几乎零新增开销 [[node_service.go:379-385](file:///d:/code/Workspace/xray-panel/internal/service/node_service.go#L379-L385)]。*

### 2.3 核心配置与运维 API 的只读/可写边界
1. `GET /inbounds`：缺省返回**全站所有节点入站**；带 `?nodeId=X` 按节点过滤 [[handler_inbound.go:33-53](file:///d:/code/Workspace/xray-panel/internal/delivery/http/handler_inbound.go#L33-L53)]。
   - `PUT /inbounds/:id` 原生支持直接修改 `nodeId` 实现入站跨节点解绑或重新绑定 [[config_service.go:764-807](file:///d:/code/Workspace/xray-panel/internal/service/config_service.go#L764-L807)]。
2. `GET /outbounds?nodeId=`、`GET /routing?nodeId=`、`GET /dns?nodeId=`：
   - 读写边界清晰：`nodeId=0` 操作 Master 本地 `config.json` 并动态热加载；`nodeId>0` 读写 `nodes` 表对应 JSON 列并失效远端缓存 [[config_service.go:1004-1060, 1224-1311, 1462-1541](file:///d:/code/Workspace/xray-panel/internal/service/config_service.go#L1004-L1060)]。
3. `GET /config/raw?nodeId=`：
   - `nodeId=0` 返回本地真实原始配置（可配合 `POST /config/save` 在线修改并应用）。
   - `nodeId>0` 返回该节点编译后的只读预览，明确带有 `"readOnly": true` [[handler_config.go:55-68](file:///d:/code/Workspace/xray-panel/internal/delivery/http/handler_config.go#L55-L68)]。**远端节点完全不支持在线写入 Raw 配置，亦不支持 ConfigSnapshots 快照回滚**。
4. `GET /logs?nodeId=`：
   - `nodeId=0` 同步读取本机磁盘日志，支持 `inbound`、`outbound`、`level` 等结构化过滤 [[handler_log.go:61-84](file:///d:/code/Workspace/xray-panel/internal/delivery/http/handler_log.go#L61-L84)]。
   - `nodeId>0` 异步派发 `log_tail` Agent 命令，轮询取回纯文本行，不支持结构化过滤 [[handler_log.go:39-59](file:///d:/code/Workspace/xray-panel/internal/delivery/http/handler_log.go#L39-L59)]。
   - `POST /logs/clear` 仅清空 Master 本机日志文件，不支持远端节点 [[handler_log.go:87-98](file:///d:/code/Workspace/xray-panel/internal/delivery/http/handler_log.go#L87-L98)]。

---

## 3. 前端 UX 合并与交互优化可行性评估 (Feasibility Assessment)

### 3.1 零后端改动即可直接支持的能力 (Zero Backend Change)
1. **全站入站跨节点统一管理**：
   `GET /inbounds` 原生返回全站所有节点的入站，每条数据已包含 `nodeId`。前端无需频繁切换顶栏节点上下文，直接在入站列表做全节点平铺、节点 Grouping、筛选标签或批量视图。
2. **入站一键解绑与跨节点迁移**：
   调用 `PUT /inbounds/:id` 将入站的 `nodeId` 修改为 `0`（移至本机）或目标节点 ID，后端已完整支持两端缓存失效及 Master 本地热重载。
3. **远端配置只读安全防护**：
   `GET /config/raw?nodeId=` 现成返回 `readOnly: true`，前端可直接据此隐藏或禁用保存按钮与快照标签页。
4. **订阅与单节点导出自适应**：
   `SubService` 已内建 `prepareInboundForNode` 逻辑，若节点禁用或未勾选直接订阅，对应入站会自动从对外订阅中剔除，但仍允许中转出站引用 [[sub_service.go:54-73](file:///d:/code/Workspace/xray-panel/internal/service/sub_service.go#L54-L73)]。

### 3.2 建议小幅扩展的 API 契约 (Recommended Enhancements)

#### 方案 A：删除节点依赖预检与级联处理 (解决用户核心痛点)
1. **新增依赖预检接口**：`GET /admin/nodes/:id/dependencies`
   - **返回数据**：
     ```json
     {
       "canDelete": false,
       "boundInbounds": [
         { "id": 12, "tag": "vps-jp", "port": 443, "protocol": "vless", "remark": "东京直连" }
       ],
       "referencingOutbounds": [
         { "tag": "relay-to-jp", "protocol": "vless", "targetAddress": "jp.example.com" }
       ],
       "hasCustomOutbounds": true,
       "hasCustomRouting": false,
       "hasCustomDNS": false
     }
     ```
   - **价值**：前端点击「删除」时弹窗直观展示阻碍原因及关联资产，不再直接弹干瘪的 409。
2. **扩展删除动作参数**：`DELETE /admin/nodes/:id?action=cascade|rebind_to_master`
   - `action=cascade`：事务内同时删除归属该节点的全部 Inbound（并清空用户 `inbound_tags` 中的无效引用）。
   - `action=rebind_to_master`：事务内将该节点所有 Inbound 的 `node_id` 自动置为 `0`，保留入站并迁回本机。
   - 缺省或未传：保持原有 409 强拦截，**100% 向后兼容**。

#### 方案 B：节点列表增加轻量摘要字段 (`GET /admin/nodes`)
- 在节点返回 DTO 中补充：
  - `inboundCount: int`（当前绑定的入站总数）；
  - `hasCustomConfig: bool`（或拆分为 `hasCustomOutbounds`, `hasCustomRouting`, `hasCustomDNS`）。
- **价值**：前端节点卡片/表格可直接呈现「关联入站 3 个 | 自定义出站已启用」，消除信息孤岛。

---

## 4. 结论与架构建议 (Summary)

1. **前后端职责分水岭**：
   - 后端底层对节点与配置的边界划分（Master 读写文件 vs Remote 读写 DB+Agent 同步）非常坚固，核心阻碍**纯属表现层与交互编排问题**。
2. **删节点阻断体验优化闭环**：
   - 前端入站列表应默认改为「展示所有节点入站（带节点标识 Tag）」，消除 `showAllNodes=false` 造成的视觉盲区；
   - 后端落地 `GET /admin/nodes/:id/dependencies` 与 `DELETE ?action=` 扩展后，删除弹窗即可实现「列出关联入站 -> 一键转移到本机 / 一键级联删除」的顺畅运维闭环。
