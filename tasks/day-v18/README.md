# OpsTool day-v18 白天长任务草案

状态为 **待派发**。每线 5 个主任务、5 个候补，合计 20 项。白天优先补真正需要交互桌面或目标系统的证据。 [night-v17 收件约定](../night-v17/README.md)

| 线路 | 任务单 | 待激活的提示词 |
| --- | --- | --- |
| DeepSeek | [SQL、窗口与 Win7 真机](deepseek.md) | [DeepSeek 白天提示词](prompt-deepseek.txt) |
| GLM / ZCode | [非 SQL 正常操作与关窗](glm.md) | [GLM 白天提示词](prompt-glm.txt) |

## 收尾与派发条件

1. night-v17 DeepSeek 已提交 `17594cc`，D1–D10 结构检查通过。GLM 原交付 `2eeeb83` 需补每项证据、独立检查点和文件所有权。 [GLM 收件补修提示词](prompt-glm-closeout.txt)
2. 两条线收件后，由 Codex 核对实际变更、处理必要修复、合并与复跑测试。以实际联审结果建立 day-v18 共同标签和两条独立工作树。
3. 确认当日可用的授权桌面、Win7/Win10、IME、读屏、RDP 和回环资源。共享桌面错开，缺少条件的项目继续走候补。首项结构通过后连续执行。

day-v18 任务按 `reports/<线路>/day-v18/<ID>/RESULT.md` 每项独立归档。字段为 `Status: PASS|PARTIAL|BLOCKED` 和 `Evidence: 层级|checks/或shots/相对路径`。每线独立 `FINAL.md` 汇总实际交付、修复和待测。派发时以真实工作树、基线和收件工具命令为准。 [指定 HTML 原型](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) · [DevTools 源码参考](../long-run-v7/devtools-reference.md)
