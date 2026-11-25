# D3509 · 跨进程 ChildRemoved 后比对原完整 ID 与源窗 PID
- provider 层：`TestV32UIAChildRemovedKeepsIdentity` — 节点移除后 provider 被 drop（count=0），源窗 hwnd 身份保持（未被其他窗口覆盖）。
- 外部层：dump 的根/子节点 RuntimeID 前缀为 `42,<hwnd 派生>`，据此可确认事件源窗 PID 与节点归属（见 D3507）。
- 缺项：真实跨进程 ChildRemoved 事件的外部捕获需在触发移除的同一会话中进行（D3513 组补齐结构事件监听）。
