# Code Reuse Thinking Guide

> 基于本仓历史重构经验沉淀的复用与反过度设计准则。

---

## 1. 复用优先：先搜后写

在新增 helper、配置常量、解析逻辑或弹窗前，先用 `rg` 确认仓库是否已有权威实现：
- **Master 与 `cmd/agent` 共享纯逻辑**：计费公式（`domain.CalcTrafficByMode` / `ReachedQuotaThreshold`）、GeoData 下载镜像（`internal/pkg/geodata`）、文件权限（`internal/pkg/fileperm`）等下沉到**纯标准库或零重依赖包**，由两者直接引用，严禁在 `internal/agent/` 复制粘贴一份。
- **编译与预览共享管道**：UI 预览、Raw 预览与 Agent 下发快照必须复用同一编译/归一化纯函数管道（如 `normalizeNodeRouting`），严禁各拼各的导致“预览看到、运行没有”。
- **静态资产单源化**：Portal 页面仅保留单一权威文件 `deploy/cloudflare-pages/portal/index.html`，严禁维护多份等价手工副本。

---

## 2. 反过度抽象（KISS 边界）

- **禁止为 ISP 而拆单实现接口**：同一仓储或编译器实现（如 `GORMNodeRepository`、`XrayCompiler`）禁止为了形式主义拆成多个碎片接口再在 `service` 层做运行时 `type assertion`。
- **禁止引入闲置抽象**：无明确多处共享痛点时，不引入全局 Store（如已清除的空置 `pinia`）、通用工厂层或透传包装类。
- **多处读同一非类型化 JSON 时再收敛**：仅当 2+ 处重复解析同一 `json.RawMessage` / `SettingsJSON` 字段时，才将其收敛到单一 accessor/decoder（如 `StreamAccessor`）。
