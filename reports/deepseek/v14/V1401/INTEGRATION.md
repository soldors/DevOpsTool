# V1401 · INTEGRATION（独立 Windows 目标机与离线验收）
- start `v14-V1401-start`=`decfbed`；end `v14-V1401-end`。无新增生产源码（候选构建/矩阵复核）。
- 构建：`$env:GOARCH=amd64|386; go build -o dist/opstool-v14-{x64,x86}.exe ./cmd/opstool`；`scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe`。
- 冒烟：`<cand> -smoke -render gdi`；UIA：`tasks/long-run-v11/check-uia-fragments.ps1`。
- 待实机：Win7 SP1、Win10、RDP、多屏。
