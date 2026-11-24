# OpsTool day-v28 · DeepSeek 长任务

产品基线 `5bdd45c`，40 项派发标签 `day-v28-expanded-base`。独立工作树 `D:/Codes/DevOpsTool/.cache/day-v28/deepseek-ui`，分支 `day-v28-deepseek`。 [任务书](deepseek.md) · [整线提示词](prompt-deepseek.txt) · [文件所有权](ownership.json) · [day-v26 联审](../day-v26/deepseek-review.md)

[D6–D10 续跑提示词](prompt-deepseek-resume.txt) 记录首批检查点、两个联审补修和剩余批次顺序。

- **D1–D20 是主任务。** D1–D5 保留原版内容，先完成结果区、隔离 PG16 目录和导出；接着完成 SQL 历史、编辑器、原生窗口、绘制与 UIA。Core day-v27 与 GLM 使用各自工作树。
- **D21–D40 是候补。** 主任务遇到目标环境依赖时可切到独立候补。主任务走通后继续候补，集中完成异常、性能、目标机复跑和候选交接。
- 每 5 项整理一组链接到已提交的证据。每项提交独立的 `RESULT.md` 和证据。最终在 `reports/deepseek/day-v28/FINAL.md` 对账全部 40 项，并给出实际修复、SHA、复跑和跨线接口。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue day-v28 -Agent DeepSeek -Task D1
```

[界面规范](../../docs/ui-design-spec.md) · [用户指定的 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [DevTools 源码参考](../long-run-v7/devtools-reference.md)
