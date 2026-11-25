# G59 · 关窗审计与临时文件 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G59-run.log

## 结论（SFTP 挂起传输 + WM_CLOSE + 审计 TransferID/RequestID 唯一）

- **挂起传输取证**：大文件下载（~2MB）进入 running → progress 字节 > 0 后 cancelWindowWork。
- **WM_CLOSE 后审计**：sftp-download 行 + http-request 行按 RefID/RequestID 唯一。
- **冷重开审计一致**：Audit reopen 后行数 ≥ 关窗前计数。
- **原目标保护**：取消后目标文件不存在（零残留）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G59CloseAuditTempFiles' -v` → exit 0。

## 补测条件

真机 WM_CLOSE 实体按键（cancelWindowWork 等价已取证）。
