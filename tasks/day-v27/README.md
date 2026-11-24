# OpsTool day-v27 · Core 长任务

产品基线 `623cdc9`，派发标签 `day-v27-core-follow-up-base`。工作树 `D:/Codes/DevOpsTool/.cache/day-v27/core`，分支 `day-v27-core`。Core 承接 5 个主任务和 5 个候补。 [任务书](core.md) · [整线提示词](prompt-core.txt) · [文件所有权](ownership.json) · [day-v20 联审](../day-v20/core-review.md)

- 先做 C1 短行边界、C2 CSV 提交前落盘、C3 SQL 分词边界。每项交付真实入口的修复与回归。跨层缺陷留可执行复现和最小建议给 Codex。
- 每项独立提交 `RESULT.md` 和本项新证据。构建、合成数据、回环真库和磁盘读回分别记录。工具链缺项记录实际尝试和补验方式。
- 验收复用本地临时目录、隔离 PG16 和现有调度器。最后提交 `FINAL.md`，列每项检查点、实际修复、原始证据、测试退出码与待联调内容。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue day-v27 -Agent Core -Task C1
```

[开发文档](../../docs/development.md) · [DevTools 参考索引](../long-run-v7/devtools-reference.md)

[Core day-v27 联审与 C9 复跑结果](core-review.md)
