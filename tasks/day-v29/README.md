# OpsTool day-v29 · GLM 长任务

产品基线 `139753f`，派发标签 `day-v29-follow-up-base`。独立工作树 `D:/Codes/DevOpsTool/.cache/day-v29/glm-modules`，分支 `day-v29-glm`。 [40 项任务书](glm.md) · [整线提示词](prompt-glm.txt) · [文件所有权](ownership.json) · [day-v25 联审](../day-v25/glm-review.md)

| 批 | 任务 | 交付重点 |
| --- | --- | --- |
| 1 | G1–G5 主任务 | SFTP 截断与另存为、审计坏行、API 在飞取消、同窗关停 |
| 2 | G6–G10 主任务 | API 草稿、URL 编辑、正文响应、受保护请求、紧凑页 |
| 3 | G11–G15 主任务 | SSH 信任、终端与重连、SFTP 异步路径、键盘操作 |
| 4 | G16–G20 主任务 | 审计和追踪列表、资产保存与连接测试、非 SQL 联验 |
| 5 | G21–G25 候补 | 原生覆盖前台、路径竞争、断线、驱动隔离、特殊文件名 |
| 6 | G26–G30 候补 | API 工作稿和 HTTPS、响应边界、审计耐久、旧资产重开 |
| 7 | G31–G35 候补 | 真实 IME、只读资产、Win7、Win10/11、异 DPI 与 RDP |
| 8 | G36–G40 候补 | 剪贴板、坏配置隔离、多会话耐久、实体关窗、候选收口 |

- 每个会话做一批，首批执行 G1–G5。按实际 HEAD 新开会话续下一批；实机缺项登记后继续可执行任务。每项独立提交结果及新证据，每批末合跑全量测试、vet 和 x64/x86 构建。
- 第八批提交 `reports/glm/day-v29/FINAL.md`，对账 40 项状态、检查点、实际改动、实机缺项及需 Codex 处理的接口。DeepSeek day-v28 与 Core day-v27 继续使用各自工作树。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/night-v14/check-follow-up.ps1" -Queue day-v29 -Agent GLM -Task G1
```

[界面规范](../../docs/ui-design-spec.md) · [用户指定 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [DevTools 参考索引](../long-run-v7/devtools-reference.md)
