# V1413 · INTEGRATION（顶栏、图标、字体与真实跨 DPI）
- start `v14-V1413-start`=V1411-end；end `v14-V1413-end`。无新增生产源码。
- 接口/锚点：`initialWindowRect`、`onDpiChanged`（px=round(logical*DPI/96)）、`topBarControls`/`hitTestClient`、`paintFindBar`；顶栏46/会话40/工具行32/侧栏268·208/状态28/行高34/详情320/圆角6·8。
- 复验：`go run ./cmd/opstool -render gdi -paintprobe`、`-keyboardprobe`、`-smoke gdi/d2d`、`night_capture.ps1 -Dpi 120`（模拟）。待实机：真 125/150、多屏、RDP、Win7 字体。
