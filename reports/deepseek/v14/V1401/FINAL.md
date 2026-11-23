# V1401 · 独立 Windows 目标机与离线验收 · FINAL（D2111–D2160）
## 摘要
- 起始 `v14-V1401-start`=v14-ui-baseline=`decfbed`。结论：50 轮，PASS 37 / PARTIAL 13 / BLOCKED 0。
- 环境 Win11 build26300 host~150%（1707×1067）；Go std+Win7 补丁 go1.26.1。**无独立 Win7 SP1 / Win10 / RDP**。
## 四候选（同一源码 HEAD，当前机 GDI 冒烟全 PASS）
| 候选 | PE | SHA256 |
| --- | --- | --- |
| dist/opstool-v14-x64.exe | x86-64 | 78C22EBFF63735E2E531D636467F71A424B40307130F0427BF838D192C3DD1F5 |
| dist/opstool-v14-x86.exe | i386 | 39DD15F53307743FBE5AF6C28638BA5473A32CDC8696F7DCE46570DD24824246 |
| dist/win7/OpsTool-Win7-x64.exe | x86-64 | 7A75D80FCF445BD71803DC639A23B2805A7EEC311EC4A93E9A9422D18DF9E503 |
| dist/win7/OpsTool-Win7-x86.exe | i386 | D8E9CD82A631FD08A760148F7A276CC154279A481EBAE0EF1B0141EDAFCA2E4C |
## 命令与退出码
`go build ./...` 0；四候选 `-smoke gdi` 0×4 PASS；`check-uia-fragments.ps1` 0（6 UIA_CLIENT PASS）；`-paintprobe`/`-keyboardprobe`/`-smoke d2d` 0 PASS。
## 证据与十组 SHA
`checks/D2111-D2115-env.txt`、`D2116-D2124-candidates.txt`、`D2116-uia-client.log`、`D2121-D2124-smoke.txt`、`D2139-*.log`；`shots/D2139-light.png`、`D2139-dark.png`；`D2111-D2115.md`…`D2156-D2160.md`。
十组 SHA：`98d5a68 a02d419 4ed0cc3 1593ff1 f094b09 b899568 1655eac 344e5bd c678be1 51c2ba7`。
## 待验（PARTIAL 13 项）
- 独立 Win7 SP1 x64/x86（D2126-2135）：候选已构建 + 当前机冒烟 PASS，目标机首帧/DLL/字体/WOW64 待实测。
- 独立 Win10（D2136-2138）、RDP/多屏：目标环境实测。
