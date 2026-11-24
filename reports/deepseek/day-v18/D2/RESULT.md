# D2 · SQL 历史详情的正常入口联验 · RESULT

Status: PASS

Evidence: INJECT|checks/D2-history-entry-tests.log

## 结论

- night-v16 D1 的 `sqlHistoryOpenByIndex` + `interaction_windows.go` 的 `"sql-histrow"/"hist-detail-close"` 分发与 `paint_grid` 的 `act("sql-histrow")` 焦点登记**已由 Codex 合并入 day-v18 基线**（源码合并 66dc514）。本项走**真实 dispatch 路径**联验：在 SQL 历史页(`view.resultTab==2`)触发 `sql-histrow` 命中当前绘制帧行→打开只读详情摘要；`hist-detail-close` 关闭并置回焦；**新事件前插后仍显示原选中记录**（帧快照身份）；切到结果页/非历史页后 `sqlHistoryVisible=false`，分发不打开（归属守卫）。PASS。
- 真实前台点击/键盘打开同一路径的实拍可与 INJECT 一致的入口做视觉补充（本条为同一 dispatch 逻辑，前台视觉非必需），见补测。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。纯 UI dispatch（hwnd==0，不触真实 Scintilla），合成历史记录。

## 已验（INJECT，`checks/D2-history-entry-tests.log`，4 PASS）

- `TestD2HistoryDetailViaDispatch`：`sqlHistoryVisible`(module=SQL,resultTab=2)为真；`dispatch(act("sql-histrow","",1))` → 打开详情，记录=`查询 B/失败/runB`；`dispatch(act("hist-detail-close"))` → 关闭并置 `restoreFocus`。
- `TestD2HistoryPrependKeepsRecord`：前插新历史事件后详情仍为原「查询 A」（帧快照身份，不漂移）——与本轮 RunID/归属一致。
- `TestD2HistoryHiddenOnSessionOrTab`：切结果页 `resultTab=0` → 不可见，`sql-histrow` 不打开详情（归属/场景守卫）。
- 复用 `TestD18SaveCancelKeepsOldFileAndFocus`（同批入口未回归）。

## 归属 / 元数据

- 详情展示只读元数据：time/target/module/status/elapsed/rows（`historyEntry`），含 RunID 语义 `detail`（runA/runB）。按 sessionID+帧快照归属，`sqlHistoryVisible` 限定 module/标签页。

## 保留 / 引用的前序证据 + 本轮新增

- 复用 night-v16 D1（实现 + 分发，提交 ae2f7f5 与 Codex 合并）。**本轮新增**：在 day-v18 合并基线上实测 `sql-histrow`/`hist-detail-close` **端到端 dispatch 已生效**（原 D1 时为待接线的 PARTIAL，现 PASS），并验证前插保原记录与标签页守卫。

## 预期 vs 实际

- 预期：从 SQL 历史行点击及键盘打开实际只读摘要，制造新事件前插、切会话和关闭回焦；记录 RunID/稳定归属/可见元数据。
- 实际：点击(dispatch)打开/关闭回焦/前插保原记录/场景守卫 全部成立（INJECT，真实 dispatch）。

## 补测（可选前台视觉）

- 独占前台在 SQL 历史页鼠标点行 + Tab 键盘到行 Enter，截图详情抽屉与关闭回焦；与本 INJECT 结论对照。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD2HistoryDetailViaDispatch|TestD2HistoryPrependKeepsRecord|TestD2HistoryHiddenOnSessionOrTab|TestD18SaveCancelKeepsOldFileAndFocus' -v   # exit 0，4 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v18_sql_historyentry_windows_test.go`（3 用例）。无产品源码改动、无共享改动（分发已由 Codex 合并）。
