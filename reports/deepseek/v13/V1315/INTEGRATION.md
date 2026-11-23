# V1315 · INTEGRATION（标准与 Win7 候选构建和发布验收）
## 八包起止索引
| 包 | start | end | 分级 |
| --- | --- | --- | --- |
| V1301 | v13-V1301-start cf16dfc | v13-V1301-end 2fb67d2 | 35 PASS / 15 PARTIAL |
| V1303 | v13-V1303-start 2fb67d2 | v13-V1303-end 4f5ba3b | 45 PASS / 5 PARTIAL |
| V1305 | v13-V1305-start 4f5ba3b | v13-V1305-end cb6762a | 41 PASS / 9 PARTIAL |
| V1307 | v13-V1307-start cb6762a | v13-V1307-end afb139f | 44 PASS / 6 PARTIAL |
| V1309 | v13-V1309-start afb139f | v13-V1309-end 203fc67 | 48 PASS / 2 PARTIAL |
| V1311 | v13-V1311-start 203fc67 | v13-V1311-end 73786e4 | 43 PASS / 7 PARTIAL |
| V1313 | v13-V1313-start 73786e4 | v13-V1313-end 51884c5 | 49 PASS / 1 PARTIAL |
| V1315 | v13-V1315-start 51884c5 | v13-V1315-end（本包 HEAD） | 39 PASS / 11 PARTIAL |
| 合计 | | | 344 PASS / 56 PARTIAL / 0 BLOCKED |
## 构建与复验
标准：`$env:GOARCH=amd64|386; go build -o dist/opstool-v13-{x64,x86}.exe ./cmd/opstool`。
Win7：`scripts\build.ps1 -Win7 -GoExe D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe`。
端到端：`check-uia-fragments.ps1 -X64 -X86`（6路径）、`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback`（7）、paintprobe/keyboardprobe。
## 待实机
Win7 SP1 x64/x86、独立 Win10、真实 100/125/150%、多屏/负坐标、RDP、Narrator/Inspect、真实中文 IME、系统剪贴板、前台原生另存为。
