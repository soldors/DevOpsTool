# v10 · 交付、文件所有权与实机边界

产品起点 `0d3570fb6fd6a4a4df8e01ea3e6c9f55bf99b0a9`，任务起点 `v10-ui-baseline`。v9 的 SQL 标签、CSV 进度和取消、IME 编码校验，以及已接通的 URL、SFTP 和审计路径均可直接走查。界面继续按 [用户原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)、[精简验收](../long-run-v5/acceptance.md) 和 [UI 规范](../../docs/ui-design-spec.md)。本轮优先消除实际路径和证据缺口。

| 所有者 | 允许范围 |
| --- | --- |
| DeepSeek | 原生窗口、SQL 页面、Scintilla、IME 消息入口与实验 UIA。`native_windows.go`、`ime_windows.go`、`main_windows.go` 由 DeepSeek 独占本轮相关改动。UIA 实验入口可在这条线真正挂载。新文件使用 `ui_v10_sql_`、`ui_v10_shell_` 或 `ui_v10_a11y_`。 |
| GLM / ZCode | API、SSH/SFTP、审计、SQL 追踪、资产及连接表单。新文件使用 `ui_v10_modules_`。资产/连接按既有资产 ID 管理。 |
| Codex | `interaction_windows.go`、`app_windows.go`、`hit_windows.go`、`ops_windows.go`、`live_windows.go`、通用对话框、关窗聚合、核心服务及适配层，以及脚本、依赖、规范和两线合并。 |

以 [ownership.json](ownership.json) 的文件范围为准。窗口分发与基础 IME 归 DeepSeek，模块级编辑语义归所在模块。涉及共享路由时，在本包 INTEGRATION 写实际调用点、动作 ID/字段、期望语义、最小 diff 与可以从程序入口复测的用例。共享接线缺失的用户路径标 PARTIAL，主线直接可修的入口要完成真实接入。

UIA 采用独立实验开关，默认仍走现有 GDI。DLL 探针、模型遍历与 Windows UIA 客户端访问是三类不同验收。DeepSeek 仅开放已定的导航和 SQL 控件，默认启用与扩大覆盖交给 Codex。两条线各用独立临时用户数据、授权回环或已有授权目标。前台、剪贴板和真实桌面输入要分时，保持 SQL 只读、凭据保护、SSH 指纹校验和文件覆盖确认。用户负责发送提示词和发布。

## 每包 50 轮的交付

1. 开始前核验分支、`v10-ui-baseline` 与源基线祖先、工作区及前包 end。当包 tag 为 `v10-<包ID>-start`，首包等于任务基线，后续包等于前包 end。续跑保留已有提交和标签。
2. 按 5 轮一组签入十个独立真实证据提交，提交间按顺序递进。每组先提交实现、回归或检查记录，再把实际 SHA 填入台账。报告和台账可单独提交。已结束的包如有补充，记入当前包 INTEGRATION，保持原包报告及标签的边界。
3. 在 `reports/<deepseek|glm>/v10/<包ID>/` 存放 `PROGRESS.csv`、`FINAL.md`、`INTEGRATION.md`、`checks/`，有有效截图时加 `shots/`。CSV 使用 UTF-8 标准序列化、固定四列 `Round,Status,Commit,Evidence`。有序写入 50 个单轮编号，包括 D 或 G 前缀。每轮引用该组真实 SHA。
4. Evidence 格式为 `层级|包内证据相对路径|本轮结果`，例如 `LOOPBACK|checks/G961-G965.md|G961 双回环请求的实际归属与计数`。路径在引用 SHA 中应存在，证据文件按轮次注明命令、退出码、当前源码 SHA、用例/输出和环境。可用 `SOURCE`、`BUILD`、`INJECT`、`LOOPBACK`、`SIM_DPI`、`LOCAL`、`TARGET`，分别表示源码核对、编译、注入/单测、真实本机协议、模拟缩放、当前机实际桌面、独立目标环境。缺项写最短补测路径。日志、配置、截图使用合成数据或已脱敏内容。
5. `PASS` 要求该轮要求的层级全部满足。真实 IME、剪贴板、原生另存为、读屏、目标 OS 或系统缩放只用该环境取得的证据判定。`PARTIAL` 记录已做子项和明确缺项，`BLOCKED` 记录无法推进的条件及复现。两类都允许完成独立轮次。
6. 报告和证据到位后创建 `v10-<包ID>-end`。在主项目运行 `pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\long-run-v10\status.ps1 -Package <包ID> -RequireComplete`，通过后进入下一包。最终 end 必须是本线 HEAD。根项目与其他 Agent 工作树由 Codex 管理。
