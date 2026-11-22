# 第 81–110 轮 · 原生界面还原

本轮围绕视觉还原、信息密度和交互状态的呈现调整原生界面。双方从同一份任务基线开工，应用代码源自 v3 集成提交 `4c6dd4f`。两条线已完成交付与本地合并。 [视觉联合评审](integration-review.md)

| Agent | 负责范围 | 工作目录 | 派发材料 |
| --- | --- | --- | --- |
| DeepSeek · D81–D110 | 公共外壳、字体与图标、SQL 工作台 | `D:\Codes\DevOpsTool\.cache\long-run-v4\deepseek-ui` | [可直接复制的提示词](prompt-deepseek.txt) · [30 轮任务单](deepseek-plan.md) |
| GLM / ZCode · G81–G110 | API、SSH/SFTP、SQL 追踪、审计、资产的页面样式 | `D:\Codes\DevOpsTool\.cache\long-run-v4\glm-ui` | [可直接复制的提示词](prompt-glm.txt) · [30 轮任务单](glm-plan.md) |

在两个 agent 窗口分别打开表中的隔离目录，把对应提示词全文作为一条消息发送。两条线都可从当下的公共绘制接口开工。中断后回到各自目录，读取本地 Git 和 `PROGRESS.md` 后继续。

1. 先读 [视觉基准与验收](visual-acceptance.md)，确认页面结构、视觉参考、字体与状态要求。
2. 按 [文件所有权与合并契约](integration-contract.md) 修改各自文件，先完成固定样本的原生截图，再核对相同条件下的差异。
3. 按 [交付报告模板](report-template.md) 提交 30 轮进度、前后截图、测量和命令结果。实机条件欠缺时注明补测方法，继续有条件完成的工作。
4. 双方交齐后由 Codex 合并，复查公共字体、图标或间距变化对其他模块的影响。测试包的发送与发布由用户处理。
