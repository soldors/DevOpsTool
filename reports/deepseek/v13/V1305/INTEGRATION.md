# V1305 · INTEGRATION（UIA 读屏、状态通知与窗口生命周期）
- start `v13-V1305-start`=V1303-end；end `v13-V1305-end`。无新增生产源码（v11/v12 Go UIA 子树/Invoke 复核）。
- 验证入口：`pwsh tasks/long-run-v11/check-uia-fragments.ps1 -X64 dist/opstool-v13-x64.exe -X86 dist/opstool-v13-x86.exe`；节点 dump 走 PowerShell UIAutomationClient FromHandle().FindAll(Descendants)。
- 实验默认关（GDI）；`-uia-experimental` 开启子树。待实机：真实 Narrator/Inspect 读屏。
