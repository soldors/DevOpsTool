# C17 · 目录页边界

Status: PASS
Evidence: LOOPBACK|checks/c17-loopback-amd64.log.b64
Evidence: LOCAL|checks/c17-loopback-exits.txt

## 验收

复用 C16 夹具并建 7 表独立 schema：Limit 3 的 offset 0/3/6 完整覆盖 7 行，offset 99 返回空且 Total=7；不存在 schema 返回空列表。取消下一次目录查询返回 ErrCanceled，先前页面切片内容不变。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30CatalogLive$/^C17$' -count=1 -v # 0
```

环境：Windows amd64、Go 1.26.1、隔离 PG16.3；原始日志 Base64。
