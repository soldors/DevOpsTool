# V707 · INTEGRATION（原生无障碍最小验证）

## 包起止与范围

- start：`v7-V707-start` = `0f32f04`；end：`v7-V707-end`
- 新增 `cmd/opstool/ui_v7_a11y_windows.go(+_test)`；改 `cmd/opstool/native_windows.go`（+uiaExperimental 字段）；`reports/deepseek/v7/V707/`。未改共享 `main/interaction/app`。默认走 GDI，实验默认关。

## 关键接口

- `setUIAExperimental(bool)` / `uiaExperimentalEnabled() bool`
- `probeUIAutomationCore() (available, freshlyLoaded bool)`
- `a11yInvokeAction(name) (action,bool)` / `a11yInvokeAllowed(name) bool`
- `a11yCoverage() (supported, unsupported []string)`
- 数据源：v6 `buildAccessibleTree()`（`ui_v6_a11y_windows.go`）。

## 需 Codex 接线 / 裁决（真实 UIA provider）

1. **WM_GETOBJECT**（共享 `native_windows.go` 窗口过程或 `main`）：当 `d.uiaExperimentalEnabled()` 且 `probeUIAutomationCore()` 可用时，对 `WM_GETOBJECT` 返回 `UiaReturnRawElementProvider`；否则默认 `DefWindowProc`（GDI 不变）。最小接线示意：
   ```go
   case wmGetObject:
       if d.uiaExperimentalEnabled() {
           return uiaReturnRawElementProvider(...) // provider 由 buildAccessibleTree 映射
       }
   ```
2. **Provider 实现**：`IRawElementProviderSimple` 根（窗口）→ 子 provider 由 `buildAccessibleTree()` 节点映射（Name/ControlType/IsEnabled/IsSelected/BoundingRectangle/Navigate）；`Invoke` 调 `a11yInvokeAction` 并经既有 `dispatch`/`postToUI` 回 UI 线程。
3. **实验开关入口**：建议 `-uia` 标志或设置项（默认关）；关闭即回退 GDI（无残留）。
4. **裁决点**：是否默认启用（建议保持实验/按需，Win7 读屏实测后再定）。

## 兼容边界

- 关闭实验时零额外绘制/COM，恒走 GDI；探针失败亦回退。语义树即时构建，无悬挂节点。Scintilla 正文交由原生子树，不重复。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run TestV707 -v
go run ./cmd/opstool -smoke -render gdi
# Explore/Accessibility Insights（交互桌面）：枚举控件树核对 模块导航/执行查询/停止
```

## 待 Codex / 待实机

- Codex：WM_GETOBJECT + provider 接线、实验开关入口、默认启用裁决。
- 待实机：真实读屏、Accessibility Insights/Inspect（D518）、Win7 SP1 客户端枚举（D523）。
