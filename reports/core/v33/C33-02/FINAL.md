# C33-02 FINAL · SQL 选择、诊断与重复执行契约

## 结论

- 轮次 C3401–C3450：50/50 PASS，0 PARTIAL，0 BLOCKED。
- 保留 `Locate` 与 `SplitAll` 的旧选区、UTF-8 字节范围和拆分语义，新增两类可解释诊断。
- PG15.3/PG16.3 真库验证复杂词法、只读执行、错误重开和原始定位日志；执行服务验证取消/失败/编辑/改名/双标签重试冻结。
- 未改共享 UI、公共窗口过程或依赖；代码、证据和候选均留本地。

## 实际修复

- `internal/core/sqltext/sqltext.go:33` 新增 `empty_statement`，`:247` 为顶层空分号记录单字节原始范围。
- `internal/core/sqltext/sqltext.go:34` 新增 `unknown_directive`，`:232`、`:238` 为行首 psql 风格反斜杠指令记录精确行范围。
- 诊断只在 `Diagnose` 收集，`SplitAll` 与 `Locate` 行为不变；修前失败见 `checks/C3421-C3425-before.jsonl`，修后与完整包回归见 `checks/C3421-C3425-diagnostics.jsonl`、`checks/C3421-C3425-sqltext-regression.jsonl`。

## 验证

- 全量非缓存回归：16 个包通过，1,390 个命名 pass 事件（1,385 个唯一测试名），0 fail；`checks/C3450-full-tests.jsonl`。
- `go vet ./...`：退出 0，无输出；`checks/C3450-vet.txt`。
- 复杂词法与只读路径在 PG15.3/PG16.3 回环通过；原始版本、脚本 SHA256、范围、文本和值见 `checks/C3446-C3447-raw-logs.jsonl`。
- 定位基线：短查询、多行、7,184 字节长注释、CJK 多语句和过期选区均稳定；分配/运行分别为 1.00、1.00、1.00、2.00、1.00，见 `checks/C3441-C3445-baseline.jsonl`。
- Windows amd64/386 构建成功；两个候选 GDI 冒烟退出 0，均输出 `PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed`。

## 候选

构建时源码 SHA：`3c2c0ce30ad3feff58cd5bf1c4244ae5529224b7`；工具链 `go1.26.1 windows/amd64`，`CGO_ENABLED=0`。

| 架构 | 本地路径 | SHA256 |
| --- | --- | --- |
| amd64 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-02/opstool-amd64.exe` | `3be58c24563d3b9e3e80ffafcc5f225ccae2cd8026ba028aed187f5ea21a1997` |
| x86 | `D:/Codes/DevOpsTool/.cache/v33-core-build/C33-02/opstool-x86.exe` | `5932d62dbe4e3303769f0b5312c48e8bd41f3ec652c04625dfd1a152dc1860b2` |

## 参考与未验条件

- DevTools R05 `internal/modules/sql_query/query_timeout.go:44` 的 `beginTabRun`、`:73` 的 `releaseTimedOutRun`：对照运行文本冻结、超时释放和迟到结果归属。
- 未操作前台 Scintilla、未生成截图、未在独立目标机运行；快捷键与焦点行为仍由 Codex/UI 线复核。
- 跨机器真库复跑需设置 `OPSTOOL_V33_PG15`、`OPSTOOL_V33_PG16` 并提供 PG15.3/PG16.3 二进制。
