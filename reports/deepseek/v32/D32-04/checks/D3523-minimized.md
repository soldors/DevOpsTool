# D3523 · 最小化后 FromPoint 与可见节点归属 — PARTIAL(LOCAL)
- 最小化后 FromPoint 仍返回前台控制台窗口（pid=39180），无法在该桌面条件下判断产品节点的可见性归属。
- 已证：provider 层最小化/恢复不影响根 RuntimeID（D3524）。
复跑：独占桌面→最小化→FromPoint 应命桌面前景而非隐藏节点；恢复后再取应回到 `[42,<hwnd>]`。
