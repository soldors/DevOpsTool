# 文件所有权与合并契约

两条线在各自隔离工作树开发。所有权按具体文件划定。新增绘制和测试文件按归属使用 `ui_v4_shell_*`、`ui_v4_sql_*` 或 `ui_v4_modules_*`，名称以实际用途结束。报告分别写入 `reports/deepseek/v4/` 和 `reports/glm/v4/`。

| 所有者 | 可改源文件 | 责任边界 |
| --- | --- | --- |
| DeepSeek | `cmd/opstool/{theme,font,icons,chrome,draw,paint_shell,layout,workbench,native,hit,hover,paint_buffer,paint_probe,interaction}_windows.go`，`cmd/opstool/{paint_sql,paint_grid,paint_inspector,live_catalog}_windows.go`，`internal/editor/editor_windows.go` | 公共样式、窗口布局、SQL 绘制、全局焦点与命中。允许修改现有文件中的视觉或布局部分，保留模块状态、原生窗口投递、参数和操作契约 |
| GLM | `cmd/opstool/{paint_api,paint_ssh,paint_modules,paint_modules_impl,api_auth,conn_dialog}_windows.go` | API、SSH/SFTP、追踪、审计和资产区，以及认证／连接对话框的样式、区域和命中登记。认证与连接文件只改呈现、排版和既有动作的焦点登记 |
| Codex | 公共输入或数据模型变更、构建与依赖、设计裁决、双方合并 | 处理跨线需求，复跑原生验收。双方以报告提交跨线建议，使用已存在的应用接口完成各自分支 |

两条线都可新增本方专用的聚焦回归测试。列表以外的现有路径，包括共享测试、`app_windows.go`、`main_windows.go`、`ime_windows.go`、`internal/core/`、`internal/adapters/`、`internal/winruntime/`、`scripts/` 和依赖文件，由 Codex 裁决。

- GLM 以 v3 已有的 `nativePainter`、`colorToken`、逻辑尺寸、`hitRegistry`、`moduleContext` 和动作 ID 完成样式。模块新增的状态布局优先派生于既有模型，GLM 无需等待 DeepSeek 的新接口。
- DeepSeek 可改公共绘制实现。已有的主题令牌与 painter 字段、行为和参数继续服务其他模块。现有的 `layout.workArea`、`paintModule` 调用、`paintHistoryTable`、`moduleContext`、共享按钮和徽标入口保持兼容。
- `drawSearchField`、`condU32`、`drawCheckbox`、`condI32` 保留现有入口。对话框、生产状态、状态栏文字和控件动作 ID 在所属绘制文件中由同一矩形生成视觉区与命中区。
- 防闪烁路径包含双缓冲、Scintilla 子窗裁剪和避免无效悬停重绘。改动后复查原生 GDI，记录窗口、控件和资源句柄的实际行为。
- 视觉工作沿用 v3 业务和存量数据。SQL 只读、认证遮蔽、HTTPS 与 SSH 主机指纹策略、SFTP 下载覆盖/取消、审计归属保持原语义。截图用 Demo 或已授权回环环境。
- 若模块需要新共用图标、动作、焦点能力或数据字段，记录所需行为、调用位置和复现。可先用现有等价入口完成独立样式。出现不可解决的跨线问题时，记录阻塞范围并继续其余工作。

双方收尾时核对 `git diff --name-only <任务基线>...HEAD` 和 `git status --short`，列出所有超出约定的需求，保持工作树干净。Codex 核验两边引用同一任务基线，先复查 DeepSeek 的共享原语与 SQL，再接入 GLM 页面并重测全部六个导航模块、两个主题、紧凑布局及两架构构建。
