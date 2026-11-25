# D3347 · 真实设备缺项与一键复跑入口
缺项清单（均附复跑命令）：
1. Win7 SP1 x64 / Win10：目标机运行候选 → 见 D3312/D3313 手册。
2. 异 DPI 双屏：记录 WM_DPICHANGED → 见 D3317 格式。
3. RDP 重连：见 D3318。
4. 真实 IME：专用前台 → 见 D3316/D3334。
5. Narrator/Inspect：见 D3319。
6. 原生另存为四路径（取消/拒绝/接受/Enter 重开）：独占前台 → 见 D3315。
一键复跑（离线，无需目标机）：
  pwsh -NoProfile -File tasks/long-run-v31/drivers/deepseek/verify_candidate.ps1 -Path <cand> -Smoke
状态查询：pwsh -NoProfile -File tasks/long-run-v31/status.ps1 -Agent DeepSeek
