# G2 · 同一进程三模块同时活跃并关停 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G2-fixture.log
Evidence: LOCAL|checks/G2-driver.log

## 真实层（单进程 PID 归属验证，三活动态同一时点）

- **慢 API**：API 模块键盘输入慢端点 → 发送 → fixture 计数 **started=1 completed=0**（服务端确认已接收；WM_CLOSE 后上下文取消传播 = HTTP 取消回执——服务端 0 完成）。
- **SSH**：fxtest 回环连接（已连接 + echo ready）→ 回收后 **ActiveSessions=0**。
- **SFTP 挂起**：stall-on 后下载 → 对话框驱动（WM_SETTEXT+BM_CLICK 保存）→ 传输挂起（**SFTP 子系统 2** = 列表+挂起下载）。
- **关窗**：WM_CLOSE → 348ms 退出 ExitCode=0；重开 audit 正常（05 截图）。PID=187024 全程同一进程。

## 命令与退出码

`pwsh -NoProfile -File G2-driver-script.ps1 ...` → exit 0。

## 补测条件

顶栏真点击/Alt+F4 真按键（WM_CLOSE 等价已取证）。
