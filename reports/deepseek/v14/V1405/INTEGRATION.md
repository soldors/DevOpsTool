# V1405 · INTEGRATION（实验 UIA 外部事件与读屏）
- start `v14-V1405-start`=V1403-end；end `v14-V1405-end`。无新增生产源码（v11/v12 Go UIA 子树复核）。
- 验证：`pwsh tasks/long-run-v11/check-uia-fragments.ps1 -X64 dist/opstool-v14-x64.exe -X86 dist/opstool-v14-x86.exe`；节点 dump 走 UIAutomationClient FromHandle().FindAll(Descendants)。
- 实验默认关（GDI）；`-uia-experimental` 开启。事件转发/读屏交 Codex 与实机。
