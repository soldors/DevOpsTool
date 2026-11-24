# C15 · 第一轮组合验收

Status: PASS
Evidence: LOOPBACK|checks/c15-summary.txt
Evidence: LOOPBACK|checks/c15-loopback-amd64.log.b64
Evidence: LOOPBACK|checks/c15.csv.b64
Evidence: LOCAL|checks/c15-exits.txt

## 验收

同一隔离 PG16 合成样本依次经正常适配器、不可变快照、精确数值排序、同一时刻筛选、省限导出和独立 `encoding/csv` 读回：

- 5 行源数据以 limit 3 读取，`Truncated=true`，导出只含快照 3 行。
- 三种偏移表示按 UTC 等值匹配；排序/筛选后标签为 `same,precise,base`。
- CSV 保留 NUMERIC 原值、BIGINT 原值和 RFC3339 时间；快照原始顺序仍为 id 1/2/3。
- summary 记录 CSV SHA256、字节数和逐行内容，原始 CSV 以 Base64 保存。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 OPSTOOL_N30_C15_EVIDENCE_DIR=<repo>/reports/core/night-v30/C15/checks go test -tags live ./internal/adapters/postgres -run '^TestNight30Live$/^C15$' -count=1 -v
# 0
```

环境：Windows amd64、Go 1.26.1、隔离 PostgreSQL 16.3、临时目录与合成只读数据。
