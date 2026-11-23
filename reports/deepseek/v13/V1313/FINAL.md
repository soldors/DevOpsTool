# V1313 · 窗口冷启动、恢复与关闭资源清理 · FINAL（D2011–D2060）
## 摘要
- 起始 `v13-V1313-start`=V1311-end。结论：50 轮，PASS 49 / PARTIAL 1 / BLOCKED 0。
- 环境 Win11 build26300。
## 结论
- 冷启动/最小化还原/最大化/主题切换/双标签/关闭资源回收/迟到事件/重开不串状态以 LOCAL + INJECT 验证；paintprobe（blank 0、句柄无泄漏）+ keyboardprobe PASS（`checks/D2051-*.log`、`D2052-keyboardprobe.log`）。
- 独立 Win7/10/RDP 补测（D2054）— PARTIAL。
## 十组 SHA
`f4b47b8 3742b3b a5f6ea5 e9890e8 17e5957 1365ea0 6df5318 7848531 3050ab5 ffc9162`
