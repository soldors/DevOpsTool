# V801 · INTEGRATION（窗口外壳与跨 DPI 绘制）

## 包起止与范围

- start：`v8-V801-start` = `9fbe2c6`；end：`v8-V801-end`
- 新增 `cmd/opstool/ui_v8_shell_geometry_windows_test.go`；`reports/deepseek/v8/V801/`（PROGRESS.csv / FINAL.md / INTEGRATION.md / shots / checks）。
- 未改生产源码（窗口居中/命中/图标/字体沿用 v7 交付并经测试复核）；未触碰 GLM 页面与共享 `interaction/app/main`。

## 关键接口 / 契约

- `initialWindowRect(area wapi.RECT) wapi.RECT`（居中 + 物理上限夹紧：宽 `min(1700, areaW-px16)`、高 `min(1000, areaH-px40)`、默认 1280×800）。
- `hitTestClient`/`topBarControls`/`topBarModules`：标题空白=`hitCaption`，品牌/导航/主题/设置/窗口按钮=`hitClient`。
- 单次 DPI 换算：所有绘制与命中 rect 均 `px(logical)`；`onDpiChanged` 重建字体+布局。

## 兼容边界

- `layout.workArea`、`paintModule`、`paintHistoryTable` 调用方式不变；`toolbarHeight=48`/`sqlToolStripHeight=32` 隔离；六模块首屏与输入（keyboardprobe）通过。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV801|TestWindowCaption|TestInitialWindowRect' -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
```

## 待 Codex / 待实机

- 待实机：多屏/跨屏 DPI（D582）、Win7/Win10 真实缩放（D583）、RDP（D584）。本包无新增共享动作或字段，无需 Codex 接线。
