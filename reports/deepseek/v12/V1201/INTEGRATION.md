# V1201 · INTEGRATION（实验 UIA 焦点、读屏与窗口退出）

## 包起止与范围

- start：`v12-V1201-start`=`964c3d6`；end：`v12-V1201-end`
- 本包无新增生产源码（v11 交付的 `ui_v11_a11y_fragment_windows.go` + point ABI 汇编已由 Codex 集成于 9adbbdf，v12 直接用真实入口验证）。证据 `reports/deepseek/v12/V1201/`。

## 关键接口（v11 已集成，本包验证）

- `uiaWindowProvider` / `uiaView` / `uiaItem`（ui_v11_a11y_fragment/view）：IRawElementProviderSimple+Fragment+FragmentRoot，`ProviderOptions=ServerSideProvider`，根 `get_HostRawElementProvider=UiaHostProviderFromHwnd`，子 `get_FragmentRoot=自定义根`。
- `ui_v11_a11y_point_windows_amd64.s` / `_386.go`：ElementFromPoint ABI（按架构）。
- 数据源：`ui_v11_a11y_children_windows.go exposedChildrenData()`。
- 对外验证：`tasks\long-run-v11\check-uia-fragments.ps1`（跨进程 PowerShell UIAutomationClient）。

## 复验命令

```powershell
go build ./...
dist\opstool-v12-x64.exe -smoke -render gdi
pwsh -NoProfile -File tasks\long-run-v11\check-uia-fragments.ps1 -X64 dist\opstool-v12-x64.exe -X86 dist\opstool-v12-x86.exe
```

## 兼容边界 / 待实机

- 实验默认关（GDI）；`-uia-experimental` 开启子树。
- 待实机：真实 Narrator/Inspect、负坐标多屏、次级窗口失效并发夹具。默认启用与扩大覆盖交 Codex 裁决。
