# G9 · 受保护请求与凭据版本 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G9-run.log

## 结论

自签 TLS 拒绝 + 恢复 200 + 错误零泄漏

定向回归：`TestNV30G6ProtectedErrorLocatable`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G6ProtectedErrorLocatable' -v` → exit 0。

（检查点前移。）
