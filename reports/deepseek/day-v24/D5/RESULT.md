# D5 · SQL 原生另存为回焦和页切换 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D5-export-focus.log
Evidence: LOOPBACK|checks/D5-loopback-csv.log

## 结论

- **导出回焦（77047bd 集成修复）**经注入选择器 `exportDialogTarget` + `dispatch(act("export"))` 验证：
  - **取消**：旧文件不变、`phase=exportCanceled`、**焦点回导出控件**（focusAfterPaint==export）。
  - **确认覆盖**：目标 SHA 变化、`phase=exportDone`、焦点回导出控件。
  - **拒绝覆盖**（选择器返回空=不覆盖）：目标文件保留原哈希、焦点回导出控件。
  - **结果页失效守卫**：选择器返回期间切到消息页 → 不强制回焦（保留用户后续焦点，旧按钮不抢焦点）。
  - 底层：取消保旧文件、覆盖 SHA 变化；真库结果→CSV 往返 LOOPBACK PASS。
- **真实 Win32 另存为四条原生路径（取消/拒绝覆盖/确认覆盖/Enter 再开）+ Esc 返回 + 对话框打开时关窗 + 后台完成时用户另选焦点保持** 需**独占授权前台 + 测试 PID/HWND/owner**，并枚举被拥有对话框避免全局 Enter；本会话桌面共用 → 原生步骤 **PARTIAL**（注入回归 + 集成守卫已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环；桌面共用、无独占前台。

## 已验（INJECT，`checks/D5-export-focus.log`，6 PASS）

- `TestD24ExportCancel`/`ConfirmOverwrite`/`RefuseOverwrite`/`NoRefocusAfterViewChanged` + `TestD18SaveCancelKeepsOldFileAndFocus`/`OverwriteChangesSha`。

## 真实真库（LOOPBACK，`checks/D5-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（8.25s）。

## 缺什么 / 补测（原生前台）

- 独占前台确认本轮测试 PID/HWND/owner 及被拥有对话框枚举后：真实点导出→取消→拒绝覆盖→确认覆盖→Enter 重开→Esc 返回→对话框打开时关窗；后台导出完成前移动焦点确认保持；记录每路焦点/文件哈希/临时文件/RunID。共享导出路由若需修复交 Codex（本线未改导出/CSV/结果）。

## 参考（DevTools R05 / 导出）

- 复用 Core 导出服务与 77047bd 回焦修复。实际采用点：`cmd/opstool/ops_windows.go`（回焦守卫）、`exportDialogTarget` 注入。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD24ExportCancel|TestD24ExportConfirmOverwrite|TestD24ExportRefuseOverwrite|TestD24ExportNoRefocusAfterViewChanged|TestD18SaveCancelKeepsOldFileAndFocus|TestD18SaveOverwriteChangesSha' -v   # 0，6 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v   # 0，PASS(8.25s)
```

## 源码改动（本线所有权）

- 无产品源码改动（验收集成修复）。新增 `cmd/opstool/ui_v24_sql_exportfocus_windows_test.go`（4 用例）。
