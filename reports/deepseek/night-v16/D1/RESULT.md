# D1 · SQL 执行历史详情 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D1-history-detail-tests.log

## 结论

- 复现点：SQL 结果区「历史」页签的行点击当前为 `interaction_windows.go:695` `d.setToast("查看历史详情（模拟）")`（模拟提示）。本线在**自有文件**内实现只读执行历史详情：`ui_v16_sql_historydetail_windows.go`（`sqlHistoryState` + `sqlHistoryOpenByIndex/Open` + `sqlHistoryDetailClose` + `restoreSQLHistoryFocus` + `paintSQLHistoryDetail`），并在 `paint_sql_windows.go paintResultHistory` 于详情打开时右侧绘制只读详情抽屉（左侧保留历史表），`native_windows.go` 增 `sqlHistory` 字段。覆盖成功/空/失败/取消四类记录的元数据投影；前插新记录后仍显示原选中记录（帧快照 `paintedRows` 身份）。
- **端到端真实点击（命中分发 "histrow" 非审计分支）在共享 `interaction_windows.go`，需 Codex 接入 2 行最小 diff**（见下）。未接入前真实点击仍走模拟 Toast，故端到端标 `PARTIAL`；本线实现由 `sqlHistoryOpenByIndex` 直接驱动并已有可运行 INJECT 证据。
- 复用既有状态/视觉（对标 `ui_followup_audit` 审计详情：帧快照 + 结构相等身份 + 关闭回焦），详情限于展示许可的执行元数据（时间/目标/状态/耗时/行数/归属），**不含语句正文**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。合成数据（`newAppState` 模拟历史 + 测试夹具），无真实库、无独占前台需求（纯逻辑/绘制）。

## 已验（INJECT，`checks/D1-history-detail-tests.log`，4 PASS）

- `TestD1HistoryDetailMetadata`：成功(126 行)/空结果(0 行)/失败/取消 四类记录均可打开，元数据 status/rows/time/target/module 正确。
- `TestD1HistoryDetailPrependKeepsRecord`：打开 SELECT c（失败）后前插一条新记录，详情仍为原 SELECT c（帧快照身份，不漂移）。
- `TestD1HistoryDetailCloseRefocus`：`sqlHistoryDetailClose(true)` 关闭并置 `restoreFocus`；`restoreSQLHistoryFocus` 清标记不 panic；直接 `sqlHistoryOpen` 亦可用。
- `TestFollowupSQLHistoryKeepsOriginalMouseAction`：**保持既有不变式**——SQL 历史行仍是 `hits.add`（不并入审计键盘焦点路由），未因本次改动回归。
- 全量 `go test ./cmd/opstool/`：exit 0，0 FAIL。

## 最小共享接线（交 Codex，`cmd/opstool/interaction_windows.go`）

1. 替换 `case "histrow"` 非审计分支的模拟提示：
```go
case "histrow":
    if d.app.module == moduleAudit {
        d.auditRowOpenByIndex(a.n)
    } else {
        d.sqlHistoryOpenByIndex(a.n) // 原: d.setToast("查看历史详情（模拟）")
        d.invalidate()
    }
```
2. 新增关闭动作（并加入动作分发白名单，`interaction_windows.go:224/231` 附近）：
```go
case "hist-detail-close":
    d.sqlHistoryDetailClose(true)
```
（`Escape` 关闭详情：可在现有 `case vkEscape` 分支加 `if d.sqlHistory.detailOpen { d.sqlHistoryDetailClose(true); return true }`。）
- 说明：`sqlHistoryOpenByIndex/detailClose/restore/…` 均已在**本线文件**实现，Codex 只需接线 2–3 行；不涉及核心/构建/其它模块。还原点：未接线时行为与现状（模拟 Toast）一致，无副作用。

## 保留 / DevTools 适配（R06）

- 参考 DevTools R06。
- 本线落点：`ui_v16_sql_historydetail_windows.go`（新）、`paint_sql_windows.go paintResultHistory`（右侧只读抽屉 + 帧快照）、`native_windows.go`（`sqlHistory` 字段）。视觉样式复用 `paintTraceDetail/paintAuditDetail` 的只读抽屉（标题+关闭+分行 标签/值+脚注）。

## 预期 vs 实际

- 预期：历史行「查看历史详情」展示当前选中记录只读元数据（四类状态），前插后仍显示原记录，长文本/键盘关闭/回焦定向回归。
- 实际：本线实现 + INJECT 证据完整（四类状态/前插保原记录/关闭回焦）；**真实点击端到端待 Codex 接入共享 `histrow` 分发**（PARTIAL）。

## 命令与退出码

```
go build ./...                                   # exit 0
go vet ./cmd/opstool/                            # exit 0
go test ./cmd/opstool/ -run 'TestD1HistoryDetailMetadata|TestD1HistoryDetailPrependKeepsRecord|TestD1HistoryDetailCloseRefocus|TestFollowupSQLHistoryKeepsOriginalMouseAction' -v   # exit 0，4 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v16_sql_historydetail_windows.go`（实现）、`cmd/opstool/ui_v16_sql_historydetail_windows_test.go`（测试）。
- 改 `cmd/opstool/paint_sql_windows.go`（`paintResultHistory` 详情抽屉+帧快照）、`cmd/opstool/native_windows.go`（`sqlHistory` 字段）。
- 共享 `interaction_windows.go` **未改**（最小 diff 交 Codex，见上）。

## 未验条件

- 真实点击端到端（需 Codex 接入 `histrow` 分发）；真实前台视觉截图；
- 长文本详情换行/截断与真实键盘关闭回焦——逻辑已覆盖，前台实拍待接入后补。
