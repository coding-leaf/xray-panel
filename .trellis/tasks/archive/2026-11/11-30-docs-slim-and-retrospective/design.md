# 技术设计：文档体系信息架构与瘦身契约

## 1. 信息分层与唯一事实源原则

本项目文档按**读者角色与变更频率**严格分层，任何事实只在最高权威位置出现一次，其余位置只引用不复述：

| 层级 | 文件 | 目标读者 | 允许记录的内容 | 严禁出现的内容 |
|---|---|---|---|---|
| **L0 全局硬门禁** | `AGENTS.md` | 所有 AI / 开发者（每轮自动加载） | 质量门禁命令、架构分层一句话索引、核心红线、Windows/上下文读取实操约束、Spec 维护铁律 | 与 `.trellis/workflow.md`/hooks 重复的阶段流程、完整目录树、发版历史 |
| **L1 工程契约库** | `.trellis/spec/{backend,frontend,guides}/*` | 按层按需加载的开发/审查代理 | 源码单点看不出的**隐形坑洞、跨层不变量、外部内核/协议/OS 契约、锁序、已知缺陷防线** | 精确 `:line` 行号、函数签名/测试名列表、`## Scenario` 追加日记、具体版本号硬编码、源码逐行翻译、他仓模板 |
| **L2 系统架构图景** | `docs/ARCHITECTURE_AND_LOGIC.md` | 新协作者 / 架构审阅 | 端到端系统拓扑、核心设计决策（为何这样设计）、跨组件协议（Agent/RouteID/中转/Portal 网关）、运行时不变量 | 协议枚举列表、Service 注册清单、`manualChunks` 清单、与代码重复的字段说明 |
| **L3 外部使用契约** | `README.md` | 运维 / 最终用户 / 贡献者 | 安装部署入口、CLI 参数与环境变量全表（Master + Agent）、排障命令、`mise` 开发构建入口、安全基线 | 内部包名与实现细节、过时版本号、营销式长句 |
| **L4 变更流水** | `CHANGELOG.md` | 发布追踪 | 历史版本发布记录（保持只追加不篡改；约定后续条目聚焦用户/运维可见契约变化） | — |

## 2. `.trellis/spec/` 目标拓扑（15 → 12 文件）

