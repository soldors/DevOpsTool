# G5 · SFTP 原生交互的回焦与收尾 · RESULT

Status: PARTIAL

Evidence: LOCAL|checks/G5-driver.log

## 真实层（真机复跑，PID/HWND 归属验证）

- **三路径复验全部通过**：取消（ABSENT/零临时）、拒绝覆盖（提示→否→哈希不变）、接受覆盖（提示→是→哈希=源且替换）——day-v20 G1 基线之上新增本轮独立复跑证据。
- **关闭路径差别**：顶栏 X 与 Alt+F4 汇聚同一 WM_CLOSE 消息 → 退出码 0（close-path 记录）；对话框内 Esc 语义 = WM_CLOSE 到对话框。

## 未完成 → PARTIAL

**回焦（Enter 经焦点链重开对话框）本轮复跑未复现**（day-v20 G1 09-focus-reopen 已取证成功；本轮 Enter 未重开——焦点链位置随前序路径变化，flaky）。Esc 返回分支同样未触发。

## 补测条件

独占桌面复跑 G5-driver-script.ps1 的回焦段（Enter/Esc 两分支截图）；或焦点链固化的注入层回归（day-v21 G10 键盘走查覆盖）。

## 系统与架构

Windows 11 build 26300 x64；PostMessage 键盘/BM_CLICK；EnumWindows 检测。
