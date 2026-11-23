# v6 交付与文件所有权

原型沿用用户指定 [HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) 和 [已裁决精简布局](../night-20261123/integration-review.md#codex-裁决)。主程序和已合并补修作为真实业务参考。截图只用 Demo 或授权的本地夹具。

| 所有者 | 既有文件 | 工作范围 |
| --- | --- | --- |
| DeepSeek | `cmd/opstool/{chrome,draw,font,hover,icons,icon_antialias,layout,live_catalog,native,paint_buffer,paint_grid,paint_inspector,paint_shell,paint_sql,result_cell,theme,topbar_menu,workbench,ui_followup_sql_rowcopy}_windows.go` 和 `internal/editor/editor_windows.go` | SQL、对象树、公共外壳和 UIA 最小原型。先选安全的原型启用方式，验证失败能回到原生 GDI 路径，真实读屏与键盘探针分开记录。 |
| GLM | `cmd/opstool/{api_ops,api_auth,api_env,api_live,conn_dialog,live_connection,paint_api,paint_ssh,paint_modules,paint_modules_impl,ssh_ops,ssh_live,ssh_live_ui,ui_v4_modules_api_nav,ui_v4_modules_metrics,ui_v5_modules_assets,ui_followup_audit}_windows.go` | API、SSH/SFTP、追踪、审计、资产页面及本线已有动作处理。调用既有回环夹具，保持主机密钥确认、凭据遮蔽、安全发送、只读与覆盖确认。 |
| Codex | `cmd/opstool/{app,interaction,main,ime,hit}_windows.go`、共享路由、核心存储与适配层、构建及依赖、合并 | 评审共享变更。新增共享字段或动作时，交接写明最小 diff、调用点、所有者和复现。开发线可用直接处理器测试或局部现有路由验证。 |

- DeepSeek 可新增 `ui_v6_sql_*`、`ui_v6_shell_*` 或 `ui_v6_a11y_*` 源码与专用测试，允许更新 `ui_followup_sql_rowcopy_windows_test.go` 等 SQL、标题栏和绘制的同属测试。GLM 可新增 `ui_v6_modules_*` 源码与专用测试，允许更新既有 `ui_v4_modules_*`、`ui_v5_modules_*`、`ui_night_modules_*`、`ui_followup_audit_*` 测试。两线核心测试边界以状态检查脚本为准。
- `layout.workArea` 仍是非 SQL 模块的工作区契约，公共绘制、焦点命中和历史表调用继续兼容。DeepSeek 维护 SQL 尺寸，GLM 维护非 SQL 模块局部尺寸。全局焦点输入或状态需要跨线时，交接给 Codex 集中连接。
- 两线各只有一个写入工作树。首包基准为 `v6-ui-baseline`，后包的开始提交等于本线路前包结束提交。每包创建一次 `v6-<包ID>-start` 与 `v6-<包ID>-end`，引用留作审查。历史 goal ID 作为历史记录。

## 交付

每 5 轮保留一个有实际代码、测试或复验证据的本地检查点。先提交代码和证据，再在后续提交写入证据 SHA。每包六组可区分的检查点用来分段审查。

- `reports/<线路>/v6/<包ID>/PROGRESS.csv` 用 UTF-8，列依次为 `Round,Status,Commit,Evidence`。每轮一行，编号完整，状态为 PASS、PARTIAL 或 BLOCKED。含逗号内容由 CSV 序列化器转义，禁止以追加无换行文本拼接。Commit 使用真实已存在且属于该包范围的 SHA。
- `FINAL.md` 汇总 30 轮、实际命令和退出码、机器、架构、主题、DPI 与样本。模拟状态、回环、当前系统实跑和目标实机分别记录。环境欠缺时写明哪一项待验及复现方法。
- `INTEGRATION.md` 给出包起止 SHA、文件范围、关键接口、共享接线、后续重测和边界风险。证据放在包目录的 `shots/` 或 `checks/`。
- EXE 与临时产物放 Git 忽略的目录。交付前执行 `git diff --name-status --no-renames v6-<包ID>-start...HEAD` 与 `git status --short`。
- Codex 根据十个包的起止引用与 300 轮记录核对真实范围。处于等待的环境与共享接线有明确记录即可接续后包，对依赖未达项的功能如实降级。两线都交齐后做联调、修复与合并。

标准验收包含 `go test ./...`、`go vet ./...`、GDI 冒烟和适用的重绘/键盘探针。DPI 与深浅、紧凑窗口按任务分别验证。前台截图和鼠标探针两线错开，双架构或 Win7 SDK 构建与 Win7 SP1 实跑分别记录。
