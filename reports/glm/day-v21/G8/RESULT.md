# G8 · API 失败恢复后的页面提示 · RESULT

Status: PASS

Evidence: INJECT|checks/G8-run.log
Evidence: LOOPBACK|checks/G8-run.log

## 结论（真实回环三终态 + 页面渲染 + 守卫）

- **超时** → 页面错误 kind="timeout"（响应面板错误态渲染不 panic）。
- **证书失败** → kind="cert"（自签 TLS 真实握手拒绝）。
- **本地取消** → pending 撤下。
- **过期响应守卫**：旧 sendID 迟到终态不改写当前响应（reqID=4 保持）。
- **重试恢复**：合法回环 200（`{"recovered":true}`）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV21G8FailureRecoveryPrompts' -v` → exit 0（60s，含 40s 超时用例）。
