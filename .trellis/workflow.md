# TrellisX Workflow

> 核心纪律：**先对齐再动代码 · 证据先于宣称 · 阶段切换靠 Handoff 不靠压缩 · 规则只写一次。**

## 任务分级

- **轻量改动**（单文件、意图明确、无取舍）：直接修改 → 跑 `AGENTS.md` 验收命令 → 简短汇报，无需建任务。
- **标准任务**（跨模块、复杂 Bug、有方案取舍、或用户要求）：运行 `tlx task create <slug>` 创建 `.trellis/tasks/<date>-<slug>/`（初始状态 `planning`），进入下方闭环。

## 持久化状态机（仅 3 态）

```text
planning ──(用户下轮确认 + tlx task start)──▶ building (含只读 Verify) ──(验收通过 + 提交)──▶ archived
```

### 1. Plan（`status: planning`，只读对齐）
- 调用 `tlx-plan`：查代码并运行 `tlx spec match <paths...>` 检索关联 Spec，产出 `plan.md`；复杂排查按需落盘同目录 `research/*.md`。
- **硬闸门**：用户未在**下一轮消息**明确确认 `plan.md` 并执行 `tlx task start <slug>` 前，Hook 拦截业务代码写入（仅放行 `.trellis/tasks/<active-task>/**`）。

### 2. Build & Verify（`status: building`，实现与独立验收）
- 按 `plan.md` 实施；偏离原计划时同步更新 `plan.md`。
- **修 Bug 规范**：先写复现失败测试并确认复现，再修代码；**禁止削弱或删除已有测试断言凑绿灯**（由 `tlx diff-tests` 审计）。
- 阶段切换或对话变长时，更新 `plan.md` 底部 **Handoff 快照**，新会话用 `tlx task use <slug>` 接力。
- 编码完成后、进入验收前，先运行 `tlx spec check`：若存在标脏 Spec，直接按 `tlx-sync-spec` 随代码增量同步（纯重构/注释/测试调整执行 `tlx spec ack`），避免只读验收阶段再返工。
- 随后调用 `tlx-verify`（优先独立只读子代理，**只读不改代码**）核验实现与 Spec 一致性并产出 `delivery.md`；存在 **Blocker** 时回流修复重验，**连续 2~3 轮未过或出现设计分歧立即上报人类**。

### 3. Wrap（沉淀与归档）
- 同类错误出现第二次或沉淀出复用套路 → `tlx-distill`；
- 用户确认交付单并提交代码后，运行 `tlx task archive <slug>`（自动追加 1 行归档索引，不写长日记）。

## 运行期闸门与提醒
- **无活跃任务（冷启动门）**：0 状态注入；新会话或任务归档后的首轮为只读对齐窗口（禁止改写非 `.trellis/` 仓库代码，第 2 轮起自动解锁；首句 `!go` 当轮直通，`TLX_COLD_START_GATE=0` 可关闭）。
- **存在活跃任务**：已绑定主会话仅注入 1~2 行状态；未绑定新会话每会话轻提示 1 行活跃任务清单（按需 `tlx task use <slug>` 接力）；子代理/Swarm 免受状态注入干扰，但继承父会话写锁。
- **收尾提醒（Stop Hook）**：仅当本会话实际改过非 `.trellis/` 代码且非 `planning` 正常结束时，检查标脏 Spec 与已有测试断言削弱，同状态最多提醒 1 次。
