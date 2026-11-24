# G4 · 受保护 API 取消后重试 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G4-run.log
Evidence: INJECT|checks/G4-run.log

## 结论（真实回环，30s 含取消传播窗口）

- **A 在飞**：运行表 runs[1] 确认在位（慢端点 started）。
- **取消 A**：cancelAPI → ctx 取消传播到回环服务端（select ctx.Done 分支）→ pending 撤下。
- **B 先完成**：响应 reqID=2 落 UI。
- **A 迟到守卫**：重放旧 sendID → 丢弃，B 的响应 reqID=2 保持。
- **显式重试 A**：新回环 → 成功 200。
- **审计归属**：http-request 行 per RefID 唯一。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV29G4ProtectedCancelRetry' -v` → exit 0（30s 含取消传播窗口）。
