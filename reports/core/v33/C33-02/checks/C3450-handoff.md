# C3450 SQL UI 交接

## 结论

C33-02 覆盖 C3401–C3450 的默认选区、复杂词法、UTF-8、选区语义、诊断、只读执行、重试冻结、属性与基线。50 行台账见 `../PROGRESS.csv`，包报告见 `../FINAL.md` 与 `../INTEGRATION.md`。

## 前端对照

- `sqltext.Statement` 的 `Start`、`End`、`Text` 契约不变，仍为 UTF-8 字节区间与原始文本。
- `Locate` 的选区优先级、反向选区按起点当光标、空白/注释选区回退语义不变。
- `SplitAll` 的既有拆分行为不变；新增诊断只在 `Diagnose` 返回，不改变执行入口。
- 新增 `DiagnosticKind`：`empty_statement` 与 `unknown_directive`，均为附加分类，旧消费者忽略未知种类不影响运行。
- `exec.Request` 未增加字段；重试测试确认调用方冻结的 `SQL` 与 `Target` 原样到达驱动。UI 可继续用 `Statement.Start/End` 保存源范围。

## 参考

- DevTools R05 `internal/modules/sql_query/query_timeout.go:44` 的 `beginTabRun` 与 `:73` 的 `releaseTimedOutRun`：对照运行文本冻结、超时释放和迟到结果归属；OpsTool 沿用现有执行服务状态机，不引入参考 UI 框架。

## 原始证据

- PG15.3：`checks/C3446-C3447-raw-logs.jsonl` 的 `TestV33C3446RawLogs/C3446`，含版本、脚本 SHA256、字节范围、定位文本和真实返回值。
- PG16.3：同一日志的 `TestV33C3446RawLogs/C3447`。
- 输入范围与重放语料：`checks/C3448-C3449-replay.jsonl`。
- 诊断修前/修后：`checks/C3421-C3425-before.jsonl` 与 `checks/C3421-C3425-diagnostics.jsonl`。

## 未验条件

- 未操作前台 Scintilla、未生成截图、未在独立目标机运行；源码级定位结论需 Codex 与 UI 线按现有快捷键入口复核。
- 真库使用本机隔离 PG15.3/PG16.3 回环；跨机器需配置 `OPSTOOL_V33_PG15`、`OPSTOOL_V33_PG16`。
- 代码、证据和候选留本地，未推送、合并或部署。
