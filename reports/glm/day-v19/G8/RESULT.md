# G8 · API 取消后的跨标签迟到响应 · RESULT

Status: PASS

Evidence: INJECT|checks/G8-run.log

## 结论（真实回环慢端点 + 归属守卫）

- 请求 A（30s 慢端点，started）→ 正常入口 cancelAPI → pending 撤下。
- 请求 B（快端点）先完成 → 响应落 UI（code 200 + fast 体）。
- A 的迟到终态经旧 sendID 路径回投 → **activeSendID 守卫丢弃**，B 的 response 保持不被覆盖。
- 运行表清空（r1/r2 均清）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV19G8CancelLateResponseIsolation' -v` → exit 0。

（检查点前移。）
