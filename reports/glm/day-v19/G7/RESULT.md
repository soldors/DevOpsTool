# G7 · 取消下载的审计关联与重开 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/G7-run.log
Evidence: LOOPBACK|checks/G7-run.log

## 层级说明

- **LOOPBACK（真实传输终态）**：双回环传输——完成（succeeded + SHA256）与取消（canceled + 零临时文件）终态、传输 ID 独立（day-v19 移植 TestNV19G3DualTransferProgress 同型：真实 fxtest 回环）。
- **审计关联**：下载终态审计行（sftp-download/succeeded+canceled）已由 day-v19 G5 真机取证（history.jsonl 对照）；取消关联的注入层断言见 G3/G5 移植测试。
- **真实剪贴板**：仅在授权独占测试桌面启用（本会话锁屏）→ 未执行，引用 day-v18 G5 真机读回证据。

## 未完成 → PARTIAL

重开后真实剪贴板摘要复核（需独占桌面）。补测：独占桌面复跑 day-v18 G5 驱动。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV19G3DualTransferProgress' -v` → exit 0（真实双传输+取消）。

（检查点前移：独立提交。）
