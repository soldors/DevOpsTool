# G1 · 真 SFTP 提前 EOF 的终态 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/G1-run.log

## 结论（真实回环传输 + 审计写入方）

- **成功 / 取消 / 失联失败**三笔可识别传输，独立 TransferID，终态审计 per TransferID 各一次唯一。
- **迟到旧 ID running** 零审计写入（归属守卫丢弃）。
- **提前 EOF + 短写**（day-v25 修复已合入 09b5c08/139753f 基线）：copyWithProgress 拒绝截断文件按成功提交。
- **10MB 中途断连**：等待 progress Bytes>0 后 CloseConns → failed 终态。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G1' -v` → exit 0（含 30s 慢端点守卫窗口）。

## 补测条件

无。
