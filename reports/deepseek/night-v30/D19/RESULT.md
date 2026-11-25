# D19 · 原生 SQL 另存为回焦 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D19-export.log

## 结论

- 注入层（`ops_windows.go exportCSV` + `exportDialogTarget`，本线不改核心导出）：
  - **取消/拒绝覆盖**：旧文件哈希不变、`phase=exportCanceled`、焦点回导出控件（`TestN30ExportCancelRefuse`）。
  - **确认覆盖 + Enter 再开**：先取消再重开选择器(调用 2 次)确认保存、SHA 变化、`phase=exportDone`（`TestN30ExportConfirmReopen`）。
  - **对话框期间换代**：写**原快照**(OLDDATA 非 NEWDATA)（`TestN30ExportSnapshotSwap`）。
  - **关窗中止**：不落盘（`TestN30ExportClosed`）。
- **真实原生前台四条路径（取消/拒绝/接受/Enter 重开 + PID/HWND/owner 绑定）需专用桌面**；本会话桌面共用 → 原生步骤 **PARTIAL**（注入覆盖快照/回焦/关窗/再开）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；临时目录合成数据；默认 GDI。

## 已验（INJECT，`checks/D19-export.log`，4 PASS）

- 见上：取消/拒绝、确认+Enter重开、换代写原快照、关窗中止。

## 待实机（PARTIAL）

- 专用前台 + 自建同名窗拒绝分支：真实取消/拒绝/接受/Enter 重开 + 文件哈希/临时残留/焦点。见 D44 驱动。

## 参考（R05 导出/R09 窗口）

- 参考导出快照/窗口驱动；采纳：快照契约、失效不回焦、关窗中止。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30ExportCancelRefuse|TestN30ExportConfirmReopen|TestN30ExportSnapshotSwap|TestN30ExportClosed' -v   # 0，4 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（快照契约正确；导出核心归 Core）。新增 `cmd/opstool/ui_night30_sql_export_reopen_windows_test.go`（4 用例）。
