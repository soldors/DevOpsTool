# D3599 · 候选清单与整线最终状态（源构建/报告提交分列）
| 项 | 值 |
| 源码提交（构建源） | 四候选均在 `ba299bb3`（D32-05 start, v32-deepseek）构建 |
| 报告提交（证据） | D3551–D3555 证据提交 + 本包 D3596–D3600 |
| 候选路径 | `dist/cand/{v32-win-x64.exe,v32-win-x86.exe,OpsTool-Win7-x64.exe,OpsTool-Win7-x86.exe}`（本地，不入 Git） |
| SHA256 | x64 508408C5…737ED；x86 4F03467C…23554；Win7x64 63EAFB4F…15F3；Win7x86 E3831BA7…5F86 |
| 冒烟 | 四者 smoke=0、paintprobe PASS、keyboardprobe 六模块 OK |
| 整线计数 | 250 行（PASS 205 / PARTIAL 45 / BLOCKED 0，见 D3598-chain.log 与 D3600 台账） |
说明：报告提交不改变候选字节（构建源固定为 ba299bb3）。
<!-- group10 -->
<!-- handoff 3596 -->
