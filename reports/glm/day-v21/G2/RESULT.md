# G2 · 慢 API + SSH + 挂起 SFTP 同窗关停 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G2-fixture.log
Evidence: LOCAL|checks/G2-driver.log

## 真实层（单进程三模块同时活动）

- **慢 API 进入活动态**：API 模块键盘输入慢端点 URL → 发送 → fixture 计数 **慢 echo started=1 completed=0**（WM_CLOSE 取消后 0 完成——上下文取消传播实证）。
- **SSH 会话在线**：fxtest 回环连接（已连接 + echo ready）→ 关窗回收后 **ActiveSessions=0**。
- **SFTP 挂起传输**：stall-on 后下载 → 对话框驱动（WM_SETTEXT+BM_CLICK 保存）→ 传输挂起（SFTP 子系统 2 = 列表+挂起下载）→ **WM_CLOSE 时传输挂起中**。
- **关窗**：PostMessage WM_CLOSE → **336ms 退出 ExitCode=0**；重开 audit 模块正常（05 截图）。
- PID/HWND 归属验证记录；键盘输入走测试进程 PostMessage。

## 命令与退出码

`pwsh -NoProfile -File G2-driver-script.ps1 ...` → exit 0。

## 补测条件

顶栏真点击与 Alt+F4 真按键（WM_CLOSE 等价路径已取证）。
