# G37 · 连接凭据引用空值 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G37-run.log

## 结论

timeout/cert/取消终态 + 页面错误渲染

定向回归：`TestNV30G8FailureRecoveryPrompts`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G8FailureRecoveryPrompts' -v` → exit 0。

（检查点前移。）
