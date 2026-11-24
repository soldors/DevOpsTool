# G1 · SFTP 真实拒绝和接受覆盖 · RESULT

Status: PASS

Evidence: LOCAL|checks/G1-driver.log
Evidence: LOOPBACK|checks/G1-fixture.log

## 真实层（真机 + 回环 + PID/HWND 归属验证）

启动测试进程 PID=124804，MainWindowHandle 归属验证（driver.log verified 行）。fxtest 回环 SSH 连接（已连接 + s1> echo ready）→ 抽屉列举（day18-g1.log 19B / zero.bin / 数据 文件.log）→ 逐路径：

- **路径 A（取消，独立文件 g1-cancel.log）**：原生对话框真实打开 → 取消 → 目标文件 ABSENT、下载目录零临时文件。
- **路径 B（拒绝覆盖，独立文件 g1-decline.log 预置 v1）**：对话框打开 → WM_SETTEXT 写目标 → 保存 → **覆盖确认提示真实出现** → 否 → 哈希前后一致（599df737… unchanged=True）。
- **路径 C（接受覆盖，独立文件 g1-accept.log 预置 v1，源改 v2）**：对话框 → 保存 → 覆盖提示 → 是 → 哈希与源一致（d58fe00e… match=True）且 changed=True（实际替换）。
- 临时文件残留 = 2（恰为两个预置旧文件，零下载残留）；回焦 Enter 重开对话框（09 截图）后取消收尾。

窗口与覆盖提示均绑定测试进程（EnumWindows 检测 + PID 过滤）。

## 命令与退出码

`pwsh -NoProfile -File G1-driver-script.ps1 ...` → exit 0（完整三路径时序见 G1-driver.log）。

## 补测条件

无（v19 锁屏截断的拒绝/接受两步已在本轮独占窗口补齐）。
