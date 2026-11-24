# D1 · SQL 原生保存与焦点恢复 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D1-export-pipeline-tests.log
Evidence: LOOPBACK|checks/D1-loopback-csv.log
Evidence: LOCAL|shots/D1-sql-result-export-anchor.png
Evidence: SOURCE|checks/D1-env.txt

## 结论

- 正常入口（SQL 结果页「导出 CSV」→ Win32 `GetSaveFileName`）的**真实原生模态对话框前台交互**（Esc / 覆盖拒绝 / 覆盖同意 / 关闭后焦点回焦）需独占授权前台；本机桌面与 GLM 共用、未取得独占授权，故该前台路径 **PARTIAL**（不臆造前台动作）。
- 该对话框下层**导出管道与文件语义**已用真实临时文件 + 既有可注入入口 `exportDialogTarget`（未改共享 `ops_windows.go`）在 INJECT 层验证通过；真库 CSV 往返在 LOOPBACK 层验证通过；结果页导出锚点在 LOCAL 层截图确认。

## 实际环境（已核对）

- OS：Windows 11 专业版 build 26300；Arch：64 位；主屏 1707×1067（host DPI≈150%）；Go go1.26.1 windows/amd64。
- 桌面输入会话：OpenInputDesktop=UNLOCKED，但无独占授权（与 GLM 共享，符合 follow-up.md 的前台共用情形）。
- 回环：嵌入式 PostgreSQL 16（`OPSTOOL_PG_LIVE=1` 可用）。

## 已验到哪里（分层，不顶替前台）

1. INJECT（真实临时文件，合成数据，`checks/D1-export-pipeline-tests.log`，4 PASS）：
   - `TestD1SaveCancelKeepsTargetAndFocus`：对话框取消（返回空串）→ 目标不创建、目录无临时残留、`exportUI.phase=exportCanceled`、`focusIndex` 不变（取消不抢焦点）。
   - `TestD1SaveOverwriteChangesSha`：同意覆盖 → 目标 SHA256 前后**不同**（被当前快照覆盖），写文件以 UTF-8 BOM 起始，`phase=exportDone`。
   - 复用 `TestV905DemoExportActionFreezesAndCancelsWithoutRequery`（冻结快照、取消逐字节保旧文件、无临时泄漏、不重跑查询）+ `TestV905ExportEventsBelongToTransfer`（进度/late 事件归属）。
2. LOOPBACK（`checks/D1-loopback-csv.log`）：`TestLiveLoopbackCSVConsistency` PASS —— 真库结果 ↔ CSV 往返一致。
3. LOCAL（`shots/D1-sql-result-export-anchor.png`）：`-bigresult` 10k 结果页，右上「导出 CSV」按钮即为导出锚点（`paint_sql_windows.go:616 addFocus(exportR, act("export"...))`）。

## 预期 vs 实际

- 预期：结果页导出 → 弹原生另存为 → 实测 Esc/拒绝/同意/回焦，读回前/后文件 SHA256。
- 实际：导出管道 + 文件语义 + 真库 CSV + 导出锚点均已实测；**原生模态对话框的前台按键与关闭回焦未取得**（缺独占授权前台）。

## 失败条件 / 缺什么

- 缺：一段**独占授权前台**（不与 GLM 共用键鼠/截图），用于真实点击「导出」并对 `GetSaveFileName` 做 Esc / 覆盖拒绝 / 覆盖同意 / 关闭回焦的实际动作。

## 补测步骤（最短，交测试员）

1. 独占会话启动 `dist\opstool-night-x64.exe -bigresult -render gdi`，切 SQL 结果页。
2. 预置合成目标 `%TEMP%\d1\查询结果.csv`（旧内容），记旧 SHA256。
3. 点「导出」→ 截图证 `GetSaveFileName` 弹出（标题「导出 CSV」，HWND）。
4. 覆盖询问「否」→ 读回目标 SHA==旧（拒绝不写）；「是」→ 读回 SHA 变化且为当前结果。
5. Esc → 目标 SHA 不变、无文件创建；关闭后 `GetFocus`/截图证明焦点回到「导出」按钮。
6. 附对话框/句柄日志 + 前后 SHA256。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD1Save|TestV905DemoExportActionFreezesAndCancelsWithoutRequery|TestV905ExportEventsBelongToTransfer' -v   # exit 0，4 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v                                        # exit 0，PASS
pwsh night_capture.ps1 -Exe dist\opstool-night-x64.exe -Out shots/D1-sql-result-export-anchor.png -Module sql -Size 1440x900 -Extra -bigresult  # exit 0
```

## 源码改动

- 仅新增 owned 测试 `cmd/opstool/ui_v14_sql_savefocus_windows_test.go`（2 用例，不改产品行为、不改共享文件）。无共享入口需协调。

## 证据（相对本任务目录）

- `checks/D1-env.txt` · `checks/D1-export-pipeline-tests.log` · `checks/D1-loopback-csv.log` · `shots/D1-sql-result-export-anchor.png`
