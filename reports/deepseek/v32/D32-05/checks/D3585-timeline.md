# D3585 · 从自有 HWND 与日志生成整条时间线 — PASS(SOURCE)
| 时刻源 | 内容 | 证据 |
| 启动 | PID/HWND/窗口矩形 | D3556-runtime.log |
| 首帧 | UIA ROOT bounds 与窗口一致 | D3560-cand-dump.log |
| 执行 | runID（mock）/ 历史追加 | D3581-3584-json.log |
| 复制/导出 | 剪贴板写入、CSV 行 | 同上 |
| 关闭 | 无残留进程 | D3559-close-cleanup.md |
时间线可在同一组日志中按“进程→窗口→操作→终态”串联。
<!-- handoff 3581 -->
