# D11 · GDI 双缓冲恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/D11-paintbuffer.log
Evidence: LOCAL|checks/D11-paintprobe.log

## 结论

- paintBuffer 缓冲契约（`paint_buffer_windows.go`，本线所有权）：
  - 正常尺寸 `prepare=true`；**非法尺寸(<=0)→false 且不破坏既有缓冲**（下一帧可恢复）；复用（较小 dc 不变）/增大重建；`release` 清空 dc/bitmap；反复 20 次 prepare/release **GDI 无泄漏**（`TestN30PaintBufferRecover`）。
- 真实绘制循环（LOCAL `-paintprobe` 有效内部 DC）：`blank-cursor-moves=200 delta=0`（空白零重绘）、`gdi-handles 104→105 delta=1`（容差内）、`RESULT=PASS`。
- 结论：无效尺寸/分配失败/尺寸变化下可恢复完整绘制、原生子窗重绘、GDI 释放——双缓冲恢复正确。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；屏幕兼容 DC + `-paintprobe`；默认 GDI。

## 已验

- INJECT `checks/D11-paintbuffer.log`（复用/增大/非法/reset/无泄漏）。
- LOCAL `checks/D11-paintprobe.log`（零空白重绘、GDI delta=1、RESULT=PASS）。

## 参考（R09 双缓冲）

- 参考 R09 双缓冲/无效尺寸；采纳：复用/重建、非法可恢复、release 释放。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30PaintBufferRecover' -v   # 0，PASS
go run ./cmd/opstool -render gdi -paintprobe                 # 0，RESULT=PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（正确）。新增 `cmd/opstool/ui_night30_shell_paintbuffer_windows_test.go`（1 用例）。
