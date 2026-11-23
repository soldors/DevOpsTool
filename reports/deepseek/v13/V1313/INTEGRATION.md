# V1313 · INTEGRATION（窗口冷启动、恢复与关闭资源清理）
- start `v13-V1313-start`=V1311-end；end `v13-V1313-end`。无新增生产源码。
- 接口：窗口创建/`onDpiChanged`/`closeUIARoot` 生命周期；paintprobe、keyboardprobe、cold smoke。
- 复验：`go run ./cmd/opstool -render gdi -paintprobe`、`-keyboardprobe`、`-smoke -render gdi`。待实机：Win7/10/RDP。
