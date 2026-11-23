# G532/G539/G551 · DevTools R10 采纳记录

参考：`internal/ui/layout/shell.go Shell.Shutdown`、`internal/modules/ssh_terminal/workspace.go Shutdown/shutdownTabsConcurrently`、`workspace_shutdown_test.go` @ 8970b93。

## 读过的真实代码
- `Shutdown`：收集各页 stop 函数 → `shutdownTabsConcurrently`。
- `shutdownTabsConcurrently`：并发执行、按下标聚合错误（顺序与页签一致）、可断言并行性（闸门按总耗时判）。

## 采纳方式与落点
1. **并发收尾**：新增 `sshShutdownAll(d, timeout)`（ui_v7_modules_shutdown_windows.go）——每会话 goroutine 执行 cancelSSHWork + sshLive.disconnect，按会话聚合错误、限时（对齐并发停机 + 限定等待，G449/G534/G538）。
2. **窗口关闭接线**：建议 Codex 在 WM_CLOSE/OnDestroy 调 `sshShutdownAll(d, 3s)`（G468 交接的窗口级聚合）；接线前逐会话清理路径已由 V604/V610 套件出证。
3. **错误聚合**：首错返回 + 按下标可定位（DevTools 按下标归位语义）。

## 差异
- DevTools 页签持有 Gio view.Shutdown；OpsTool 会话取消句柄 + live disconnect（同步快速）。
- 并行可断言闸门：本线以 3s 限时 + 基线耗时断言（G534）替代。
