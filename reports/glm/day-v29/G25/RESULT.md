# G25 · SFTP 文件名与路径边界 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G25-run.log

## 结论

10MB 中途断连 + 三终态审计

定向回归：`TestNV29G1RealTerminalToAudit`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV29G1RealTerminalToAudit' -v` → exit 0。

（检查点前移。）
