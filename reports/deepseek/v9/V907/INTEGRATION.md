# V907 · INTEGRATION（实验性 UIA 原生桥与客户端验证）

## 包起止与范围

- start：`v9-V907-start` = `0f5f3b6`；end：`v9-V907-end`
- 新增 `cmd/opstool/ui_v9_a11y_windows.go(+_test)`；`reports/deepseek/v9/V907/`。未改 Codex 的 `main_windows.go`/窗口过程。

## 关键接口

- 本线（纯逻辑）：`a11yParent`/`a11yChildAt`/`a11yScreenBounds`/`a11yVisibleTree`/`a11yScaleRect`（+`a11yFindByRuntimeID`/`runtimeIDEq`）。
- 复用：v8 `enumerateA11y()`（`ui_v8_a11y_windows.go`）、`a11yProviderEnabled`/`setUIAExperimental`、`probeUIAutomationCore()`、`-uia-probe`。

## 需 Codex 接线的最小 diff（真实 provider）

```go
// native_windows.go 窗口过程：
case wmGetObject:
    if d.a11yProviderEnabled() && probeUIAutomationCore() {
        return uiaReturnRawElementProvider(hwnd, wParam, lParam, providerFromEnum(d.enumerateA11y()))
    }
    // 默认 DefWindowProc（GDI 不变）
```
- `providerFromEnum`：把 `a11yNode` 映射 `IRawElementProviderSimple`；`Navigate Parent/Child` 用 `a11yParent`/`a11yChildAt`；`BoundingRectangle` 用 `a11yScreenBounds`（+`a11yScaleRect` 每 DPI）；`Invoke` 经 `a11yInvokeAction`→`postToUI`；隐藏零矩形不暴露（`a11yVisibleTree`）。
- 开关：`-uia` 或设置项，**默认关**（GDI）。

## 兼容边界

- 默认 `uiaExperimental=false`，零额外 COM/绘制；探针失败回退 GDI；模型不含 Scintilla 正文/凭据。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run TestV907 -v
go run ./cmd/opstool -uia-probe
# 接线后：交互桌面 Inspect 枚举控件树
```

## 待实机

- 真实 UIA 客户端（Inspect/Accessibility Insights）、读屏、Win7 SP1。
