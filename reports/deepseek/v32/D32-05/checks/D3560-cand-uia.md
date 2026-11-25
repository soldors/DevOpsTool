# D3560 · 候选上的实验 UIA 外部枚举
`dist\cand\v32-win-x64.exe -uia-experimental` + `uia_receiver_x64.exe --dump-tree <pid>`：
- `ROOT name="OpsTool 工作台" ct=50032 rt=[42,1312984] bounds=[287,176,1420,843]`，退出码 0；
- 子节点含模块页签与编辑器（草稿名暴露问题同 D3526，已交 Codex）。
- 关闭后无残留进程（D3559）。
日志：checks/D3560-cand-dump.log。
