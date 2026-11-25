# G8 · 请求正文与响应子页归属 · RESULT

Status: PASS

Evidence: INJECT|checks/G8-run.log

## 结论

timeout/cert/取消终态页面渲染 + 守卫 + 重试

定向回归：`TestNV30G8FailureRecoveryPrompts`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G8FailureRecoveryPrompts' -v` → exit 0。

（检查点前移。）
