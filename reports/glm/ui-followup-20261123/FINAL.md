# ui-followup-20261123 · 审计记录真实只读详情（GLM 补修线）

## 环境与范围

- 分支：`ui-followup-20261123-glm`；基线：`ui-followup-20261123-base` = HEAD `4bb178c`；**本线最终 SHA：见结项行**
- 祖先核对：`1a59162` ✓、`c513c1c` ✓（`git merge-base --is-ancestor` 通过）；工作树开工时干净。
- 执行依据：`tasks/night-20261123/integration-review.md`「审计行键盘入口：先实现真实的只读详情，再让记录行进入焦点链」。
- 所有权遵守：仅改 `paint_modules_impl_windows.go`（审计段 15 行）、`app_windows.go`（auditState +6 行）、新增 `ui_followup_audit_windows{,_test}.go`、`reports/glm/ui-followup-20261123/`。共享 `paint_grid_windows.go`、`interaction_windows.go` 零改动。中途误用 `gofmt -w cmd/opstool` 触碰的 9 个非本方文件已即时还原（与 v5 夜间同类噪声，无一语义变化）。

## 交付语义

| 项 | 实现 |
| --- | --- |
| 详情内容 | 时间/模块/操作/目标/结果/耗时（+行数当 >0）；缺省值显示「—」；耗时 0 → 「0 ms」 |
| 数据边界 | 仅承接 `historyEntry` 已脱敏摘要；凭据/请求头/终端内容/原始载荷不在该结构内；`auditSafeText`（core.Scrub 兜底挂点）在快照时对 title/target/detail 再过一遍 |
| 身份与跟随 | 打开时快照 + 全字段稳定身份键 `time|module|title|target|status|elapsed|rows`；paintAudit 每帧重解析：记录仍在（筛选变化/前插/同名并存）→ 保持原记录；消失 → `auditDetailMaybeCollapse` 明确收起 |
| 打开 | `auditRowOpen(h)`（统一入口）/ `auditRowOpenByIndex(i)`（行命中索引，模块限定 audit，越界 no-op） |
| 关闭 | `auditDetailClose(focusRestore)`；Esc 同义（处理器可直测） |
| 回焦 | 关闭后扫描焦点链：优先原行（行进入焦点链后生效）→ 回搜索框 → 回模块筛选 → 夹取合法索引；两条路径均有测试 |
| 首屏 | 详情默认关闭，精简首屏不变；打开时右侧 320（≤1/3 宽、≥200）整高面板，表格同步收窄（<220 时详情让位） |
| 主题/窄窗/长字段 | 深色令牌、800×600、144 字符目标/200 字操作名/120 行摘要均回归通过 |

## 覆盖（7 个针对性回归，全 PASS）

`TestFollowupOpenRealDetail`（真实详情+脱敏掩码+关闭焦点命中）、`FilterNoCrossTalk`（保持/收起两分支）、`SameNameRecords`（同名区分+前插不串行）、`NoRecords`（无记录/清空收起）、`KeyboardCloseFocus`（回原行/回搜索双路径）、`NarrowAndDarkAndLong`（3 宽度+深色+长字段+极窄让位）、`EscHandlerSemantics`（Esc=关闭+重开稳定）。

## 命令与退出码（最终提交实测）

| 命令 | 退出码 |
| --- | --- |
| `go test ./cmd/opstool/ -run TestFollowup -v` | 0（7/7） |
| `go test ./cmd/opstool/` | 0 |
| `go test ./...` | 0（16 包 ok） |
| `go vet ./...` | 0 |
| `-render gdi -smoke` / `-paintprobe` / `-keyboardprobe` | 0 / PASS ×3 |

## 截图（shots/，Demo 数据）

audit-light-lean.png、audit-dark-lean.png（1440×900 精简首屏）、audit-compact-lean.png（800×600）。详情打开态可视样本需运行时状态（无 CLI 预置），以 headless 绘制回归覆盖；合并接线后按下方 E2E 路径补拍。

## 共享最小接线方案（Codex，共 3 处）

1. **audit-row-open**（替换审计模拟提示）：`interaction_windows.go:565`
   ```go
   case "histrow":
       if d.app.module == moduleAudit {
           d.auditRowOpenByIndex(a.n) // 本线处理器：越界/模块不符 no-op
       } else {
           d.setToast("查看历史详情（模拟）") // SQL 执行历史沿用原路径，单独复验
       }
       d.invalidate()
   ```
2. **行进入焦点链**（裁决后置条件）：`paint_grid_windows.go:486` `d.hits.add` → `addFocus`（SQL/审计共用绘制，需同轮复查 SQL 历史表键盘行为）。
3. **audit-detail-close / Esc**：`interaction_windows.go` Esc 段（`asset-detail-close` 预案之后）加
   ```go
   if d.app.module == moduleAudit && d.app.audit.detailOpen {
       d.auditDetailClose(true) // 回原行→搜索→模块筛选
       return true
   }
   ```
   详情面板「关闭」按钮命中 `audit-detail-close` 已由本线登记，dispatch 加 `case "audit-detail-close": d.auditDetailClose(true)`；Enter 在详情打开时优先派发关闭（对齐 api-details 先例）。

合并后端到端待跑：鼠标点行 → 详情跟随 → 筛选排除收起 → 点行 Tab/Enter 打开 → Esc 关闭回原行 → 深色/125% 实机截图。

## 待验

- 打开态截图（需接线后 E2E）；实机深色 125%/150% 缩放。
- SQL 执行历史（同一 paintHistoryTable）在本线零改动，`case "histrow"` 分叉合并后需单独复验 SQL 历史路径（原 toast 行为不变）。
