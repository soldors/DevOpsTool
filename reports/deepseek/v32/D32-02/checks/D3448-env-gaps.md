# D3448 · 前台不足时的系统/层级/复跑命令
系统：Win11 build26300 x64，AppliedDPI=144(150%)，无独占可操作前台、无真实 IME 自动化、无目标机。
已验层级：INJECT（68 个 v32 用例，含本包 33 个新增）、SIM_DPI（120/144 重排）、LOCAL（D3356/D3390 来自 D32-01）。
逐项复跑命令：
  # 编辑器/查找/运行/事件
  定向运行 ./cmd/opstool/ -run 'TestV32SQL|TestV32Find|TestV32Run|TestV32IME|TestV32Cancel|TestV32Stale|TestV32Readonly|TestV32EditorUsable|TestV32CloseRunning|TestV32Keys|TestV32CtrlC|TestV32Surrogate|TestV32Repeat|TestV32Own|TestV32DPIReflow' -json -count=1
  # 真实 IME / 实体键 / 剪贴板（需独占前台）
  PowerShell：启动 dist 候选 → 微软拼音→记录候选窗（步骤见 D3426–D3434 各文档）

<!-- group10 -->
