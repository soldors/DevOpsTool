# V1007 · INTEGRATION（实验 UIA 原生 provider 与真实客户端）

## 包起止与范围

- start：`v10-V1007-start` = `ec17464`；end：`v10-V1007-end`
- 新增 `cmd/opstool/ui_v10_a11y_windows.go(+_test)`（本线所有）。未改 `native_windows.go` 窗口过程（实验挂载分叉交 Codex，见下）。

## 关键接口

- `providerShouldActivate() bool`：`uiaExperimental && probeUIAutomationCore()`。
- `handleGetObject(wParam,lParam) bool`：仅当激活且 lParam∈{UiaRootObjectId 0xFFFFFFE7, OBJID_CLIENT 0xFFFFFFFC} 返回 true。
- `providerSupportedClients() []string`。
- 数据源（v9）：`enumerateA11y()`（root [42] + children + runtimeID/role/state/bounds）、`a11yParent`/`a11yChildAt`/`a11yScreenBounds`/`a11yVisibleTree`/`a11yScaleRect`。

## 需 Codex 接线的最小 diff（真实 provider）

`cmd/opstool/native_windows.go` `nativeWindowProc` switch 增：
```go
case wmGetObject: // WM_GETOBJECT = 0x003D
    if d != nil && d.handleGetObject(wParam, lParam) {
        return uiaReturnRawElementProvider(hwnd, wParam, lParam, providerFromEnum(d.enumerateA11y()))
    }
    // else fall through to DefWindowProc
```
- `providerFromEnum`：`a11yNode` → `IRawElementProviderSimple`（Name=UIA_NamePropertyId；ControlType 由 Role；IsEnabled/IsSelected；BoundingRectangle 用 `a11yScreenBounds`(+`a11yScaleRect`)；Navigate Parent/Child 用 `a11yParent`/`a11yChildAt`；Invoke 经 `a11yInvokeAction`→`postToUI`）；隐藏零矩形剔除（`a11yVisibleTree`）。
- 启用：`-uia` 或设置项，默认关（GDI）。**默认启用与扩大覆盖由 Codex 裁决。**

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV1007|TestV907|TestV807' -v
go run ./cmd/opstool -uia-probe
# 接线后：交互桌面 Inspect/Accessibility Insights 枚举控件树
```

## 待实机

- 真实 UIA 客户端（Inspect）、读屏（Narrator）、Win7 SP1、负坐标多屏。
