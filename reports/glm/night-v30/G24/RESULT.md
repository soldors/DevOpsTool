# G24 · 审计轮转后的长记录 · RESULT

Status: PASS

Evidence: INJECT|checks/G24-run.log

## 结论

轮转+超限行+读失败回滚，跨归档去重

## 命令与退出码

定向回归：`TestNV30G3AuditOversizeAndIOFail` → exit 0。

（检查点前移。）
