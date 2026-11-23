# V1109 · INTEGRATION（Windows 交付矩阵、真实显示与候选包复验）

## 五包起止索引（本线真实审查边界）

| 包 | start | end | 分级 |
| --- | --- | --- | --- |
| V1101 | v11-V1101-start db6949a | v11-V1101-end b4c4748 | 30 PASS / 20 PARTIAL |
| V1103 | v11-V1103-start b4c4748 | v11-V1103-end 24ec141 | 26 PASS / 24 PARTIAL |
| V1105 | v11-V1105-start 24ec141 | v11-V1105-end e805aa2 | 44 PASS / 6 PARTIAL |
| V1107 | v11-V1107-start e805aa2 | v11-V1107-end dfb0d59 | 45 PASS / 5 PARTIAL |
| V1109 | v11-V1109-start dfb0d59 | v11-V1109-end（本包 HEAD） | 37 PASS / 13 PARTIAL |
| 合计 | | | 182 PASS / 68 PARTIAL / 0 BLOCKED |

## 全量源码改动（本线 v11-deepseek，相对 v11-ui-baseline=db6949a）

- 新增 `cmd/opstool/ui_v11_a11y_children_windows.go(+_test)`（UIA 子树数据层，可测）。其余为证据/复核；未改 GLM/共享 `interaction/app/ops`。

## 四候选（同一源码 SHA dfb0d59）

见 FINAL 表；Win7 候选由 go-win7-local-1.26.1 补丁 Go 构建；四候选当前机 GDI 冒烟 PASS。

## 需 Codex 平台接线（UIA 子树/Invoke，V1101/V1103 的跨进程部分）

- 参考 `D:\Codes\DevOpsTool\tasks\long-run-v11\uia-hwnd-reference\hwnd-fragment.cpp`（x64/x86 跨进程已验虚拟 Button）：三独立 IUnknown 接口（Simple/Fragment/FragmentRoot）、根 `ProviderOptions=ServerSideProvider(0x2)` + `get_HostRawElementProvider=UiaHostProviderFromHwnd`、子 `get_FragmentRoot=自定义根`、`WM_GETOBJECT(UiaRootObjectId)` 返回根 Simple。数据源可用本线 `exposedChildrenData()`。接后外部客户端 `FromHandle(hwnd).FindAll(Descendants)` 复验。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
scripts\build.ps1 ; scripts\build.ps1 -Win7 -GoExe 'D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe'
dist\opstool-v11-x64.exe -smoke -render gdi
$env:OPSTOOL_PG_LIVE='1'; go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v
```

## 待实机 / 待裁决

- Win7 SP1、Win10 独立、真实 100%/125%/150%、RDP/跨屏、真实 IME、读屏、系统剪贴板、原生另存为、外部 UIA 客户端遍历+Invoke（Go provider 子树交 Codex 按参考接）。
