# Journal - coding-leaf (Part 1)

> AI development session journal
> Started: 2026-09-29

---



## Session 1: 按真实代码整理 Trellis spec 文档
<!-- trellis-session: v=2 fp=5c5b3f3062c32983 -->

**Date**: 2026-09-29
**Task**: 按真实代码整理 Trellis spec 文档
**Branch**: `master`

### Summary

复用 00-bootstrap-guidelines：补全 backend/logging-guidelines.md，校正 database/error-handling 与源码偏差，前端 spec 拆为 index+4 子文档（写实：无 Store/无测试/strict:false），配置 implement/check.jsonl，留档 research 证据；go vet/build 与 npm build 通过，go test 存在与本任务无关的既有 Windows 失败。

### Git Commits

| Hash | Message |
|------|---------|
| `ccdaa1c` | docs(trellis): 按真实代码整理 spec 文档并补全 logging 与前端规约 |

### Status

[OK] **Completed**


## Session 2: 前端控制台底座重构与 Inbounds 标杆落地
<!-- trellis-session: v=2 fp=5a808293e06738ec -->

**Date**: 2026-09-29
**Task**: 前端控制台底座重构与 Inbounds 标杆落地
**Branch**: `master`

### Summary

完成前端控制台底座（Vercel+Linear）与 Inbounds 标杆重构，实现 Table-First、Inspector 抽屉与 SubRoute Popover 交互

### Git Commits

| Hash | Message |
|------|---------|
| `d2de9a7` | feat(web): 重构控制台底座为 Vercel+Linear 风格并完成 Inbounds 标杆落地 |

### Status

[OK] **Completed**


## Session 3: UsersView 用户管理控制台重构落地与归档
<!-- trellis-session: v=2 fp=419faa8d3f4faa53 -->

**Date**: 2026-09-29
**Task**: UsersView 用户管理控制台重构落地与归档
**Branch**: `master`

### Summary

将 UsersView 重构为基础设施控制台风格，落地 Table-First、双抽屉架构 (Inspector + Form) 与中性批量操作栏

### Git Commits

| Hash | Message |
|------|---------|
| `7aea01d` | feat(web): 重构 UsersView 为基础设施控制台风格 (Table-First + 双抽屉) |

### Status

[OK] **Completed**


## Session 4: 全站剩余页面控制台化批量收敛归档
<!-- trellis-session: v=2 fp=44d9701bb86412e3 -->

**Date**: 2026-09-29
**Task**: 全站剩余页面控制台化批量收敛归档
**Branch**: `master`

### Summary

全面重构 OutboundsView、DashboardView、RoutingView 及辅助视图为 Neutral 控制台风格，彻底消灭全站 glass-panel 与毛玻璃渐变

### Git Commits

| Hash | Message |
|------|---------|
| `ba9f936` | feat(web): 全面完成全站视图控制台化改造与中性语义令牌收敛 |

### Status

[OK] **Completed**


## Session 5: 登录与Portal网关控制台风格收敛归档
<!-- trellis-session: v=2 fp=eee28a949234b6bf -->

**Date**: 2026-09-29
**Task**: 登录与Portal网关控制台风格收敛归档
**Branch**: `master`

### Summary

重构 LoginView、PortalClaimView 为 Vercel 开发者控制台风格，清除全站残留毛玻璃与彩光渐变

### Git Commits

| Hash | Message |
|------|---------|
| `052e8b9` | feat(web): 重构登录与 Portal 凭据提取网关为 Vercel 开发者控制台风格 |

### Status

[OK] **Completed**


## Session 6: 前端包体结构优化与 InboundsView 巨石分层重构
<!-- trellis-session: v=2 fp=033321e74bb7de3b -->

**Date**: 2026-09-29
**Task**: 前端包体结构优化与 InboundsView 巨石分层重构
**Branch**: `master`

### Summary

前端包体结构优化：沉淀通用 UI 容器 FormField/SectionCard，提取通用领域工具 utils/format 和 utils/clipboard，拆分 InboundsView 表格、详情抽屉与异步懒加载表单抽屉，优化 Vite manualChunks 消除碎片，通过全套测试与构建门禁

### Git Commits

| Hash | Message |
|------|---------|
| `b594a36` | chore(task): archive 09-29-web-bundle-structure-refactor |

### Status

[OK] **Completed**


## Session 7: 强化 TypeScript 与 LSP 代码卫生约束
<!-- trellis-session: v=2 fp=505579b17e47a3ef -->

**Date**: 2026-09-29
**Task**: 强化 TypeScript 与 LSP 代码卫生约束
**Branch**: `master`

### Summary

配置 web/tsconfig.json 启用 noUnusedLocals、noUnusedParameters 等严格约束，补齐 VSCode/LSP 规则并清理存量代码卫生，使 vue-tsc 保持 0 错误 0 警告门禁

### Git Commits

| Hash | Message |
|------|---------|
| `67eb26e` | chore(task): archive 09-29-ts-lsp-hygiene-config |

### Status

[OK] **Completed**


## Session 8: 沉淀 Modal 原语并彻底拆解 UsersView 巨石视图
<!-- trellis-session: v=2 fp=fa411d82ae216008 -->

**Date**: 2026-09-29
**Task**: 沉淀 Modal 原语并彻底拆解 UsersView 巨石视图
**Branch**: `master`

### Summary

沉淀通用组件 Modal.vue，将 1935 行的 UsersView 巨石拆分为 Table、DetailDrawer 与异步懒加载的 FormDrawer/ShareModal/TrafficModal，提取 UserSubscriptionService 服务类与 sanitizeUserPayload，全量门禁 100% 通过

### Git Commits

| Hash | Message |
|------|---------|
| `1160447` | chore(task): archive 09-29-users-view-decomposition-and-modal |

### Status

[OK] **Completed**


## Session 9: 拆解 OutboundsView 巨石视图与组件化重构
<!-- trellis-session: v=2 fp=5275d7c3c8c05bab -->

**Date**: 2026-09-29
**Task**: 拆解 OutboundsView 巨石视图与组件化重构
**Branch**: `master`

### Summary

