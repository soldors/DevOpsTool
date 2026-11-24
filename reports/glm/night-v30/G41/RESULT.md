# G41 · 审计过滤空态和重开 · RESULT

Status: PASS

Evidence: INJECT|checks/G41-run.log

## 结论

审计摘要脱敏 + 稳定记录 ID

定向回归：`TestNV30G5AuditCopySummaryMasked`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G5AuditCopySummaryMasked' -v` → exit 0。

（检查点前移。）
