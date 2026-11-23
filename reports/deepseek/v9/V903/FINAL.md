# V903 · SQL 会话和只读执行可靠性 · FINAL（D761–D810）

## 摘要

- 工作树：`…\long-run-v9\deepseek-ui`，分支 `v9-deepseek`；起始 `v9-V903-start` = `38239d1`（= V901-end）
- 结论：50 轮，PASS 44 / PARTIAL 6（D765/D786/D787/D791 授权 PostgreSQL 回环缺失、D800 截图锁屏、D807 外部授权机）/ BLOCKED 0。
- **环境限制**：桌面锁屏（无前台截图）；嵌入式 PostgreSQL 回环测试需 `OPSTOOL_PG_LIVE=1`（本会话未配置授权回环），真库轮次标 PARTIAL。

## 参考出处与采纳

- DevTools R01/R05/R06：`query_timeout.go`（`beginTabRun`/`releaseTimedOutRun` 标签/任务归属）、`schema_refresh.go`/`schema_paging.go`（局部刷新/分页）、`history.go`（冻结来源）。→ OpsTool 落点：`runID`/`closeAfterRun` 归属、`clampCatalogOffset`、per-session `view`。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v9_sql_session_windows.go`（+test）：
  - `activeAfterRemove(oldActive, removeIdx, newLen)`：删除标签后新活动下标（相邻焦点恢复，D769）。
  - `decideCloseRunning(running, userConfirmed)`：立即/确认后延迟/放弃（D781–D784）。
  - `lateEventBelongsTo(eventSessionID, eventRunID, curID, curRunID)`：迟到终态归属（D785/D790）。
- 复用验证（Codex 共享）：`closeSession`（运行确认→`closeAfterRun`+`cancelRun`→终态 `removeQuerySession`）、`browseAsset`（仅改 browse）、`saveSessionView`/`activateSession`、`runCurrent`（`clearFindSelection`+`sqltext.Locate`）、全局执行门禁 `runningSession`。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./cmd/opstool/ -run TestV903` | 0 | 3 项 PASS |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-paintprobe` | 0 | PASS |

## 证据与十组 SHA

`checks/D761-D765-baseline.txt`…`D806-D810-delivery.txt`；`D805-paintprobe.log`、`D806-directlog.log`。
十组 SHA：`e3207c7`(D761-765) `c96ad7f`(D766-770) `ab64b32`(D771-775) `5237da1`(D776-780) `4013f9f`(D781-785) `4c94a69`(D786-790) `b43e263`(D791-795) `d93c53c`(D796-800) `dcb0edf`(D801-805) `0c181af`(D806-810)。

## 待验（PARTIAL / 复现）

- **D765/D786/D787/D791**：授权只读 PostgreSQL 回环——`OPSTOOL_PG_LIVE=1 OPSTOOL_PG_HOST=… OPSTOOL_PG_DB=… OPSTOOL_PG_USER=… OPSTOOL_PG_PASS=… go test -tags live ./internal/adapters/postgres`；核对成功/零行/超时/取消/重跑、只读拒绝写、目录分页/末页/刷新。
- **D800**：解锁桌面后截 SQL 首屏/关运行标签确认对话框/详情面板。
- **D807**：授权外部机器 + 回环 DSN。
