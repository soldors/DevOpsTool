# v12 · 文件所有权与发布验收

产品基线 `9adbbdf64cc5a532568c3bb4a609cc6591a4ceed`，派发基线 `v12-ui-baseline`。v11 已打通 UIA 子树和导航、运行、停止的跨进程动作，也已接入 SQL、API 与 SSH/SFTP 的真实回环路径。v12 聚焦实际桌面、系统输入与对话框、读屏及目标 Windows。 [v11 当前状态](../long-run-v11/integration-review.md)

| 所有者 | 保护范围 |
| --- | --- |
| DeepSeek | 原生 GDI 壳层、SQL、Scintilla、IME、实验 UIA。可修改已有这条线的 GDI/窗口入口和 v11 UIA Go/汇编。新增 Go 或必要的原生 ABI 汇编文件用 `ui_v12_sql_`、`ui_v12_shell_` 或 `ui_v12_a11y_` 起头。 |
| GLM / ZCode | API、SSH/SFTP、审计、追踪、资产及连接表单。新增文件用 `ui_v12_modules_` 起头。应用动作经过已有入口，没有目标前台时分列回环和注入。 |
| Codex | 通用交互分发、共享状态、服务编排、核心适配器、构建脚本、依赖、共享接线与最终合并。 |

按 [机器所有权](ownership.json) 核验路径。共享改动用 INTEGRATION 写实际调用点、最小 diff 和复验。如果两个 Agent 共用同一个 Windows 桌面，请错开前台输入、剪贴板、截图和重绘探针。仅在已授权的测试实例与合成数据上操作。

按 [用户 HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)、[精简验收](../long-run-v5/acceptance.md) 与 [UI 规范](../../docs/ui-design-spec.md) 还原界面。DevTools `D:\Codes\DevTools\db_ops_studio_ui` 源码已核对为 `8970b93`，逐包参考已有源码对照。权限使用既有只读 SQL、凭据保护、主机指纹和覆盖确认。实验 UIA 保持默认关闭。

## 逐组和整包证据

1. 首包的 `v12-<包ID>-start` 等于共同任务基线。其他包 start 等于上包 end。续跑从最后已通过的五轮检查点继续。
2. 每五轮一个真实证据提交，按历史递进。每组至少有一个被台账引用的证据文件，由该组 SHA 新增或修改。记录命令、退出码、OS、架构和观测结果。先提交证据，再用该 SHA 写入台账并提交。第一组跑 `-RequireCheckpoint` 确认流程，之后每组复跑。
3. 在 `reports/<线路>/v12/<包ID>/PROGRESS.csv` 用 UTF-8 标准 CSV 写固定列 `Round,Status,Commit,Evidence`，逐行写完整 D/G 编号。每包 50 行、10 个独立 SHA。
4. Evidence 写 `层级|包内证据路径|本轮结果`，例如 `LOOPBACK|checks/G1461-G1465.md|G1464 受控 HTTP TLS 回环收到合成请求`。层级为 `SOURCE`、`BUILD`、`INJECT`、`LOOPBACK`、`SIM_DPI`、`LOCAL`、`TARGET`。截图只取测试程序或测试桌面范围。
5. 只有实际达到任务要求的验证层级才标 `PASS`。缺前台、独立 Win7/10、真实缩放、读屏或接线时，按 `PARTIAL` 记录已经验证的部分与补测步骤，完全无法推进的单轮标 `BLOCKED` 后继续独立项。独立测试程序的结果与实际 OpsTool 的结果分别注明。
6. 50 行和报告齐备后建 `v12-<包ID>-end`，运行 `-Package <包ID> -RequireComplete`，再进入下包。末包 end 与分支 HEAD 相同。最终报告列出各包 SHA、分级、可复验证据的绝对路径、候选哈希和发布阻塞。候选产物留本地，用户负责分发。
