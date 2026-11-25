# D3556 · 四候选运行时启动（本机 Win11 build26300 / 150%）
`candidate_runtime.ps1` 结果（checks/D3556-runtime.log）：
| 候选 | 结果 | 窗口矩形 | 客户区 |
| v32-win-x64 | OK | [287,176,1420,843] | 1133x666 |
| v32-win-x86 | OK | 同上 | 1133x666 |
| OpsTool-Win7-x64 | OK | 同上 | 1133x666 |
| OpsTool-Win7-x86 | OK | 同上 | 1133x666 |
四者均以同一 `-size 1200x800` 启动、窗口类 `OpsToolWorkbench`、默认居中且尺寸一致（DPI 缩放后 1133x666）。
<!-- handoff 3556 -->
