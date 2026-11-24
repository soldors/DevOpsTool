# G9 · SSH 桥初始化失败后恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/G9-run.log

## 结论（独立数据目录 + 真实初始化路径）

- **信任存储损坏**（坏 JSON）→ initLive 容错返回 nil + SSH 桥缺失 → SSH 动作整体撤下（ssh-toggle/ssh-host 零命中——day-v18 接线的门禁语义），其它模块数据目录共享可用。
- **重建有效配置**（`{"version":1,"records":[]}`）→ 重开 → SSH 桥恢复 → ssh-host 动作可达。
- 附探针：直接 openSSHLive 的真实错误 `sshcfg.parse: storage: 主机信任文件损坏或版本不受支持`（人可读）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV19G9SSHBridgeInitFailureRecovery' -v` → exit 0。

## 共享入口

无（损坏/恢复均为数据目录级操作；共用初始化路径的降级语义已在 day-v18 接线内实现）。

（检查点前移。）
