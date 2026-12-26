---
covers:
  - web/index.html
  - web/tsconfig.json
  - web/eslint.config.*
  - web/src/views/LoginView.vue
  - web/src/views/PortalClaimView.vue
watch: []
---

# Frontend Quality & Security Redlines

## 1. 额外前端门禁（`mise run gate` 之外须补跑）

```bash
cd web && mise x -- npm run format:check && mise x -- npm run lint  # 0 errors, 0 warnings
cd web && mise x -- npm run build:demo                              # 验完后必重跑 mise run gate 再 go build .
```

## 2. 类型、测试现状与文案红线

- **TS & 测试现状**：`tsconfig.json` 为 `"strict": false`，但开启 `noUnusedLocals`/`noUnusedParameters`（占位加 `_`）；**`web/` 无自动化单元/E2E 测试框架**，交互改动须手工在浏览器及 Demo 模式核验。
- **防探测与控制台文案红线**：保留 `System Management Console` 等中性防探测文案；Toast 与确认弹窗用克制中文控制台语气，**禁感叹号 `！` 与冗余“已成功”**，冒号用全角 `：`，中英文间留半角空格；反馈统一走 `toast` / `confirmDialog` 单例（禁原生 `alert`/`confirm`）。
- **语义真实与零敏感硬编码**：面板未开放的协议组合须注明“面板当前管理策略暂未开放”，禁误称“Xray 不支持”；TLS 表单禁出现 `allowInsecure`；源码与 `mock/` 禁出现真实公网 IP、生产域名、Token 或私钥。
