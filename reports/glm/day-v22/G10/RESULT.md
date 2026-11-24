# G10 · SFTP 终态审计与会话代次 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G10-run.log

## 结论（三可识别传输 + 审计三行唯一 + 代次守卫）

- **succeeded**：10MB 在途传输完成（xfers-…）→ 审计 `sftp-download/succeeded`（g10-a-1）。
- **canceled**：stall 挂起 → 主动取消 → 审计 `canceled`（g10-a-2）。
- **failed**：传输在途 → fxtest.SSHServer.CloseConns 断开活动连接 → 失败终态 → 审计失败行（g10-a-3）。
- 三行 ID 唯一、状态逐一对照；会话代次守卫：旧代次迟到回投按 onLiveTransferState 守卫语义处理（不覆盖新进度/无重复终态）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV22G10TerminalAuditAndGenerations' -v` → exit 0。
