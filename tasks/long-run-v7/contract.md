# v7 交付与文件所有权

以仓库内保存的[用户指定 HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)、[精简验收](../long-run-v5/acceptance.md)和[界面规范](../../docs/ui-design-spec.md)校对视觉，以 [v6 集成版](../long-run-v6/integration-review.md)为行为基线。DevTools 用于核对实现思路和已有用例。保持 Go/GDI/Scintilla、只读 SQL 和用户原有操作设计。

| 所有者 | 范围 |
| --- | --- |
| DeepSeek | SQL、Scintilla、公共外壳、实验性原生无障碍。既有文件为 `cmd/opstool/{chrome,draw,font,hover,icons,icon_antialias,layout,live_catalog,native,paint_buffer,paint_grid,paint_inspector,paint_shell,paint_sql,result_cell,theme,topbar_menu,workbench,ui_followup_sql_rowcopy,ui_v6_sql_objactions,ui_v6_sql_connpicker,ui_v6_sql_find,ui_v6_a11y}_windows.go` 和 `internal/editor/editor_windows.go`，以及同领域归属测试。新文件以 `ui_v7_sql_`、`ui_v7_shell_`、`ui_v7_a11y_` 开头。 |
| GLM / ZCode | API、SSH/SFTP、追踪、审计、资产和连接表单。既有文件为 `cmd/opstool/{api_ops,api_auth,api_env,api_live,conn_dialog,live_connection,paint_api,paint_ssh,paint_modules,paint_modules_impl,ssh_ops,ssh_live,ssh_live_ui,ui_v4_modules_api_nav,ui_v4_modules_metrics,ui_v5_modules_assets,ui_followup_audit,ui_v6_modules_api_edit,ui_v6_modules_trace_audit,ui_v6_modules_assets_forms}_windows.go`，以及同领域归属测试。新文件以 `ui_v7_modules_` 开头。 |
| Codex | `app_windows.go`、`interaction_windows.go`、`main_windows.go`、`ime_windows.go`、`hit_windows.go`、`ops_windows.go`、其他核心服务与适配层、构建和依赖、跨线验收与主程序合并。 |

精确范围由 [ownership.json](ownership.json) 给出。DeepSeek 维护 `layout.workArea`、焦点登记和共享表格的既有调用契约，特别是审计和 SQL 各自的历史行行为。GLM 维护页面内部矩形与动作处理器。需要改共享状态、输入、动作、关窗或弹窗路由时，在本线文件实现可测试处理器，向 Codex 提交入口、字段、最小 diff、调用顺序、兼容性和复现步骤。保留本线结束引用，联调由 Codex 在独立工作树进行。

## 基线与运行方式

- 共同代码起点为 `3af517a`。首包从任务文档提交标记 `v7-ui-baseline` 开工。每线只在自己的 v7 工作树写入，前包的结束即下包的起点。按包先后连续推进，按真实缺项结项并继续独立轮次。
- 每包含 30 轮，开始和交付时分别建 `v7-<包ID>-start`、`v7-<包ID>-end` 标签。每 5 轮先提交实际实现、测试或证据，下一次提交写已存在的证据 SHA。各包使用六个可审查的本地检查点。
- DevTools 是只读参考。各包开工核对 [参考对照](devtools-reference.md) 并在报告记录具体源码或用例、采纳方式和适配差异。应用依赖与运行路径使用本项目现有实现，许可证或新增依赖问题交给 Codex。
- 平行运行时，使用各自的临时配置目录和预先授权的回环夹具。前台截图、原生对话框与键盘驱动错开。只读、凭据遮蔽、SSH 主机信任和下载覆盖确认均沿用现行契约。允许用合成数据或本地夹具验证，涉及真机、现网环境和外部连接时如实登记可用范围。

## 每包交付

- `PROGRESS.csv` 用 UTF-8 CSV 序列化器。表头为 `Round,Status,Commit,Evidence`，每个记录单独一行，30 个编号连续。Evidence 中的逗号应正确转义，长说明放报告。Commit 使用本包范围内可查真实提交。
- PASS 表示该轮定义的验收已通过。PARTIAL 表示实现或对应替代证据已完成而共享接线、原生窗口或真机仍待验。BLOCKED 写清条件并继续其余可做轮次。依赖 Codex 接线的用户入口用 PARTIAL，处理器直测在证据中单列。
- `FINAL.md` 列出用户可见差异、参考出处、范围、实际命令和退出码、主题/DPI/架构、环境与待验步骤。`INTEGRATION.md` 列出包起止 SHA、动作及最小接线、兼容边界和复验顺序。把截图、测量、检查记录放入该包的 `shots/` 或 `checks/`，数量以 Git 中的文件为准。
- 标配检查 `go test ./...`、`go vet ./...`、GDI 冒烟和适用的重绘/键盘探针。构建、单测、回环、原生窗口、模拟 DPI、目标真机分开记录。Win7 候选的构建与 Win7 SP1 实跑分别记录。
- 源码与证据提交到本地，二进制写入 Git 忽略目录。发送提示词与分发候选包由用户处理。两条线全部交付后，Codex 执行收件对账、共享接线、修复、联调与本地合并。
