# V1301 · INTEGRATION（Windows 实机矩阵与 Win7 兼容收口）

## 包起止与范围

- start：`v13-V1301-start`=`v13-ui-baseline`=`cf16dfc`；end：`v13-V1301-end`
- 本包无新增生产源码（构建/候选/探针/实机矩阵复核）；证据 `reports/deepseek/v13/V1301/`。

## 构建与候选

- 标准：`$env:GOARCH=amd64; go build -o dist/opstool-v13-x64.exe ./cmd/opstool`；`GOARCH=386` → x86。
- Win7：`scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe` → dist/win7/OpsTool-Win7-{x64,x86}.exe。
- 冒烟：`<cand> -smoke -render gdi` 均 PASS。

## 共享接线

- 无共享动作改动。目标机（Win7 SP1/Win10/RDP）实跑需授权环境；构建与当前机证据已列。

## 待实机

- Win7 SP1 x64/x86、独立 Win10、RDP 重连：目标环境实测首帧/控件/字体/DLL。
