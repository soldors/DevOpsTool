# G1 · SFTP 真实终态到审计落盘 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G1-run.log

## 结论（真实回环三终态 → 正常审计写入方 → 重开核对）

- 三笔可识别传输（独立 TransferID）：成功（succeeded）、取消（canceled）、**传输途中失联失败**（等待 progress Bytes>0 后 CloseConns，断连发生在传输途中）。
- 事件流经正常审计写入方 `audit.RecordForSFTPAsset` → JSONL 落盘（与 sshLive.route 同一写入函数）。
- 重开：三条 sftp-download 终态行 per TransferID **各一次、无重复**，状态逐一对照（succeeded/canceled/failed）。
- **迟到旧 ID**：已删除归属的旧 TransferID running 重放 → RecordForSFTPAsset 不判终态 → **零审计写入**；新会话不受干扰。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G1RealTerminalToAudit' -v` → exit 0。

## 补测条件

无。
