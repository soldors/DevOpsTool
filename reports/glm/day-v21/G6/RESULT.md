# G6 · 损坏 SSH 配置与健康 API/资产共存 · RESULT

Status: PASS

Evidence: INJECT|checks/G6-run.log
Evidence: LOOPBACK|checks/G6-run.log

## 结论（同一数据目录，真实初始化路径）

- 坏信任库 → SSH 桥缺失 → SSH 动作整体撤下（门禁语义）。
- **健康模块共存**：同目录资产与两条 API 草稿加载 → 真实回环发送 200（API 命中与回环证据）。
- **恢复**：信任库写回 version:1 信封 → 冷启动 → 真实连接本地测试主机（sshConnected）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV21G6BrokenSSHHealthyModules' -v` → exit 0。

## 补测条件

无（G10 组合场景补齐；窗口回投口径 hwnd=1）。
