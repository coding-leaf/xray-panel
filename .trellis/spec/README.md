# Spec 参考字典

本目录存放项目稳定事实、对外契约与模块边界（只记“是什么”，不写流程说教）。

- **高信号路径锚点**：在 Spec 顶部添加 YAML frontmatter `covers:`（仅锚定核心契约/入口，避免 `src/**` 告警疲劳），支持 `tlx spec match` 反向路由与 `tlx spec check` 标脏。
- **全局横切 Spec**：如 `logging.md`、`error-handling.md` 可省略 `covers:`，不会触发误报标脏，并会在 `tlx spec match` 末尾自动列出供按需自取。
