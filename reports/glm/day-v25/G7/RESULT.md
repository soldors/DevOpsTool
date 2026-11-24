# G7 · 本地审计筛选、详情与复制 · RESULT

Status: PASS

Evidence: INJECT|checks/G7-run.log

## 结论（坏行 + 多页记录 + 注入剪贴板）

- **坏行场景**：>1MB 超限行存在下筛选/详情/复制正常（day-v25 G3 修复承载）。
- **多页记录**：30 条种子分页可读；筛选命中稳定记录 ID。
- **详情与复制**：详情抽屉 + 注入剪贴板摘要 `审计 … · SQL · run-query · … · 成功 · 79 ms`——含敏感标记的行被脱敏过滤（synthetic-secret-marker 不出现）。
- **过期详情守卫**：筛选变更后原详情不在结果集 → 自动关闭。

## 命令与退出码

`go test ./cmd/opstool/ -run 'TestNV25G7AuditFilterDetailCopy' -v` → exit 0。
