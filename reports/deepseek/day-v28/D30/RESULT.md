# D30 · 分栏捕获丢失与恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/D30-splitter.log

## 结论

- 分栏拖动捕获丢失/恢复（`interaction_windows.go endSplitDrag` + `native_windows.go wmCaptureChanged`，本线所有权）：
  - **捕获丢失(WM_CAPTURECHANGED)/结束**：`endSplitDrag` 清 `dragSplit/splitterCaptured`（释放捕获状态），**幂等**（重复调用无害）（`TestD30CaptureLossResets`）。
  - **未拖动时** `endSplitDrag` 早返回，不改比例（`TestD30NoDragNoop`）。
  - **恢复后比例仍可键盘调整**：splitter 焦点上下键调整 `resultsHeightRatio`，夹在 [0.12,0.85]（`TestD30RatioAdjustableAfterRecover`）。
  - **恢复后标题栏命中正常**：空白区仍 `hitCaption`（`TestD30TitlebarHitAfterRecover`）。
- 结论：捕获丢失后拖动正常结束、比例可继续调整、标题栏/结果区命中恢复——正确，无产品缺陷（endSplitDrag 幂等 + captureChanged 处理已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D30-splitter.log`，4 PASS）

- 见上：失捕获重置幂等、无拖动 noop、比例可调、标题栏命中。

## 口径

- 拖动开始设 `dragSplit+splitterCaptured+SetCapture`；`WM_CAPTURECHANGED`→`endSplitDrag`（幂等：清标志 + ReleaseCapture）。比例 `resultsHeightRatio` clamp[0.12,0.85]，splitter 键盘上下键调整。

## 参考（R09 窗口/分栏）

- 参考 R09 分栏拖动/捕获；采纳：捕获丢失幂等结束、比例可调、命中恢复。实际采用点：`interaction_windows.go endSplitDrag/onMouseMove`、`native_windows.go wmCaptureChanged`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD30CaptureLossResets|TestD30NoDragNoop|TestD30RatioAdjustableAfterRecover|TestD30TitlebarHitAfterRecover' -v   # 0，4 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（捕获/恢复正确）。新增 `cmd/opstool/ui_v28_sql_splitter_capture_windows_test.go`（4 用例）。
