# D3559 · 关闭与残留进程检查
- 四候选经 WM_CLOSE/等待退出，脚本结束后 `Get-Process <candidate>` 计数保持 0（无残留）。
- 关闭超时兜底仅杀本次 PID（脚本内 Stop-Process 限本进程）。
<!-- handoff 3556 -->
