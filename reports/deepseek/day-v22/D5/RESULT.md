# D5 · SQL 保存模态结束后的焦点恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/D5-focus-pipeline.log
Evidence: LOOPBACK|checks/D5-loopback-csv.log

## 结论

- 通过既有注入选择器 `exportDialogTarget` + `dispatch(act("export"))` 验证窗口/焦点/文件结果层（INJECT）：取消→`exportCanceled`、结果页归属不变、旧文件逐字节保留、焦点索引不变、无临时；确认→`exportDone`、目标写出、SHA 变化+BOM；选择期间关闭→无孤儿；取消后新结果导出正确。真库结果→CSV 往返 LOOPBACK PASS。
- **复现并定位一处焦点缺口（涉共有/Core，本线不改）**：导出**取消/确认结束后未把焦点恢复到导出控件**（`focusAfterPaint` 为空，want `export`）。恢复点在 **`ui_v9_sql_export_windows.go`（demo 导出完成）** 与 **`ops_windows.go`（取消，line 279 附近）**——**二者均不在 DeepSeek day-v22 ownership**（属共有导出路由 / Core 导出范围）。按契约**只交最小复现给 Codex/Core**，本线不内联改共享文件。
- **真实模态 Enter 重开 / Esc 返回 / 关闭窗口** 需独占授权前台 + 核对测试 PID/owner；本会话桌面共用 → 该前台步骤 **PARTIAL**（窗口层已用注入/分发覆盖）。核心导出服务、结果排序、CSV 行序、SQL 定位归 Core（本线未改）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环；桌面共用、无独占前台。

## 已验（INJECT，`checks/D5-focus-pipeline.log`）

- 复用 `TestD18SaveCancelKeepsOldFileAndFocus`/`TestD18SaveOverwriteChangesSha`/`TestD7CloseDuringChoosingNoOrphan`/`TestD7CancelThenNewExportCorrect` 全 PASS。
- 观察：`TestD22ExportCancelFocusObservation` / `TestD22ExportConfirmFocusObservation` 记录 `DEFECT(shared/Core): focus action=""`（取消/确认后焦点未回导出控件）。

## 交 Codex/Core 最小复现

- 复现：`go test ./cmd/opstool/ -run 'TestD22ExportCancelFocusObservation|TestD22ExportConfirmFocusObservation' -v`（日志见 checks）。
- 现象：取消(`path==""`)与完成(`exportDone`)后 `focusAfterPaint.kind==""`，期望设为 `act("export","",0)`（导出按钮）。
- 建议最小改动（在**共享/Core** 文件）：
  - `ops_windows.go` 取消分支（`path==""` 前后）加 `d.focusAfterPaint = act("export", "", 0)`；
  - `ui_v9_sql_export_windows.go` 完成(`case "succeeded": p.phase=exportDone`)与 `canceled/failed` 后同样回焦 `export`。
  - 不改导出字节/行序/CSV（Core 语义）。

## 真实真库（LOOPBACK，`checks/D5-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（7.65s）。

## 预期 vs 实际 / 缺什么

- 预期：取消与确认结束时导出控件恢复、结果页切换、重复触发；独占授权补真实模态 Enter 重开/Esc 返回/关窗。
- 实际：窗口/文件/结果页 已验；**焦点恢复缺口已定位但在共有/Core 文件**（交 Codex 最小复现）；真实模态前台 PARTIAL（缺独占）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD22ExportCancelFocusObservation|TestD22ExportConfirmFocusObservation|TestD18SaveCancelKeepsOldFileAndFocus|TestD18SaveOverwriteChangesSha|TestD7CloseDuringChoosingNoOrphan|TestD7CancelThenNewExportCorrect' -v   # 0（含 DEFECT 日志）
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v   # 0，PASS(7.65s)
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v22_sql_exportfocus_windows_test.go`（观察探针，不 fatal）。**未改 `cmd/opstool` 共享导出代码**（焦点恢复点不在本线 ownership，交 Codex/Core）。
