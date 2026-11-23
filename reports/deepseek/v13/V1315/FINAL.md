# V1315 · 标准与 Win7 候选构建和发布验收 · FINAL（D2061–D2110）
## 摘要
- 起始 `v13-V1315-start`=V1313-end。结论：50 轮，PASS 39 / PARTIAL 11 / BLOCKED 0。
- 环境 Win11 build26300；嵌入式 PG16；Win7 补丁 Go go-win7-local-1.26.1（go1.26.1）。
## 四候选（同一源码 HEAD，当前机 GDI 冒烟全 PASS）
| 候选 | PE | SHA256 |
| --- | --- | --- |
| dist/opstool-v13-x64.exe | x86-64 | 478A8348C0B1F21CAA24BCD9459C129AFA9BF4D34142E6404CE5872D142EE547 |
| dist/opstool-v13-x86.exe | i386 | ADCC32C82E2B5FB41284B766BA1C216CFF976C78C00221D9BCBAF29E841D1DA3 |
| dist/win7/OpsTool-Win7-x64.exe | x86-64 | 7A75D80FCF445BD71803DC639A23B2805A7EEC311EC4A93E9A9422D18DF9E503 |
| dist/win7/OpsTool-Win7-x86.exe | i386 | D8E9CD82A631FD08A760148F7A276CC154279A481EBAE0EF1B0141EDAFCA2E4C |
## 端到端证据
- 四候选 GDI 冒烟 PASS（`checks/D2069-smoke.txt`）；PE/SHA（`D2066-D2074-candidates.txt`）。
- 外部 UIA 客户端跨进程 **6/6 PASS**（`D2087-uia-client.log`）；真库回环 **7/7 PASS**（`D2091-loopback.txt`）；paintprobe/keyboardprobe PASS。
## 十组 SHA
`56174fd f60b50d 145dce6 da7a1ee 8fffdbe b752770 fd16bf5 66cafa1 ec601bc e9b7610`
## 待验（PARTIAL 11 项）
- 独立 Win7 SP1 x64/x86、独立 Win10（D2076-2078）、真实 100/125/150%（D2081/2082）、多屏/负坐标（D2083）、RDP（D2084）、读屏/Inspect（D2088）、真实 CSV 另存为（D2093）、系统剪贴板（D2094）、真实中文 IME（D2099）：目标环境实测；构建与当前机端到端已覆盖。
