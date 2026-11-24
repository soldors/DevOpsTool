# G3 · 审计读取恢复反馈 · RESULT

Status: PASS

Evidence: INJECT|checks/G3-run.log

## 结论

>1.1MB 超限行计损坏不中止扫描（前后记录均可读）；CreateFileW 独占句柄使 audit.Open 报错；解除独占后追加安全、去重唯一。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV30G3AuditOversizeAndIOFail' -v` → exit 0。

（检查点前移。）
