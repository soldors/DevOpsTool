# V606 · 数据来源与共享接线（G321/G345）

## 数据来源矩阵（G321）

| 列表 | 来源 | 身份 | 详情投影 |
| --- | --- | --- | --- |
| 审计 | `app.history`（审计/请求/终端记录，audit 记账方写入，上游 core.Scrub） | paintedRows 帧快照 + 结构相等 | 时间/模块/操作/目标/结果/耗时/摘要（已脱敏）— ui_followup 详情 |
| SQL 追踪 | `app.history` 中 module==SQL 的本地执行记录 | 同上 | 时间/脚本/目标/状态/耗时/行数（V606 元数据投影，不含语句正文；语句在 SQL 会话查看） |
| SQL 执行历史（会话内） | 会话历史 | paintHistoryTable histrow | SQL 路径沿用（ui_followup_sql_rowcopy），不在本包范围 |

## G345 · 共享历史动作与焦点路由建议（Codex）

1. `trace-row` dispatch 建议改为（替换 inspector 直开）：`case "trace-row": d.traceRowOpenByIndex(a.n)`（paintedRows 帧快照索引；inspector 仍可由详情面板引导）。
2. `trace-detail-close` dispatch case：`d.traceDetailClose(true)`。
3. `trace-page-prev/next`、`audit-page-prev/next` dispatch case：`d.tracePageShift(±1)` / `d.auditPageShift(±1)`。
4. Esc：`moduleTrace && trace.detailOpen` → `traceDetailClose(true)`（对齐 api/asset 先例）。
5. `histrow` add→addFocus（沿用 N06 建议）使审计行键盘可达，回焦走 `restoreAuditFocus`。
6. wheel 翻页（可选）：列表区 wheel → page shift（可见翻页入口已满足 G337）。

## 共享字段 diff（app_windows.go，随本包审阅）

- `traceState += {detailOpen, detail, paintedRows, restoreFocus, page, lastCap}`
- `auditState += {page, lastCap}`（详情字段沿用 ui_followup 合并版）
