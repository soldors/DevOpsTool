# D3503 · 客户端与目标进程架构、PID、HWND（避免订错实例）
| 项 | 实测值 | 来源 |
| 客户端架构 | x64（185856B）/ x86（150528B） | D3502/D3505 receiver 首行 arch |
| 目标进程 | fixture pid=36752（x64 运行）、43628（x86 客户端配 x64 fixture） | receiver 第二行 |
| 目标窗口 | hwnd=0x0D0962（x64）、0x520934（第二轮） | receiver `fixture hwnd=` |
| 订阅范围 | TreeScope_Subtree，PID 绑定目标进程 | receiver argv[2] |
结论：接收器按 PID 定位目标窗口，日志同时打印 arch/PID/HWND，可直接排除订错实例。
