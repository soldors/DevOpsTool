# V1101 · INTEGRATION（原生 UIA 子树与实际控件几何）

## 包起止与范围

- start：`v11-V1101-start` = `db6949a`；end：`v11-V1101-end`
- 新增 `cmd/opstool/ui_v11_a11y_children_windows.go(+_test)`（子树数据层）。未改 `native_windows.go`/`ui_v10_a11y_windows.go`（保持 v10 根 provider 原样，避免回归）。
- 证据仅 `reports/deepseek/v11/V1101/`。

## 关键接口（数据层）

- `exposedChildrenData() []a11yExposedChild`：从 v8 `enumerateA11y()` 派生白名单子节点（role∈Tab/Button/Text），含 runtimeID/Name/Role/Enabled/Selected/Rect。
- `runtimeIDForChild(ch) []int32`：根哨兵 42 + 语义 path（稳定）。
- `exposedChildScreenRect(ch, winX, winY) [4]float64`：客户区逻辑矩形 + 窗口原点（单次换算）。
- `childControlType(role) uintptr`：角色→UIA ControlType(Tab/Button/Text)。

## 需 Codex 平台侧接线（真实 provider 子树，按 C++ 参考）

参考 `D:\Codes\DevOpsTool\tasks\long-run-v11\uia-hwnd-reference\hwnd-fragment.cpp`（x64/x86 跨进程已验）：
1. 三**独立** IUnknown 接口：`IRawElementProviderSimple`、`IRawElementProviderFragment`、`IRawElementProviderFragmentRoot`，QUERYINTERFACE 各返回各自接口指针（非合并 vtable）。
2. 根 Simple `get_ProviderOptions = ProviderOptions_ServerSideProvider(0x2)`（**不要**加 ClientSide 0x1 / UseComThreading 0x20 除非需要）；根 `get_HostRawElementProvider` 返回 `UiaHostProviderFromHwnd(hwnd)`。
3. 根 FragmentRoot `Navigate(First/LastChild)` → 首/末子；子 Fragment `Navigate(Parent)` → 自定义根；子 `get_FragmentRoot` → 自定义根；子 `get_HostRawElementProvider` → 空；子 `GetRuntimeId` = SAFEARRAY{-1(UiaAppendRuntimeId), idx}；`get_BoundingRectangle` = 屏幕矩形。
4. `WM_GETOBJECT(UiaRootObjectId)` 仍 `UiaReturnRawElementProvider(hwnd, wp, lp, rootSimplePtr)`。
- 数据源可用本线 `exposedChildrenData()`（节点名/角色/矩形/runtimeID）。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run TestV1101 -v
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
go run ./cmd/opstool -uia-probe
# 外部客户端：opstool -render gdi -uia-experimental 后 PowerShell UIAutomationClient FromHandle(hwnd).FindAll(Descendants)
```

## 待实机 / 待裁决

- Go provider 子树/Invoke 跨进程验收（20 项 PARTIAL）交 Codex 按上述参考接线后复验。
- 负坐标多屏（无第二显示器）。
