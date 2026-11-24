# OpsTool day-v28 · DeepSeek 长任务

产品基线 `5bdd45c`，派发标签 `day-v28-follow-up-base`。独立工作树 `D:/Codes/DevOpsTool/.cache/day-v28/deepseek-ui`，分支 `day-v28-deepseek`。 [任务书](deepseek.md) · [整线提示词](prompt-deepseek.txt) · [文件所有权](ownership.json) · [day-v26 联审](../day-v26/deepseek-review.md)

- 先做 D1–D3。用实际绘制出来的控件和正常输入入口，验证 10,000 行结果的选择、详情和复制落在同一条记录。Core day-v27 与 GLM 使用各自工作树。
- D4 使用隔离 PG16 验证实际目录服务到界面分发的整条路径。D5 先验导出快照，再在可用的专用桌面上验原生对话框。环境依赖的项记具体缺口并继续下一项。
- 每项提交 `reports/deepseek/day-v28/<ID>/RESULT.md` 及独立证据。全部处理后提交 `FINAL.md`，列各项状态、SHA、复跑和跨线接口。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue day-v28 -Agent DeepSeek -Task D1
```

[界面规范](../../docs/ui-design-spec.md) · [用户指定的 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [DevTools 源码参考](../long-run-v7/devtools-reference.md)
