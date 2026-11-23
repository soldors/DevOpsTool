# V1009 · INTEGRATION（Windows 候选包和桌面矩阵终验）

## 五包起止索引（本线真实审查边界）

| 包 | start | end | 报告 |
| --- | --- | --- | --- |
| V1001 | v10-V1001-start 03625d9 | v10-V1001-end d6a743a | reports/deepseek/v10/V1001/ |
| V1003 | v10-V1003-start d6a743a | v10-V1003-end d9f11fd | reports/deepseek/v10/V1003/ |
| V1005 | v10-V1005-start d9f11fd | v10-V1005-end ec17464 | reports/deepseek/v10/V1005/ |
| V1007 | v10-V1007-start ec17464 | v10-V1007-end cf8290a | reports/deepseek/v10/V1007/ |
| V1009 | v10-V1009-start cf8290a | v10-V1009-end（本包 HEAD） | reports/deepseek/v10/V1009/ |

## 全量源码改动（本线 v10-deepseek，相对 v10-ui-baseline=03625d9）

- 新增 `cmd/opstool/ui_v10_a11y_windows.go(+_test)`（UIA provider 激活门 + WM_GETOBJECT 决策）。
- 前四包其余为证据/复核（窗口/SQL/IME 逻辑沿用 v7/v8/v9 且经 LOCAL/INJECT/LOOPBACK 验证）。未改 GLM/共享 `interaction/app/ops`。

## 产物

- 标准 x64/x86（dist/），Win7 x64/x86（dist/win7/，补丁 Go 构建），同一源码 SHA cf8290a；SHA256 见 FINAL。4 候选当前机 GDI 冒烟全 PASS。

## 需 Codex 最小接线 / 合并顺序

1. `native_windows.go nativeWindowProc` 增 `case wmGetObject: if d.handleGetObject(...) { return UiaReturnRawElementProvider(hwnd,wParam,lParam, providerFromEnum(d.enumerateA11y())) }`（默认 GDI）。`providerFromEnum` 由 v9 `enumerateA11y` + `ui_v9_a11y` 导航函数映射（V1007 INTEGRATION）。
2. 合并顺序：先合 `ui_v10_a11y_windows.go`（无副作用），再接 WM_GETOBJECT。UIA 默认启用与扩大覆盖由 Codex 裁决（建议默认关）。
3. 验证：`go build/vet/test` + `-uia-probe` + 交互桌面 Inspect。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
scripts\build.ps1 ; scripts\build.ps1 -Win7 -GoExe 'D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe'
dist\opstool-v10-x64.exe -smoke -render gdi
$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v
```

## 待实机

- Win7 SP1、Win10 独立、真实 125%/150% 缩放、RDP/多屏、真实 IME、读屏、系统剪贴板、Inspect UIA 客户端。
