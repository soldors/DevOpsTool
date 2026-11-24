# G9 · SFTP 传输中断、重连与重试 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G9-run.log

## 结论（真实回环，口径注明）

- **中断**：传输挂起（stall）后服务端失联（Close）→ 客户端取消 → 终态 canceled（零目标残留）。fxtest 无逐字节中断钩子——"中断"口径=服务端不可达+客户端取消；逐字节中断需服务端夹具扩展（交 Codex 评估）。
- **恢复重试**：新回环同目录同名中文名文件（`中 断 文 件.log`）重下 → succeeded、哈希一致、传输 ID 独立。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV21G9TransferInterruptReconnectRetry' -v` → exit 0。
