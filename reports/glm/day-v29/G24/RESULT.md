# G24 · 审计耐久与去重 · RESULT

Status: PASS

Evidence: INJECT|checks/G24-run.log

## 结论

>1MB 超限行 + I/O 失败 + 恢复续写

定向回归：`TestNV29G3AuditOversizeAndIOFail`。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV29G3AuditOversizeAndIOFail' -v` → exit 0。

（检查点前移。）
