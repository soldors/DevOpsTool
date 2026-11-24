# D5 · 导出对话框期间结果替换与关窗 · RESULT

Status: PASS

Evidence: INJECT|checks/D5-export-swapsafe.log

## 结论

- 经注入选择器 `exportDialogTarget` 在**“对话框期间”**触发同页结果替换 / 切标签 / 关窗，验证 `exportCSV` 的**快照契约**（`result := s.result; snap := *result; view := buildExportSnapshot(result,...)` 在打开对话框前捕获）：
  - **结果替换**（同页、runID OLD→NEW、内容 OLDDATA→NEWDATA）：导出**仍写进入对话框时的原快照**——文件含 `OLDDATA`、**不含 `NEWDATA`**（不写新结果）；`phase=exportDone`。
  - **结果页切换/失效**：`s.result == result` 指针不等（或 resultTab≠0）→ **不把焦点回失效导出按钮**（`focusAfterPaint` 不为 export）。
  - **对话框期间关窗**（`d.closed=true`）：**不落盘**（目标文件不存在）。
  - 复用正常取消保旧文件+回焦（`TestD18SaveCancelKeepsOldFileAndFocus`）。
- 结论：产品 `ec1a6e0` 的导出快照契约**正确**——对话框期间结果替换/切页/关窗均按原快照或中止，不写新结果、不回失效按钮。真实原生前台（取消/拒绝/确认/Enter 再开/PID·HWND·owner 驱动）需独占前台（PARTIAL 单列该前台项）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI；`exportDialogTarget` 注入（不弹真实对话框）。

## 已验（INJECT，`checks/D5-export-swapsafe.log`，4 PASS）

- `TestD26ExportSwapsWritesOriginalSnapshot`（写原快照 OLDDATA 非 NEWDATA）、`TestD26ExportSwapsNoFocusRestore`（换页不回焦）、`TestD26ExportClosedDuringDialog`（关窗不落盘）、`TestD18SaveCancelKeepsOldFileAndFocus`。

## 快照契约

- 开始时 `snap := *s.result` 值拷贝 + `view.Order` 冻结 → 对话框期间结果换代不影响写入内容；回焦守卫用 `s.result==result` 指针比对，换代即不回焦；`d.closed` 即中止。临时文件 0（复用底层）。

## 缺什么 / 补测

- 独占前台 + PID/HWND/owner 绑定驱动 + 被拥有对话框枚举：真实取消/拒绝覆盖/确认覆盖/Enter 再开；本轮注入层覆盖快照/回焦/关窗契约。核心导出/CSV 写入语义归 Core（未改）。

## 参考（DevTools R05 导出）

- 参考 R05 导出/快照；采纳：进入对话框冻结结果快照与顺序、换代不影响写入、失效不回焦。实际采用点：`cmd/opstool/ops_windows.go exportCSV`（快照捕获 + 回焦守卫）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD26ExportSwapsWritesOriginalSnapshot|TestD26ExportSwapsNoFocusRestore|TestD26ExportClosedDuringDialog|TestD18SaveCancelKeepsOldFileAndFocus' -v   # 0，4 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权）

- 无产品源码改动（快照契约已正确）。新增 `cmd/opstool/ui_v26_sql_export_swapsafe_windows_test.go`（3 用例）。
