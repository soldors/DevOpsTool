# G37 · 损坏配置模块隔离 · RESULT

Status: PASS

Evidence: INJECT|checks/G37-run.log

## 结论

坏信任 → 撤下 → 重建恢复

定向回归：`TestNV30G9SSHBridgeInitFailureRecovery`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G9SSHBridgeInitFailureRecovery' -v` → exit 0。

（检查点前移。）
