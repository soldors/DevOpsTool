# V807 · INTEGRATION（实验性原生 UIA provider）

## 包起止与范围

- start：`v8-V807-start` = `03d7626`；end：`v8-V807-end`
- 新增 `cmd/opstool/ui_v8_a11y_windows.go(+_test)`；改 `cmd/opstool/native_windows.go`（+`uiaExperimental bool` 字段）；`reports/deepseek/v8/V807/`。未改 Codex 的 `main_windows.go`/`interaction_windows.go`。

## 关键接口

- `enumerateA11y() a11yNode`、`a11yNode.dumpEnum()/.find()/.count()`、`sanitizeA11yName`、`a11yProviderEnabled`/`setUIAExperimental`/`uiaExperimentalEnabled`。
- 数据源：v6 `buildAccessibleTree()`；探针 `probeUIAutomationCore()`（v7）；`-uia-probe`（main）。

## 需 Codex 接线的最小 diff（真实 provider）

```go
// native_windows.go 窗口过程增加：
case wmGetObject:
    if d.uiaExperimentalEnabled() && probeUIAutomationCore() {
        return uiaReturnRawElementProvider(hwnd, wParam, lParam, providerFromEnum(d.enumerateA11y()))
    }
    // 否则默认 DefWindowProc（GDI 不变）
```
- `providerFromEnum`：把 `a11yNode` 映射 `IRawElementProviderSimple`（Name=UIA_NamePropertyId、ControlType=Role、IsEnabled、IsSelected、BoundingRectangle、Navigate 按 Children；Invoke 经 `a11yInvokeAction`→既有 `postToUI`/`dispatch`）。
- 启用入口：建议 `-uia` 标志或设置项，**默认关**；关闭即回退 GDI（无残留）。发布隔离由 Codex 决定。

## 兼容边界

- 默认 `uiaExperimental=false`，零额外绘制/COM，恒走 GDI；探针失败亦回退。Scintilla 正文不入模型（原生子树自提供）。`layout.workArea`/共享表未改。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run TestV807 -v
go run ./cmd/opstool -uia-probe
# 接线后：交互桌面用 Inspect/Accessibility Insights 枚举控件树
```

## 待 Codex / 待实机

- Codex：WM_GETOBJECT + provider 实现、`-uia` 开关、默认启用裁决。
- 待实机：Inspect（D667）、读屏（D668）、Win7 候选（D675）。
