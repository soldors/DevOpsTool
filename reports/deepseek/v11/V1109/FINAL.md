# V1109 · Windows 交付矩阵、真实显示与候选包复验 · FINAL（D1411–D1460）

## 摘要

- 起始 `v11-V1109-start`=`dfb0d59`（=V1107-end）。结论：50 轮，PASS 37 / PARTIAL 13 / BLOCKED 0。
- 环境：Win11 内核 26300；桌面未锁屏；嵌入式 PostgreSQL 16 回环可用；Win7 补丁 Go `D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe`（go1.26.1）可用。

## 四候选产物（同一源码 SHA `dfb0d59` / v11-V1109-start 树）

| 候选 | PE | SHA256 |
| --- | --- | --- |
| dist/opstool-v11-x64.exe | x86-64 | 40F7492A373BADE8B8784E5B18715346E4A9BE12878F429EAB42D97B40522EDD |
| dist/opstool-v11-x86.exe | i386 | 8EAA36D149F1B635060C5A52A65DC4A31EEC073F7F1F9BB8D4C31E8A55C97C99 |
| dist/win7/OpsTool-Win7-x64.exe | x86-64 | 26FB62857BDECAD53079C25EF76D6852A43FEC5B1C55B8E68C28645403783011 |
| dist/win7/OpsTool-Win7-x86.exe | i386 | 9AFB9DD02D85981124E2B9876D400EEDB50553C4ED81866C1315C432BDC8C409 |

四候选在当前 Win11 机 GDI 冒烟全 PASS（`checks/D1419-D1425-smoke.txt`）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0/0/0 | 0 FAIL |
| `scripts\build.ps1`（标准）/ `-Win7 -GoExe <patchGo>` | 0/0 | 4 候选 |
| 4 候选 `-smoke -render gdi` | 0×4 | 全 PASS |
| `-paintprobe` | 0 | PASS（blank 0、handles 104→103） |
| `-keyboardprobe` / `-smoke d2d` / `-uia-probe` | 0 | PASS / available |
| `OPSTOOL_PG_LIVE=1 go test -tags live ... -run TestLiveLoopback` | 0 | 7 PASS |

## 证据与十组 SHA

`checks/D1411-D1415.md`…`D1456-D1460.md`、`D1416-D1425-builds.txt`、`D1419-D1425-smoke.txt`、`D1452-*.log`、`D1442-uiaprobe.log`；`shots/D1431-1440-light.png`、`D1437-dpi120.png`、`D1430-dark.png`。
十组 SHA：`e75aac3 eb549e1 251da0e febd940 5015236 52058cc 4d739fc ec414df 0a176b5 cfd49d4`。

## 待验（PARTIAL 13 项）

- **Win7 SP1 实机**（D1426–1428/1433）：Win7 x64/x86 候选已构建 + 当前机 GDI 冒烟；目标机首帧/图标/字体/DPI 待实测。
- **独立 Win10**（D1429）、**真实 100%**（D1436）、**跨屏/负坐标**（D1439）、**RDP**（D1440）。
- **真实中文 IME**（D1441）、**实验 UIA 客户端遍历+Invoke**（D1443，Go 子树 PARTIAL，参考已验）、**Narrator/Inspect**（D1444）、**真实另存为**（D1448）、**系统剪贴板**（D1449）。
