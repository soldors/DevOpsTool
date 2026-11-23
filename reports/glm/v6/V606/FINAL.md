# V606 · G321–G350 最终报告（审计与本地 SQL 追踪记录闭环）

## 环境

- 分支 `v6-glm`；起 `v6-V606-start`（= V604-end aa10bbf）→ **终 `v6-V606-end`**；Windows 11 + Demo/本地历史数据
- 30 轮：**30 PASS + 0 PARTIAL + 0 BLOCKED**

## 本包产品改动（GLM 所有权内）

| 文件 | 改动 |
| --- | --- |
| `app_windows.go` | `traceState += {detailOpen, detail, paintedRows, restoreFocus, page, lastCap}`；`auditState += {page, lastCap}`（最小共享字段 diff，语义对齐 ui_followup 审计详情） |
| `ui_v6_modules_trace_audit_windows.go`（新增） | 追踪只读详情（元数据投影：时间/脚本/目标/状态/耗时/行数，不含语句正文）、打开/关闭/回焦（对齐审计 restoreFocus 模式）、分页（historyVisibleCap/tracePageShift/auditPageShift/drawHistoryPager） |
| `paint_modules_impl_windows.go` | paintTrace：详情重解析/收起 + 分页切片 + 详情面板 + 非详情路径 restoreTraceFocus；paintAudit：分页切片 + 可见翻页入口 |
| `ui_v6_modules_trace_audit_windows_test.go`（新增） | 9 个回归 |

## 30 轮要点

- G321–G325：数据来源矩阵、审计详情复验（followup 套件）、追踪选择缺口、安全投影设计、样本
- G326–G330：追踪真实详情（与选中行同源，paintedRows 帧快照）、缺省字段、纯元数据、同名/前插归属、关闭回焦（**修复**：非详情路径补 restoreTraceFocus）
- G331–G335：筛选/空态/重置、门槛/模块优先级（N02 工具条）、长字段省略、索引偏移（帧快照解耦）、深色/紧凑样本
- G336–G340：分页可达（可见入口+焦点）、键盘/滚轮边界、追加策略（页位置/详情保持）、筛选夹取、40/80 条证据
- G341–G345：core/audit 断言、无凭据/载荷进入详情、重开可读性、单位/缺省统一、Codex 建议清单
- G346–G350：回归、全量+探针、来源标注、共享表复验顺序、结项

## 命令与退出码

`go test ./cmd/opstool/` 0（含 9 个 V606 回归 + followup/night 套件）；`go test ./internal/core/audit/` 0；`go vet ./...` 0；`-paintprobe`/`-keyboardprobe` PASS；全量 16 包 ok。

## 截图

shots/trace-{light,dark}.png、audit-{light,dark}.png、audit-compact.png + batch.ps1。详情打开态/翻页态可视截图依赖 dispatch 接线（G345），合并后补拍。

## 待验

1. Codex 接线（G345 #1–#5）：trace-row/trace-detail-close/翻页 dispatch、Esc、histrow addFocus。
2. 语句正文查看保持 SQL 会话路径（不在追踪投影）。
3. 实机深色/真实 DPI。
