# V606 · 集成契约（G321–G350）

## 范围

- start `v6-V606-start`（= V604-end）→ end `v6-V606-end`。

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/app_windows.go` | +共享字段：traceState 详情/分页 6 字段、auditState 分页 2 字段 |
| `cmd/opstool/ui_v6_modules_trace_audit_windows.go` | 新增：追踪详情（元数据投影）、开关/回焦、分页 |
| `cmd/opstool/paint_modules_impl_windows.go` | 追踪/审计 paint：详情+分页接线、restoreTraceFocus 修复 |
| `cmd/opstool/ui_v6_modules_trace_audit_windows_test.go` | 新增：9 回归 |
| `reports/glm/v6/V606/**` | CSV/FINAL/INTEGRATION/checks/shots(5) |

## 关键接口

- `traceRowOpen(h)` / `traceRowOpenByIndex(i)`（paintedRows 帧快照）/ `traceDetailClose(restore)` / `restoreTraceFocus()` / `traceDetailRect`（复用 auditDetailRect）。
- `historyVisibleCap` / `tracePageShift` / `auditPageShift` / `drawHistoryPager`（可见翻页入口，page/lastCap 存于各自 state）。
- 身份：结构相等（与 ui_followup 审计详情一致），paintedRows 帧快照解耦点击与实时列表。

## 共享接线（Codex，G345）

1. `trace-row` → `d.traceRowOpenByIndex(a.n)`；2. `trace-detail-close` case；3. `trace-page-prev/next`、`audit-page-prev/next` case；4. Esc：trace detailOpen → `traceDetailClose(true)`；5. `histrow` add→addFocus。

## 共享历史表复验顺序（G349）

1. 合并后先跑 `TestFollowup*`（审计详情回归）→ `TestV606*`（追踪详情/分页）→ `ui_night_modules_*`（N02/N04/N06 布局与焦点）→ SQL 历史表（paint_sql 路径 + ui_followup_sql_rowcopy）。
2. 分页只改传入行切片，paintHistoryTable 本体未动；SQL 会话历史未分页（保持原样）。

## 边界风险

- `a.paintedRows` 每帧覆盖（帧快照），dispatch 若跨帧延迟点击需用最新快照（Codex dispatch 直调即满足）。
- 追踪详情不含语句正文——语句展示保持在 SQL 会话/inspector 路径。
