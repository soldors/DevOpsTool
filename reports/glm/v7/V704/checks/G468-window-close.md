# G468 · 关窗步骤与共享事件交接（接线前后证明）

## 现状（接线前，本线验证）

- 会话关闭：`closeSSHSession(index)` = cancelSSHWork（取消传输/浏览句柄）+ live disconnect + gen++ + 邻居焦点回落；幂等（V610 复验）。
- 窗口关闭：共享外壳收到 WM_CLOSE → 各模块自行清理。SSH 侧依赖：窗口关闭时应逐会话调用 `cancelSSHWork + sshLive.disconnect`（现有探针/套件未覆盖窗口级路径）。

## 建议接线（Codex，最小 diff）

1. 窗口关闭处理（chrome/native 的 WM_CLOSE 或 OnDestroy）遍历 `d.app.ssh.sessions` 调 `d.cancelSSHWork(sess)` + `d.sshLive.disconnect(sess.id)`；并发聚合可参照 DevTools `shutdownTabsConcurrently`（带超时）。
2. 事件：SSH/SFTP 事件已按 `core.Event{SessionID/Generation}` 归属，关闭后 gen++ 使迟到事件失效——无需新增共享事件。

## 接线前后证明

- 接线前（本线）：单元级 — `TestV602G298CloseSessionCleanup`（V604 套件）、`TestV704G447/G448`、`TestV610G402DoubleCloseSafety` 证明逐会话清理幂等且不波及他人；窗口级聚合缺失（无法在无窗环境驱动 WM_CLOSE）。
- 接线后（待 Codex）：keyboardprobe/paintprobe 正常退出（gdi-handles delta ≤0）+ 窗口关闭后 adapter 会话计数归零（可用诊断日志或套件断言）。
