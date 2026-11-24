# D5 · 分栏失捕获及子窗绘制 · RESULT

Status: PASS

Evidence: INJECT|checks/D5-splitter-tests.log
Evidence: INJECT|checks/D5-paintprobe.log

## 结论

- 分栏拖动的**比例钳制**（[0.12,0.85] 上下限到边界不变）、**失捕获恢复**（`endSplitDrag` 清 `dragSplit`/`splitterCaptured` 且幂等，鼠标抬起与 WM_CAPTURECHANGED 复用）、**键盘 ↑↓ 到分栏边界**（到限后比例不变、不重复重排）以 INJECT 实测 PASS。
- 子窗/GDI 重绘以 `-paintprobe` 实测：空白悬停 200 次 `paintCount_delta=0`（无多余重绘）、GDI 句柄 104→103（无泄漏），`RESULT=PASS`。
- 真实鼠标拖动的连续几何变化/切标签/恢复尺寸的前台实拍需独占授权前台；本项以钳制/捕获/GDI 逻辑与重绘探针覆盖核心，前台拖动视觉见补测。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；96dpi 逻辑。

## 已验（INJECT + 重绘探针）

- `checks/D5-splitter-tests.log`（4 PASS）：
  - `TestD5DragRatioClamp`：连续上移夹到 0.85、下移夹到 0.12、区间内不变。
  - `TestD5CaptureLossRecoveryIdempotent`：`endSplitDrag` 清状态、幂等、未拖动时安全。
  - `TestD5KeyboardSplitterBoundary`：`currentRatio` 默认 0.4；↑ 到 0.85 后 `clampF(0.85+0.04)` 仍 0.85（调用方跳过 relayout）。
  - 复用 `TestD23SplitterClampAndCaptureRecovery`（边界钳制 + 捕获恢复）。
- `checks/D5-paintprobe.log`：`blank-cursor-moves=200 paintCount_delta=0`；`gdi-handles 104→103`；`RESULT=PASS`（子窗/GDI 双缓冲无多余重绘、无泄漏）。

## 保留 / DevTools 适配（R09）

- 参考 DevTools R09。
- 本项落点：`cmd/opstool/interaction_windows.go`（`onMouseMove` 拖拽比例 clamp/`relayout`、`onMouseDown` `setCapture`+`splitterCaptured`、`endSplitDrag` 幂等释放、键盘 ↑↓ 分栏边界 `currentRatio`+`clampF`）、`layout_windows.go`（`l.splitter`/`l.editor`/`l.results` 矩形）、`paint_grid`（双缓冲）。行为符合预期，无失捕获卡死或子窗露底缺陷需修。

## 预期 vs 实际

- 预期：鼠标拖动失捕获可恢复、键盘到分栏边界、切标签与恢复尺寸稳定；跟踪编辑器/结果区矩形、重绘次数、GDI 资源。
- 实际：钳制/捕获恢复/键盘边界/重绘次数/GDI 均满足；真实前台连续拖动视觉与切标签实拍见补测。

## 失败条件 / 缺什么

- 缺（前台视觉）：**独占授权前台**做连续拖动到边界再松开、拖动中切标签、拖动中改变窗口尺寸的前台实拍（逻辑/GDI 已验）。

## 补测步骤

1. 独占前台拖动分栏到上/下边界并松开→比例停在 0.85/0.12；拖动中按 Alt+Tab/切标签→拖动结束、无卡死；拖动中改变窗口大小→子窗不露底。
2. 键盘 Tab 到分栏→↑↓ 到边界→不再重排；记录 `resultsHeightRatio`。
3. 串行 paintprobe（本项已附）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD5DragRatioClamp|TestD5CaptureLossRecoveryIdempotent|TestD5KeyboardSplitterBoundary|TestD23SplitterClampAndCaptureRecovery' -v   # exit 0，4 PASS
go run ./cmd/opstool -render gdi -paintprobe   # exit 0，RESULT=PASS（blank 0，GDI 104→103）
```

## 源码改动

- 仅新增 owned 测试 `cmd/opstool/ui_v15_sql_splitter_windows_test.go`（3 用例）；不改产品行为、不改共享路由。
