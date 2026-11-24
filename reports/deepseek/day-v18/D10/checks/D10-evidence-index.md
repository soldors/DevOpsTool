# D10 evidence index — candidate ↔ verified evidence ↔ gaps

Source: day-v18 合并基线 66dc514；构建机 Win11 26300 Arch64；Go1.26.1 + Win7 补丁 Go。

## Verified on current machine (LOCAL — 冒烟 exit 0)
| Candidate | PE | SHA256 | LOCAL smoke |
| --- | --- | --- | --- |
| opstool-day-x64.exe | x86-64 | 128E663B52EA795FA77499F8849047CB05FF14A80CD57A7BEAEEE1DCEFE12445 | exit 0 |
| opstool-day-x86.exe | i386 | A79A9EBD9223A088A9ED2A25FA1E57B55FC308A08962B269ADB1B3DB21166FD6 | exit 0 |
| OpsTool-Win7-x64.exe | x86-64 | 567F8F58EA96C3391CA134BBF049B5347AEBB45C2EBDD76BB7EB8BF49892A61C | exit 0 |
| OpsTool-Win7-x86.exe | i386 | 285A565AF5D6E7286715721191D845746C2C1054B5224DA30BE724443ADB7562 | exit 0 |

## Per-machine binding (verified vs gap)
| Machine / env | Evidence level | Status | Where |
| --- | --- | --- | --- |
| 当前机 Win11 26300 x64（全部4候选 GDI 冒烟） | LOCAL | PASS | 本表 + D3/D6 checks |
| 当前机双屏放置（同 DPI） | LOCAL | 验证 | D5 checks/D5-dual-screen-placement.log |
| 独立 Win7 SP1 x86（首帧/Scintilla/字体/再启） | TARGET | 缺项 | D3 补测步骤 |
| 独立 Win10 x64（运行/切页/关闭/重开） | TARGET | 缺项 | D6 Win10 手测包 |
| 不同 DPI 跨屏 + RDP 重连 | TARGET | 缺项 | D5 补测步骤 |
| 真实中文 IME 前台组合 | TARGET(前台) | 缺项 | D4 补测步骤 |
| UIA 事件通知 | TARGET | 缺项（事件 ABI 未接线） | D9 Codex 建议 |

## Reuse / gaps
- 复用 night-v14 D6 / v17 D5-D10 采集方式；本轮在 66dc514 基线上重建并取新 SHA256（源码已变化）。
- 目标机 TARGET 缺项单列，不并入 LOCAL。
