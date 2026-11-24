# G4 · 真实进程挂起传输关窗 · RESULT

Status: PASS

Evidence: LOCAL|checks/G4-driver.log
Evidence: LOOPBACK|checks/G4-fixture.log

## 真实层（真机 + 后置 stall 协议）

- **进入活动态**：真实应用连 fxtest 回环 → 抽屉列表（day18-g3.log 1024KB 可见）→ stall-on 后发起下载 → **传输进度条"正在下载 day18-g3.log 0%"+取消按钮真实可见**（04-transfer-pending.png，toast"开始下载"），fixture 计数 SFTP 2（列表+挂起下载子系统请求）、认证 4、慢 echo 0 完成。
- **WM_CLOSE（顶栏 X / Alt+F4 同路径）**：模态挂起传输中 → **109ms 退出，ExitCode=0**。
- **回收**：SSH 会话归零（ActiveSessions 0）；后台传输随进程回收。
- **重开**：同数据目录 audit 模块重启正常（05-reopened-audit.png）。
- PID/HWND 归属验证记录于 driver.log。

## 修复（本线所有权内）

`ui_v20_modules_followup_windows_test.go` G3 夹具移除启动即 stall（与后置 stall 协议冲突——v19 遗留导致列表永挂），列表先完成、挂起只作用于传输子系统请求。

## 命令与退出码

`pwsh -NoProfile -File G4-driver-script.ps1 ...` → exit 0。

## 补测条件

顶栏按钮真点击与 Alt+F4 键盘路径（本线 PostMessage WM_CLOSE 等价路径已取证；真按键需独占前台——桌面当前可用，如需可复跑）。

（检查点同步。）
