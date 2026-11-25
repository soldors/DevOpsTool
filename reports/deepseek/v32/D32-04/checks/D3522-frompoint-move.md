# D3522 · 窗口移动后外部 FromPoint 找到同一节点 — PARTIAL(LOCAL)
- 移动后 `ROOT bounds` 随窗口更新为 `[487,296,1620,963]`（与 GetWindowRect 一致），证明坐标随窗口移动正确平移。
- FromPoint 在同一屏幕点返回的是 **另一个进程的窗口**（`pid=39180`，控制台窗口，name 为 exe 路径），而非目标 `pid=41540`。
- 原因：本机桌面非独占，控制台窗口覆盖了该点；按执行约定停止前台步骤并记录实际层级。
复跑：独占桌面（仅本应用在最前）→ `--from-point <pid> <x> <y>` 应返回 `pid=<目标>` 与 matcing RuntimeID。
日志：checks/D3522-dump-after-move.log、D3522-frompoint-before/after-move.log。
