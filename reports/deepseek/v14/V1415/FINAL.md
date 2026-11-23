# V1415 · SQL 与 Windows 候选最终交接 · FINAL（D2461–D2510）
## 摘要
- 起始 `v14-V1415-start`=V1413-end。结论：50 轮，PASS 48 / PARTIAL 2 / BLOCKED 0。
- 环境 Win11 build26300；嵌入式 PG16；Win7 补丁 Go go-win7-local-1.26.1。
## 四候选（同一源码 HEAD，当前机 GDI 冒烟全 PASS）
| 候选 | PE | SHA256 |
| --- | --- | --- |
| dist/opstool-v14-x64.exe | x86-64 | 78C22EBFF63735E2E531D636467F71A424B40307130F0427BF838D192C3DD1F5 |
| dist/opstool-v14-x86.exe | i386 | 39DD15F53307743FBE5AF6C28638BA5473A32CDC8696F7DCE46570DD24824246 |
| dist/win7/OpsTool-Win7-x64.exe | x86-64 | 7A75D80FCF445BD71803DC639A23B2805A7EEC311EC4A93E9A9422D18DF9E503 |
| dist/win7/OpsTool-Win7-x86.exe | i386 | D8E9CD82A631FD08A760148F7A276CC154279A481EBAE0EF1B0141EDAFCA2E4C |
## 端到端证据
- 四候选 GDI 冒烟 PASS（`checks/D2470-smoke.txt`）；PE/SHA（`D2466-D2474-candidates.txt`）。
- 外部 UIA 客户端跨进程 **6/6 PASS**（`D2486-uia-client.log`）；真库回环 **7/7 PASS**（`D2481-loopback.txt`）；paintprobe/GDI-D2D/keyboardprobe PASS（`D2480-*`/`D2478-*`/`D2479-*`）。
## 命令与退出码
`go build ./...` 0；`go vet ./...` 0；四候选 `-smoke gdi` 0×4；`check-uia-fragments.ps1` 0（6 PASS）；`TestLiveLoopback` 0（7 PASS）；`-paintprobe`/`-keyboardprobe`/`-smoke d2d` 0 PASS。
## 证据与十组 SHA
`checks/D2461-D2465.md`…`D2506-D2510.md`、`D2466-D2474-candidates.txt`、`D2470-smoke.txt`、`D2478/2479/2480-*.log`、`D2481-loopback.txt`、`D2486-uia-client.log`；`shots/D2497-light.png`、`D2497-dark.png`。
十组 SHA：`0bc0fa0 10a32b2 5a25344 f8bf26a 641d0fa ea05144 4c93e00 bb8eaa2 88ac617 ec2caad`。
## 待验（PARTIAL 2 项）
- 已可用读屏机代表路径（D2488，无读屏）、真实中文 IME 编辑/查找（D2489，无 IME）：外部环境实测；客户端 API 与回环/构建已覆盖。
