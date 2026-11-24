# C12 · PostgreSQL 预览边界

Status: PASS
Evidence: LOOPBACK|checks/c12-loopback-amd64.log.b64
Evidence: BUILD|checks/c12-vet-live.log
Evidence: LOCAL|checks/c12-exits.txt

## 验收

新增共享隔离 PG16 夹具 `internal/adapters/postgres/night30_live_test.go` 的 C12 子测试，经正常 `Adapter.RunQuery` 验证：

- 查询 0/1/10/11 行及适配器 limit 0/1/10/11；limit 0 使用 `PreviewRowLimit=10000`。
- 10001 行在默认预览下保留 10000 且 `Truncated=true`；显式 limit 10001 时读满且不截断。
- 列元数据为 `int4,numeric,timestamptz,date,text`；Permission 为 read-only。
- 读值/流错误不返回部分快照的单元证据见 C1，未在真库伪造连接故障。

## 命令与退出码

```text
go vet -tags live ./internal/adapters/postgres                         # 0
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^TestNight30Live$/^C12$' -count=1 -v
# 0
```

环境：Windows amd64、Go 1.26.1、隔离 PostgreSQL 16.3、临时数据/运行目录、`generate_series` 合成只读数据。原始日志 GBK/CRLF，以 Base64 保存。
