# V604 · 集成契约（G291–G320）

## 范围

- start `v6-V604-start`（= V602-end）→ end `v6-V604-end`；产品代码零改动，仅新增测试与证据。

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/ui_v6_modules_ssh_windows_test.go` | 新增：10 个 SSH/SFTP 闭环回归 |
| `reports/glm/v6/V604/**` | CSV/FINAL/INTEGRATION/checks(G313)/shots(5) |

## 关键接口（复用确认）

- `sshLive.inspectAndPrompt/writeInput/download/disconnect`：UI→服务最短路径已存在，本包验证后未新增调用。
- `browseOwner{uiID,generation}`：多会话目录/下载归属守卫（迟到结果丢弃）。
- `cancelSSHWork`：关闭会话清理传输/浏览句柄；断开保留 UI 现场（恢复语义）。

## 共享接线建议

1. `ssh-sess-close` 加入 Enter 白名单（1 行，非阻塞）。
2. 无其它新增；既有 hostkey/sftp/ssh 动作语义保持。

## 后续重测

- 授权桌面环境：下载另存为 E2E（G310）。
- 实机：Win7 SP1 双架构、RDP、真实 DPI。
