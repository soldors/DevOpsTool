# V1205 · SQL 真库执行恢复与 CSV 文件验收 · FINAL（D1561–D1610）

## 摘要

- 起始 `v12-V1205-start`=`f7df0bd`（=V1203-end）。结论：50 轮，PASS 45 / PARTIAL 5 / BLOCKED 0。
- 环境：Win11 内核 26300；嵌入式 PostgreSQL 16 回环真实可用；桌面未锁屏。

## 真库证据（LOOPBACK）

`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback` → **7/7 PASS**（`checks/D1571-loopback.log`）：CatalogPaging、WideAndRetry、CSVConsistency、Ping、ReadOnlySelect、WriteDenied、Metadata。CSV/export 定向 19 项 PASS（`checks/D1591-csv-tests.log`）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0 | 0 FAIL |
| `OPSTOOL_PG_LIVE=1 go test -tags live ... -run TestLiveLoopback` | 0 | 7 PASS |
| CSV/export 定向（V803/V905/CSV/WriteCSV/D26/FollowupCopy） | 0 | 19 PASS |

## 证据与十组 SHA

`checks/D1561-D1565.md`…`D1606-D1610.md`、`D1571-loopback.log`、`D1591-csv-tests.log`；`shots/D1576-wide-10k.png`。
十组 SHA：`a2ad51c db91e06 4daadeb ef59118 6b63a08 953b763 edda87c 44b3e79 aa1b46f 0c07692`。

## 待验（PARTIAL 5 项）

- 前沿系统另存为对话框/取消回焦（D1581/1582）、系统剪贴板读回（D1600）、真实超时夹具（D1573）、前台实录（D1607）：交互桌面手动验收；逻辑以 INJECT/LOOPBACK 覆盖。
