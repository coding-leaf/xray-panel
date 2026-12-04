# Spec 参考字典

本目录存放**路径绑定的项目事实、对外契约与模块局部暗坑**（记“是什么”与“这片代码有哪些不能碰的雷区”，不写跨模块操作流水账）。

- **路由锚点（`covers:`）**：在 Spec 顶部添加 YAML frontmatter `covers:`，供 `tlx spec match` 改前确定性召回与 `unmappedAreas` 覆盖检查。
- **标脏锚点（可选 `watch:`）**：供 `tlx spec check` / `tlx spec ack` 追踪内容哈希；省略时默认沿用 `covers:`；当规范面向大量消费方（如全栈守则）时，可配 `watch: [...]` 仅锚定核心定义者/配置文件，或配 `watch: []` 声明仅路由不标脏，避免 `src/**` 告警疲劳。
- **局部暗坑（`## 暗坑与约束`）**：强绑定具体模块的踩坑经验与不变量优先写入对应 Spec，而非做成全局 Skill——改到相关路径必命中，代码变动自动标脏防腐。
- **全局横切 Spec**：如 `logging.md`、`error-handling.md` 可省略 `covers:`，不会触发误报标脏，并会在 `tlx spec match` 末尾自动列出供按需自取。
