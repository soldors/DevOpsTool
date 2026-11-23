# V1303 · INTEGRATION（跨 DPI、原型像素和重绘体验）

- start `v13-V1303-start`=V1301-end；end `v13-V1303-end`。无新增生产源码（DPI/重绘/探针复核）。
- 关键入口/锚点沿用 v7-v12：`initialWindowRect`、`onDpiChanged`（单次换算 px=round(logical*DPI/96)）、`paintFindBar`、`hitTestClient`/`topBarControls`；顶栏46/会话40/工具行32/侧栏268·208/状态28/行高34/详情320/圆角6·8。
- 复验：`go run ./cmd/opstool -render gdi -paintprobe`、`night_capture.ps1 -Dpi 120`（模拟）、host150% 实拍。
- 待实机：真 125%/150%、多屏/负坐标、RDP。