将 1222 行 OutboundsView 巨石视图拆解为 Table、DetailDrawer 与异步懒加载的 FormDrawer，沉淀出站领域模型与纯函数清洗器 sanitizeOutboundPayload，全量门禁与严格 TS 检查 100% 通过并归档

### Git Commits

| Hash | Message |
|------|---------|
| `8700c5f` | chore(task): archive 09-29-outbounds-view-decomposition |

### Status

[OK] **Completed**


## Session 10: 文档刷新与归档：README / 架构总览 / SDLC 封存
<!-- trellis-session: v=2 fp=330f476c475b78df -->

**Date**: 2026-09-30
**Task**: 文档刷新与归档：README / 架构总览 / SDLC 封存
**Branch**: `master`

### Summary

统一版本事实源到 v2.6.0-beta.1，校正 README 参数与分层树，按 v2.6 重写架构总览，封存旧架构文档与 SDLC 机制到 docs/archive/

### Main Changes

- main.go Version 与 web/package.json 同步至 v2.6.0-beta.1，消除四处版本分叉
- README 补齐 12 个启动 flag、Go 1.26 徽章与 23 目录分层树
- 按 v2.6 重写 docs/ARCHITECTURE_AND_LOGIC.md，旧 v2.0.0 版封存为 docs/archive/ARCHITECTURE_AND_LOGIC.v2.0.0.md
- docs/sdlc/ 整体封存至 docs/archive/sdlc/ 并新增 docs/archive/README.md 封存惯例
- 沉淀版本事实源规则到 .trellis/spec/backend/index.md

### Git Commits

| Hash | Message |
|------|---------|
| `f253b8f` | docs: 刷新 README 与架构总览至 v2.6.0-beta.1 并封存旧文档与 SDLC |

### Testing

- [OK] mise x -- go build . 退出 0
- [OK] mise x -- go vet ./... 0 warning
- [OK] mise x -- go test ./... 全绿
- [OK] web: npm run build 成功，banner 显示 xray-panel-web@2.6.0-beta.1

### Status

[OK] **Completed**

### Next Steps

- 无（任务已归档）

## Session 11: 架构整理与通用类抽取以应对未来 Xray 特性追新 (v2.6.0 发布)
<!-- trellis-session: v=2 fp=09-30-xray-extensibility-refactor -->

**Date**: 2026-09-30
**Task**: 架构整理与通用类抽取以应对未来 Xray 特性追新
**Branch**: `master`

### Summary

抽取强类型 InboundStreamAccessor 消除三重重复手写解析，策略化 gRPC 账户构建器（AccountBuilder Registry），下沉 Curve25519/UUID 路由掩码至 internal/pkg/crypto，抽取四大订阅协议通用原语并瘦身，清洗前端死逻辑，统一版本至 v2.6.0 并通过全套门禁。

### Main Changes

- **强类型 InboundStreamAccessor**：在 `internal/domain/stream_accessor.go` 抽取通用流配置访问器，收敛 Vision Flow 与 Shadowsocks Cipher 规则，`compiler.go`、gRPC 下发与 `node_converter.go` 共享。
- **gRPC 账户构建策略中心**：在 `internal/adapter/xray/account_builder.go` 建立 `AccountBuilder Registry`，解耦 `grpc_client.go` 单体大 switch，支持未来新协议零侵入注册。
- **密码学与路由基础设施下沉**：新建 `internal/pkg/crypto/reality.go`，集中收敛 Curve25519 密钥生成、公钥推导与 VLESS 路由 UUID 掩码替换，消除 cross-layer 反向依赖。
- **协议通用原语与瘦身**：在 `internal/protocol/helpers.go` 抽取 `ValidateBaseNode`、`AttachClashTLS`、`AttachSingBoxTLS`、`BuildNodeQueryParams`，各协议实现精简 50%+。
- **前端死代码清洗**：移除 `web/src/views/users/services/subscription.ts` 中未使用的 `generateNodeLink`。
- **版本对齐**：统一 `main.go`、`web/package.json`、`README.md` 至 `v2.6.0` 正式版。

### Testing

- [OK] `mise x -- go test ./...` 100% PASS
- [OK] `mise x -- go vet ./...` 0 warning
- [OK] `mise x -- go build .` 成功产出单二进制
- [OK] 前端 `npm run build` & `npm run typecheck` 0 错误通过

### Status

[OK] **Completed**


## Session 12: 解耦 domain 泄露与统一 Xray 协议适配层并落地真实验证 SS2022
<!-- trellis-session: v=2 fp=9834989eec4696fd -->

**Date**: 2026-09-30
**Task**: 解耦 domain 泄露与统一 Xray 协议适配层并落地真实验证 SS2022
**Branch**: `master`

### Summary

解耦 domain 泄露、统一 Xray 协议适配层，引入本地临时不可追踪的 pre 版本 Xray-core 真实语法检验，彻底清除假装补全兜底，完整落地 SS2022

### Git Commits

| Hash | Message |
|------|---------|
| `3d7b496` | chore(task): archive 09-30-decouple-xray-adapter-and-ss2022 |

### Status

[OK] **Completed**


## Session 13: 规范入站出站协议匹配与表单清洗
<!-- trellis-session: v=2 fp=c9bcdbeae4f0c3db -->

**Date**: 2026-10-01
**Task**: 规范入站出站协议匹配与表单清洗
**Branch**: `master`

### Summary

修复并补全前端入站和出站节点在添加/编辑时的协议专属表单配置与数据清洗

### Git Commits

| Hash | Message |
|------|---------|
| `1837318` | fix(web): 规范入站与出站全协议表单匹配与传输安全层数据清洗 |

### Status

[OK] **Completed**


## Session 14: 修复协议契约准确性与配置语义
<!-- trellis-session: v=2 fp=0a732c8515f806f6 -->

**Date**: 2026-10-01
**Task**: 修复协议契约准确性与配置语义
**Branch**: `master`

### Summary

修复协议契约准确性与配置语义：纠正前端策略定性文案、移除废弃allowInsecure、收敛SS2022多用户至AES白名单、彻底根除REALITY假兜底与互推并推行严格校验

### Git Commits

| Hash | Message |
|------|---------|
| `baa52bc` | fix(protocol): 纠正策略定性文案、清理废弃allowInsecure、收敛SS2022并根除REALITY假兜底 |

