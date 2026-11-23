# v14 · 文件所有权与证据交付

源码基线 `909615df141531c4aff19b095a154e4521fcbc9a`。使用 `v14-ui-baseline` 派发。v13 的主要产品路径已联审。每个包从用户实际入口取得证据，并按可达的环境推进。 [v13 联合评审](../long-run-v13/integration-review.md)

[用户指定 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md) · [精简验收](../long-run-v5/acceptance.md)

| 所有者 | 文件边界 |
| --- | --- |
| DeepSeek | 公共 Shell、Win32/GDI、Scintilla、IME、实验 UIA 和 SQL。新增实现和测试用 `ui_v14_shell_`、`ui_v14_sql_` 或 `ui_v14_a11y_`。 |
| GLM / ZCode | API、SSH/SFTP、审计与追踪、资产与连接表单。新增实现和测试用 `ui_v14_modules_`。 |
| Codex | 共享交互分发、应用状态、通用对话框、核心服务/适配器、构建依赖、最终联调和本地合并。 |

以 [机器所有权](ownership.json) 为准。每线只提交自身源码和报告。共享入口实际有缺陷时，在 INTEGRATION 附文件、动作、复现和最小 diff。以当前代码中的 `apiURLEditAt`、`apiURLKeyDown`、`downloadDialogTarget`、`cancelWindowWork` 为准。DevTools 参考仓库在 `D:\Codes\DevTools\db_ops_studio_ui`，参考提交 `8970b93`，按各包 R 编号记录读过的源码与取舍。 [DevTools 源码对照](../long-run-v7/devtools-reference.md)

## 环境与结果

仅用授权测试库、主机、桌面和隔离数据目录。保留 SQL 只读、凭据保护、TLS、SSH 指纹门禁和覆盖确认。UIA 保持实验默认关。两线使用相同交互桌面时错开操作、截图和串行探针。用独占测试会话执行系统剪贴板，写入和读取的内容限本次合成数据。候选产物本地留存，用户负责分发。

| 层级 | 可证明的范围 |
| --- | --- |
| SOURCE | 源码或现行接线核对 |
| BUILD | 已执行的构建及架构 |
| INJECT | 单测、注入或独立夹具调用的范围 |
| LOOPBACK | 本机真实协议、进程内服务器或真库回环 |
| SIM_DPI | 强制或模拟缩放 |
| LOCAL | 当前机实际桌面和运行路径 |
| TARGET | 对应任务指定的真实目标环境 |

满足当轮标准填 `PASS`。只能完成其中一部分填 `PARTIAL` 并记下补测步骤。具体阻断填 `BLOCKED` 并继续不依赖该条件的轮次。目标机未测不可用当前机候选冒烟代替，注入路径也不可当作原生对话框或读屏结果。每行写独立实际观察、结果或缺项，不用一次测试退出码推定五十轮通过。

## 检查点与验收

1. 开工先核对分支、工作树和上一包的已验收 end。首包 start 指向派发基线，后续 start 指向上一包 end。每五轮提交本组实际证据，收件需要十组递进的证据 SHA。
2. 在独立测试目录准备 `five-results.json`，内容为五项 JSON 数组。字段用 `Status`、`Evidence`。证据格式为 `层级|checks/或shots/包内相对路径|本轮实际结果`，每组至少有一项引用了该次提交新增或修改的证据。以下对象是五项中的一项，按实际结果填写。
   ```json
   {"Status":"PARTIAL","Evidence":"INJECT|checks/D2111-D2115.md|已验证独立测试目录，缺目标 Win7 SP1"}
   ```
3. 提交本组证据后运行台账生成器，追加 `Round,Status,Commit,Evidence` 且只有五行新增。提交台账后检查当前包。首五轮检查通过再进入下一组；中断后从已验收的组续写。
   ```powershell
   pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\long-run-v14\write-progress-group.ps1 -Package V1401 -Results "<五轮结果 JSON 的绝对路径>"
   pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\long-run-v14\status.ps1 -Package V1401 -RequireCheckpoint
   ```
4. 第 50 轮后提交 `FINAL.md` 和 `INTEGRATION.md`，创建 `v14-<包ID>-end`，用同脚本 `-Package <包ID> -RequireComplete` 收件，再开始后包。结束时末包 end 等于分支 HEAD，保存整线门禁输出。机器通过说明提交结构完整，实测范围以逐轮证据为准。
5. 交接独立包起止 SHA、证据分级、缺项、现行路由和复测路径。候选附源码 SHA、完整 SHA256、架构、命令退出码和真实运行系统。
