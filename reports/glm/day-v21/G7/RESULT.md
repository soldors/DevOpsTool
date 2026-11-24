# G7 · 终态审计的崩溃与重开一致性 · RESULT

Status: PASS

Evidence: LOCAL|checks/G7-run.log

## 结论（隔离 JSONL + 硬退 + 重开）

- 崩溃前 3 终态逐条落盘（Append 每条即写——崩溃语义下零丢失）。
- 重开：3 行零损坏、TransferID/RequestID 唯一（g7-t1/t2/t3 各 1 次）、摘要脱敏扫描通过。
- 尾行恢复后继续写事件（第 4 行追加成功，最终文件 SHA256 记录于日志）。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV21G7AuditCrashReopenConsistency' -v` → exit 0。

## 补测条件

半行写入的尾行损坏恢复（corrupt 计数路径由 audit 包既有回归覆盖）。
