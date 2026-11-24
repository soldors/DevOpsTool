# D5 · SQL 原生另存为与异常回焦 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D5-export.log

## 结论

- 经注入选择器 `exportDialogTarget` + `dispatch(act("export"))` 验证（产品 5bdd45c 导出快照契约 + 回焦集成，本线不改核心导出）：
  - **取消/拒绝覆盖**（返回空）：旧文件哈希不变、`phase=exportCanceled`、焦点回导出控件。
  - **确认覆盖 + Enter 再开**：先取消再重新打开选择器（调用计数 2）确认保存，目标 SHA 变化、`phase=exportDone`。
  - **对话框期间结果换代**：仍写进入对话框时的**原快照**（OLDDATA，不含 NEWDATA）。
  - **关窗中止**：对话框期间 `d.closed=true` → 不落盘。
- **真实 Win32 原生另存为四条路径（取消/拒绝覆盖/接受覆盖/Enter 重开）+ 窗口失配/桌面锁定/超时结束**需**独占授权前台 + PID/HWND/owner/标题绑定驱动**；本会话桌面共用、无专用前台 → 原生步骤 **PARTIAL**（注入层已覆盖快照/回焦/关窗/再开；前台单列）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；临时目录合成数据；默认 GDI。

## 已验（INJECT，`checks/D5-export.log`，5 PASS）

- `TestD28ExportCancelRefuse`/`ConfirmAndEnterReopen`/`SnapshotSwapWritesOld`/`ClosedAborts` + `TestD18SaveCancelKeepsOldFileAndFocus`。

## 待实机（PARTIAL 原因）

- 专用前台 + 自建同名窗（PID/owner 不匹配、不可操作、消失、超时）拒绝分支；真实取消/拒绝/接受/Enter 重开；记录输入动作计数、退出、文件哈希、临时残留、焦点。见 D19（前台驱动）对应。

## 参考（R05 导出/R09 窗口）

- 参考导出快照与窗口驱动；采纳：快照契约写原快照、失效不回焦、关窗中止。实际采用点：`cmd/opstool/ops_windows.go exportCSV`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28ExportCancelRefuse|TestD28ExportConfirmAndEnterReopen|TestD28ExportSnapshotSwapWritesOld|TestD28ExportClosedAborts|TestD18SaveCancelKeepsOldFileAndFocus' -v   # 0，5 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（快照契约正确）。新增 `cmd/opstool/ui_v28_sql_export_full_windows_test.go`（4 用例）。
