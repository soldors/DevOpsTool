# G27 · HTTPS 回环回归 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G27-run.log

## 结论

自签 TLS 拒绝 + 恢复 200

定向回归：`TestNV30G6ProtectedErrorLocatable`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G6ProtectedErrorLocatable' -v` → exit 0。

（检查点前移。）
