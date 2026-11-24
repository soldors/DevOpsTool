# G6 · API 请求在飞时取消和迟到终态 · RESULT

Status: PASS

Evidence: INJECT|checks/G6-run.log
Evidence: LOOPBACK|checks/G6-run.log

## 结论（真实回环）

- 请求 A（慢端点 started）→ 正常入口 cancelAPI → pending 撤下；请求 B 快端点先完成 → 响应落 UI。
- A 的迟到终态经旧 sendID 回投 → activeSendID 守卫丢弃，B 的响应保持（reqID=2）。
- 运行表清空（r1/r2）。服务端取消经 r.Context().Done 传播（慢端点 0 完成）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G8CancelLateResponseIsolation' -v` → exit 0（30s，含慢端点守卫窗口）。
