# Cross-Layer Thinking Guide

> 面向 `xray-panel` 多层架构（SQLite ↔ Service ↔ Xray gRPC/Compiler ↔ Agent ↔ HTTP ↔ Vue ↔ Mock）的跨层核对清单。

---

## 1. 数据形态与序列化边界

- **Go 切片禁序列化为 `null`**：所有供前端 `.map()`/`.push()` 消费的 JSON 列表字段（如 `RoutingConfig.Rules`、`NodeDependencies.*`），在后端归一化边界必须初始化为 `make([]T, 0)`，并配单测断言 `"[]"`。
- **前后端默认值唯一真相**：协议默认流控（VLESS `flow`）、心跳与离线窗口（`60s` / `180s`）、远端端口回退（`ExternalPort <= 0` 回落入站 `Port`）、域名策略枚举（`UseIPv4v6` 非 `PreferIPv4`）在后端、Agent、前端文案与脚本间必须口径一致。
- **API 路径前缀统一**：面板管理路由统一使用 `/api/...`（切勿混入 `/api/v1/...` 制造双挂兼容债）；`/api/agent/*` 与管理员 `JWTAuth` 边界严格隔离。

---

## 2. 跨端状态与缓存联动

- **三态与双端 SSOT**：改动影响 Xray 运行态的配置时，同时核查 Master 本地（DB + gRPC + `config.json`）与远端 Agent（Master `FullConfigHash` + Agent `Persist` + `ReconcileWithRuntime`）两条链路，确保无孤儿、无重启复活。
- **写操作 → 缓存失效全覆盖**：新增或修改影响远端配置/中转凭据的写入口时，必须核对调用 `InvalidateUsers()`、`InvalidateNode(id)` 还是 `invalidateAllNodeCaches()`。
- **超时边界对齐**：`http.Server.WriteTimeout = 60s`；凡涉及跨节点或外部慢 I/O（>5s），一律走异步 `NodeCommand`（`202` + 轮询），严禁在 HTTP Handler 阻塞等待。

---

## 3. 前端与 Demo Mock 同步

- 修改任意 `/api/*` 请求路径、查询参数或响应字段后，同步检查并更新 `web/src/mock/`，确保 `demo` 模式（GitHub Pages）零报错。
- 新增凭据类或权限类后端变更时，同步检查 `SettingsView` 是否需要写入新 `res.token` 实现无感续签。

---

## 4. 改前必做三问（历史返工复盘防线）

1. **改前先 `rg` 全仓搜索**：修改任何常量、字段名、超时/心跳窗口或默认文案前，先全仓检索全部出现位置（后端、Agent、前端、Mock、安装脚本），杜绝“改了一端漏了另一端”。
2. **新增资源/上下文先定三件套**：引入新的跨模块实体或导航范围前，必须先写清：① **作用域边界**（Global vs Master vs Node-Scoped）、② **删除与级联预检闭环**、③ **缓存失效与 `mock/` 同步清单**。
3. **验证审查结论先核源码**：审查意见宣称安全漏洞、行为变更或测试缺口时，必须对照真实源码与数据信任边界核实，避免盲改。
