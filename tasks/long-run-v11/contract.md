# v11 · 文件所有权与交付证据

源码起点 `437673273860a0568187622d3913a0d6b84c02d4`，派发基线 `v11-ui-baseline`。v10 已交付可被外部客户端读取的实验 UIA 窗口根。v11 在此基础上验证子节点、动作、焦点及保留默认回退。Win7 SP1、独立 Win10、真实 DPI/IME/RDP、读屏、系统剪贴板和原生对话框按实测层级分别记录。 [v10 联审](../long-run-v10/integration-review.md)

| 所有者 | 负责范围 |
| --- | --- |
| DeepSeek | 公共 GDI 壳层、SQL、Scintilla、自绘 IME 和实验 UIA。可修改本线已有代码及 `native_windows.go`、`ime_windows.go`、`main_windows.go` 的相关入口。新 Go 文件以 `ui_v11_sql_`、`ui_v11_shell_`、`ui_v11_a11y_` 启头。 |
| GLM / ZCode | API、SSH/SFTP、审计、追踪、资产和连接表单。新 Go 文件以 `ui_v11_modules_` 启头。 |
| Codex | 共享分发、数据模型、服务编排、关窗聚合、通用对话框、核心适配器、构建、依赖和代码合并。 |

以 [机器所有权](ownership.json) 注册实际路径。需要改共享文件时报告入口、动作 ID/代次及最小 diff，并在 owned 代码上完成可先验证的部分。可验证的改动经实际程序入口走通。默认 GDI 与实验 UIA 分开验证；任何自绘节点只暴露已允许的用户可见信息，动作复用现有权限和会话归属。

界面按 [用户指定 HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)、[精简验收](../long-run-v5/acceptance.md) 与 [UI 规范](../../docs/ui-design-spec.md) 校对。参考 `D:\Codes\DevTools\db_ops_studio_ui` 的实际实现，FINAL 写明引用的函数和本项目落点。保留 SQL 只读、凭据脱敏、TLS/指纹与覆盖确认。所有前台、剪贴板、文件操作在已授权的测试会话和合成数据上完成。应用自动化只针对本任务启动的测试进程及隔离工作目录。

## 五轮早检和五十轮收件

1. 先核验分支、基线与上一包 end。创建 `v11-<包ID>-start`，首包指向 `v11-ui-baseline`，后续包指向前包 end。续跑以现有 SHA 和台账为准。
2. 每五轮用一个新的证据提交。证据和代码先提交，再用真实 SHA 填台账。台账提交后执行 `pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\long-run-v11\status.ps1 -Package <包ID> -RequireCheckpoint`。报错在本组解决，然后推进下一组。
3. `reports/<线路>/v11/<包ID>/PROGRESS.csv` 使用 UTF-8 标准 CSV 四列 `Round,Status,Commit,Evidence`。每行一个带 D/G 前缀的正式轮次，五行共用一个实际证据 SHA，每包十组且顺序递进。证据路径必须在对应 SHA 已存在，报告不代替证据。
4. Evidence 写 `层级|包内路径|本轮结果`，如 `LOOPBACK|checks/G1211-G1215.md|G1214 两条回环响应均有真实请求 ID`。层级使用 `SOURCE`、`BUILD`、`INJECT`、`LOOPBACK`、`SIM_DPI`、`LOCAL` 或 `TARGET`。证据保留对应轮次、命令、退出码、时间、架构、OS/DPI 和实际观测。
5. 只有实际通过本轮要求的环境与路径才标 `PASS`。缺共享钩子、实机、权限环境或者真实前台取证时标 `PARTIAL` 并给出最短补测。无法推进的场景标 `BLOCKED`，继续独立轮次。
6. 50 行齐备后提交 `FINAL.md` 和 `INTEGRATION.md`，打 end 标签并执行 `-Package <包ID> -RequireComplete`。下一包从该 end 起。已封包的补充写在当前包交接，避免改动旧报告或补写未发生的验证。末包报告各包起止、分级、命令、证据绝对路径与候选哈希。
