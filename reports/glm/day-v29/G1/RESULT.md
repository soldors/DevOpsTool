# G1 · SFTP 截断从操作到落盘 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G1-run.log

## 结论（10MB 回环传输，等待进度字节>0 后 CloseConns 断连）

- **成功**：sftp-download/succeeded（10MB 全量哈希核对）。
- **取消**：stall → cancel → canceled。
- **失联失败**：传输途中（progress Bytes>0）→ CloseConns → failed/canceled。
- **审计落盘**：三条 sftp-download 行 per TransferID 各一次唯一；迟到旧 ID running 零写入。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV29G1RealTerminalToAudit' -v` → exit 0。

## 补测条件

无。
