# OpsTool day-v23 · DeepSeek 长任务

产品起点 `3461596`，派发标签 `day-v23-follow-up-base`。分支 `day-v23-deepseek`，工作树 `.cache/day-v23/deepseek-ui`。DeepSeek 承接 5 个主任务和 5 个候补。GLM 的 day-v22 与 Core 的 day-v20 各自在独立工作树执行。 [上轮联审](../day-v22/deepseek-review.md) · [任务书](deepseek.md) · [整线提示词](prompt-deepseek.txt)

- 首做 D1，随后完成 D2/D3 的窗口交互和 D4/D5 的联验。前台或设备暂不可用时推进隔离测试及其他可执行任务。D1 的截图改动以用户原型和已规定的字体、图标、间距为准。
- [机器所有权](ownership.json) 约束文件。D2/D3 在共享状态与交互文件的改动分别限于 SQL 会话的编辑器视图状态、SQL 资源树的键盘入口。其余共享接口交 Codex 联审。只对本次合成数据、隔离回环和测试窗口执行。独占授权且确认测试 PID/HWND/owner 后执行前台动作，截图仅采集测试对象。
- 每项独立提交 `reports/deepseek/day-v23/<ID>/RESULT.md` 和本项新证据。一行 `Status:`，一行或多行 `Evidence:`。记录实际机器、架构、命令和退出码。模型、真实子窗、前台以及独立目标机分别登记。
- 首项通过后持续执行。可执行任务处理后，独立提交 `reports/deepseek/day-v23/FINAL.md`，列结果、检查点、修复、证据和待验条件。

```powershell
pwsh -NoProfile -File "D:\Codes\DevOpsTool\tasks\night-v14\check-follow-up.ps1" -Queue day-v23 -Agent DeepSeek -Task D1
```

[用户 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md) · [DevTools 源码索引](../long-run-v7/devtools-reference.md)

[Codex 联审与复验结果](deepseek-review.md)
