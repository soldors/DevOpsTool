# G36 · 审计剪贴板占用 · RESULT

Status: PASS

Evidence: INJECT|checks/G36-run.log

## 结论

注入剪贴板 + 脱敏

定向回归：`TestNV30G5AuditCopySummaryMasked`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G5AuditCopySummaryMasked' -v` → exit 0。

（检查点前移。）
