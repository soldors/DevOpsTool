# C53 · 只读权限与取消联合

Status: PASS
Evidence: LOOPBACK|checks/c53-loopback-amd64.log.b64
Evidence: LOCAL|checks/c53-loopback-exits.txt

## 验收

隔离 PG16 目标强制只读：INSERT 返回 ErrPermission 且数据未变；已取消查询返回 ErrCanceled；紧接健康 SELECT 返回原 1 行。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30CatalogLive$/^C53$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16.3；原始日志 Base64。
