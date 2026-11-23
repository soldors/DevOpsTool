# v8 · 交付与文件所有权

共同源代码基线为 `ae96c89`，任务基线为 `v8-ui-baseline`。以 [v7 联审后行为](../long-run-v7/integration-review.md) 为准。窗口和页面按 [用户指定 HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)、[精简验收](../long-run-v5/acceptance.md) 与 [UI 规范](../../docs/ui-design-spec.md) 检查。参考 DevTools 时记录适用的具体实现或测试。 [DevTools 参考图谱](../long-run-v7/devtools-reference.md)

| 所有者 | 工作边界 |
| --- | --- |
| DeepSeek | SQL、公共窗口绘制、Scintilla、自绘输入区域和实验 UIA。维护已归属的 v6/v7 文件与 `ui_v8_sql_`、`ui_v8_shell_`、`ui_v8_a11y_` 文件。 |
| GLM / ZCode | API、SSH/SFTP、追踪审计、资产与连接表单。维护已归属的 v6/v7 文件与 `ui_v8_modules_` 文件。 |
| Codex | `app_windows.go`、`interaction_windows.go`、`main_windows.go`、`ime_windows.go`、`hit_windows.go`、`ops_windows.go`、其他核心服务和适配层、构建/依赖、共享接线与集成。 |

文件权限以 [ownership.json](ownership.json) 为准。SQL 导出与 SFTP 下载共享 `ops_windows.go` 对话框入口，分别提交本线用例和接线建议。IME 与 API URL 导航共用输入路由，按控件分别给出测试契约。UIA 以可隔离的实验实现为目标，默认沿用 GDI。启用开关、共享状态和模块间事件统一接线。 `layout.workArea` 和共享行表格的调用方式继续兼容。

## 交付方式

- 各线路只在各自的 v8 工作树提交，配置使用独立临时目录，前台窗口和键盘验收两线错开。真实连接使用已有授权的回环或目标环境，保持只读、凭据遮蔽、SSH 主机信任及下载覆盖确认。产品构建仍使用本项目的依赖。
- 启动每包时建 `v8-<包ID>-start`。每五轮提交一组可复验代码、测试或证据。写台账时使用该组已存在的提交 SHA，六组 SHA 独立且按先后顺序。完成本包的代码、CSV、报告和证据后再建 `v8-<包ID>-end`，确认下一包起点等于该 SHA。
- 台账在 `reports/<线路>/v8/<包ID>/PROGRESS.csv`，UTF-8、30 轮，每轮独占一行。使用标准 CSV 写入 `Round,Status,Commit,Evidence`。每包目录归档本包的文件和报告，上一包需要补正时先记录并交 Codex 裁决。
- `FINAL.md` 记录实际用户路径、截图数、测试命令和退出码、参考出处、环境与剩余项。`INTEGRATION.md` 记录起止 SHA、变更范围、共享字段或动作的最小补丁和复验方法。证据放 `checks/` 或 `shots/`。
- 编译、注入、回环、真实原生窗口、模拟 DPI、目标真机分开记账。用户入口还需 Codex 接线或实机缺失时为 PARTIAL。截图按实际可见画面和文件计数，UIA 探针与真实 provider/读屏分别记录。
- Codex 在两条线交齐后按十个包对账、联调并合并。产物在本地 Git 忽略目录。用户负责发送提示词和发布候选包。