| 原文件（行数） | 目标文件（目标行数） | 变更策略 |
|---|---|---|
| `backend/index.md` (57) + `backend/directory-structure.md` (40) | `backend/index.md` (~55) | **合并**并删除 `directory-structure.md`：去目录树留分层边界表、`cmd/agent` 依赖隔离红线、5 处版本同步清单（含 `cmd/agent/main.go`）、Spec 合并替换铁律 |
| `backend/database-guidelines.md` (55) | `backend/database-guidelines.md` (~45) | 去 `:line`；留 WAL/单写池原因、`Omit` 流量保护、6s 防冲正、CAS、`Delete` vs `DeleteCascade`、新增 `traffic_logs` 纯控制面裁剪盲区坑洞 |
| `backend/error-handling.md` (85) | `backend/error-handling.md` (~65) | 修第 79 行截断句；按真实源码修正各端点响应信封例外；注明 best-effort 清理例外；去过期行号保留 10 条三态 Saga 铁律 |
| `backend/logging-guidelines.md` (147) | `backend/logging-guidelines.md` (~35) | 删 `slog` 数量统计/示例/18 个行号；留 `slog`+`os.Stdout`、`FromContext` 现状、`log_reader.go` 零分配铁律、脱敏红线 |
| `backend/quality-guidelines.md` (660) | `backend/quality-guidelines.md` (~160) | **核心瘦身**：删全部 7 段式发版日记/签名/测试名；按 6 大主题重组高密度硬契约与隐形坑洞（并发锁序、Xray 内核坑、协议/RouteID/中转/Clash 契约、Agent SSOT/spool/60s 超时、安全/TG HTML/反代头/mawk/跨平台差异、回归测试物理防线） |
| `frontend/index.md` (45) + `frontend/directory-structure.md` (54) | `frontend/index.md` (~45) | **合并**并删除 `directory-structure.md`：清零 `createPinia` 矛盾与幽灵行号；留零全局 Store 三类状态存放、特性就近组织、`useActiveNode` 单源、`go:embed` & 单源 Portal |
| `frontend/api-and-dataflow.md` (99) | `frontend/api-and-dataflow.md` (~45) | 删 `api/index.ts` 逐行翻译与行号；留 401/解包、`TokenVersion` 续签、`mock/` 同步契约、Inbound/Outbound 清洗与 `sockopt` 非破坏合并、空切片防御 |
| `frontend/components-and-routing.md` (100) | `frontend/components-and-routing.md` (~45) | 删 UI 布局/文案复述与幽灵行号；留 Vue 3.4 禁 `useId()`、`inheritAttrs: false`、Design Tokens、6 入口 + `/nodes/:id` 工作台 Props/防冲刷 `?tab=`、定时器清理与单调序号、`matchMedia` 约定 |
| `frontend/quality-guidelines.md` (111) | `frontend/quality-guidelines.md` (~35) | 删 `pinia` 残留与照抄 `package.json`/`tsconfig.json` 表；修“唯一保障”自相矛盾；留 4 条质量门禁、无前端单测现实、安全与零原生弹窗红线 |
| `guides/index.md` (97) + `guides/review-3pass-guide.md` (30) | `guides/index.md` (~45) | **合并**并删除 `review-3pass-guide.md`：保留项目特定的思考触发器 + 3-Pass 审查门禁 + 复盘防线（先定作用域/级联删除/缓存失效清单再编码） |
| `guides/code-reuse-thinking-guide.md` (223) | `guides/code-reuse-thinking-guide.md` (~35) | 彻底清除 147–223 行 Trellis CLI 外部模板污染；浓缩为本仓经验（先 `rg` 再建、纯标准库共享给 `cmd/agent`、单一编译管道与单源静态页、禁为 ISP 而拆单实现接口） |
| `guides/cross-layer-thinking-guide.md` (327) | `guides/cross-layer-thinking-guide.md` (~45) | 彻底清除 126–288（重复两遍）及 302–327 行外部模板污染；浓缩为本仓跨层契约清单（Go↔JSON↔TS 非 `nil` 空切片、Master↔Agent SSOT/端口/心跳窗口、路由前缀统一、API 与 `mock/` 联动） |

## 3. 兼容与防退化设计

1. **Trellis 自动化兼容性**：
   - `.agent/hooks/trellis_agy_hook.py` 仅扫描 `.trellis/spec/{guides,backend,frontend}/index.md` -> 三个 `index.md` 均完整保留且内部链接全部更新，无悬空链接。
   - `.agent/skills/trellis-break-loop/SKILL.md:180-181` 显式引用 `cross-layer-thinking-guide.md` 与 `code-reuse-thinking-guide.md` -> 两个文件名保留不动。
   - `AGENTS.md` 的 `<!-- TRELLIS:START --> ... <!-- TRELLIS:END -->` 区块原样保留，兼容未来 `trellis update`。
2. **工作区安全边界**：
   - 仅修改规划内的文档与清理目标，不动 `.agent/**`、`.trellis/workflow.md` 及业务代码。
   - `11-19-multi-node-direct-agent` 归档操作需先移除已取消的 `11-19-m4-invite-code-onboarding` 子任务引用（或用 `task.py remove-subtask` + 清理目录后调用 `task.py archive 11-19-multi-node-direct-agent --skip-branch-validation`），确保 `task.py list` 干净无残链。
3. **防止文档再次腐烂的机制**：
   - **禁止精确行号锚点**：Spec 中改用 `package/file.go` + 符号名（如 `XrayCompiler.CompileRemoteNodeFull`、`ApplyVlessRouteToUUID`），代码增删行不会导致文档立刻失真；
   - **禁止硬编码当前版本号**：除 `README.md` 顶部徽章与 `CHANGELOG.md` 之外，Spec 只声明“以 `main.go` 为唯一版本真相并同步 5 处位置”，避免每次发版忘改 Spec；
   - **合并替换制**：在 `backend/index.md` 与 `AGENTS.md` 显式约定，未来沉淀新坑洞必须原地合并进对应主题，严禁继续往末尾堆叠 `## Scenario:` 发版日记。
