# V1301 · Windows 实机矩阵与 Win7 兼容收口 · FINAL（D1711–D1760）

## 摘要

- 起始 `v13-V1301-start`=`v13-ui-baseline`=`cf16dfc`。结论：50 轮，PASS 35 / PARTIAL 15 / BLOCKED 0。
- 环境：Win11 内核 build 26300，用户 admin，主屏 1707×1067（host ≈150% DPI）；Go 标准与 Win7 补丁均 go1.26.1。**无独立 Win7 SP1 / Win10 / RDP / 第二屏**。

## 四候选（同一源码 HEAD，当前机 GDI 冒烟全 PASS）

| 候选 | PE | SHA256 |
| --- | --- | --- |
| dist/opstool-v13-x64.exe | x86-64 | 478A8348C0B1F21CAA24BCD9459C129AFA9BF4D34142E6404CE5872D142EE547 |
| dist/opstool-v13-x86.exe | i386 | ADCC32C82E2B5FB41284B766BA1C216CFF976C78C00221D9BCBAF29E841D1DA3 |
| dist/win7/OpsTool-Win7-x64.exe | x86-64 | 7A75D80FCF445BD71803DC639A23B2805A7EEC311EC4A93E9A9422D18DF9E503 |
| dist/win7/OpsTool-Win7-x86.exe | i386 | D8E9CD82A631FD08A760148F7A276CC154279A481EBAE0EF1B0141EDAFCA2E4C |

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | 通过 |
| 四候选 `-smoke gdi` | 0×4 | PASS（candidates-smoke.txt） |
| `-paintprobe` / `-keyboardprobe` / `-smoke d2d` | 0 | PASS |

## 证据与十组 SHA

`checks/D1711-D1715-env.txt`、`D1716-D1719-candidates-smoke.txt`、`D1716-D1719-candidates-pe.txt`、`D1754-*.log`；`shots/D1712-win11-light.png`、`D1737-dark.png`；`D1711-D1715.md`…`D1756-D1760.md`。
十组 SHA：`c53ddf6 584dde5 e5cdbcb ef0b91c 10ea55b e145bda 87c5136 08e2f59 cf3a492 854417c`。

## 待验（PARTIAL 15 项）

- **Win7 SP1 x64/x86 实机**（D1721–1730）：候选已构建 + 当前机 GDI 冒烟 PASS；目标机首帧/控件/DLL/字体回退待实测。
- **独立 Win10**（D1731）、**RDP/重连**（D1746–1749）：环境缺失，附最短复验步骤。
