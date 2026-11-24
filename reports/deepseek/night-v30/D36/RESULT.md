# D36 · 鼠标捕获丢失 · RESULT

Status: PASS

Evidence: INJECT|checks/D36-splitter.log

## 结论

- 分栏拖动捕获丢失/恢复（`interaction_windows.go endSplitDrag` + `native_windows.go wmCaptureChanged`，本线所有权）：
  - 拖动中失捕获/取消/切模块/重排 → `endSplitDrag` 幂等清 `dragSplit/splitterCaptured`（`TestN30SplitterLostResets`）。
  - 恢复后**比例仍可键盘调整**（splitter 上下键，clamp[0.12,0.85]）（`TestN30SplitterRatioAfterRecover`）。
  - 恢复后**标题栏命中正常**（空白 hitCaption）（`TestN30SplitterTitlebarAfterRecover`）。
- 结论：捕获丢失后拖动结束、比例可调、命中恢复——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D36-splitter.log`，3 PASS）

- 失捕获重置/幂等、比例可调、标题栏命中。

## 参考（R09 分栏/捕获）

- 参考 R09 分栏捕获；采纳：幂等结束、比例可调、命中恢复。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30SplitterLostResets|TestN30SplitterRatioAfterRecover|TestN30SplitterTitlebarAfterRecover' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_splitter_lost_windows_test.go`（3 用例）。
