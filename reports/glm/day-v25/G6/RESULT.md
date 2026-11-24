# G6 · SSH/SFTP 键盘链剩余动作 · RESULT

Status: PASS

Evidence: INJECT|checks/G6-run.log

## 结论

- SSH 页 Enter 白名单中 ssh-toggle/sftp-toggle 已被上游（day-v24）采纳——不再需要最小建议。
- Tab 焦点链走查存活、焦点跨模块拒绝行为通过。
- day-v22 G7 缺口复现已转为基线行为（ssh-toggle 在白名单内正常派发）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G6BrokenSSHHealthyModules' -v` → exit 0。

（检查点前移。）
