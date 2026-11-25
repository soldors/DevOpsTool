# D3327 · 脚本默认不夺前台
verify_candidate.ps1 行为：
1. 只做 Get-FileHash / PE 头只读解析 / 可选 -Smoke 冒烟（-WindowStyle Hidden）。
2. 不调用 SetForegroundWindow / SetFocus / SendInput / 键鼠注入。
3. 不终止非本次启动的进程（仅超时 Stop-Process 自身 PID）。
结论：默认不夺前台，可安全批量运行。
