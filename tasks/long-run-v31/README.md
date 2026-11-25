# OpsTool v31 · 三条线各五包

从本地 `main` 的产品与验收基线 `bf5bc4961321e0f62b6f4bdccc79f4013960603c` 开始。派发标签为 `v31-baseline`。Core、DeepSeek、GLM 各 5 包、每包 50 轮，共 15 包、750 轮。同一线路按包顺序推进，三条线使用独立工作树。

[近期联审与用户 Win7 x86 手测](../day-v28-v29-final-review.md) · [Core PG15/PG16 与 race 补验](../night-v30/integration-review.md) · [交付约定](contract.md) · [文件所有权](ownership.json)

| 线路 | 工作树（相对于项目根） | 分支 | 整线提示词 |
| --- | --- | --- | --- |
| Core | `.cache/long-run-v31/core` | `v31-core` | [复制提示词](prompt-core.txt) |
| DeepSeek | `.cache/long-run-v31/deepseek-ui` | `v31-deepseek` | [复制提示词](prompt-deepseek.txt) |
| GLM / ZCode | `.cache/long-run-v31/glm-modules` | `v31-glm` | [复制提示词](prompt-glm.txt) |

| 批次 | Core | DeepSeek | GLM |
| --- | --- | --- | --- |
| 1 | [C31-01 PostgreSQL 目录、连接与分页契约](C31-01.md)<br>`C3101–C3150` | [D31-01 Windows 原生外壳、首帧与视觉对齐](D31-01.md)<br>`D3101–D3150` | [G31-01 非 SQL 五模块完整走查](G31-01.md)<br>`G3101–G3150` |
| 2 | [C31-02 SQL 分词、选区与实际方言](C31-02.md)<br>`C3151–C3200` | [D31-02 SQL 编辑工作流、查找与真实 IME](D31-02.md)<br>`D3151–D3200` | [G31-02 API 真实编辑、持久化与受保护发送](G31-02.md)<br>`G3151–G3200` |
| 3 | [C31-03 结果比较、视图与宽表性能](C31-03.md)<br>`C3201–C3250` | [D31-03 SQL 结果导航、原生导出与历史](D31-03.md)<br>`D3201–D3250` | [G31-03 SSH/SFTP 传输恢复与前台隔离驱动](G31-03.md)<br>`G3201–G3250` |
| 4 | [C31-04 CSV 原子提交、并发与磁盘故障](C31-04.md)<br>`C3251–C3300` | [D31-04 实验 UIA、读屏与 GDI 资源](D31-04.md)<br>`D3251–D3300` | [G31-04 审计、追踪、资产与持久化恢复](G31-04.md)<br>`G3251–G3300` |
| 5 | [C31-05 只读任务生命周期与 Core 终验](C31-05.md)<br>`C3301–C3350` | [D31-05 原生 SQL 候选与手测收口](D31-05.md)<br>`D3301–D3350` | [G31-05 关窗恢复、实机补验与非 SQL 候选](G31-05.md)<br>`G3301–G3350` |

## 开工与收件

三条线各复制一份整线提示词。每 5 轮交一组实际证据；每 10 轮汇总一个阶段。可在同一会话持续推进。会话结束后按已提交检查点接力。阶段缺目标机或独占前台时登记实际层级和缺项，继续本包可验证工作。

```powershell
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/long-run-v31/status.ps1"
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/long-run-v31/status.ps1" -Package C31-01 -RequireCheckpoint
pwsh -NoProfile -File "D:/Codes/DevOpsTool/tasks/long-run-v31/status.ps1" -Agent Core -RequireComplete
```

`READY` 表示台账完整且逐项状态都是 PASS。`READY_WITH_GAPS` 表示台账完整且包含实际未通过项，不能当成验收全部通过。Codex 用提交、源代码差异和实际日志裁决合并。候选及正式分发沿用用户手工流程。
