# D44 · 独占前台截图归属 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/D44-selftest.log

## 结论

- 交付截图归属驱动 `tasks/night-v30/drivers/deepseek/capture_attribution.ps1`（+ `d44_selftest.ps1`，本线 drivers）：
  - 只接受**可见**目标窗口，校验 class/title/PID；匹配→`GO hwnd=.. pid=.. captures=0 verify=ok`；不匹配/不可见/消失→`REFUSE reason=.. captures=0`（退出 2，不截图/不操作他窗）。
  - **自测（自建同名假窗，LOCAL）`SELFTEST_RESULT=True`**：GO 命中主窗(exit0)、PID 不匹配(REFUSE exit2)、标题消失(gone exit2)，全部 captures=0，拒绝分支不误伤。
- **真实独占前台屏幕截图**（仅抓本应用窗口像素）需专用授权桌面；本会话桌面共用、无异 DPI/独占前台 → 真实截图 **PARTIAL**（归属校验逻辑已实证；实拍待专用桌面，需先经此驱动校验再捕获）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；PowerShell 7；自建 WinForms 假窗（临时目录）。

## 已验（LOCAL，`checks/D44-selftest.log`）

- GO/pid_mismatch/gone 三诊断、captures=0、拒绝不误伤。

## 缺什么 / 补测（PARTIAL）

- 专用前台：驱动 GO 后仅对本应用窗口做屏幕位图捕获（客户区裁剪），双进程假同名窗验证 PID/HWND 稳定；失配退出。系统截屏在专用会话用合成数据。

## 参考（R09 窗口/截图归属）

- 参考 R09 前台窗口归属；采纳：可见+PID+class/title 校验、拒绝零捕获。

## 命令与退出码

```
pwsh -File tasks/night-v30/drivers/deepseek/d44_selftest.ps1   # SELFTEST_RESULT=True，exit 0
pwsh -File tasks/night-v30/drivers/deepseek/capture_attribution.ps1 -Title <t> -TargetPid <pid>  # GO=0 / REFUSE=2
```

## 源码改动（本线 drivers 所有权）

- 新增 `tasks/night-v30/drivers/deepseek/capture_attribution.ps1`、`d44_selftest.ps1`。