### Status

[OK] **Completed**


## Session 15: 修复UsersView后台轮询防空转缺陷
<!-- trellis-session: v=2 fp=auto -->

**Date**: 2026-10-09
**Task**: 修复UsersView后台轮询防空转缺陷
**Branch**: `master`

### Summary

修复 UsersView 在标签页切入后台时未清除速度轮询定时器的缺陷，对齐 App 与 DashboardView 的 visibilitychange 暂停行为，防止无意义网络轮询消耗 VPS 资源

### Git Commits

| Hash | Message |
|------|---------|
| `98355e5` | fix(web): 修复UsersView后台轮询防空转缺陷并同步前端产物 |
| `e8c9867` | chore(task): archive 10-09-fix-users-speed-polling |

### Status

[OK] **Completed**


## Session 16: Inbound traffic user binding
<!-- trellis-session: v=2 fp=f2dc782dfeefc67a -->

**Date**: 2026-10-10
**Task**: Inbound traffic user binding
**Branch**: `master`

### Summary

实现了将免密/本地入站节点（如 SOCKS local）流量绑定归属至指定用户的功能，自动累加用户流量增量与日日志

### Git Commits

| Hash | Message |
|------|---------|
| `bec74df` | feat(inbounds): 支持入站流量单租户绑定归属用户及同步核算 |

### Status

[OK] **Completed**


## Session 17: 本机免认证代理可观测性重构、日志解析协议升级与时序修复 (v2.6.1 发布)
<!-- trellis-session: v=2 fp=c2f057e75bd68b67 -->

**Date**: 2026-10-10
**Task**: 本机免认证代理可观测性重构、日志解析协议升级与时序修复 (v2.6.1 发布)
**Branch**: `master`

### Summary

解耦入站流量与用户归属，修复日志解析协议前缀与兜底分流兼容，修复前端挂载异常与时序，升级事实源至 v2.6.1 并归档

### Git Commits

| Hash | Message |
|------|---------|
| `f9af2b9` | feat(observability): 发布 v2.6.1 本机免认证代理可观测性重构、日志解析协议升级与时序修复 |

### Status

[OK] **Completed**


## Session 18: 优化 Xray 日志解析模块为零分配 Scanner
<!-- trellis-session: v=2 fp=0be5616d3c625770 -->

**Date**: 2026-10-11
**Task**: 优化 Xray 日志解析模块为零分配 Scanner
**Branch**: `master`

### Summary

移除 accessLogRe 和 errorLogRe，实现确定性状态扫描器与 []byte 零分配过滤，吞吐量提升 5~18 倍

### Git Commits

| Hash | Message |
|------|---------|
| `bfe0793` | perf(log): 优化日志解析为零堆分配 Scanner 并补充基准测试 |

### Status

[OK] **Completed**


## Session 19: 治理用户CRUD三态一致性与Saga反向补偿，加固CI门禁
<!-- trellis-session: v=2 fp=b9fadaa0ef768389 -->

**Date**: 2026-10-11
**Task**: 治理用户CRUD三态一致性与Saga反向补偿，加固CI门禁
**Branch**: `master`

### Summary

治理用户CRUD三态吞错并引入Saga反向补偿事务机制，解耦配置同步接口并补充故障注入单测，加固CI类型检查与真实Xray环境门禁

### Git Commits

| Hash | Message |
|------|---------|
| `0bea056` | ci(gate): 补充前端类型检查门禁与真实Xray-core集成测试环境 |

### Status

[OK] **Completed**


## Session 20: 治理用户删除持久化顺序与Saga独立超时补偿，加固客户端保留机制并建立端到端重启一致性回归测试
<!-- trellis-session: v=2 fp=f4e65f8ce88fc99a -->

**Date**: 2026-10-11
**Task**: 治理用户删除持久化顺序与Saga独立超时补偿，加固客户端保留机制并建立端到端重启一致性回归测试
**Branch**: `master`

### Summary

修复删除用户时先编译配置导致用户在config.json残留的幽灵复活缺陷，重构DeleteUser为Xray移除->DB删除->落盘写配置状态机；修正活跃用户清零时编译器保留旧clients的逻辑；引入基于context.WithoutCancel的独立限时超时补偿工厂；新增端到端真实SQLite+ConfigService+物理文件的重启一致性回归测试与故障注入测试；更新CI下载Xray至v25稳定版

### Git Commits

| Hash | Message |
|------|---------|
| `81b2b55` | ci(workflow): 升级集成测试Xray-core下载版本至v25稳定版 |

### Status

[OK] **Completed**


## Session 21: v2.6.4 VLESS流控关闭持久化与Xray协议对齐发布
<!-- trellis-session: v=2 fp=cf5eab6f908ee085 -->

**Date**: 2026-10-15
**Task**: v2.6.4 VLESS流控关闭持久化与Xray协议对齐发布
**Branch**: `master`

### Summary

修复入站与出站VLESS TCP流控关闭持久化、回显及Xray内核协议校验拦截，升级发布v2.6.4

### Git Commits

| Hash | Message |
|------|---------|
| `2cb9554` | release: v2.6.4 修复入站出站 VLESS TCP 流控关闭持久化、回显及 Xray 协议对齐 |

### Status

[OK] **Completed**


## Session 22: 精细化路由编排与编译器放权支持
<!-- trellis-session: v=2 fp=7a6719a6758fe1db -->

**Date**: 2026-10-15
**Task**: 精细化路由编排与编译器放权支持
**Branch**: `master`

### Summary

移除 compiler.go 中对 vlessRoute 的静默过滤，确立机制极简中立与策略放权原则，更新单测与架构规约，解决跨机节点隧道被入口机规则提前截流的问题

### Git Commits

| Hash | Message |
|------|---------|
| `a613192` | fix(routing): 废除 compiler.go 对 vlessRoute 过滤并遵循机制极简与策略放权原则 |

### Status

[OK] **Completed**


## Session 23: 路由规则拖拽重排与移动端响应式布局优化
<!-- trellis-session: v=2 fp=e0eb85a51cd1e861 -->

**Date**: 2026-10-15
**Task**: 路由规则拖拽重排与移动端响应式布局优化
**Branch**: `master`

