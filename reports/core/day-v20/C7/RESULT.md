# C7 · PostgreSQL 回环类型与 CSV 对照

Status: PASS
Evidence: INJECT|checks/c7-live-amd64.log.b64
Evidence: INJECT|checks/c7-existing-loopback-amd64.log.b64
Evidence: INJECT|checks/c7-loopback-summary.txt
Evidence: INJECT|checks/c7-loopback.csv.b64

## 新增真库验收

`internal/core/result/postgres_live_test.go` 使用 `embedded-postgres` 启动隔离的 PostgreSQL 16 回环实例，数据目录和运行目录均为测试临时目录，仅连接 `127.0.0.1` 的测试端口。建表后通过只读会话执行正常 `RunQuery` 入口。

- 字段类型实际为 `int8,numeric,text`。
- 直接执行 `id::text, amount::text` 得到 `9007199254740993,0.10000000000000001`，与快照 `Cell.Text` 完全一致。
- `Sort(id asc, amount desc)` 得到 `null,same-int,base,precise`，NULL 保持最小且稳定排序。
- `Filter(amount > 0.1)` 保留 `same-int,precise`，未因 float64 精度丢失 `0.10000000000000001`。
- `export.Service.StartSync` 使用视图行索引及 `Columns=[2,1,0]` 写出真实 CSV，`1.00` 与 `0.10000000000000001` 原值未变形。
- 实际 CSV 字节以 Base64 保存，避免 Git 行尾检查改写证据。

## 指定既有回环测试

- `TestLiveLoopbackWideAndRetry`：PASS。创建 10,000 行三列宽表，核实查询预览截断为 1,000 行、中文列值、200ms 慢查询取消及取消后的成功重试。日志中的宽查询取消与 `pg_sleep` 取消属于预期路径。
- `TestLiveLoopbackCSVConsistency`：PASS。核实两行查询的 DESC 顺序和快照重复读取不变。该测试并未调用导出服务或生成 CSV；真实 CSV 对照由本次新增 `TestC7PostgresBigIntNumericToCSV` 补齐。

## 命令与退出码

```text
OPSTOOL_PG_LIVE=1 OPSTOOL_C7_EVIDENCE_DIR=<repo>/reports/core/day-v20/C7/checks go test -tags live ./internal/core/result -run '^TestC7' -count=1 -v   # amd64: 0
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run '^(TestLiveLoopbackWideAndRetry|TestLiveLoopbackCSVConsistency)$' -count=1 -v   # 0
```

首次夹具运行因初始化连接误设 `ReadOnlySession=true` 而拒绝建表；已修正为仅查询入口使用只读会话，产品代码未修改。

## Codex 联调清单

- 适配器、窗口和公共接口无需变更；本次仅新增 Core 所有权内的 `live` 测试。
- 日志由 PostgreSQL 子进程输出本地 GBK 编码并含 CRLF，原始字节以 `.log.b64` 保留，避免 Git 行尾检查改写；判断测试结论应使用 Go 的 `PASS/FAIL` 行。
- 真库测试默认跳过，必须显式设置 `OPSTOOL_PG_LIVE=1`；二进制由嵌入式测试依赖从缓存准备。
