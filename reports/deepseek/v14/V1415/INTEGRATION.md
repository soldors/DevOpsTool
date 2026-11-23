# V1415 · INTEGRATION（SQL 与 Windows 候选最终交接）
## 八包起止索引（本线真实审查边界）
| 包 | start | end | 分级 |
| --- | --- | --- | --- |
| V1401 | v14-V1401-start decfbed | v14-V1401-end 9def739 | 37 PASS / 13 PARTIAL |
| V1403 | v14-V1403-start 9def739 | v14-V1403-end 64febac | 41 PASS / 9 PARTIAL |
| V1405 | v14-V1405-start 64febac | v14-V1405-end b5e4c9b | 40 PASS / 10 PARTIAL |
| V1407 | v14-V1407-start b5e4c9b | v14-V1407-end 1c7b4f3 | 42 PASS / 8 PARTIAL |
| V1409 | v14-V1409-start 1c7b4f3 | v14-V1409-end 8a15295 | 49 PASS / 1 PARTIAL |
| V1411 | v14-V1411-start 8a15295 | v14-V1411-end c9c15c7 | 49 PASS / 1 PARTIAL |
| V1413 | v14-V1413-start c9c15c7 | v14-V1413-end 912e862 | 39 PASS / 11 PARTIAL |
| V1415 | v14-V1415-start 912e862 | v14-V1415-end（本包 HEAD） | 48 PASS / 2 PARTIAL |
| 合计 | | | 345 PASS / 55 PARTIAL / 0 BLOCKED |
## 构建与复验
标准：`$env:GOARCH=amd64|386; go build -o dist/opstool-v14-{x64,x86}.exe ./cmd/opstool`。
Win7：`scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe`。
端到端：`check-uia-fragments.ps1 -X64 -X86`（6）、`TestLiveLoopback`（7）、paintprobe/keyboardprobe/GDI-D2D。
## 待实机
Win7 SP1 x64/x86、独立 Win10、真实 100/125/150%、多屏/负坐标、RDP、Narrator/Inspect、真实中文 IME、系统剪贴板、前台原生另存为。
