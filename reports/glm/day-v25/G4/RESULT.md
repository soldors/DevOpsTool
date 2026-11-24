# G4 · 受保护 API 在飞取消与真实重试 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G4-run.log
Evidence: LOCAL|checks/G4-run.log

## 结论（真实回环，跨标签切换 + 审计归属）

- **A 在飞**：运行表 runs[1] 在位（服务端 started 计数确认已接收）。
- **A 取消**：cancelAPI → ctx 取消回执传播到回环服务端（select ctx.Done 分支）→ pending 撤下。
- **切标签 B 先完成**：响应 reqID=2 落 UI（`{"b":true}` 200）。
- **A 迟到终态重放**：sendID=1 守卫丢弃，B 的响应保持（reqID=2 不变）。
- **审计归属**：http-request 行 per RefID 唯一（终态不重复）；合成数据零泄漏。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G4InFlightCancelTabSwitchRetry' -v` → exit 0（30s 含取消传播窗口）。

## 补测条件

前台正常操作（PostMessage 键盘路径由 G3/G4 驱动承载——如需可复跑）。
