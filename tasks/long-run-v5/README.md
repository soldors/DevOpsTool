# v5 · 按附件原型精简原生界面

本轮以用户上传的 [OpsMaster HTML](../long-run-v4/reference/deepseek_html_20261121_a12ad3.html) 为页面结构和视觉基准。附件与仓库留存文件的 SHA-256 一致，均为 `66aac8dc368e8c387913c6ca600f930d20d0b46aff1afc13568d4309ace9efcf`。对照源码为 `263a27a`，包含居中启动、标题栏拖动与双击、字体平滑和图标抗锯齿。两条工作树基于同一个新增任务资料提交 `v5-ui-baseline`。

| Agent | 负责范围 | 从这里开工 | 派发 |
| --- | --- | --- | --- |
| DeepSeek | 顶栏、状态栏、公共字体与图标、SQL 两栏 | `D:\Codes\DevOpsTool\.cache\long-run-v5\deepseek-ui` | [复制完整提示词](prompt-deepseek.txt) |
| GLM / ZCode | API、SSH/SFTP、追踪、审计、资产 | `D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui` | [复制完整提示词](prompt-glm.txt) |

分别打开表中的工作目录，把对应 TXT 的全文作为一条消息发送。每条线按 [删减清单与验收](acceptance.md) 连续做完，在 [文件所有权](integration-contract.md) 内提交本地代码和报告。双方交齐后由 Codex 评审并合并。发送与发布由用户处理。
