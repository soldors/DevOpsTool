# D13 · 双缓冲失败恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/D13-paintbuffer.log
Evidence: LOCAL|checks/D13-paintprobe.log

## 结论

- **paintBuffer 缓冲契约**（`paint_buffer_windows.go`，本线所有权）实测（INJECT）：
  - 正常尺寸 `prepare=true`（创建缓冲、dc 有效）；**非法尺寸(<=0) → false 且不破坏已有缓冲**（下一帧可恢复）。
  - **复用**：较小尺寸沿用现有缓冲（dc 不变）；**增大**超出当前尺寸 → 重建（新尺寸）。
  - `release` 清空 dc/bitmap；**反复 prepare/release 20 次 GDI 无泄漏**（base=1→after=1）。
- **真实绘制循环**（LOCAL，`-paintprobe` 有效内部 DC）：`full-repaints requests=20 paintCount_delta=20 buffered_hits=21`（每次双缓冲命中）、`blank-cursor-moves=200 delta=0`（空白零重绘）、`resize-cycles=12`、`minimize-restore` 恢复、`gdi-handles 104→103`、`RESULT=PASS`。
- 结论：缓冲创建失败/非法尺寸/尺寸变化/最小化恢复下可恢复完整绘制、命中有效、资源释放——双缓冲恢复正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实屏幕兼容 DC + `-paintprobe` 有效内部 DC；默认 GDI。

## 已验

- INJECT `checks/D13-paintbuffer.log`（契约：复用/增大/非法/reset/无泄漏）。
- LOCAL `checks/D13-paintprobe.log`（20 全重绘命中、空白 0 重绘、缩放/最小化恢复、GDI 104→103、RESULT=PASS）。

## 绘制请求/命中/句柄

- 全窗重绘 20 请求 → 20 命中（buffered_hits 累计 21）；空白移动 0 增量；GDI 净 -1（无泄漏）。

## 参考（R09 绘制/双缓冲）

- 参考 R09 双缓冲/无效尺寸；采纳：尺寸复用/重建、非法尺寸可恢复、release 释放。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28PaintBufferContract' -v   # 0，PASS
go run ./cmd/opstool -render gdi -paintprobe                  # 0，RESULT=PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（缓冲契约正确）。新增 `cmd/opstool/ui_v28_shell_paintbuffer_windows_test.go`（1 用例）。
