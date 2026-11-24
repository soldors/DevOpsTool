# D4 · 长 SQL 正常执行入口的回归和修复 · RESULT

Status: PASS

Evidence: INJECT|checks/D4-longrun.log

## 结论

- **真实 Scintilla 子窗**挂载 ≥1KB 多语句只读草稿（**2596 字节**，含行首中文注释/含分号注释/尾注释、中文列名与值、补充平面字符 `𝕏😀`），经正常执行入口 `runCurrent`（F5 / Ctrl+Enter 共用入口）核对：
  - **草稿无截断**：`pane.GetText()` 读回 == 原文（2596B，参考 day-v23 已修 `SCI_GETTEXTLENGTH`，本轮复验完整）。
  - **实际送达语句正确**：光标置于第 2 句内 → `sqltext.Locate(got,caret,caret)` == 单条第 2 句 `SELECT 2 AS 第二句, …`，不含第 1/3 句（`FROM t1`/`FROM t3` 不在送达文本）。
  - **跨语句选区被拒**：多条选区 `SplitAll≥2`（runCurrent 会拒「请选择一条 SQL 语句后再运行」）；单条选区 `SplitAll==1` 允许。
  - **会话归属**：`runCurrent` 使 `app.runningSession==s.id`、`s.runID` 生成、`s.status∈{Connecting,Running}`；归属当前会话（切标签按会话 id/RunID 独立）。
- **无需产品修复**：真实子窗 + 正常入口下长草稿送达与归属正确（SCI 长度修复已在前基线合入）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla（`editor.Load`）+ 隐藏父窗口；默认 GDI。F5 与 Ctrl+Enter 均经 `onKeyDown→runCurrent` 同一路径（Ctrl 键态在注入下不模拟，逻辑同一入口）。

## 已验（INJECT，`checks/D4-longrun.log`，3 PASS）

- `TestD24LongDraftDeliveredStatement`：2596B 无截断；光标第 2 句送达单条正确。
- `TestD24MultiStatementSelectionRejected`：跨语句选区拒绝、单条允许。
- `TestD24LongRunSessionAttribution`：runCurrent 绑定 session id/runID/running。

## 送达口径

- “实际送达 SQL” = `runCurrent` 内部对 **真实 pane 文本** 执行的 `sqltext.Locate(text, selStart, selEnd).Text`（与产品同函数、同文本源）；本次核对等于光标所在单条语句。
- F5/Ctrl+Enter：`onKeyDown` 中 `wParam==vkF5 || (vkReturn && ctrl)` → `runCurrent()`，两者同一入口（注入层统一验证）。

## 保留 / 引用前序 + 本轮新增

- 复用 day-v23 SCI_GETTEXTLENGTH 长度修复。**本轮新增**：≥1KB 真实草稿（CJK/补充平面/注释）经 runCurrent 的送达语句/会话归属核对。

## 缺什么 / 补测

- 回环 PostgreSQL 真库再复验（Core 工作树负责），前台真实 F5/Ctrl+Enter 键击需独占前台；本轮注入层 + 真实子窗已覆盖送达与归属逻辑。

## 参考（DevTools R05 会话归属 / SQL 定位）

- 参考 R05 会话状态与 `sqltext` 语句边界；采纳：**按光标/选区定位单条语句送达，会话 id/RunID 归属**。实际采用点：`cmd/opstool/ops_windows.go runCurrent` + `internal/core/sqltext.Locate/SplitAll`（Core 未改）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD24LongDraftDeliveredStatement|TestD24MultiStatementSelectionRejected|TestD24LongRunSessionAttribution' -v   # 0，3 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权）

- 无产品源码改动（runCurrent/sqltext 逻辑已正确）。新增 `cmd/opstool/ui_v24_sql_longrun_windows_test.go`（3 用例）。
