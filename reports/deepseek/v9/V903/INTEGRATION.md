# V903 · INTEGRATION（SQL 会话和只读执行可靠性）

## 包起止与范围

- start：`v9-V903-start` = `38239d1`；end：`v9-V903-end`
- 新增 `cmd/opstool/ui_v9_sql_session_windows.go(+_test)`；`reports/deepseek/v9/V903/`。未改 Codex 的 `interaction_windows.go`/`ops_windows.go`。

## 关键接口

- 本线（纯逻辑）：`activeAfterRemove`、`decideCloseRunning`（closeImmediate/closeAfterConfirm/closeCanceled）、`lateEventBelongsTo`。
- 复用（Codex）：`closeSession`/`removeQuerySession`/`activateSession`/`saveSessionView`（interaction）、`runCurrent`/`stopCurrent`（ops）、`browseAsset`、`connPickerChoose`（v6）。

## 需 Codex 接线的最小 diff（关运行标签确认，可选强化）

`closeSession` 已实现运行确认与 `closeAfterRun` 延迟；如需统一判定可：
```go
switch decideCloseRunning(s.runID != "", answer == wapi.ID_YES) {
case closeAfterConfirm: s.closeAfterRun = true; d.cancelRun(s); return
case closeCanceled: return
}
```
- 迟到终态：用 `lateEventBelongsTo(ev.SessionID, ev.ID, s.id, s.runID)` 决定是否落地，避免误关其他标签。

## 兼容边界

- 只读（`target.ReadOnly=true`）、目标冻结（`connPickerChoose` 运行冻结）、浏览独立（`browseAsset` 只改 `s.browse`）。`paintHistoryTable`/`layout.workArea` 未改。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV903|TestD26|TestV701' -v
go run ./cmd/opstool -smoke -render gdi
```

## 待实机

- 授权只读 PostgreSQL 回环（成功/零行/超时/取消/重跑、只读拒绝写、目录分页）；解锁桌面截图；外部授权机。
