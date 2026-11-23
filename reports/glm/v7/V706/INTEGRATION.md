# V706 · 集成契约（G471–G500）

## 范围

- start `v7-V706-start`（= V704-end）→ end `v7-V706-end`。

## 文件

| 文件 | 状态 |
| --- | --- |
| `cmd/opstool/app_windows.go` | +traceState/auditState `filterKey` 字段 |
| `cmd/opstool/ui_v6_modules_trace_audit_windows.go` | +historyFilterKey、auditDetailPreview（R06） |
| `cmd/opstool/paint_modules_impl_windows.go` | 筛选指纹归零接线（trace+audit） |
| `cmd/opstool/ui_v7_modules_trace_audit_windows_test.go` | 新增：9 回归 |
| `reports/glm/v7/V706/**` | CSV/FINAL/INTEGRATION/checks(2)/shots(6) |

## 共享接线（Codex，沿用 V606 G345 清单）

1. `trace-row`→`traceRowOpenByIndex`；2. `trace-detail-close` case；3. `trace-page-prev/next`、`audit-page-prev/next` case；4. Esc 关追踪详情；5. `histrow` add→addFocus。
6. 可选：搜索/筛选输入时同步 filterKey 归零（当前 paint 帧归零已满足页夹取语义）。

## 复验顺序

1. `TestV706*`/`TestV606*`（本包）；2. `TestFollowup*`（审计详情）；3. `ui_night_modules_*`（N02/N06）；4. SQL 会话历史（paintHistoryTable 未动）。

## 边界

- filterKey 用 \x1f 分隔拼接搜索/门槛/模块文本——不改共享路由。
- 分页切片不改 paintHistoryTable 本体；SQL 会话历史未分页。
