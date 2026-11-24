# OpsTool day-v20 长任务

day-v19 已审回归合入 `901fbe6`，双架构全量测试通过。两条线从该集成点派发，使用 `day-v20-follow-up-base`。每线 5 个主任务、5 个候补，合计 20 项。 [day-v19 联审](../day-v19/integration-review.md)

| Agent | 分支 | 任务单 | 整线提示词 |
| --- | --- | --- | --- |
| DeepSeek | `day-v20-deepseek` | [D1–D10](deepseek.md) | [复制 DeepSeek](prompt-deepseek.txt) |
| GLM / ZCode | `day-v20-glm` | [G1–G10](glm.md) | [复制 GLM](prompt-glm.txt) |

DeepSeek 从 UIA 通知的架构调用问题开始，引用回收、结构事件及实际投递各独立验收。GLM 重点完成 SFTP 原生覆盖两条路径和进程关窗。以用户实际入口和现有隔离证据为准。 [UIA Win32 参考夹具](../long-run-v11/uia-hwnd-reference/README.md) · [用户 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md)

## 所有权和执行

新增文件使用各线 `ui_v20_` 命名，以 [机器所有权](ownership.json) 为准。共有路由、状态、核心服务和构建由 Codex 协调。通知功能需要双架构实测和独立客户端阳性对照，引用 day-v19 的诊断时保留实际失败范围。真实桌面须明确独占授权；桌面共享或锁定时做本线候补。首项结构检查通过后继续可执行项。

## 收件

每个任务独立提交 `reports/<线路>/day-v20/<ID>/RESULT.md` 及真实原始证据。写明系统、架构、输入、实际结果、命令和退出码。以下只展示字段格式，证据路径使用本任务提交中实际文件。

```text
Status: PARTIAL
Evidence: INJECT|checks/fixture-run.log
```

```powershell
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue day-v20 -Agent DeepSeek -Task D1
pwsh -NoProfile -File D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1 -Queue day-v20 -Agent GLM -Task G1
```

逐项写真实验证层级。使用 `PARTIAL` 表示本项实测不完整，附已做部分和补测条件。各线最后独立交 `FINAL.md`，包括每项检查点 SHA、修复、实际证据和待联调问题。
