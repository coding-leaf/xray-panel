# M2：节点工作台化与侧边栏极简收敛（待 M1 完成后细化实施）

> 父任务：[11-29-multi-node-ux-audit](file:///d:/code/Workspace/xray-panel/.trellis/tasks/11-29-multi-node-ux-audit/prd.md)（共享 `research/01~03` 全部审计报告）

## Goal & Locked Direction (From Parent Brainstorm D1 & D2)

在 M1 止血闭环落地后，将全站前端信息架构彻底重构为**「以节点为容器」的集群工作台模型**：

1. **侧边栏从 11 个一级入口收敛为 6 个**：
   - `运行监控` (`/`)：保留主控监控并增加全集群节点健康/流量摘要卡片；
   - `节点工作台` (`/nodes` & `/nodes/:id`)：将 **Master 本机 (ID 0)** 与所有远端节点统一纳入集群节点列表；点进任意节点进入统一的「节点工作台」页面，内聚 7 个 Tab：`概览运维` / `入站网关` / `出站出口` / `路由分流` / `DNS` / `配置与快照(远端只读预览)` / `节点运行日志`；
   - `入站总览` (`/inbounds`)：跨节点全量入站大表（承接 M1 默认全节点可见与显式节点筛选，增加直达节点工作台入口）；
   - `用户与订阅` (`/users`)：全局用户与跨节点授权；
   - `线路与拓扑` (`/topology`)：内置节点选择器（不再依赖全局顶栏），并评估跨节点中转链路展示；
   - `系统与审计` (`/settings`)：整合系统设置与**独立的「面板审计日志」Tab**。
2. **彻底移除顶栏全局 `activeNodeId` 下拉切换器**：
   - 改为仅在 `/nodes/:id` 节点工作台顶部提供「快速切换其他节点」选择器，彻底消除全局页与节点页上下文撕裂。
3. **旧路由无缝重定向**：
   - `/outbounds`、`/routing`、`/dns`、`/config`、`/logs` 自动重定向至对应节点的 `/nodes/:id?tab=...`，不破坏已有书签与操作习惯。

## Next Steps (When M1 Completes)

- 激活本任务后补充 M2 详细 `design.md`、`implement.md`、`implement.jsonl`、`check.jsonl`，再进入 M2 实现。
- **M2 Swarm 分工预研**：延续「零文件冲突 `workspace:"share"` 并行 + 模型分级」模式 —— `gemini-4-neon-high` 负责核心架构（`/nodes/:id` 节点工作台骨架与路由/重定向重构、Master 虚拟节点接入、跨层 Verifier），`gemini-4-hydrogen-high` 负责繁杂页面适配（侧边栏 6 入口收敛与顶栏移除、首页集群摘要卡片、系统设置审计日志 Tab 迁移、拓扑内置节点选择器、Mock 对齐与 Monitor）。
