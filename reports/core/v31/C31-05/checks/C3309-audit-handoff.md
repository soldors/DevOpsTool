# C3309 · 固定样本审计投影与跨线交接

## 已验证投影

`TestAuditCountMatchesExecution` 使用固定成功、失败、取消三类执行事件，核对 3 条 SQL 审计记录：

- `RefID` 与真实 RunID 一一对应；`SessionID` 保持 `s1`。
- 成功记录 `State=succeeded`、`Counts[rows]=50`；失败记录保留 `ErrorKind`；取消记录为 `canceled`。
- `Source=local`；快照 `ReadRows`、`Truncated`、`Elapsed` 进入 Counts/Duration。
- 非终态由 `RecordForRun` 拒绝；重复终态由 Store 的 `RecordOnce` 去重。

`TestQueryFilters` 复跑模块、状态、错误种类、资产、环境、时间窗、耗时、自由文本、来源和组合筛选。

## 跨线缺陷最小复现与建议

- 文件：`internal/core/audit/query.go:140` 的 `RecordForRun(ev, target, sqlPreview, started)`。
- 现象：`sqlPreview` 参数未赋给 `Record.SQLPreview`；构造 `Record` 的字段列表见 `query.go:147-158`。
- 复现：向 `RecordForRun` 传非空且已脱敏的预览，返回记录的 `SQLPreview` 仍为空；自由文本检索因此不能命中该执行预览。
- 影响面：仅审计投影和详情/自由文本筛选；不影响 RunID、状态、行数或执行结果。
- 建议 diff：在 `Record` 字面量中增加 `SQLPreview: sqlPreview`，并补一条固定样本断言。调用方必须继续传入已脱敏文本。
- 所有权：`internal/core/audit` 属 GLM 线；Core 未修改该文件，交 Codex/GLM 审核接线。

## 数据与凭据

- 样本为合成 `s1`、`db`、50 行和固定错误，不含真实资产或凭据。
- 审计目标由 `DescribeTarget` 生成；本线真库错误测试另核对合成密码不出现在错误摘要中。
