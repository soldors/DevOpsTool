# G6 · 受保护 API 错误可定位 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G6-run.log

## 结论（真实回环三终态）

- **不受信证书**：httptest 自签 TLS → `kind="cert" · "TLS/证书校验失败，请检查服务器证书"`（可定位类别，无测试值泄漏；服务端同步记录 `tls: bad certificate` 握手拒绝）。
- **超时**：45s 慢端点 → `kind="timeout" · "请求超时"`。
- **主动取消**：pending 撤下 + 运行表条目清空（ctx 取消传播）。
- **不泄漏检查**：三条终态消息均不含合成密钥与 cred:// 引用。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV18G6ProtectedErrorLocatable' -v` → exit 0（60s，含超时用例等待）。
