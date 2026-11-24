# OpsTool day-v26 · DeepSeek 长任务

产品基线 `ec1a6e0`，派发标签 `day-v26-follow-up-base`。工作树 `D:/Codes/DevOpsTool/.cache/day-v26/deepseek-ui`，分支 `day-v26-deepseek`。本轮包含 5 个主任务和 5 个候补。 [任务书](deepseek.md) · [整线提示词](prompt-deepseek.txt) · [文件所有权](ownership.json) · [day-v25 联审](../day-v25/deepseek-review.md)

- 优先推进结果区键盘与复制、旧行归属和真库目录三项。前台与目标机暂不可用时，保存可复跑的证据并继续可执行任务。UIA 并发复验使用 day-v25 接收器新增的结构回调时间戳。
- 从正常入口复现产品故障，交付修复与回归。每项独立提交 `RESULT.md` 和新证据。用 SOURCE、BUILD、INJECT、LOOPBACK、SIM_DPI、LOCAL、TARGET 标注证据。
- 涉及共享交互文件时只修改明确归属的 SQL 结果区操作。使用合成数据、隔离回环和本轮测试窗口。GLM 继续在自己的 day-v25 工作树执行。
- 结束时提交 `FINAL.md`，记录实际通过路径、待实机条件、检查点 SHA 与共享联调项。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue day-v26 -Agent DeepSeek -Task D1
```

[HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [界面规范](../../docs/ui-design-spec.md) · [DevTools 参考索引](../long-run-v7/devtools-reference.md)

[day-v26 联审记录](deepseek-review.md)
