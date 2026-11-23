# V1009 · Windows 候选包和 DeepSeek 桌面矩阵终验 · FINAL（D1161–D1210）

## 摘要

- 起始 `v10-V1009-start` = `cf8290a`（= V1007-end）；结论：50 轮，PASS 36 / PARTIAL 14（Win7 SP1/Win10/RDP/多屏/真实DPI/真实IME/读屏/剪贴板/UIA 客户端 环境缺失）/ BLOCKED 0。
- 环境：桌面未锁屏；OS Win11 内核 26300；本机 150%。
- **重要**：本包**四个候选 EXE 全部构建成功**（含用 `D:\Codes\DevOpsTool\.cache\go-win7-local-1.26.1\bin\go.exe` 补丁 Go 构建的 Win7 候选），并在当前 Win11 机上全部 GDI 冒烟 PASS。

## 四候选产物（同一源码 SHA cf8290a / v10-V1009-start）

| 候选 | PE 架构 | SHA256 |
| --- | --- | --- |
| dist/opstool-v10-x64.exe | x86-64 | C716C194904B84A8C74DC6C8A8F934AAA3EBADCE0151105C1157B7DFD33A35C7 |
| dist/opstool-v10-x86.exe | i386 | 068CA5D6AD32E94E3460C351A342C16C09203FC714544C37A46A608A7B77944C |
| dist/win7/OpsTool-Win7-x64.exe | x86-64 | B0197F6207E61F63F2F44CB1BC60B9F6D740913D6F318AAD0A1AEAC6ECF2A620 |
| dist/win7/OpsTool-Win7-x86.exe | i386 | 3CE972FB6C52974020BEB667619DE525471C13C191E910B46AA226D2A4D9CAD6 |

## 参考出处（R03/R07/R09）

- R03（VisibleDataIndices/WriteAtomic）；R07（layoutNavItem + 焦点测试法）；R09（palette/size/layoutWindowButton + TestNativeWindowTransitions）。采纳见各包 INTEGRATION。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0/0/0 | 通过（0 FAIL，checks/D1206-*.log） |
| `scripts\build.ps1`（标准） | 0 | dist/opstool-v10-x64/x86.exe |
| `scripts\build.ps1 -Win7 -GoExe <patchGo>` | 0 | dist/win7/OpsTool-Win7-x64/x86.exe |
| 4 候选 `-smoke -render gdi` | 0×4 | 全 PASS（当前 Win11 机） |
| `-smoke -render d2d` / `-paintprobe` / `-keyboardprobe` | 0 | PASS |
| `OPSTOOL_PG_LIVE=1 go test -tags live ... -run TestLiveLoopback` | 0 | 3 PASS（ReadOnly/WriteDenied/CSVConsistency） |

## 证据与十组 SHA

`checks/D1161-D1165.md`…`D1206-D1210.md`、`D1180-d2d-smoke.log`、`D1196-D1197-loopback.log`、`D1202-paintprobe.log`、`D1203-keyboardprobe.log`、`D1206-*.log`；`shots/D1201-760.png`、`D1201-1000.png`、`D1201-1440.png`、`D1187-dark.png`。
十组 SHA：`b51ca24`(D1161-1165) `dcd6e49`(D1166-1170) `7fb839d`(D1171-1175) `1d55d6d`(D1176-1180) `25c4e66`(D1181-1185) `815c3bd`(D1186-1190) `682ae72`(D1191-1195) `aeba24a`(D1196-1200) `47790c7`(D1201-1205) `0aa8264`(D1206-1210)。

## 待实机（PARTIAL / 复现）

- **Win7 SP1**（D1181–D1185）：将 `dist/win7/OpsTool-Win7-x64/x86.exe` 复制到 Win7 SP1 实机运行，核对启动/窗口/字体/子窗/最小化恢复。
- **Win10 独立**（D1186）：独立 Win10 机启动/退出 + 深色浅色标题栏。
- **真实 125%/150% 系统缩放**（D1189）：目标机系统缩放采集锚点（96/120/144 为 `-forcedpi` 模拟）。
- **RDP/多屏/负坐标**（D1191–D1194）：RDP 会话重连、第二块不同 DPI 显示器拖动。
- **真实系统剪贴板 / 真实中文 IME / 读屏 / UIA 客户端**（D1198/D1199/D1200）：交互桌面手动验收。
