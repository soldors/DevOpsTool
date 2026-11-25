# D3594 · 共享缺口的最小复现与最短工序、可用工具链
| 缺口 | 最小复现 | 最短工序 | 工具链 |
| 原生 Scintilla 子窗名暴露草稿 | `uia_receiver --dump-tree <pid>` 看 ct=50033 节点 | 启动候选→dump | VS2022 + 接收器 |
| 外部 GDI 计数为 0 | `gdi_probe.ps1` → POSITIVE_COUNT=0 | 启动候选→采样 | PowerShell + GetGuiResources |
| FromPoint 归属受桌面干扰 | `--from-point` 返回他进程 pid | 独占桌面重跑 | 接收器 |
| UI 回环全链路 | 缺 OPSTOOL_PG_* | 注入五变量后跑 live 用例 | Go + PG 夹具 |
| Narrator/Inspect | 缺设备/独占桌面 | 按 D3531–D3535 步骤 | 系统读屏工具 |
<!-- handoff 3591 -->
