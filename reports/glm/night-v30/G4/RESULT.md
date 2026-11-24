# G4 · 在飞 API 的跨标签归属 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G4-run.log

## 结论

慢 API started → 取消（ctx 回执传播）→ B 先完成（200）→ A 迟到终态守卫丢弃（reqID=2 保持）→ 运行表清空。day-v25 G4 同口径（day-v22 移植 + day-v30 基线复跑）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G8CancelLateResponseIsolation|TestNV30G3SlowAPICancelOnClose' -v` → exit 0。

（检查点前移。）
