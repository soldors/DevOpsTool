# OpsTool day-v22 · 双线长任务

DeepSeek 从联审提交 `84cb187` 的产品代码开工。派发标签 `day-v22-follow-up-base`，分支 `day-v22-deepseek`，工作树 `.cache/day-v22/deepseek-ui`。本线先做原生 UIA 接收和夹具。 [DeepSeek 联审](../day-v21/deepseek-review.md) · [DeepSeek 任务书](deepseek.md) · [复制 DeepSeek 提示词](prompt-deepseek.txt)

GLM 从集成提交 `97cc80c` 的产品代码开工。派发标签 `day-v22-glm-follow-up-base`，分支 `day-v22-glm`，工作树 `.cache/day-v22/glm-modules`。本线先做驱动门禁，再做关窗、断连与审计恢复。 [GLM 联审](../day-v21/glm-review.md) · [GLM 任务书](glm.md) · [复制 GLM 提示词](prompt-glm.txt)

[GLM day-v22 联审与复验](glm-review.md)

两线各 5 个主任务、5 个候补。Core 继续 day-v20。独占前台的测试分开执行，回环和注入可并行。

## 开工与收件

- DeepSeek 先做 D1/D2 的原生接收器与夹具；GLM 首做 G1，前台暂不可用时优先完成独立的 G3/G4 及候补。
- 按 [机器所有权](ownership.json) 开发。可复用的原生夹具、启动脚本放各自的 `tasks/day-v22/drivers/<线路>/`。使用合成数据与测试窗口，前台操作需要明确独占授权以及测试 PID/HWND、owner 校验。截图只包含测试窗口。
- 每项独立提交 `reports/<线路>/day-v22/<ID>/RESULT.md` 和该项证据，用一行 `Status:` 给出实际状态，用 `Evidence: INJECT|checks/<实际文件>` 等字段列出真实证据层级。客户端接收、ABI 返回、注入、真实目标机分别登记。
- 首项检查通过后继续，完成可执行项后独立提交 `reports/<线路>/day-v22/FINAL.md`，汇总检查点、产品修复、证据及需要 Codex 联调的文件。源分支留本地。

```powershell
pwsh -NoProfile -File "D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1" -Queue day-v22 -Agent DeepSeek -Task D1
pwsh -NoProfile -File "D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1" -Queue day-v22 -Agent GLM -Task G1
```
