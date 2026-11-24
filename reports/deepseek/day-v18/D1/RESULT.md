# D1 · SQL 真实另存为、覆盖和回焦 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D1-export-pipeline-tests.log
Evidence: LOOPBACK|checks/D1-loopback-csv.log
Evidence: LOCAL|shots/D1-result-export-anchor.png

## 结论

- 导出管道（对话框返回→写文件 / 取消 / 覆盖）与文件语义以 INJECT 实测 PASS：**取消**(对话框返回空串)→旧文件逐字节保留、无临时残留、`phase=exportCanceled`、焦点索引不变；**同意覆盖**→目标 SHA256 改变、写文件以 UTF-8 BOM 起始、`phase=exportDone`。底层真库结果→CSV 往返以 LOOPBACK 实测 PASS。
- **真实 Win32 另存为模态对话框的前台实际交互（点「导出」→ GetSaveFileName → 实按 Esc/覆盖拒绝/覆盖同意 + 关闭后焦点回焦的实拍）需独占授权前台**；本机桌面虽 UNLOCKED（session 1）但为与 GLM 共用、无独占保证，且无可靠 GUI 点击/模态处理前置，故该前景交互 **PARTIAL**（不臆造前台动作）。结果页导出锚点以 LOCAL 截图确认。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；桌面 UNLOCKED/session 1（但共用，无独占授权）；嵌入式 PG16 回环可用。合成数据。

## 已验（INJECT，`checks/D1-export-pipeline-tests.log`，3 PASS）

- `TestD18SaveCancelKeepsOldFileAndFocus`：预置旧目标→对话框取消(空串)→`phase=exportCanceled`、旧文件 SHA 不变、目录仅 1 文件(无临时)、`focusIndex` 不变。
- `TestD18SaveOverwriteChangesSha`：对话框同意覆盖→目标 SHA 变化、`phase=exportDone`、文件以 `EF BB BF`(BOM) 起始。
- 复用 `TestV905DemoExportActionFreezesAndCancelsWithoutRequery`（冻结快照、取消保旧文件、不重跑查询、无临时泄漏）。

## 真实真库（LOOPBACK，`checks/D1-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（7.86s）：真库结果导出 CSV 后读回一致。

## 保留 / 引用的前序证据 + 本轮新增

- 复用 night-v14 DS-M1 的文件层（`ae2f7f5`）与 V1403 待验缺口；**本轮新增**：在 day-v18 基线（含 Codex 合并 66dc514）上重跑导出管道两用例并新增结果页导出锚点 LOCAL 截图，确认合并后导出路径未回归。
- 落点：`ops_windows.go saveFileDialog/exportCSV/writeCSV`（共享，未改）、`paint_sql_windows.go`（导出按钮 `act("export")`）。

## 预期 vs 实际

- 预期：从实际结果页打开系统保存对话框，实做取消/拒绝/同意/键盘关闭；读回源与新/旧文件 SHA256；取消后焦点回可操作入口。
- 实际：管道/文件语义/SHA/回环 已验（INJECT+LOOPBACK）+ 导出锚点截图（LOCAL）；**原生模态前台交互实拍未取得**（缺独占前台）。

## 失败条件 / 缺什么 / 补测步骤

- 缺：**独占授权前台** + 隔离目录初始不同内容的旧文件。补测：
  1. 独占会话启动 `dist/opstool-day-x64.exe -bigresult`，切 SQL 结果页，点「导出」→ 截图证 GetSaveFileName 弹出（标题「导出 CSV」）。
  2. 预置 `%TEMP%\d1\查询结果.csv` 旧内容，记旧 SHA256。
  3. 覆盖询问「否」→ 读回目标 SHA==旧；「是」→ 读回 SHA 变化且为当前结果。
  4. Esc/键盘关闭 → 目标 SHA 不变、无新文件；关闭后 `GetFocus`/截图证明焦点回到「导出」按钮。
  5. 附窗口/句柄/对话框日志 + 新旧 SHA256。

## 命令与退出码

```
go build ./...                                            # 0
go test ./cmd/opstool/ -run 'TestD18SaveCancelKeepsOldFileAndFocus|TestD18SaveOverwriteChangesSha|TestV905DemoExportActionFreezesAndCancelsWithoutRequery' -v   # 0，3 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v   # 0，PASS(7.86s)
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v18_sql_savefocus_windows_test.go`（2 用例）。无产品源码改动、无共享改动。