### Summary

在 RoutingView 中引入 GripVertical 拖拽把手与序号直跳调序，移除单步箭头按钮，并重构移动端卡片流响应式布局

### Git Commits

| Hash | Message |
|------|---------|
| `9412f01` | feat(ui): RoutingView 支持 ⋮⋮ 拖拽重排、序号直跳并适配移动端卡片流响应式布局 |

### Status

[OK] **Completed**


## Session 24: 消灭隐式路由两层皮与单一事实源重构
<!-- trellis-session: v=2 fp=868b0dcb6d27475b -->

**Date**: 2026-10-15
**Task**: 消灭隐式路由两层皮与单一事实源重构
**Branch**: `master`

### Summary

彻底移除 compiler.go 隐式 Layer 3 追加，确立路由规则单一事实源；新建入站线路默认显式追加至尾部；在 RoutingView 中加回高对比度、适宜尺寸的上下移动箭头按钮与列宽保护

### Git Commits

| Hash | Message |
|------|---------|
| `593344c` | refactor(routing): 废除编译器隐式追加，确立路由单一事实源并加回高对比度排位箭头 |

### Status

[OK] **Completed**


## Session 25: v2.6.5 路由单一事实源重构与移动端响应式发布
<!-- trellis-session: v=2 fp=2b560da5828f50d9 -->

**Date**: 2026-10-15
**Task**: v2.6.5 路由单一事实源重构与移动端响应式发布
**Branch**: `master`

### Summary

发布 v2.6.5，完成路由单一事实源重构、跨机节点防截流、把手拖拽与高对比度排位交互，同步更新四处版本号与CI并推送至GitHub

### Git Commits

| Hash | Message |
|------|---------|
| `225ab79` | release: v2.6.5 路由单一事实源重构、跨机节点防截流、把手拖拽与移动端卡片流响应式 |

### Status

[OK] **Completed**


## Session 26: 修复移动端适配、用户保存异常与虚拟节点转化，新增出站过滤与核心日志等级
<!-- trellis-session: v=2 fp=7951230f0e566379 -->

**Date**: 2026-10-24
**Task**: 修复移动端适配、用户保存异常与虚拟节点转化，新增出站过滤与核心日志等级
**Branch**: `master`

### Summary

分三个批次完成移动端双模卡片流全量适配、旧入站移除幂等容错、虚拟节点VLESS协议收敛与精确过滤、访问日志按出站过滤以及Xray日志等级动态配置与热重载全栈能力

### Git Commits

| Hash | Message |
|------|---------|
| `7da74f1` | fix(service): 容错清理失效 Inbound 时的 RPC 异常并规范虚拟节点转化与过滤 |
| `d253ff7` | feat(logs): 新增访问日志按出站过滤与 Xray 核心日志等级全栈配置能力 |
| `8a2ad4d` | feat(ui): 全量适配移动端双模卡片流布局与全面屏底部安全区 |

### Status

[OK] **Completed**


## Session 27: v2.6.7 用户与订阅高可定制化、全链路动态版本号、配置对齐与陈年隐患根治
<!-- trellis-session: v=2 fp=097189a830075e9d -->

**Date**: 2026-11-02
**Task**: v2.6.7 用户与订阅高可定制化、全链路动态版本号、配置对齐与陈年隐患根治
**Branch**: `master`

### Summary

完成 11-01-prep-agent-arch-and-fixes 及其 4 个子任务交付：支持用户全字段可编辑与热重载安全同步、订阅节点排序权重与置顶公告/流量状态节点、URI Fragment RFC3986 %20 空格编码修复、面板版本号全链路动态绑定、补齐入站/出站/路由/DNS 缺失配置，并根治重启后面板空 Flow (none) 自动恢复为 xtls-rprx-vision 以及 SubRoute 僵尸 vlessRoute 规则残留两大陈年缺陷。

### Git Commits

| Hash | Message |
|------|---------|
| `3e9f8a5` | release: v2.6.7 用户与订阅高可定制化、全链路动态版本号、前后端配置对齐与陈年隐患根治 |

### Status

[OK] **Completed**


## Session 28: 修复客户端uTLS指纹分发、Socks热拔插报错、CSPRNG随机Token与多协议入站参数
<!-- trellis-session: v=2 fp=0df5d71bf13958d8 -->

**Date**: 2026-11-02
**Task**: 修复客户端uTLS指纹分发、Socks热拔插报错、CSPRNG随机Token与多协议入站参数
**Branch**: `master`

### Summary

修复单节点分享链接uTLS指纹失效并新增入站客户端指纹选择器；消除非VLESS协议Vision徽标误显与Socks/HTTP/Dokodemo-door动态UserManager gRPC报错；将前端随机SubToken升级为128-bit 32位十六进制CSPRNG；补齐VMess/Trojan/SS/Socks/HTTP/Dokodemo-door入站专属参数与后端适配器。

### Git Commits

| Hash | Message |
|------|---------|
| `74f6dda` | fix(protocol,sub,ui): 修复客户端uTLS指纹分发、Socks热拔插报错、CSPRNG随机Token与多协议入站参数 |

### Status

[OK] **Completed**


## Session 29: 重构线路与拓扑中心为三栏动态脉冲连线可视化拓扑画布
<!-- trellis-session: v=2 fp=9bf442a5f9680c32 -->

**Date**: 2026-11-02
**Task**: 重构线路与拓扑中心为三栏动态脉冲连线可视化拓扑画布
**Branch**: `master`

### Summary

完成 11-02-visual-pipeline-topology 任务：将 TopologyView 重构为三栏动态脉冲连线拓扑图（接入网关 -> 分流通道/路由策略 -> 落地出口），实现全协议路由流向推导引擎（SubRoute、Scoped/Global路由规则、Default Fallback兜底）、SVG三次贝塞尔曲线与流动脉冲粒子动画、BFS双向悬停链路高亮与原位操作，并沉淀前端拓扑规范至 .trellis/spec。

### Git Commits

| Hash | Message |
|------|---------|
| `f671448` | feat(topology): 重构线路与拓扑中心为三栏动态脉冲连线可视化拓扑画布 |

### Status

[OK] **Completed**


