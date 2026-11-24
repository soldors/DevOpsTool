# D5 · SQL 另存为原生回焦验收 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D5-focus-regression.log
Evidence: LOOPBACK|checks/D5-loopback-csv.log

## 结论

- **3461596 已集成导出回焦修复**（`ops_windows.go` 选择器返回后：`if moduleSQL && 同会话 && 结果相同 && 结果页==0 { d.focusAfterPaint = act("export","",0) }`）。本项验收：
  - **取消**：同会话/结果/结果页有效 → `phase=exportCanceled`、**焦点回导出控件**（focusAfterPaint==export）。
  - **确认**：文件写出、`phase=exportDone`、**焦点回导出控件**。
  - **期间会话视图失效**（切到消息页/换逻辑）：守卫不成立 → **不强制回焦**（保留用户后续焦点，不误回旧导出按钮）。
  - 复用底层：取消保旧文件、覆盖 SHA 变化、BOM；真库结果→CSV 往返 LOOPBACK PASS。
- **真实 Win32 另存为模态前台（取消/确认/Enter 重开/Esc 返回/对话框打开时关窗、后台完成时用户移动焦点保持）需独占授权前台 + 测试 PID/HWND/owner**；本会话桌面共用 → 原生步骤 **PARTIAL**（注入回归 + 集成守卫逻辑已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环；桌面共用、无独占前台。

## 已验（INJECT，`checks/D5-focus-regression.log`，5 PASS）

- `TestD23ExportCancelRefocus`（取消回焦）、`TestD23ExportConfirmRefocus`（确认写出+回焦）、`TestD23ExportNoRefocusWhenSessionChanged`（视图失效不回焦）、`TestD18SaveCancelKeepsOldFileAndFocus`、`TestD18SaveOverwriteChangesSha`。

## 真实真库（LOOPBACK，`checks/D5-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（7.64s）；核心导出/CSV 行序/结果归 Core（未改）。

## 预期 vs 实际 / 缺什么

- 预期：独占授权用正常鼠键验证取消/确认/Enter 重开/Esc 返回、对话框打开时关窗、后台完成时用户移动的焦点保持；每条记测试 PID/HWND/owner、前后焦点、文件状态、RunID。
- 实际：集成回焦逻辑（取消/确认/视图失效守卫）+ 文件/回环 已验（INJECT+LOOPBACK）；**原生前台鼠标键盘路径未取（缺独占）**。
- 缺/补测：独占前台确认测试 PID/HWND/owner 后：点导出→取消→确认→Enter 重开→Esc 返回→对话框打开时关窗；后台导出完成前移动焦点确认保持。

## 参考（DevTools R05/导出）

- 复用 Core 导出服务与 3461596 回焦修复；本线不改导出/CSV/结果。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD23ExportCancelRefocus|TestD23ExportConfirmRefocus|TestD23ExportNoRefocusWhenSessionChanged|TestD18SaveCancelKeepsOldFileAndFocus|TestD18SaveOverwriteChangesSha' -v   # 0，5 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v   # 0，PASS(7.64s)
```

## 源码改动（本线所有权）

- 无产品源码改动（验收 3461596 集成修复）。新增 `cmd/opstool/ui_v23_sql_exportrefocus_windows_test.go`（3 用例）。证据 2 日志。
