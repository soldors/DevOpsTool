# v11 · 双 Agent 五包长任务

v10 合并代码为 `437673273860a0568187622d3913a0d6b84c02d4`。`v11-ui-baseline` 在该提交上增加本轮任务文件。各 Agent 各 5 包，每包 50 轮，各 250 轮。两条线独立并行，各自按包推进。 [v10 联审](../long-run-v10/integration-review.md) · [DevTools 源码对照](../long-run-v7/devtools-reference.md)

| Agent | 工作树 | 分支 | 可复制总提示词 |
| --- | --- | --- | --- |
| DeepSeek | `D:\Codes\DevOpsTool\.cache\long-run-v11\deepseek-ui` | `v11-deepseek` | [DeepSeek 五包](prompt-deepseek.txt) |
| GLM / ZCode | `D:\Codes\DevOpsTool\.cache\long-run-v11\glm-modules` | `v11-glm` | [GLM / ZCode 五包](prompt-glm.txt) |

| 包 | Agent | 轮次 | 主题 | 上一包 | 任务单和提示词 |
| --- | --- | --- | --- | --- | --- |
| V1101 | DeepSeek | D1211–D1260 | 原生 UIA 子树与实际控件几何 | 共同基线 | [逐轮任务](V1101.md) · [单包提示词](prompt-V1101.txt) |
| V1102 | GLM / ZCode | G1211–G1260 | API 前台工作流与真实回环请求验收 | 共同基线 | [逐轮任务](V1102.md) · [单包提示词](prompt-V1102.txt) |
| V1103 | DeepSeek | D1261–D1310 | UIA 动作、焦点与读屏实验 | V1101 | [逐轮任务](V1103.md) · [单包提示词](prompt-V1103.txt) |
| V1104 | GLM / ZCode | G1261–G1310 | SSH/SFTP 原生另存为、覆盖和传输恢复 | V1102 | [逐轮任务](V1104.md) · [单包提示词](prompt-V1104.txt) |
| V1105 | DeepSeek | D1311–D1360 | SQL 中文输入、查找和模态焦点闭环 | V1103 | [逐轮任务](V1105.md) · [单包提示词](prompt-V1105.txt) |
| V1106 | GLM / ZCode | G1311–G1360 | 审计、追踪与真实剪贴板及记录回放 | V1104 | [逐轮任务](V1106.md) · [单包提示词](prompt-V1106.txt) |
| V1107 | DeepSeek | D1361–D1410 | SQL 运行中恢复、宽表定位与 CSV 实际文件 | V1105 | [逐轮任务](V1107.md) · [单包提示词](prompt-V1107.txt) |
| V1108 | GLM / ZCode | G1361–G1410 | 资产、连接表单与隔离数据重开 | V1106 | [逐轮任务](V1108.md) · [单包提示词](prompt-V1108.txt) |
| V1109 | DeepSeek | D1411–D1460 | Windows 交付矩阵、真实显示与候选包复验 | V1107 | [逐轮任务](V1109.md) · [单包提示词](prompt-V1109.txt) |
| V1110 | GLM / ZCode | G1411–G1460 | 非 SQL 真路径、关窗恢复与交付审查 | V1108 | [逐轮任务](V1110.md) · [单包提示词](prompt-V1110.txt) |

**DeepSeek 续跑**　V1101 首组已通过，可独立任务继续。见 [阶段裁决](decision-v1101.md) 和 [续跑提示词](prompt-deepseek-resume.txt)。

## 收件与同步

用户每线发送一次总提示词。单包提示词可用于指定恢复点。两条线各用自己的分支、配置和回环夹具。需要操作同一个 Windows 前台时错开时间。

- 每完成 5 轮并保存证据、台账后，运行 `pwsh -NoProfile -File .\tasks\long-run-v11\status.ps1 -Package V1101 -RequireCheckpoint`。在各自工作树里运行时使用提示词里的主项目绝对路径。
- 完成 50 轮并打 end 标签后，用 `-Package V1101 -RequireComplete` 验整包。全十包收件用 `-RequireComplete`。末包 end 应等于本线 HEAD。
- 路径、轮次、顺序、范围和分级证据齐备后，Codex 复核行为、共享接线和合并。v10 的源代码及旧证据保留原样。 [所有权与交付](contract.md)
