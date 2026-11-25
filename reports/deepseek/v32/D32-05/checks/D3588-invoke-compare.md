# D3588 · x64/x86 外部 UIA 真实 Invoke 与事件对照
对候选（`-uia-experimental`）运行接收器 `OpsToolWorkbench <pid> --invoke`：
| 架构 | 订阅 | PROP | STRUCT | FOCUS | 非零 | 退出 |
| x64 | 三项 S_OK | 2 | 4 | 4 | 1 | 0 |
| x86 | 三项 S_OK | 2 | 4 | 4 | 1 | 0 |
- 事件源 pid 分别 57488 / 57976（各自实例），RuntimeID 形态一致（`[42,<hwnd>,4,1]`、`[42,<hwnd>,4,10]`）。
- Invoke 触发后 `PROP#2 IsEnabled new=1`、`STRUCT#3/4`、`FOCUS#3/4` 均到达外部客户端。
日志：checks/D3588-invoke-x64.log、D3588-invoke-x86.log。
<!-- group8 -->
<!-- g8b -->
<!-- handoff 3586 -->
