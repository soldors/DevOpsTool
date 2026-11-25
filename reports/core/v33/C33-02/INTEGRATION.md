# C33-02 INTEGRATION · Codex 联审交接

## 变更范围

- `internal/core/sqltext/sqltext.go`：仅新增两类诊断及扫描器内收集分支。
- `internal/core/sqltext/v33_*_test.go`：默认选区、复杂词法、UTF-8、选区语义、诊断、属性与基线。
- `internal/core/exec/v33_retry_freeze_test.go`：执行输入冻结回归，无生产代码变更。
- `internal/adapters/postgres/v33_*_live_test.go`：PG15/PG16 词法、只读和原始日志夹具。
- `reports/core/v33/C33-02/`：50 行台账、证据、FINAL 与交接。
- 未修改 `cmd/opstool`、`internal/core/contracts.go`、依赖或共享路由。

## 消费端影响

- `Statement`、`Locate`、`SplitAll` 签名和旧行为不变。
- `DiagnosticKind` 新增 `empty_statement` 与 `unknown_directive`；旧消费者忽略未知种类可继续运行。
- 空语句诊断针对顶层空分号；未知指令诊断针对语句起点出现的反斜杠行，不把字符串或 SQL 表达式中的反斜杠误报为指令。
- `exec.Request` 未增加字段；源范围仍由 UI 持有的 `Statement.Start/End` 表达，执行服务继续冻结 `SQL` 与 `Target`。

## 复验

- 诊断修前/修后：`checks/C3421-C3425-before.jsonl` 与 `checks/C3421-C3425-diagnostics.jsonl`。
- 双版本词法：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags live ./internal/adapters/postgres -run '^TestV33C3406ComplexLexer$'`。
- 双版本只读：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags live ./internal/adapters/postgres -run '^TestV33C3426ReadOnlyPath$'`。
- 全量回归与 vet：`checks/C3450-full-tests.jsonl`、`checks/C3450-vet.txt`。

## 联审关注点

1. 新增诊断是否由 UI 展示、按严重级别分组或仅写入消息区，由 Codex 决定；Core 不改变执行流程。
2. `unknown_directive` 表示“客户端无法辨识”，不尝试模拟 psql 元命令。
3. 反向选区仍按 `selStart` 当光标，不交换端点；这是刻意保留的旧契约。
4. 真库为本机 Windows amd64 隔离回环，前台 Scintilla 与独立目标机未验。

## 收件

- 台账：50/50 PASS，`-RequireCheckpoint` 退出 0。
- 候选：amd64/x86 构建与 GDI 冒烟通过，SHA 见 `FINAL.md`。
- 分支：`v33-core`；end 标签：`v33-C33-02-end`。
- 未推送、合并或部署。
