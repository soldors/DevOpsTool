# D3524 · 恢复并重新枚举后核对屏幕坐标与 RuntimeID — PASS(LOCAL)
- 恢复后窗口 `[487,296,1620,963]`，重新 dump 的 `ROOT bounds` 与之逐值一致，RuntimeID 仍为 `[42,1509620]`
  （同一 hwnd 派生前缀，未因最小化/恢复而更换身份）。
日志：checks/D3524-dump-after-restore.log、D3521-3525-coords.log。
<!-- reopen-group5 -->
