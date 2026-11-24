# OpsTool day-v24 · DeepSeek 长任务

产品基线 `77047bd`，分派起点为标签 `day-v24-follow-up-base`。DeepSeek 使用 `D:/Codes/DevOpsTool/.cache/day-v24/deepseek-ui` 和分支 `day-v24-deepseek`，承担 5 个主任务、5 个候补。GLM 和 Core 继续使用各自工作树。 [任务书](deepseek.md) · [整线提示词](prompt-deepseek.txt) · [机器所有权](ownership.json) · [day-v23 联审](../day-v23/deepseek-review.md)

- 优先做 D1、D3、D4。没有独占桌面时，D1/D2 先跑原生离屏夹具和可跑的注入层，再推进 D3/D4/D7/D10。仅在相关条件具备后回补原生对话框、输入法和目标系统，记录实际未完路径。
- 产品改动从正常入口复现，保存修前失败和修后通过。已有证据用于对照。每项独立提交 RESULT.md 和本项新证据。证据层级用 SOURCE、BUILD、INJECT、LOOPBACK、SIM_DPI、LOCAL、TARGET 标记。
- 收尾提交 FINAL.md，按 ID 给检查点 SHA、复现和证据路径、待实机步骤，以及给 Codex 的共享改动建议。候选产物和报告留本地。

```powershell
pwsh -NoProfile -File "D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1" -Queue day-v24 -Agent DeepSeek -Task D1
```

[HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md) · [DevTools 参考索引](../long-run-v7/devtools-reference.md)

[Codex 联审与复验结果](deepseek-review.md)
