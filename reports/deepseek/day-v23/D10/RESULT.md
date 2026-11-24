# D10 · 真实 GDI 绘制循环与资源 · RESULT

Status: PASS

Evidence: LOCAL|checks/D10-paintprobe.log
Evidence: INJECT|checks/D10-paintloop.log

## 结论

- **有效内部内存 DC 上的真实绘制循环**（`-paintprobe`，应用自身有效 DC/位图，非 0 DC）：
  - `full-repaints requests=20 paintCount_delta=20`（20 次整帧请求=20 次绘制，无多余）；
  - **`blank-cursor-moves=200 paintCount_delta=0`**（空白悬停移动 200 次**零重绘**，符合期望 0）；
  - `resize-cycles=12 paintCount=33`、`minimize-restore paintCount=35`（调整大小/最小化还原重绘计数合理）；
  - **`gdi-handles start=104 end=103 delta=-1`**（尺寸反复切换 + 主题 + 裁剪后句柄**回落、无增长**）。
  - `RESULT=PASS`。
- **模型布局结果**另列：离屏 `paintBuffer.prepare(0,...)` 在本会话无有效屏幕 DC 时不可用（`TestD23PaintLoopRealDCHandleStable` 优雅 SKIP），真实验证以应用内部有效 DC 的 `-paintprobe` 为准。
- 无白帧/无空白悬停重复重绘/调整大小后句柄回落——满足验收；未发现可复现绘制重复需修复。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；**默认 GDI**（`-render gdi`）；`-paintprobe` 有效内部内存 DC。

## 已验（LOCAL，`checks/D10-paintprobe.log`）

- 见上：整帧 20/20、blank-cursor delta=0、resize 12→33、minimize-restore→35、GDI 104→103、RESULT=PASS。

## 已验（INJECT，`checks/D10-paintloop.log`）

- `TestD23PaintLoopRealDCHandleStable`：本会话离屏 buf 无屏幕 DC → SKIP（graceful）；真实验证走 paintprobe 有效内部 DC。

## 分层

- 真实有效 DC（paintprobe 内部位图）：PASS（整帧/空白悬停/调整大小/句柄回落）。
- 离屏自建 buf DC：本会话不可用（SKIP），不改变结论。
- 模型布局：GPIO 计数与重绘由 paintprobe 真实统计。

## 参考（DevTools/UI 规范）

- 默认 GDI、单次缩放；无重复无效重绘。实际采用点：`paint_probe_windows.go`（probe）、`paint_buffer_windows.go`（内存 DC）。

## 命令与退出码

```
go run ./cmd/opstool -render gdi -paintprobe   # 0，RESULT=PASS（blank-cursor delta=0，GDI 104→103）
go test ./cmd/opstool/ -run 'TestD23PaintLoopRealDCHandleStable' -v   # 0（本会话 SKIP：无屏幕 DC）
```

## 源码改动（本线所有权）

- 新增 `cmd/opstool/ui_v23_shell_paintloop_windows_test.go`（1 用例，graceful skip）。证据 2 日志。