## Session 30: Outbound Mux 支持与 Xray 配置参数完整性对齐
<!-- trellis-session: v=2 fp=b936d6e0fe5bb5e5 -->

**Date**: 2026-11-03
**Task**: Outbound Mux 支持与 Xray 配置参数完整性对齐
**Branch**: `master`

### Summary

补齐 Outbound Mux/XUDP、sendThrough、targetStrategy、sockopt.dialerProxy、acceptProxyProtocol、Sniffing 排除项及 Routing 源地址规则的前后端全链路编解码、Vision 互斥保护与真机校验，并沉淀至 Trellis Spec。

### Git Commits

| Hash | Message |
|------|---------|
| `d66a0f6` | feat(xray): 补齐Outbound Mux编解码与Xray核心Schema全链路无损重编译支持 |
| `ea56676` | feat(web): 新增出站Mux/XUDP、dialerProxy链式代理及入站反代嗅探与路由源地址配置 |
| `ae19c1b` | docs(spec): 沉淀Outbound Mux与Xray Schema无损重编译及sockopt非破坏性合并契约 |

### Status

[OK] **Completed**


## Session 31: 补齐出站UseIPv4v6/UseIPv6v4双栈优先策略与语义闭环
<!-- trellis-session: v=2 fp=9465d1dec5f819d6 -->

**Date**: 2026-11-09
**Task**: 补齐出站UseIPv4v6/UseIPv6v4双栈优先策略与语义闭环
**Branch**: `master`

### Summary

在Freedom直连与通用出站targetStrategy中补齐UseIPv4v6(PreferIPv4)、UseIPv6v4(PreferIPv6)及ForceIP*全系列枚举，修正UseIPv4/6与DNS查询策略文案，消除Freedom双选择器冲突与AsIs回显盲区，并通过Herdr多智能体辩论与xray.exe实测验证。

### Git Commits

| Hash | Message |
|------|---------|
| `a3663ec` | feat(web): 补齐出站UseIPv4v6/UseIPv6v4双栈优先策略并修正解析语义与回显闭环 |
| `2b55a54` | docs(spec): 沉淀出站域名解析策略UseIPv4v6双栈优先语义与表单防冲突规范 |

### Status

[OK] **Completed**


## Session 32: v2.6.8 全栈架构并发清零、批量性能飞跃与网络防线优化
<!-- trellis-session: v=2 fp=8f48d9cfb0e5ecc8 -->

**Date**: 2026-11-13
**Task**: v2.6.8 全栈架构并发清零、批量性能飞跃与网络防线优化
**Branch**: `master`

### Summary

分 M1/M2/M3 三批次完成 20 项架构并发竞态清零、批量用户单次编译与 batch-delete、SQLite 批量原子 UPSERT 与历史表自动裁剪、授信代理限流与 Nginx proxy_protocol 透传、REALITY 原生 HTTP/2 探测、SPA 静态缓存分离及前端轮询防重入与移除空置 Pinia，发布 v2.6.8。

### Git Commits

| Hash | Message |
|------|---------|
| `da753ca` | fix(core): 清零gRPC/Supervisor/节点转换并发竞态并加固授信代理限流与REALITY H2探测 |
| `bdb8ddd` | perf(backend): 批量操作合并编译单次读盘、历史表自动裁剪批量UPSERT及网络边缘加固 |
| `e2f7251` | perf(web): 接入批量删除接口、补齐轮询防重入与定时器清理、优化日志单套渲染并移除Pinia |
| `8a5b726` | docs(spec): 沉淀配置串行化、授信代理限流、SQLite批量UPSERT裁剪与前端零Store规范 |
| `09a77db` | docs(release): 发布 v2.6.8 更新日志与版本元数据 |

### Status

[OK] **Completed**


## Session 33: 前端 Prettier/ESLint 工具链、保守语义增强与克制文案统一
<!-- trellis-session: v=2 fp=a46d730bf59ecd46 -->

**Date**: 2026-11-13
**Task**: 前端 Prettier/ESLint 工具链、保守语义增强与克制文案统一
**Branch**: `master`

### Summary

引入 Prettier + ESLint 9（devDependencies），按 modern-web-guidance 保守增强 Modal/Drawer/FormField/Input/Toast/LoginView/PortalClaimView/style.css 语义与可访问性，统一全站克制中文文案与全角冒号/空格排版并更新前端 spec。

### Git Commits

| Hash | Message |
|------|---------|
| `7868b35` | feat(web): 引入 Prettier/ESLint 工具链，保守增强前端语义并统一克制文案 |
| `6d25c20` | build(web): 同步前端格式与文案优化后的嵌入构建产物 |

### Status

[OK] **Completed**


## Session 34: 修复 VLESS Vision 重部署覆盖顽疾并收敛 AGY Trellis 工作流
<!-- trellis-session: v=2 fp=1a3995787c07b005 -->

**Date**: 2026-11-13
**Task**: 修复 VLESS Vision 重部署覆盖顽疾并收敛 AGY Trellis 工作流
**Branch**: `master`

### Summary

剥离编译态顶层 inbounds[].settings.flow 杜绝 Xray 重载回填覆盖 none 用户，统一 User>Inbound 流控优先级，修复 SyncFromFile 反向同步抹除入站流控与 Reality 客户端字段问题，对齐前端回显并升级 AGY Trellis 首轮零深读门禁

### Git Commits

| Hash | Message |
|------|---------|
| `e09849c` | chore(workflow): 收敛 AGY Trellis 首轮零深读门禁、Hook 瘦身与技能遮蔽 |
| `fba12a4` | fix(vless): 剥离编译态顶层 settings.flow，统一流控优先级与启动同步无损保留 |

### Status

[OK] **Completed**


## Session 35: Multi-Node Direct Agent & Traffic Failover (M1-M3)
<!-- trellis-session: v=2 fp=52eddca2aa9a519f -->

**Date**: 2026-11-19
**Task**: Multi-Node Direct Agent & Traffic Failover (M1-M3)
**Branch**: `master`

### Summary

