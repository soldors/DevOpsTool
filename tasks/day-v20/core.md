# Core · day-v20 核心数据开发线

工作树 `D:\Codes\DevOpsTool\.cache\day-v20\core`，分支 `day-v20-core`，基线标签 `day-v20-core-follow-up-base`。面向 SQL 的结果精度、视图行序、语句定位和 CSV 文件交付。先完成 C1，从一个已复现的产品缺陷开始。 [派发与收件](README.md) · [机器所有权](ownership.json) · [DevTools 源码对照](../long-run-v7/devtools-reference.md)

## 5 个主任务

| ID | 交付 | 开发与验收 |
| --- | --- | --- |
| C1 | 大整数和高精度小数精确排序与筛选 | 从 DeepSeek D9 的两个反例开始：`9007199254740993 > 9007199254740992`、`0.10000000000000001 > 0.1`。在 `CompareCells` 和 `MatchCell` 复用精确数值语义，复测升降序、等值/范围筛选、科学计数、负数、NULL 和相同数值的不同表示。明确支持的类型及现有回退，覆盖普通浮点值、非数值输入与比较一致性，保留原值字节。提交修复前失败与修复后通过的日志。 |
| C2 | 结果视图分页边界与稳定行身份 | 复现 `View.Page` 非零 offset 配合超大 limit 时的整数溢出风险，修复并验证 x86/x64。通过 `Sort → Filter → Page → Rows` 断言重复值稳定、筛选缩减、空页/末页、`RowID` 与原始行号一一对应，避免动到快照内容。对数据及视图状态差异给出小型可复跑夹具。 |
| C3 | SQL 选区字节边界和语句定位 | 通过 `sqltext.Locate` 复现端点落在中文或补充平面字符内部时的行为，收敛到有效 UTF-8 边界，记录确定的端点规则。覆盖反向/越界参数按当前契约处理、空白和注释选区、带分号的字符串、dollar quote 和嵌套注释。返回文本须等于原始字节切片并保持既有 F5/Ctrl+Enter 的单次语句定位语义。 |
| C4 | CSV 冻结行序与列投影 | 在 `export.Service.Start` 用可控同步点验证异步任务接收的 `Order`/`Columns` 是否受调用方后续修改影响，修复可复现的别名问题。保留不可变快照本体的现有契约，明确 nil、显式空切片、非法下标、重复行与指定列顺序。把 C2 的原始行索引接入真实临时文件，验证导出与视图顺序一致、字节数/行数相符且查询未重跑。 |
| C5 | CSV 文件提交、取消与失败恢复 | 走 `Start`、`StartSync` 和现有 `replaceFile` 注入点，控制取消、超时、重命名失败和成功覆盖的时序。验证原文件哈希、`.part` 清理、每个 TransferID 单一终态以及失败后立即重试。区分临界点之前收到取消与文件已经提交，实测后仅修复复现的问题。Windows 成功替换记录真实文件证据。 |

## 5 个候补

| ID | 交付 | 开发与验收 |
| --- | --- | --- |
| C6 | 万行宽表排序与筛选性能 | 固定合成数据、列数、类型和输入顺序，记录 C1 前后耗时与分配；保留相邻大整数、NULL、同值以及末页位次的断言。有明确热点时做小范围优化并复测，保留可重跑基准。 |
| C7 | PostgreSQL 类型到 CSV 的回环对照 | 用隔离 PG 回环或现有嵌入式夹具核实 BIGINT、NUMERIC 的字段类型和文本映射，比对数据库得到的原值、本地 sort/filter 和 CSV。复跑 `TestLiveLoopbackWideAndRetry`、`TestLiveLoopbackCSVConsistency` 并说明它们实际覆盖的范围。需要改适配器时给 Codex 单独复现。 |
| C8 | 非有限数值与排序回退一致性 | 复核 NaN、Inf、空文本、无效数字与正常值混合时的三元顺序、反对称性和等值关系。避免沿用 NaN 与所有数值相等的结果。兼容要求涉及行为调整时记录数据类型与实际影响，有可验证排序缺陷才改。 |
| C9 | 导出争用、关闭与任务隔离 | 在隔离目录对相同目标和不同目标发起多个任务，使用可控提交时序验证归属、临时文件与关闭后的终态。若发现同目标竞争会破坏完整文件，附复现并按现有覆盖契约作最小修复。 |
| C10 | CSV 文本互操作 | 用独立 CSV 读取器对照 BOM、字段引号、逗号、嵌入 CR/LF、中文和头行。写明 NULL 与空串在 CSV 中的既有表达，核对公式保护与负数原值。遇到序列化错误给出原始字节、读回差异及最小修复。 |

## 交叉项与验收

- 生产改动范围为 `internal/core/result`、`internal/core/export`、`internal/core/sqltext` 下的直接 Go 文件；原始证据放 `reports/core/day-v20/`。保留公共接口与快照字段形状。窗口、原生对话框、公共路由、PostgreSQL 适配器、SQL 执行权限和其他模块由既有线路或 Codex 负责。
- D9 的基线证据在 `D:\Codes\DevOpsTool\.cache\day-v20\deepseek-ui\reports\deepseek\day-v20\D9\RESULT.md`，提交 `34ba3d8` 可读。其 UI 复现测试当前以旧错误为预期。C1 交接时注明 `TestD20SharedCompareBigIntPrecisionRepro` 需在联审时更新为正确预期。Core 在核心服务中新增结果正确的回归，D9 与最终 UI 复验由 Codex 对齐。
- 查看 DevTools `db_ops_studio_ui`（当前参考 `8970b93`）的 `internal/exportio/exportio.go`、可见行索引与 `internal/modules/sql_query/script_exec.go`。记录实际参考函数和采用点，结果语义以 OpsTool 当前入口为准。
- 首项过机检后继续推进。复现不足时记录证据缺口，推进可执行任务。运行三个包的定向测试和现有全量守门，记录各次结果与架构。以回环、注入、构建及当前机实跑的实际层级交付，验收无需占用前台桌面。用合成数据和临时目录完成工作。
- 每项独立提交 `reports/core/day-v20/<ID>/RESULT.md` 和所引证据。机器字段和运行命令见派发说明。末尾单独交 `reports/core/day-v20/FINAL.md`，汇总检查点、修复、命令退出码、证据、环境缺口与 Codex 联调项。
