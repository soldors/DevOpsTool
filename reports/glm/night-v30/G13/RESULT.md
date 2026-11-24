# G13 · SSH 桥初始化失败后恢复 · RESULT

Status: PASS

Evidence: INJECT|checks/G13-run.log

## 结论

坏信任文件 → SSH 撤下 + 其它模块可用 → 重建配置重开恢复

定向回归：`TestNV30G9SSHBridgeInitFailureRecovery`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G9SSHBridgeInitFailureRecovery' -v` → exit 0。

（检查点前移。）
