# OpsTool day-v22 · DeepSeek 单线长任务

DeepSeek 从联审提交 `84cb187` 的产品代码开工。派发标签 `day-v22-follow-up-base`，分支 `day-v22-deepseek`，工作树 `.cache/day-v22/deepseek-ui`。设 5 个主任务和 5 个候补。GLM 保留 day-v21 队列，Core 保留 day-v20 队列。 [DeepSeek 联审](../day-v21/deepseek-review.md) · [任务书](deepseek.md) · [复制整线提示词](prompt-deepseek.txt)

## 开工与收件

- 先做 D1/D2 的原生接收器与夹具。等待真实前台或设备时可推进 D4、D5 的隔离测试和本线候补。保留两架构事件、触发和状态变化证据。
- 按 [机器所有权](ownership.json) 开发。可复用的原生夹具、启动脚本放 `tasks/day-v22/drivers/deepseek/`。使用合成数据与测试窗口，前台操作需要明确独占授权以及测试 PID/HWND、owner 校验。截图只包含测试窗口。
- 每项独立提交 `reports/deepseek/day-v22/<ID>/RESULT.md` 和该项证据，用一行 `Status:` 给出实际状态，用 `Evidence: INJECT|checks/<实际文件>` 等字段列出真实证据层级。客户端接收、ABI 返回、注入、真实目标机分别登记。
- 首项检查通过后继续，完成可执行项后独立提交 `reports/deepseek/day-v22/FINAL.md`，汇总检查点、产品修复、证据及需要 Codex 联调的文件。源分支留本地。

```powershell
pwsh -NoProfile -File "D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1" -Queue day-v22 -Agent DeepSeek -Task D1
```
