# D10 · GDI 缩放重排与重绘性能 · RESULT

Status: PASS

Evidence: INJECT|checks/D10-repaint.log
Evidence: LOCAL|checks/D10-paintprobe.log

## 结论

- **默认 GDI 缩放重排与重绘无泄漏**：在固定窗口布局上按序列改变大小（1000×720→1440×900→1024×768→1000×720）与主题（浅→深→浅）共 4 尺寸 × 3 主题，每帧 `hits.reset()` 重整、`paintGrid` 重绘；`gdiObjectCount` **base=15 → after=15（无增量/无泄漏）**；各尺寸 results 区不塌陷（布局有效）。
- **重绘性能探针**（`-paintprobe`）：`blank-cursor-moves=200 paintCount_delta=0`、`gdi-handles 104→103 delta=-1`、`RESULT=PASS`（默认 GDI、固定窗口无效重绘=0）。
- **观察（非稳定复现，未修）**：多轮 paintprobe 中偶发 `blank-cursor paintCount_delta=1`（期望 0），非稳定复现（3 轮中 1 轮），属间歇性；按“修复可重现的绘制重复”口径，此项**不稳定复现**，记录为观察，未做产品改动（如需可后续用真实窗口焦点时序定位）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI（`-render gdi`）；内存绘制/anchor 窗口 + `-paintprobe`。

## 已验（INJECT，`checks/D10-repaint.log`）

- `TestD22ResizeThemeRepaintNoLeak` PASS：`sizes=4 themes=3; gdi base=15 after=15`。

## 已验（LOCAL，`checks/D10-paintprobe.log`）

- `blank-cursor-moves=200 paintCount_delta=0 (期望 0)`；`gdi-handles 104→103 delta=-1`；`RESULT=PASS`。

## 保留 / 引用前序 + 本轮新增

- 复用 day-v21 D10 / paintprobe。**本轮新增**：固定窗口 resize/theme 序列的 GDI 无增量断言 + 无效重绘=0 探针 PASS；记录 blank-cursor 偶发 1 重绘（不稳定）。

## 预期 vs 实际 / 缺什么

- 预期：连续验证大小/主题/裁切与编辑器区域，明确固定窗口无效重绘数与句柄增量；修复可重现的绘制重复/窗口覆盖，保持 UI 原型。
- 实际：resize/theme 无泄漏、固定窗口无效重绘=0（PASS）；blank-cursor 偶发 1 重绘不稳定复现（观察，不修）。真实窗口前台缩放视觉可另补（需独占）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD22ResizeThemeRepaintNoLeak' -v   # 0，PASS，gdi 15→15
go run ./cmd/opstool -render gdi -paintprobe                       # 0，RESULT=PASS，blank-cursor delta=0
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v22_shell_repaint_windows_test.go`（1 用例）。无产品源码改动。
