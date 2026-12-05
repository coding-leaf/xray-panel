---
covers:
  - web/index.html
  - web/tsconfig.json
  - web/eslint.config.*
  - web/src/views/LoginView.vue
  - web/src/views/PortalClaimView.vue
watch:
  - web/index.html
  - web/tsconfig.json
  - web/eslint.config.*
---

# Frontend Quality & Security Guidelines

> 前端质量门禁、类型/测试现状与文案安全红线（完整脚本与编译选项以 `web/package.json`、`web/tsconfig.json` 为准）。

---

## 1. 交付质量门禁（`web/` 目录）

```bash
cd web && mise x -- npm run format:check  # Prettier
cd web && mise x -- npm run lint          # ESLint 9 (0 errors, 0 warnings)
cd web && mise x -- npm run typecheck     # vue-tsc --noEmit
cd web && mise x -- npm run build         # vite build -> web/dist
```

---

## 2. 类型卫生与自动化测试现状

- **TS 现状**：`tsconfig.json` 保持 `"strict": false`，但开启 `noUnusedLocals`、`noUnusedParameters`（占位参数用 `_` 前缀）、`noFallthroughCasesInSwitch` 与 `forceConsistentCasingInFileNames`；新增领域 API 须补齐接口类型，避免继续扩散 `any`。
- **测试现状**：`web/` **没有**前端单元/E2E 测试框架（仓库中仅 `deploy/gateway.test.js` 覆盖 CF 网关）；`format:check` + `lint` + `typecheck` + `build` 是唯一前端自动化门禁，交互逻辑变更须手工在浏览器核验关键路径。
- **依赖克制**：新增运行时依赖前先确认 Tailwind + `lucide-vue-next` 无法满足，避免扩大 `web/dist` 内嵌体积。

---

## 3. 安全、表单与文案红线

- **防探测外壳与克制文案**：保留 `web/index.html`、`LoginView`、`PortalClaimView`、`App.vue` 的中性防探测文案（`System Management Console` 等）；Toast 与确认弹窗使用克制中文控制台语气，禁感叹号 `！` 与冗余“已成功”，冒号用全角 `：`，中英文间留半角空格；用户可见反馈与二次确认统一走 `toast` / `confirmDialog` 单例（禁原生 `alert`/`confirm`）。
- **语义归因真实**：面板策略暂未开放的协议组合须注明“面板当前管理策略暂未开放/暂仅支持原生监听”，严禁误称为“Xray 不支持”；REALITY 必填项缺失须拦截提交；TLS 表单严禁出现 `allowInsecure`。
- **零敏感硬编码**：源码、配置与 `web/src/mock/` 严禁出现真实公网 IP、生产域名、Token 或私钥。