Delivered M1 (Node model, Master single-endpoint sync control plane with hash short-circuit & idempotent batch_id, ultra-thin cmd/agent binary with zero heavy deps), M2 (multi-node direct subscription aggregation, UA detection & Clash safe skip, Vue 3 Node UI & inbound node binding), and M3 (dual-accounting monthly quota, billing reset day, 80%/90%/95% tiered TG alerts/drain/circuit-breaker, offline autonomous agent circuit-breaker, TG Bot node commands, and quota watermark UI). Deferred optional M4 (invite-code onboarding) per user priority.

### Git Commits

| Hash | Message |
|------|---------|
| `e3bf065` | feat(node): add multi-node model, master sync control plane, and thin agent binary (M1) |
| `e76747f` | feat(node): aggregate direct nodes in subscriptions, add client UA/Clash fallback, and deliver Node UI (M2) |
| `b64734b` | feat(node): add node monthly quota dual-accounting, tiered TG alerts, and auto/offline circuit breaker (M3) |

### Status

[OK] **Completed**


## Session 36: Global Node Switcher, Per-Node Full Config & On-Demand Logs
<!-- trellis-session: v=2 fp=0bf1b8db8683c965 -->

**Date**: 2026-11-19
**Task**: Global Node Switcher, Per-Node Full Config & On-Demand Logs
**Branch**: `master`

### Summary

Delivered global top-bar node switcher (zero-Pinia), per-node Outbound/Routing/DNS persistence & compilation, automatic static relay credential injection (eliminating manual relay-*@internal DB users), and on-demand whitelisted journalctl remote log viewer.

### Git Commits

| Hash | Message |
|------|---------|
| `f7d7d06` | fix(agent): preserve .json extension for xray -test temp config and 0644 permissions for nobody service |
| `b0330a6` | chore(node): set default agent sync interval to 60s and online window to 180s |
| `5c9f559` | feat(node): add global node switcher, per-node full config/logs, and auto static relay injection |

### Status

[OK] **Completed**


## Session 37: Node Sync Status Badges, Multi-Node Topology & Remote GeoData
<!-- trellis-session: v=2 fp=17071ee3d3b0d299 -->

**Date**: 2026-11-19
**Task**: Node Sync Status Badges, Multi-Node Topology & Remote GeoData
**Branch**: `master`

### Summary

Added real-time synced/pending/error config sync status badges with 1-RTT agent lightweight ack, fixed TopologyView multi-node activeNodeId isolation and managed-node badges on local view, and implemented on-demand remote GeoData updater with >=100KB guard and rollback.

### Git Commits

| Hash | Message |
|------|---------|
| `b77f0de` | feat(node): add config sync status badges with immediate ack, fix multi-node topology, and add remote GeoData update |

### Status

[OK] **Completed**


## Session 38: M1: 核心稳定性止血修复、拓扑一键发布剔除与快速去重
<!-- trellis-session: v=2 fp=9fe6e07d077f89f1 -->

**Date**: 2026-11-19
**Task**: M1: 核心稳定性止血修复、拓扑一键发布剔除与快速去重
**Branch**: `master`

### Summary

完成 2026-11-19 审查与 M1 实施：修复 P0-1(xray.Manager 拦截远端入站+非空 E2E 与 TG /adduser 回归)、P1-2/P1-6(远端 SubRoute 编译统一与 Raw 缓存失效/冲突阻断)、P1-3(SS/SS-2022 增量热加载 Method 透传)、P1-4(远端直连 ExternalPort 回退)、P1-8(0600 EnvironmentFile 与 60s 默认间隔)、彻底移除拓扑一键发布、删除死代码与重复逻辑、沉淀 backend/quality-guidelines 第 12 节。全量 Go(-race)/Agent/前端门禁通过。

### Git Commits

| Hash | Message |
|------|---------|
| `459c8ab` | fix(m1): harden multi-node stability, remove topology quick publish, and cleanup duplicates |

### Status

[OK] **Completed**


## Session 39: M2: 统一异步 NodeCommand 通道与流量表清理收口
<!-- trellis-session: v=2 fp=2b741c03bf437df2 -->

**Date**: 2026-11-19
**Task**: M2: 统一异步 NodeCommand 通道与流量表清理收口
**Branch**: `master`

### Summary

完成 M2 实施：将远端日志与远端 GeoData 合并为统一异步 NodeCommand 状态机(180s TTL/防并发覆写/跨节点404/202 Accepted)、Agent 后台受控协程执行与即时上报+心跳兜底补传、前端 2s 轮询与定时器清理；GORMNodeRepository.Delete 事务级联删流量子表与 TrafficSyncJob 独立于 xrayManager 的 7 天批次每日清理；4 个写接口补齐 RefreshSyncStatus；沉淀 backend/quality-guidelines 第 13 节。全量 Go(-race)/Agent/前端门禁通过。

### Git Commits

| Hash | Message |
|------|---------|
| `6e0ed5c` | feat(m2): unify async NodeCommand channel, cascade-prune traffic batches, and align write sync status |

### Status

[OK] **Completed**


## Session 40: M3 与 2026-11-19 审查总任务收官：前端交互收敛、Portal 单源化与后端 KISS 精简
<!-- trellis-session: v=2 fp=f2f4e35a366fcaaa -->

**Date**: 2026-11-20
**Task**: M3 与 2026-11-19 审查总任务收官：前端交互收敛、Portal 单源化与后端 KISS 精简
**Branch**: `master`

### Summary

完成 M3 实施并归档 M3 与 Parent 总任务：路由 meta.nodeScoped 作用域收敛与远端禁点重启核心、InboundsView 去冗余筛选与 Topology->Logs 上下文透传、合并 useActiveNode/useNodes 单一状态源、新增 4-Tab NodeOpsDrawer 并把 GeoData 从 RoutingView 迁至 SettingsView、单源化 deploy/cloudflare-pages/portal/index.html 与 _worker.js 4 路径改写、收敛单一 domain.NodeRepository 与 RemoteNodeCompiler 并抽取纯标准库 internal/pkg/geodata、补全 /admin/nodes Demo Mock 与 180s/离线物理网卡口径提示；沉淀前后端 Spec。全量 Go(-race)/Agent/Gateway/前端门禁全绿。

### Git Commits

| Hash | Message |
|------|---------|
| `2a613eb` | refactor(m3): consolidate node UI & store, add NodeOpsDrawer, single-source portal, and simplify node repos |

