# G3 · 传输中途断连与恢复 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G3-run.log

## 结论（fxtest.SSHServer.CloseConns 中途断连）

- **已写入字节且未完成**：目标临时增长后服务端 CloseConns 断开活动连接（回环过快时已完成则口径单列——本轮 1.2MB 回环内断连时点记录于日志）。
- **终态**：断连后失败/取消（非 succeeded）；旧目标保护与临时清理按适配器 no-replace 口径。
- **恢复**：已信任主机重连 → 新 TransferID 重试（Overwrite 授权）→ succeeded、哈希与源一致、新 ID 独立。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G3MidTransferDisconnect' -v` → exit 0。
