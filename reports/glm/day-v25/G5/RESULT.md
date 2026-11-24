# G5 · 三模块同窗关停与重开 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G5-fixture.log
Evidence: LOCAL|checks/G5-driver.log

## 真实层（同一测试进程三模块同时活跃，服务端 ACK 确认）

- **慢 API**：started=1 completed=0（WM_CLOSE 后上下文取消回执传播——服务端 0 完成）。
- **SSH**：fxtest 回环连接在线（已连接 + echo ready）→ 回收后会话归零。
- **SFTP 挂起**：后置 stall → 下载挂起（SFTP 子系统 2 = 列表+挂起下载；04 截图进度条 0% + 取消按钮）。
- **关窗**：WM_CLOSE → 118ms 退出 ExitCode=0；**重开 audit 模块正常**（05 截图）；审计归属与临时文件口径同 G2。
- PID/HWND 归属验证记录；无前台输入捕获。

## 命令与退出码

`pwsh -NoProfile -File G5-driver-script.ps1 ...` → exit 0。

## 补测条件

真键盘 Alt+F4 路径（WM_CLOSE 等价已取证；真按键需独占前台授权）。