### Status

[OK] **Completed**


## Session 41: 修复 Clash/Mihomo 订阅 REALITY ML-KEM 握手超时与模板卫生
<!-- trellis-session: v=2 fp=e02cb01031a2371e -->

**Date**: 2026-11-20
**Task**: 修复 Clash/Mihomo 订阅 REALITY ML-KEM 握手超时与模板卫生
**Branch**: `master`

### Summary

定位并修复 v2.7.0 在 Xray 26.11.9 下 Clash/Mihomo 全 REALITY 节点 Timeout 根因：在 AttachClashTLS 注入 reality-opts.support-x25519mlkem768=true，将虚拟信息节点从 AUTO 测速组排除（PROXIES 保留），移除重复 port/socks-port 仅保留 mixed-port；补全 Fail-Repro First 单元测试并部署至 vps-jp 实机验证恢复连通，沉淀至 backend/quality-guidelines 第 9 节。

### Git Commits

| Hash | Message |
|------|---------|
| `7c2e9fe` | fix(sub): enable reality support-x25519mlkem768 for Clash Mihomo and sanitize AUTO/mixed-port |

### Status

[OK] **Completed**


## Session 42: Agent 安装脚本自动拉取 GitHub Release 二进制
<!-- trellis-session: v=2 fp=203a8b4e859544ac -->

**Date**: 2026-11-20
**Task**: Agent 安装脚本自动拉取 GitHub Release 二进制
**Branch**: `master`

### Summary

在 .github/workflows/release.yml 补齐 xray-agent-linux-amd64/arm64 构建与 Release 发布；升级 NodeService.RenderInstallScript 自动识别架构、检测 xray 缺失告警、默认从 GitHub Release 拉取并原子安装 /usr/local/bin/xray-agent（支持 AGENT_BIN_URL 覆盖）且保留 0600 agent.env 与 60s 间隔；更新单测与 backend/quality-guidelines 第 12 节，全量测试、-race、go vet 与双架构编译通过。

### Git Commits

| Hash | Message |
|------|---------|
| `6fdc25b` | feat(agent): auto-download xray-agent from GitHub Release in install script and publish agent binaries |

### Status

[OK] **Completed**


## Session 43: Fix xray-agent gRPC user hot-update drift and establish Master SSOT
<!-- trellis-session: v=2 fp=d1c9a88ba96c75ea -->

**Date**: 2026-11-21
**Task**: Fix xray-agent gRPC user hot-update drift and establish Master SSOT
**Branch**: `master`

### Summary

Established Master compiled snapshot as single authoritative source of truth via DiskConfigHash/FullConfigHash, added zero-reload ConfigManager.Persist and SyncStateStore, extended Xray gRPC with GetInboundUsers/GetSysStats for cross-platform runtime drift self-healing, fixed UserSyncer AddUser handler-not-found swallowing, updated backend specs, and verified all Go/race/build gates.

### Git Commits

| Hash | Message |
|------|---------|
| `c1e9715` | fix(agent): enforce Master SSOT disk persistence and Xray gRPC runtime self-healing |

### Status

[OK] **Completed**


## Session 44: Agent 部署文档、独立脚本与非 root 防坑加固
<!-- trellis-session: v=2 fp=97f77a52d1053bcc -->

**Date**: 2026-11-21
**Task**: Agent 部署文档、独立脚本与非 root 防坑加固
**Branch**: `master`

### Summary

新增 deploy/install-agent.sh、加固 RenderInstallScript root 校验、补充 NodeTokenModal 提示并完善 README.md 的 Master/Agent 双模式部署文档

### Git Commits

| Hash | Message |
|------|---------|
| `bd6becc` | feat(deploy): add standalone agent install script, root-check safeguard, and Agent deployment docs |

### Status

[OK] **Completed**


## Session 45: 节点弹窗单行一键安装命令体验优化
<!-- trellis-session: v=2 fp=c12657c225f15bf4 -->

**Date**: 2026-11-21
**Task**: 节点弹窗单行一键安装命令体验优化
**Branch**: `master`

### Summary

将 NodeTokenModal 主入口升级为单行可粘贴执行的 curl | sudo bash 命令，折叠完整脚本，消除 heredoc EOF 冲突并在 install-agent.sh 拦截占位符 Token

### Git Commits

| Hash | Message |
|------|---------|
| `1b025e6` | feat(nodes): upgrade install modal to one-liner command and harden heredoc delimiters |

### Status

[OK] **Completed**


## Session 46: 节点命名收束、双层订阅暴露控制与称呼统一
<!-- trellis-session: v=2 fp=67cc33961a1f76eb -->

**Date**: 2026-11-21
**Task**: 节点命名收束、双层订阅暴露控制与称呼统一
**Branch**: `master`

### Summary

新增 Node.DirectSubEnabled 与 Inbound.SubExposed 双层正交开关，重构所见即所得统一命名引擎与重名消歧，移除默认冗余 SubRoute，统一全站托管节点/订阅显示名称称呼并补齐 SettingsView 模板实时预览

### Git Commits

| Hash | Message |
|------|---------|
| `adc3600` | feat(nodes): add dual-layer subscription exposure controls, WYSIWYG naming engine, and UI consolidation |

### Status

[OK] **Completed**


## Session 47: Fix traffic_sync WARN spam, PANEL_HOST default loopback binding, and freedom.domainStrategy migration
<!-- trellis-session: v=2 fp=8836386ca37f4f5e -->

**Date**: 2026-11-28
**Task**: Fix traffic_sync WARN spam, PANEL_HOST default loopback binding, and freedom.domainStrategy migration
**Branch**: `master`

### Summary

Eliminated repeated traffic_sync.go:343 RemoveUser WARN logs via service.IsXrayIgnorableRemoveError and Manager.RemoveUser disabled/missing inbound short-circuit; added PANEL_HOST/-host listen binding defaulting to 127.0.0.1 with net.JoinHostPort normalization; migrated freedom domainStrategy/targetStrategy to streamSettings.sockopt.domainStrategy across XrayCompiler, Vue outbounds UI/mock, and embedded web/dist with zero warnings verified on Xray 26.10.31.

### Git Commits

