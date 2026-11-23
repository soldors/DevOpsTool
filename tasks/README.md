# OpsTool 十轮开发任务

当前双 Agent 长任务是 [v8 五包连续开发](long-run-v8/README.md)，DeepSeek D561–D710 与 GLM G561–G710 各 150 轮。历史交付见 [v7 联审](long-run-v7/integration-review.md)、[v6 联审](long-run-v6/integration-review.md) 和 [v4 原生界面还原](long-run-v4/README.md)。[第 51–80 轮](long-run-v3/README.md)、[第 21–50 轮](long-run-v2/README.md) 与 [首批各 20 轮](long-run/README.md) 保留任务和评审记录。本页保留初始交付里程碑和验收编号。

每轮任务单可独立交给一个 agent。第 01 至 07 轮交付 PostgreSQL 只读 SQL 工作流。第 08、09 轮分别交付 API 和 SSH。第 10 轮联调和验收。功能行为以 [开发文档](../docs/development.md) 为准，界面以 [设计规范](../docs/ui-design-spec.md) 为准。进入任务前先读根目录 [AGENT.md](../AGENT.md)。

DeepSeek 与 GLM 的开发边界、首批任务和合并顺序见 [双 agent 并行开发](parallel-development.md)。GLM 可提前实施第 03 轮的独立存储部分，连接资产整轮验收仍依赖第 02 轮。

## 任务台账

| 轮次 | 任务 | 前置 | 当前状态 |
| --- | --- | --- | --- |
| 01 | [GDI 工作台与主题](01-gdi-workbench.md) | 已验证的桌面 Demo | 待派发 |
| 02 | [对象浏览器与查询会话](02-sql-workspace.md) | 01 | 待派发 |
| 03 | [连接资产与凭据存储](03-connection-assets.md) | 02 | 待派发 |
| 04 | [PostgreSQL 接入与元数据](04-postgres-catalog.md) | 03 | 待派发 |
| 05 | [只读 SQL 执行与任务生命周期](05-sql-execution.md) | 04 | 待派发 |
| 06 | [结果表格与 CSV 导出](06-results-and-csv.md) | 05 | 待派发 |
| 07 | [本地历史、审计与 SQL 试用包](07-history-audit-preview.md) | 06 | 待派发 |
| 08 | [API 调试与请求集合](08-api-workbench.md) | 07 | 待派发 |
| 09 | [SSH 会话与 SFTP 文件浏览](09-ssh-sftp.md) | 07 | 待派发 |
| 10 | [跨系统验收与发布包](10-release-validation.md) | 07、08、09 | 待派发 |

第 07 轮结束时可交付首个只读 SQL 试用包。第 08、09 轮可以在各自独立的工作目录并行开发。两轮可能共用窗口导航、配置和审计入口，共享部分由协调者按顺序合并。多数据库驱动和服务端 SQL 追踪作为后续独立迭代。

## 派发和验收

1. 发给执行 agent 当前轮次文件的绝对路径、工作目录、已通过的前置轮次，以及本轮可使用的测试环境。由执行 agent 阅读任务单和关联规范，再实施本轮范围。
2. 派发后在台账记录状态、执行 agent、任务编号或工作目录。状态可用「待派发」「进行中」「待验收」「已验收」「阻塞」。若另有只读核查，记录为本轮验收备注。
3. 执行 agent 回报改动文件、验收项和证据、复现命令，以及需要实机或外部资源验证的事项。待测事项注明具体环境和阻塞点。
4. 协调者检查结果并更新台账。编译、冒烟、模拟交互、真实连接及各 Windows 版本的实测分别记录。实际功能未完成的依赖保持待验收或阻塞。

### 可直接派发的指令

> 在给定工作目录完成任务单指定的轮次。先读 AGENT.md 和该轮任务单，确认前置交付与现有代码，再实现本轮范围。默认保留当前 GDI 和 Scintilla 路径。按本轮验收项进行验证，回报改动文件、实际运行的命令、通过的验收项和仍需人工验证的事项。使用明确授权的测试库、API 或主机完成真实连接测试。
