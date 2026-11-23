# V1001 · INTEGRATION（窗口壳层、DPI 与原型校准）

## 包起止与范围

- start：`v10-V1001-start` = `03625d9`；end：`v10-V1001-end`
- 本包无生产源码改动（窗口壳层沿用 v9 交付并经真实截图/测试复核）；证据仅在 `reports/deepseek/v10/V1001/`。未触 GLM/共享文件。

## 关键接口 / 契约

- `initialWindowRect(area)`：居中 + 物理上限夹紧（宽 `min(1700, areaW-px16)`、高 `min(1000, areaH-px40)`、默认 1280×800）。
- `hitTestClient` / `topBarControls` / `topBarModules`：标题空白=`hitCaption`(2)、品牌/导航/主题/设置/窗口按钮=`hitClient`。
- 单次 DPI 换算 `px=round(logical*DPI/96)`；`onDpiChanged` 应用 lParam 建议 RECT。
- 字体：brand=Segoe UI / mono=Consolas / ui=Microsoft YaHei UI（回退 Courier New）。

## 共享接线

- 无新增动作/字段；窗口分发与 IME 归 DeepSeek（本线），共享 `interaction/app` 未改。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
# 真实窗口：解锁桌面运行 opstool -render gdi，拖动/双击/最小化/居中
```

## 待实机

- 多屏/混合 DPI/RDP（D996–D1000）；Win10/Win7 SP1（D1002–D1004）；真实 100/125% 系统缩放。
