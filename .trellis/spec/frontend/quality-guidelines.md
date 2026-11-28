# Quality & Build Guidelines

> 前端质量门禁、无测试现状与安全防线

---

## 构建与类型门禁

交付前端改动前必须通过以下门禁命令（均以 `web/` 为工作目录）：

```bash
cd web && mise x -- npm run format:check  # prettier --check
cd web && mise x -- npm run lint          # eslint . (0 errors, 0 warnings)
cd web && mise x -- npm run typecheck     # vue-tsc --noEmit
cd web && mise x -- npm run build         # vite build
```

`web/package.json` 提供的完整脚本：

| 脚本 | 命令 | 用途 |
|------|------|------|
| `dev` | `vite` | 本地开发（`/api` 代理到 `http://127.0.0.1:9000`） |
| `dev:demo` | `vite --mode demo` | demo/mock 模式开发 |
| `build` | `vite build` | 生产构建，输出 `web/dist` |
| `build:demo` | `vite build --mode demo` | demo 构建 |
| `typecheck` | `vue-tsc --noEmit` | 类型检查 |
| `lint` | `eslint .` | ESLint 9 Flat Config 静态与 Vue 规则检查 |
| `lint:fix` | `eslint . --fix` | 自动修复可修复的 Lint 问题 |
| `format` | `prettier --write "src/**/*.{vue,ts,js,css}" index.html` | Prettier 代码格式化（无分号、单引号、2 空格） |
| `format:check` | `prettier --check "src/**/*.{vue,ts,js,css}" index.html` | Prettier 格式一致性校验 |
| `preview` | `vite preview` | 预览构建产物 |

---

## `modern-web-guidance` 兼容与保守增强策略

- **兼容基线与浮层骨架**：面向跨桌面与移动端 WebView 稳定性，核心浮层 `Modal.vue` / `Drawer.vue` 保留既有 `Teleport + Transition` DOM 骨架与 Footer 安全区，不强迁原生 `<dialog>` / `@starting-style`；在此之上补齐 `role="dialog"`、`aria-modal="true"`、`aria-labelledby`、`aria-label="关闭"` 及开/关焦点恢复（`nextTick(() => restoreFocus())`）。
- **表单与通知语义**：登录/认证等表单需补全 `<main>` 地标、`<label for>` 关联、`autocomplete`、`inputmode`、`autocorrect="off"`、`autocapitalize="none"`、`spellcheck="false"` 及显隐开关 `aria-pressed`；`ToastContainer.vue` 使用 `aria-live="polite"` 与 `role="status"`/`role="alert"`。
- **CSS 渐进增强**：滚动条使用标准 `scrollbar-width: thin` + `scrollbar-color`，并将 `::-webkit-scrollbar*` 封装在 `@supports not (scrollbar-color: auto)` 中；为脉冲与过渡动画提供 `@media (prefers-reduced-motion: reduce)` 降噪。

---

## 类型安全与代码卫生（写实与约束）

- `web/tsconfig.json` 显式保持 `strict: false` —— 存量类型错误不作为阻断门禁；
  API 泛型默认 `any`，页面普遍 `ref<any>`。
- **代码卫生硬门禁**：
  - `"noUnusedLocals": true`：禁止声明未使用的局部变量与僵尸导入；
  - `"noUnusedParameters": true`：禁止未使用的函数参数（占位参数必须显式使用 `_` 或 `_` 前缀如 `_from`）；
  - `"noFallthroughCasesInSwitch": true`：拦截 switch case 穿透隐患；
  - `"forceConsistentCasingInFileNames": true`：防止跨平台文件名大小写问题。
- 环境变量无 `ImportMetaEnv` 声明，读取处使用 `(import.meta as any).env?.*`。

> **规范**：不要求为存量代码补齐严格类型，但**新增领域 API 应参照
> `web/src/api/reality.ts` 提供类型**，避免继续扩散无类型数据。
> 所有代码提交必须保证 `npm run typecheck` 零警告零错误。

---

## 测试现状：无

- **前端没有任何自动化测试**：无 vitest / jest / playwright / cypress 依赖，
  无测试文件、无测试脚本、无测试配置文件。
- 唯一自动化保障是 `typecheck` 与 `build`。
- 修改前端逻辑时，需手工在浏览器验证关键路径，并在任务记录中说明验证方式。

---

## 移动端响应式与多终端适配规范

