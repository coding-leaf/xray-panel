# Shared Thinking & Review Guides

> 编码前自检、3-Pass 审查门禁与历史复盘防线。

---

## 1. 可用指南

| 文档 | 适用时机 |
|---|---|
| [Code Reuse Thinking Guide](./code-reuse-thinking-guide.md) | 新增工具函数、跨端共享逻辑、发现多处复制或想拆接口前 |
| [Cross-Layer Thinking Guide](./cross-layer-thinking-guide.md) | 改动横跨 DB / Service / Xray / Agent / HTTP / 前端 / Mock 时 |

---

## 2. 改前必做三问（历史返工复盘防线）

1. **改前先 `rg` 全仓搜索**：修改任何常量、字段名、超时/心跳窗口或默认文案前，先全仓检索全部出现位置（后端、Agent、前端、Mock、安装脚本），杜绝“改了一端漏了另一端”。
2. **新增资源/上下文先定三件套**：引入新的跨模块实体或导航范围前，必须先写清：① **作用域边界**（Global vs Master vs Node-Scoped）、② **删除与级联预检闭环**、③ **缓存失效与 `mock/` 同步清单**。
3. **验证 AI 审查结论先核源码**：审查意见宣称安全漏洞、行为变更或测试缺口时，必须对照真实源码与数据信任边界核实，避免盲改。

---

## 3. 3-Pass 合并前审查门禁（`trellis-check`）

- **Pass 1 — 正确性与测试真实性**：覆盖边界/空值/显式错误传播；测试须终端实跑通过，禁弱化断言，修 Bug 坚持 Fail-repro First。
- **Pass 2 — 并发与安全红线**：共享状态加锁过 `-race`，检查 goroutine/Body/Timer 释放，确认零真实 IP/域名/Token/私钥泄漏。
- **Pass 3 — 契约一致性与 KISS**：核对 `.trellis/spec/` 与 PRD 契约；剔除单实现 interface、空转包装与过度抽象；非功能性 Nit 单次评审 ≤ 5 条。
