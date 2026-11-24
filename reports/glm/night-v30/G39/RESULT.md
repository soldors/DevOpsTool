# G39 · 一次失败后的正常重试 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G39-run.log

## 结论

timeout/cert/取消 + 重试恢复 200

定向回归：`TestNV30G8FailureRecoveryPrompts`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G8FailureRecoveryPrompts' -v` → exit 0。

（检查点前移。）