- **桌面表格 + 移动卡片流双模规范**：
  - 核心实体列表（用户、入站、出站、路由规则）统一采用 Tailwind `sm:` (640px) 断点作为分水岭；
  - 桌面端（`hidden sm:block`）渲染高密度表格；移动端（`sm:hidden space-y-2.5`）切换为多行信息触摸卡片流；
  - **卡片交互与事件冒泡防护**：整卡点击统一调出检视器抽屉（`@click="emit('inspect', item)"`），内部复选框（Checkbox）与操作按钮栏必须绑定 `@click.stop`，杜绝误触抽屉；
  - **弹性文本与折行保护**：卡片底部操作栏一律添加 `flex-wrap`，防止小屏截断；超长字段（如邮箱、Tag、目标端点）需配置 `min-w-0 flex-1 truncate`。
- **浮层与弹窗底部安全区内边距**：
  - `Drawer.vue` 与 `Modal.vue` 的 Footer 底部必须携带 `pb-[max(0.875rem, env(safe-area-inset-bottom))]`，防止 iOS / Android 全面屏手势条遮挡“保存/确定/取消”按钮。


- **凭据不留存**：禁止在 `LocalStorage` / `SessionStorage` 长久保存明文提取码；
  Portal 等敏感页面必须支持超时锁屏物理自毁（见 `frontend/index.md`）。
- **Token 处理**：认证 token 存于 `localStorage.token`，由 axios 拦截器注入请求头，
  401 时由拦截器统一清除并跳登录 —— 页面不要自行重复实现该逻辑。

---

## 协议配置表单与交互契约

- **表单强校验阻断**：
  - 开启 REALITY 时，`Target (dest)`、`SNI 域名 (serverNames)`、`私钥 (privateKey)` 为必填项，未填写时必须在提交前通过 Toast 拦截，禁止生成空配置或回退默认占位符；
- **废弃字段彻底绝迹**：
  - TLS 证书与 streamSettings 表单中严禁出现 `allowInsecure` 选项与对应模型字段；
- **UI 文案克制与防探测口径**：
  - 保留 `web/index.html`、`router/index.ts`、`LoginView.vue`、`PortalClaimView.vue`、`App.vue` 的中性防探测外壳（如 `System Management Console`、`XRAY PANEL`、`分布式网管接入点`），并去除无意义双语后缀（如 `· Ready`）；
  - Toast 与状态文案采用克制中文控制台语气，不使用感叹号 `！` 与冗余“已成功”修饰；拼接冒号统一全角 `：`；中英文/数字间保留半角空格；协议专有名词统一为 `REALITY`、`Mux`、`2FA` 等。
- **文案语义真实性**：
  - 遇到面板未实现/未开放组合（如 Socks/HTTP streamSettings、VMess+REALITY），文案必须注明为“面板当前管理策略暂未开放/暂仅支持原生监听”，禁止表述为“Xray 不支持”；
  - 出站域名解析策略（`freedom.streamSettings.sockopt.domainStrategy` / 非 `freedom` 出站的 `outbound.targetStrategy`）必须准确区分单栈与双栈优先回退：`UseIPv4` / `UseIPv6` 为仅单栈（无回退），双栈优先回退（`PreferIPv4` / `PreferIPv6`）在 Xray-core 中的唯一合法枚举值为 `UseIPv4v6` / `UseIPv6v4`（直接写入 `"PreferIPv4"` 会触发 Xray Exit Code 23）；Xray 26+ 已弃用 `freedom.settings.domainStrategy` 且 `freedom` 不支持顶层 `outbound.targetStrategy`，因此 `protocol === 'freedom'` 时前端必须将 `settingsJson` 保持为 `'{}'`、将策略写入 `streamSettings.sockopt.domainStrategy`（读取回显与摘要优先读 `sockopt.domainStrategy` 并兼容回退旧 `settings.domainStrategy`），同时隐藏底部 `targetStrategy` 并将 `"AsIs"` 归一化为 `""`，防止双选择器冲突、弃用告警与回显空白。
- **不引入明文敏感信息**：禁止在源码、配置或 demo 数据中写入真实公网 IP、生产域名、
  Token 或私钥；mock 数据使用模拟值。

---

## 依赖与产物

- 构建产物输出到 `web/dist`，由根目录 `embedded.go`（`//go:embed all:web/dist`）
  打包进单一二进制；因此**前端构建失败会阻断后端交付**。
- `web/vite.config.ts` 使用 `base: './'`，并手动切分 vendor chunk（`:26-49`）；
  新增大型依赖时留意产物体积。
- 新增运行时依赖前先确认是否必要（当前核心依赖仅 vue、vue-router、pinia、
  axios、lucide-vue-next、qrcode.vue）。