| Hash | Message |
|------|---------|
| `f310956` | fix(runtime): silence traffic_sync remove warns, default PANEL_HOST to 127.0.0.1, migrate freedom sockopt |

### Status

[OK] **Completed**


## Session 48: M1 Core Security Hardening (Auth/JWT/TOTP, panel.env, Agent Limiter, Config Perms & CORS)
<!-- trellis-session: v=2 fp=e787eee2076a2cc4 -->

**Date**: 2026-11-28
**Task**: M1 Core Security Hardening (Auth/JWT/TOTP, panel.env, Agent Limiter, Config Perms & CORS)
**Branch**: `master`

### Summary

Completed Milestone 1 security hardening: added AdminUser.TokenVersion revocation with seamless session reissue, RFC 6238 monotonic TOTP anti-replay, server-held Setup2FA secret & active-2FA overwrite protection; migrated install.sh to fail-closed CSPRNG 0600 panel.env with safe inline secret upgrade migration and PANEL_INIT_PASSWORD/0600 initial-password.txt; added 120-M /api/agent/* limiter & NodeService valid-token snapshot cache; hardened Xray config.json to 0640 root:<xray-group>/0600 and .bak to 0600 via internal/pkg/fileperm; tightened CORS to strict same-origin with optional PANEL_CORS_ORIGINS.

### Git Commits

| Hash | Message |
|------|---------|
| `5fb60f8` | security(m1): harden auth JWT/TOTP, panel.env secrets, agent limiter, config perms, and CORS |

### Status

[OK] **Completed**


## Session 49: M2 Agent Install Verification, ListNodes Perf, and Release CI Gate
<!-- trellis-session: v=2 fp=985122cb970b1959 -->

**Date**: 2026-11-28
**Task**: M2 Agent Install Verification, ListNodes Perf, and Release CI Gate
**Branch**: `master`

### Summary

Completed Milestone 2: added -v/-version to cmd/agent and unified SHA-256 (mawk-safe POSIX awk), ELF64+arch, pre-stop smoke test, and backup/rollback across deploy/install-agent.sh and NodeService.RenderInstallScript; split structuralHashes + InvalidateUsers() with preloaded bounded errgroup and epoch-keyed singleflight in NodeService.ListNodes; hardened release.yml & ci.yml with dynamic tag resolution, go-version-file: go.mod, npm run typecheck, and pre-release race test gate.

### Git Commits

| Hash | Message |
|------|---------|
| `5200eca` | feat(m2): verify agent installs, optimize ListNodes caching/singleflight, gate release CI |

### Status

[OK] **Completed**


## Session 50: M1 多节点 UX 止血闭环（依赖预检、级联删节点、全节点入站与审计日志修复）
<!-- trellis-session: v=2 fp=015238de10e8e422 -->

**Date**: 2026-11-29
**Task**: M1 多节点 UX 止血闭环（依赖预检、级联删节点、全节点入站与审计日志修复）
**Branch**: `master`

### Summary

完成全站多节点 UX 三路审计，落地 M1 止血闭环：新增节点摘要与依赖预检接口、单事务级联删除并精确清理用户标签、删节点依赖弹窗、入站默认全节点平铺、NodeOpsDrawer 关联入站 Tab、远端审计日志防蒸发与独立配置提示，全套门禁通过并沉淀 Spec。

### Git Commits

| Hash | Message |
|------|---------|
| `4a5872e` | feat(multi-node): add node dependency check, cascade delete, all-node inbounds, and audit log preservation |

### Status

[OK] **Completed**


## Session 51: M2 节点工作台化与侧边栏极简收敛
<!-- trellis-session: v=2 fp=873bf07c5e486a4e -->

**Date**: 2026-11-29
**Task**: M2 节点工作台化与侧边栏极简收敛
**Branch**: `master`

### Summary

通过五路零冲突 Swarm 并行完成 M2 重构：侧边栏收敛为 6 入口并取消顶栏全局切换器、旧路由平滑重定向、统一 Master(#0) 与远端节点至 /nodes/:id 7-Tab 工作台、抽离独立 AuditLogsPanel 挂入 /settings?tab=audit、首页新增集群节点摘要卡片、拓扑页内置节点选择器并透传子组件，全套前后端门禁通过并沉淀 Spec。

### Git Commits

| Hash | Message |
|------|---------|
| `1a948e1` | feat(multi-node): unify Master and remote nodes into /nodes/:id workbench with 6-item navigation |

### Status

[OK] **Completed**


## Session 52: 远端空入站路由修复与跨节点快捷中转互联
<!-- trellis-session: v=2 fp=fa4bbe2d45d39f9c -->

**Date**: 2026-11-29
**Task**: 远端空入站路由修复与跨节点快捷中转互联
**Branch**: `master`

### Summary

根治新装 0 入站远端节点路由 rules:null 崩溃 Bug；泛化后端静态中转凭据注入支持 Remote→Remote 与 ExternalHost 及全节点缓存失效；入站接口派生透出 realityPublicKey；出站表单新增「从托管节点入站快捷导入」生成器与随机凭据/gRPC serviceName 修复，补齐入站详情公钥展示与远端拓扑中转徽章，全套门禁通过并沉淀 Spec。

### Git Commits

| Hash | Message |
|------|---------|
| `cc5b214` | feat(relay): fix empty-inbound null routing rules, enable all-node static relay, and add outbound quick import |

### Status

[OK] **Completed**


## Session 53: 文档体系更新、瘦身与历史实现复盘
<!-- trellis-session: v=2 fp=a2f4c16c39724bd9 -->

**Date**: 2026-11-30
**Task**: 文档体系更新、瘦身与历史实现复盘
**Branch**: `master`

### Summary

以源码为唯一权威来源，精简重构 .trellis/spec（15文件/2130行→12文件/411行）、AGENTS.md、README.md 与 docs/ARCHITECTURE_AND_LOGIC.md（升至 v2.9.0），删除 docs/archive/（27文件）并收口 11-19 悬空任务，完成过往实现返工复盘与人类规则解读。

### Git Commits

| Hash | Message |
|------|---------|
| `2ed43eb` | docs: slim specs, AGENTS.md, README and architecture doc; remove legacy archive |

### Status

[OK] **Completed**
