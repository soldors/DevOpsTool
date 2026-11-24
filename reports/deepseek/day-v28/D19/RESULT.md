# D19 · 专用前台驱动的归属与安全退出 · RESULT

Status: PASS

Evidence: LOCAL|checks/D19-driver-selftest.log

## 结论

- 交付可复跑前台驱动 `tasks/day-v28/drivers/deepseek/foreground_driver.ps1`（+ 自测 `d19_selftest.ps1`，本线所有权 drivers）：
  - 输入：`-Class/-Title/-TargetPid/-TimeoutMs/-RequireVisible`；按类/标题枚举窗口，校验 **PID 归属、可见、启用**。
  - 输出：首行 `LASTLINE GO|REFUSE reason=... actions=0 ...`；**GO 退出码 0，REFUSE/超时退出码 2**。
  - **安全**：所有 REFUSE（pid_mismatch / gone(timeout) / not_visible / not_enabled）分支 `actions=0`，**绝不**调用 SetForegroundWindow/点击/发送键/结束进程；仅在归属匹配时返回 GO（实际输入由调用方在 D5 前台执行）。
- **自测（本轮自建同名窗，LOCAL）** `SELFTEST_RESULT=True`：
  - case1 标题匹配（不限定 pid）→ **GO exit 0 actions=0**。
  - case2 错误 PID(1，必不等于窗口 pid) → **REFUSE pid_mismatch exit 2 actions=0**（不误操作）。
  - case3 不存在标题 → **REFUSE gone(timeout) exit 2 actions=0**。
  - 证明拒绝分支不操作/不终止其它应用（actions=0，仅枚举/校验）。
- 该驱动供 **D5 前台另存为**在做任何前台动作前先行归属校验（缺专用前台时以注入层替代，D5 仍 PARTIAL）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；PowerShell 7 (pwsh)；自建 WinForms 受控同名窗（临时目录）。

## 已验（LOCAL，`checks/D19-driver-selftest.log`）

- 三用例：GO(0)/PID mismatch(2)/gone timeout(2)，全部 actions=0。

## 安全口径

- REFUSE/GONE/TIMEOUT → actions=0，无前台/输入/终止调用；GO 仅表示归属校验通过。驱动以只读枚举 + 校验判定，自身不做输入。

## 参考（R09 窗口驱动/前台）

- 参考 R09 前台窗口归属校验/安全退出；采纳：PID/可见/启用校验、拒绝零动作、可复跑驱动。实际采用点：`tasks/day-v28/drivers/deepseek/foreground_driver.ps1`。

## 命令与退出码

```
pwsh -File tasks/day-v28/drivers/deepseek/d19_selftest.ps1   # SELFTEST_RESULT=True，exit 0
pwsh -File tasks/day-v28/drivers/deepseek/foreground_driver.ps1 -Title <t> -TargetPid <pid>  # GO=0 / REFUSE=2
```

## 源码改动（本线所有权 drivers）

- 新增 `tasks/day-v28/drivers/deepseek/foreground_driver.ps1`、`d19_selftest.ps1`。
