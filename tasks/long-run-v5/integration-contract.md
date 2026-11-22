# v5 文件所有权

两条线从同一个 `v5-ui-baseline` 开工。新增源码和回归用本方 `ui_v5_shell_*`、`ui_v5_sql_*` 或 `ui_v5_modules_*` 前缀。改动前核对下表，范围之外的现有文件由 Codex 合并处理。

| 所有者 | 可修改的现有文件 | 说明 |
| --- | --- | --- |
| DeepSeek | `cmd/opstool/{theme,font,icons,icon_antialias,chrome,draw,paint_shell,layout,workbench,native,hit,hover,paint_buffer,interaction,paint_sql,paint_grid,paint_inspector,result_cell}_windows.go` 与 `internal/editor/editor_windows.go` | 公共绘制、窗体、SQL 及其动作。共享输入路由文件只改公共窗口行为和 SQL 动作。 |
| GLM | `cmd/opstool/{paint_api,paint_ssh,paint_modules,paint_modules_impl,api_auth,conn_dialog,ui_v4_modules_api_nav,ui_v4_modules_metrics}_windows.go` | 其他五个模块的布局、绘制、命中和对话框呈现。既有 `ui_v4_modules_*_windows_test.go` 归此路线。 |
| Codex | 其余现有文件及跨路线改动 | 共用数据模型、非 SQL 共享动作路由、合并验收、依赖与构建。 |

各路线的改动范围也包括本方新回归与 `reports/deepseek/v5/` 或 `reports/glm/v5/`。涉及旧回归的几何断言时，所有方可按新锚点更新本方测试。共享断言变更记入交接，并保留原失败证据。

- DeepSeek 负责 SQL 页面自己的内容边距。GLM 负责非 SQL 页面各自的边距，`layout.workArea` 继续传入完整的非 SQL 客户区，合并后每页只应用一次内边距。
- 稳定接口包括 `nativePainter`、`colorToken`、`paintModule`、`paintHistoryTable`、`drawPlusGlyph`、`drawChevronIcon`、`drawSearchGlyph`、现有主题令牌和 `hitRegistry` 动作。新模块功能使用当前接口或本方局部助手。需要新增共享动作时，在 INTEGRATION 写出建议动作、触发矩形、焦点标签和语义。
- 沿用只读与目标冻结、API 秘密遮蔽、SSH 主机信任、SFTP 下载阶段、审计和已保存资产的当前行为。使用 Demo 或既有本地测试夹具验证页面。改动后核对子窗剪裁、本地输入和关闭资源。
- 每条线提交前执行 `git diff --name-only v5-ui-baseline...HEAD` 和 `git status --short`。使用本地提交与本地截图。公共模板、原型和其他路线文件由 Codex 维护。
