# V1003 · SQL 运行会话、宽表和 CSV 前台闭环 · FINAL（D1011–D1060）

## 摘要

- 工作树：`…\long-run-v10\deepseek-ui`，分支 `v10-deepseek`；起始 `v10-V1003-start` = `d6a743a`（= V1001-end）
- 结论：50 轮，PASS 46 / PARTIAL 4（D1037/D1040/D1052/D1054 前台原生对话框/系统剪贴板/关窗收尾）/ BLOCKED 0。
- **环境**：桌面未锁屏；OS Win11 内核 26300；本机 150%。

## 参考出处（R01/R03/R05）

- R01（`schema_refresh.go`/`schema_paging.go`）→ 目录局部刷新/页回退（v7 `clampCatalogOffset`）。
- R03（`datagrid_filter.go` `VisibleDataIndices`、`result_nav.go` `shiftResultSet`、`exportio.go` `WriteAtomic`）→ 稳定行身份（abs-row）+ 冻结导出快照 + 原子写。
- R05（`query_timeout.go` 标签/任务归属）→ per-session runID / closeAfterRun。

## 真实数据库证据（LOOPBACK）

`OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback` → **7/7 PASS**（75.4s）：CatalogPaging, WideAndRetry, CSVConsistency, Ping, ReadOnlySelect, WriteDenied, Metadata（日志 checks/D1013-loopback-live.log、D1021-D1022-readonly.log、D1041-D1046-csvprogress.log）。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go test ./...` | 0/0 | 通过（0 FAIL） |
| `OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopback -v` | 0 | 7 PASS |
| SQL 定向 (D26/V703/V803/V905/FollowupCopy/CSV/RunEvents/V903) | 0 | 全 PASS |
| `-paintprobe` / `-keyboardprobe` | 0/0 | PASS |

## 证据与十组 SHA

`checks/D1011-D1015.md`…`D1056-D1060.md`、loopback 日志；`shots/D1012-wide-10k.png`、`D1012-result-126.png`。
十组 SHA：`fb5b6db`(D1011-1015) `0e963e5`(D1016-1020) `d1cc808`(D1021-1025) `a497bb1`(D1026-1030) `87099ef`(D1031-1035) `1a2fe19`(D1036-1040) `f3d06d6`(D1041-1045) `7c961db`(D1046-1050) `f923856`(D1051-1055) `71ec0e0`(D1056-1060)。

## 待验（PARTIAL / 复现）

- **D1037/D1040**：前台原生另存为对话框取消后回焦、Enter/shortcut 触发 + 焦点恢复——交互桌面手动验收。
- **D1052**：系统剪贴板长中文原值写入/读回——交互桌面 + 文本编辑器粘贴核对（逻辑 `resultRowCopyText` 已测）。
- **D1054**：关闭主窗时运行任务与导出收尾——关窗聚合（Codex）+ 前台观察。
