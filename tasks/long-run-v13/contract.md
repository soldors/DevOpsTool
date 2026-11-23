# v13 · 文件所有权与实机候选验收

源码基线 `68f32bdb2e43cb6748b5e9fa2fe2560e8a30804b`。v12 当前机冒烟、回环和 UIA 外部调用已经通过，v13 以真实目标环境、正式使用路径和可交付候选为重点。界面按 [用户指定 HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html)、[精简验收](../long-run-v5/acceptance.md) 和 [UI 规范](../../docs/ui-design-spec.md)。 [v12 联审](../long-run-v12/integration-review.md)

| 所有者 | 主要边界 |
| --- | --- |
| DeepSeek | 公共 Shell、Win32 消息和 GDI、IME、Scintilla、SQL 及实验 UIA。相关现有入口和 ABI 汇编可在范围内维护，新增命名为 `ui_v13_sql_`、`ui_v13_shell_` 或 `ui_v13_a11y_`。 |
| GLM / ZCode | API、SSH/SFTP、审计和追踪、资产和连接表单。新增命名为 `ui_v13_modules_`。 |
| Codex | 共享交互分发、应用状态、通用对话框、核心服务/适配器、构建依赖、联调与发布前整体验收。 |

以 [机器所有权](ownership.json) 为准。共享改动在 INTEGRATION 给入口、动作 ID、实际问题、最小 diff 与验收步骤。DevTools `D:\Codes\DevTools\db_ops_studio_ui` 的参考提交为 `8970b93`，按包引用本地源码位置。实验 UIA 默认关闭。真实应用只用经授权的库和主机，保留 SQL 只读、凭据保护、TLS、SSH 指纹和覆盖确认。两线共用桌面时错开截图、输入、剪贴板和串行窗口探针。候选产物留本地，用户负责分发。

## 检查点

1. 在本线工作树核对分支。首包 `v13-<包ID>-start` 指向 `v13-ui-baseline`，续包指向上一包 end。每五轮先提交实际代码与证据，保留十组独立递进 SHA。
2. 用 UTF-8 写 `reports/<线路>/v13/<包ID>/PROGRESS.csv`，列为 `Round,Status,Commit,Evidence`，每轮一个完整 D/G 编号。Evidence 是 `层级|checks/或shots/包内路径|实测结果`，例如 `LOCAL|checks/D1711-D1715.md|D1712 当前 Win11 工作区与 DPI 已采集`。每组证据提交至少新增或修改一份该组引用的证据文件。
3. `SOURCE` 表示源码，`BUILD` 表示编译，`INJECT` 表示单测/注入，`LOOPBACK` 表示真实测试协议，`SIM_DPI` 表示模拟缩放，`LOCAL` 表示当前机实际窗口，`TARGET` 表示目标机。只有实测达成对应要求才标 `PASS`。环境缺失或接线未就绪标 `PARTIAL` 并记录补测步骤，具体无法推进的轮次标 `BLOCKED` 后继续独立项。
4. 每组台账提交后执行 `pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\long-run-v13\status.ps1 -Package <包ID> -RequireCheckpoint`，先解决收件错误再继续。50 行齐备后提交 `FINAL.md`、`INTEGRATION.md`，建 end 标签后用 `-Package <包ID> -RequireComplete`。最终 end 等于分支 HEAD。
5. 交接标准版/Win7 各自的构建源码 SHA、候选 SHA256、实际命令和系统。当前 Win11 冒烟的候选与真实 Win7 SP1/独立 Win10 的实跑结果分别报告。

## 台账生成

可在独立测试目录准备一份 JSON 文件，顶层数组包含当前五轮各一项，按顺序写入 `Status` 和 `Evidence`。示例中的一条如下，同组要填写五条实际结果。

```json
{"Status":"PARTIAL","Evidence":"INJECT|checks/D1711-D1715.md|当前机注入已过，独立 Win7 尚待实机"}
```

提交本组证据后，执行 `pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\long-run-v13\write-progress-group.ps1 -Package V1301 -Results <五轮结果.json>`。生成器按当前包的起点与已有台账填轮次，以当前工作树 HEAD 填证据 SHA。提交台账再执行早检。
