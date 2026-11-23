# V1209 · Windows 发布候选与 SQL 端到端终验 · FINAL（D1661–D1710）

## 摘要

- 起始 `v12-V1209-start`=`f211ada`（=V1207-end）。结论：50 轮，PASS 37 / PARTIAL 13 / BLOCKED 0。
- 环境：Win11 内核 26300；嵌入式 PG16；Win7 补丁 Go `go-win7-local-1.26.1`。

## 四候选产物（同一源码 HEAD，当前机 GDI 冒烟全 PASS）

| 候选 | PE | SHA256 |
| --- | --- | --- |
| dist/opstool-v12-x64.exe | x86-64 | 4D7CE89E1781CFA9E70F1E406CFDE474CD1242D0F046548F0B3C490EEA65B83B |
| dist/opstool-v12-x86.exe | i386 | EC6798B3041181994A23C8FE8C6ACC955A620F1B94CE9D043573814CF61E8A88 |
| dist/win7/OpsTool-Win7-x64.exe | x86-64 | 7A75D80FCF445BD71803DC639A23B2805A7EEC311EC4A93E9A9422D18DF9E503 |
| dist/win7/OpsTool-Win7-x86.exe | i386 | D8E9CD82A631FD08A760148F7A276CC154279A481EBAE0EF1B0141EDAFCA2E4C |

## 端到端证据

- 四候选 GDI 冒烟 PASS（`checks/D1676-D1679-smoke.txt`）。
- **外部 UIA 客户端跨进程 6/6 PASS**（x64/x86 × default/invoke/cancel，`checks/D1699-D1700-uia-client.log`）。
- 真库回环 **7/7 PASS**（`checks/D1696-loopback.log`）。
- paintprobe PASS（blank 0、handles 104→103）、keyboardprobe PASS、D2D PASS。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build/vet/test ./...` | 0 | 0 FAIL |
| `scripts\build.ps1` + `-Win7 -GoExe <patchGo>` | 0/0 | 4 候选 |
| 4 候选 `-smoke gdi` | 0×4 | PASS |
| `check-uia-fragments.ps1 -X64 -X86` | 0 | 6 UIA_CLIENT PASS |
| `OPSTOOL_PG_LIVE=1 ... -run TestLiveLoopback` | 0 | 7 PASS |
| `-paintprobe`/`-keyboardprobe`/`-smoke d2d` | 0 | PASS |

## 证据与十组 SHA

`checks/D1661-D1665.md`…`D1706-D1710.md`、`D1666-D1672-builds.txt`、`D1676-D1679-smoke.txt`、`D1696-loopback.log`、`D1699-D1700-uia-client.log`、`D1704-*.log`；`shots/D1701-760/1440.png`、`D1687-dark.png`。
十组 SHA：`f0eabee 4a5e38b de1a1b6 7669799 5450781 59570f3 70aaed5 71585c5 4f79bbe 69547b1`。

## 待验（PARTIAL 13 项）

- **Win7 SP1/Win10 实机**（D1681-1688）、**真实 125%/150%**（D1689）、**RDP/跨屏/负坐标**（D1691-1694）、**系统剪贴板**（D1698）：目标环境实测；四候选已构建 + 当前机冒烟 + UIA 端到端 PASS。
