# G1 · 补 G6 并交付可复用的隔离驱动 · RESULT

Status: PASS

Evidence: LOCAL|checks/G1-driver.log

## 结论（可复用隔离驱动 day21-g1.ps1，随证据交付可复跑）

**四级检查**（Assert-TestTarget）：可见性 → PID 归属 → GA_ROOTOWNER owner 链 → IsHungAppWindow；拒绝分支**零输入**（不点击不发键，inputCount=0 断言）；清理只按已启动的测试 PID 记录。

**双独立子进程同名对话框**（真实独立 PID/owner，pwsh WinForms 子进程 A/B 同标题）五场景复演：

- A：EnumWindows+标题匹配 → 四级检查 ACCEPT recorded PID 窗口（B 被.pid check 拒绝）。
- B：recorded PID=999999 → 全部 REJECT（零输入）。
- C：正确 PID + 错 owner root → REJECT（零输入）。
- D：不存在标题 → 49ms 超时零命中。
- E：不可见窗模拟锁屏/不可确认独占 → REJECT 安全退出（真实锁屏按前序 day-v19 08C 锁屏截图分列引用）。

**补交映射**：day-v20 G6 的缺口（驱动卫生/限定进程/清理）由此驱动固化——PID 记录、零输入断言、按 PID 清理全部落地；脚本可复跑（checks/G1-driver-script.ps1 + 子进程脚本留痕）。

## 系统与架构

Windows 11 build 26300 x64；PowerShell 7；合成 WinForms 窗体（非真实产品对话框）。

## 命令与退出码

`pwsh -NoProfile -File G1-driver-script.ps1 -Evidence <dir>` → exit 0。

## 补测条件

无（合成进程/窗口覆盖全部拒绝分支；真实产品对话框的三步交互由 day-v20 G1 真机证据承载）。
