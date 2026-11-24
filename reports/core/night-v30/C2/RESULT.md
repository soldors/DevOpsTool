# C2 · 同时刻多表示

Status: PASS
Evidence: LOOPBACK|checks/c2-loopback-summary.txt
Evidence: LOOPBACK|checks/c2-loopback-amd64.log.b64
Evidence: LOOPBACK|checks/c2-loopback.csv.b64
Evidence: LOCAL|checks/c2-env.txt

## 验收

复用 day-v27 已合入的 `TestDay27C9PostgresTypesToViewCSV`（`internal/core/result/postgres_types_live_test.go:22`）与隔离 PG16 夹具，无新增生产改动。

同一时刻以 UTC、`+01:00`、`+08:00` 插入，另含 NULL 行；经正常 `postgresadapter.RunQuery`、result 视图和真实 CSV 验证：

- `timestamptz` 快照与 CSV 均为 UTC RFC3339：`2023-12-31T23:30:00Z`。
- `timestamp` 保留无时区格式并规范小数秒为 `.1`；`date` 保留 `YYYY-MM-DD 00:00:00`。
- 精确 BIGINT/NUMERIC 文本保持，NULL 不参与等值。
- 等值筛选三种偏移均得到相同三行；排序与 CSV 顺序为 `same,precise,base`。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 OPSTOOL_C9_EVIDENCE_DIR=<repo>/reports/core/night-v30/C2/checks go test -tags live ./internal/core/result -run '^TestDay27C9PostgresTypesToViewCSV$' -count=1 -v
# 0
```

环境：Windows amd64、Go 1.26.1、隔离 PostgreSQL 16.3、临时数据/运行目录、合成只读数据。原始 PostgreSQL 日志为 GBK/CRLF，保存为 Base64；数据库/快照对照和 CSV 原始字节分别见 summary 与 `.csv.b64`。
