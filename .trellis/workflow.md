# TrellisX Workflow

> 核心纪律：**先对齐再动代码 · 证据先于宣称 · 阶段切换靠 Handoff 不靠压缩 · 规则只写一次。**

## 任务分级

- **轻量改动**（单文件、意图明确、无取舍）：直接修改 → 跑 `AGENTS.md` 验收命令 → 简短汇报，无需建任务。
- **标准任务**（跨模块、复杂 Bug、有方案取舍、或用户要求）：运行 `tlx task create <slug>` 创建 `.trellis/tasks/<date>-<slug>/`（初始持久化状态 `planning`），进入下方闭环。

## 持久化状态机（仅 3 态）

```text
planning ──(用户下轮明确确认 + tlx task start)──▶ building (含只读 Verify 环节) ──(验收通过 + 提交)──▶ archived
```

### 1. Plan（`status: planning`，只读对齐）
- 调用 `tlx-plan`：查代码并通过 `tlx spec match <paths...>` 检索相关 Spec，产出 `plan.md`。
- 复杂排错或深层调用链分析可按需落盘同目录 `research/*.md`，`plan.md` 中只保留 1 行结论与链接。
- **硬闸门**：用户未在**下一轮消息**明确确认 `plan.md` 并执行 `tlx task start <slug>` 翻转为 `building` 前，Hook 拦截业务代码写入（仅白名单放行 `.trellis/tasks/<active-task>/**`）。

### 2. Build & Verify（`status: building`，实现与独立验收循环）
- 按 `plan.md` 实施；若实现偏离原计划，同步更新 `plan.md`。
- **修 Bug 规范**：先写复现失败测试并确认复现，再修业务代码；**不要削弱或删除已有测试断言来凑绿灯**（验收期由 `tlx diff-tests` 确定性审计）。
- 阶段切换或对话变长时，更新 `plan.md` 底部 **Handoff 快照**，开新会话后运行 `tlx task use <slug>` 绑定接力，避免中途压缩失真。
- 实现完成后调用 `tlx-verify`（优先独立只读子代理/全新上下文，**只读不改代码**）产出 `delivery.md`。
- **回流与熔断**：若 `delivery.md` 存在 **Blocker**，回到实现修复后重验；**连续 2~3 轮未通过或出现设计分歧时，立即停止并上报人类决策**。

### 3. Wrap（知识保鲜 + 归档）
- 按需触发知识保鲜：
  - `tlx spec check` 发现标脏 Spec → 调用 `tlx-sync-spec`（支持提交前直接 `tlx spec ack`，连同业务代码一笔提交）；
  - 同类错误出现第二次或沉淀出复用套路 → 调用 `tlx-distill`。
- 用户确认交付单并提交业务代码后，执行 `tlx task archive <slug>`（自动向 `.trellis/tasks/archive/index.md` 追加 1 行检索索引，不写长日记）。

## 运行期状态注入与隔离
- **无活跃任务**：0 注入（只护已建任务，不拦未建任务的自由改动）。
- **存在活跃任务（仅主会话）**：已绑定会话按 `sessionId` 注入 **1~2 行极简状态行**；未绑定新会话每会话仅轻提示 1 行活跃任务清单（不加锁），按需 `tlx task use <slug>` 接力；子代理/Swarm 免受主会话状态注入干扰（但父会话处于 `planning` 时继承写锁，仅放行当前任务 `research/**`）。
- **收尾兜底（`Stop` Hook，O(1) 快路径）**：仅当本会话（或其派发的子代理/Swarm）实际修改过非 `.trellis/` 仓库代码、非 `planning` 阶段且正常空闲结束时，检查标脏 Spec 与已有测试断言削弱；按 `(sessionId, fingerprint)` 去重每状态最多提醒 1 次，纯问答/只读审计 0 成本直接放行。
