# D5 · SQL 原生另存为完整交互 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D5-export-interaction.log
Evidence: LOOPBACK|checks/D5-loopback-csv.log

## 结论

- 经注入选择器 `exportDialogTarget` + `dispatch(act("export"))` 验证导出四条注入路径（`ops_windows.go` 导出回焦集成，本线不改核心导出）：
  - **取消**：旧文件哈希不变、`phase=exportCanceled`、焦点回导出控件。
  - **拒绝覆盖**（返回空=不选目标）：目标文件保留原哈希、焦点回导出控件。
  - **确认覆盖**：目标 SHA 变化、`phase=exportDone`、焦点回导出控件。
  - **Enter 再开**：第一次取消后再 dispatch 导出，选择器再次打开（调用计数 2）并确认保存成功。
  - **结果页切换守卫**：选择器返回期间离开结果页 → 不强制回焦（旧按钮不抢焦点）。
  - 真库结果→CSV 往返 LOOPBACK PASS。
- **真实 Win32 另存为原生模态四条路径（取消/拒绝覆盖/确认覆盖/Enter 重开）+ Esc 返回 + 对话框打开时关窗**需**独占授权前台 + PID/HWND/owner 绑定窗口驱动、枚举被拥有对话框避免全局 Enter**；本会话桌面共用 → 原生步骤 **PARTIAL**（注入层已覆盖行为与回焦；原生实拍缺）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环；桌面共用、无独占前台。

## 已验（INJECT，`checks/D5-export-interaction.log`，7 PASS）

- `TestD25ExportCancelFocus`/`RefuseOverwrite`/`ConfirmOverwrite`/`EnterReopen`/`ViewGuard` + `TestD18SaveCancelKeepsOldFileAndFocus`/`OverwriteChangesSha`。

## 真实真库（LOOPBACK，`checks/D5-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（6.95s）。

## 缺什么 / 补测（原生前台）

- 独占前台确认本轮测试 PID/HWND/owner + 被拥有对话框枚举后：真实点导出→取消→拒绝覆盖→确认覆盖→Enter 重开→Esc 返回→对话框打开时关窗；记录每路焦点 action、文件哈希、临时文件、RunID。共享导出/CSV 路由如需变更交 Codex（本线未改）。

## 参考（DevTools R05 导出）

- 复用 Core 导出服务与集成回焦；采纳：四条路径 + 回焦守卫 + Enter 再开。实际采用点：`cmd/opstool/ops_windows.go` 导出回焦守卫、`exportDialogTarget` 注入。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD25ExportCancelFocus|TestD25ExportRefuseOverwrite|TestD25ExportConfirmOverwrite|TestD25ExportEnterReopen|TestD25ExportViewGuard|TestD18SaveCancelKeepsOldFileAndFocus|TestD18SaveOverwriteChangesSha' -v   # 0，7 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v   # 0，PASS(6.95s)
```

## 源码改动（本线所有权）

- 无产品源码改动（验收集成回焦）。新增 `cmd/opstool/ui_v25_sql_exportinteraction_windows_test.go`（5 用例）。
