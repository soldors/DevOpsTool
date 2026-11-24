# G1 · SFTP 原生对话框和覆盖结果 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G1-inject-run.log
Evidence: LOOPBACK|checks/G1-driver.log
Evidence: LOCAL|checks/G1-sha256.txt

## 真实缺陷修复（本线所有权内）

`paint_ssh_windows.go` 的 live SSH 页自 v4 起为占位（"真实 SSH/SFTP 尚未启用"），而动作层（ssh-toggle/sftp-download 原生另存为、D63-D74 事件处理）早已接线——占位是过时遗留。本轮接线：live 且 SSH 桥可用时渲染与 Demo 相同的真实页；live 但桥缺失时保持门禁撤下（防 Demo 动作混入真实会话）。配套更新 `ui_v6_modules_ssh_windows_test.go` 门禁契约（关窗门禁以 d.closed 回投丢弃为准），全套测试 0 失败。

## 本轮新增实际观察（真实应用 + fxtest 回环，非引用）

1. **真实应用启动 live SSH**：`day18-glm.exe -live -data-dir <夹具> -module ssh` → 主机清单加载 worker-loopback（01-startup.png）。
2. **真实回环连接**：点击主机行 → 连接 → 真实 SSH 握手 → "已连接 ops@127.0.0.1:12572" + 终端出现夹具标记 `s1> echo ready`（04-sftp-open.png）。fixture 记录认证 3 次、SFTP 子系统 1 请求（G1-fixture.log）。
3. **真实 SFTP 目录列举**：抽屉列出 day18-g1.log 19B / zero.bin 0B / 数据 文件.log 18B（中文与零字节）。
4. **真实下载完成**：点击下载 → 真实 GetSaveFileName 对话框曾出现（预填默认名）→ 传输完成 toast + 抽屉"下载完成 day18-g1.log"，本地位图逐字节一致：`91935b25…d4950b` == 源内容 SHA256（G1-sha256.txt）。
5. **注入层交互语义**（INJECT|G1-inject-run.log）：应用真实 live 下载路径（startDownload→sshLive.download→真实回环传输）+ 注入选址——取消不发起（无 transfer、零临时文件）、成功 SHA256 一致、覆盖拒绝内容不变、覆盖接受内容替换、命中区含 sftp-download。

## 未完成 → PARTIAL

原生对话框的**三步前台动作**（取消/拒绝覆盖/接受覆盖 + 焦点回落实测）未能稳定驱动：本会话中 GetSaveFileName 多数瞬间自动返回默认名（无可见 UI），一次真实显示后秒级消失——模态对话框行为在该共享桌面会话异常。注入层已覆盖等价语义（见上 5）。

## 补测条件

独占授权前台会话复跑 `checks/G1-driver-script.ps1`（随证据交付，含启动夹具/应用/UIA 驱动/SHA 比对全流程）；复跑要点：确认无并发输入干扰后执行 P5-P9 三步对话框动作与焦点回落截图。

## 命令与退出码

- 真实驱动：`pwsh -NoProfile -File G1-driver-script.ps1 ...` → 各阶段日志（G1-driver.log）
- 注入回归：`go test ./cmd/opstool/ -run 'TestNV18G1DownloadInjectedDialog' -v` → exit 0
- 全套：`go test ./...` → 15 包 ok

（证据补遗：G1-sha256.txt 于本提交补齐。）
