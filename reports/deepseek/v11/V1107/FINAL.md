# V1107 · SQL 运行中恢复、宽表定位与 CSV 实际文件 · FINAL（D1361–D1410）

## 摘要

- 起始 `v11-V1107-start`=`e805aa2`（=V1105-end）。结论：50 轮，PASS 45 / PARTIAL 5 / BLOCKED 0。
- 环境：Win11 内核 26300；嵌入式 PostgreSQL 16 回环真实可用（`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback` → **7/7 PASS**）；桌面未锁屏。

## 真库证据（LOOPBACK）

7/7：CatalogPaging、WideAndRetry、CSVConsistency、Ping、ReadOnlySelect、WriteDenied、Metadata（`checks/D1361-D1395-loopback.log`）。覆盖目录末页、宽表、CSV 一致性、只读 SELECT、写拒绝。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` / `go test ./...` | 0/0/0 | 0 FAIL |
| `OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback` | 0 | 7 PASS |
| CSV/export 定向（V803/V905/CSVEscaping/WriteCSV/D26/FollowupCopy） | 0 | 19 PASS |
| `-keyboardprobe` / `-smoke gdi` | 0 | PASS |

## 证据与十组 SHA

`checks/D1361-D1365.md`…`D1406-D1410.md`、`D1361-D1395-loopback.log`、`D1391-D1394-csv-tests.log`；`shots/D1376-wide-10k.png`。
十组 SHA：`48fad7b 4aee89d 4990567 1eebbdf 5da72d2 b86b305 e520d0b 608cb54 142b611 f3afac4`。

## 待验（PARTIAL 5 项）

- 真实前台系统另存为对话框/取消回焦（D1381/1382）、系统剪贴板读回（D1400）、真实超时夹具（D1373）、前台实录（D1407）：交互桌面手动验收；逻辑以 INJECT/LOOPBACK 覆盖。
