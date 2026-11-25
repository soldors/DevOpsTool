# D3646 · 窗口矩形记录（复跑输入）
见 checks/D3646-window-rect.log：
- 本机 Win11 build26300 x64，AppliedDPI=144（150%）。
- 候选 dist/v33-win-x64.exe（SHA256 93EB37CE…DAD70，源码当前 HEAD）启动成功，窗口 `[287,176,1420,843]`、客户区 1133x666。
复跑：`pwsh -NoProfile -File tasks/long-run-v33/drivers/deepseek/candidate_runtime.ps1 -ExeList <exe> -OutFile <log>`
<!-- group10 -->
