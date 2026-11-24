# D2 · 结果复制与历史详情归属 · RESULT

Status: PASS

Evidence: INJECT|checks/D2-copyattrib.log

## 结论

- 结果复制与历史详情归属（`ui_followup_sql_rowcopy_windows.go resultRowCopyText` + `interaction_windows.go case "row"` + `ui_v16_sql_historydetail_windows.go`，本线所有权验证）：
  - **复制跟随当前可见行**：排序/筛选后 `resultRowCopyText` 按 `visibleRowOrder[selected]` 取当前行原值（`TestN30CopyFollowsVisibleOrder`）。
  - **旧按钮动作失效**：行动作携带快照指针+会话+sourceIndex；换代后旧快照 action 命中校验 `a.resultRow.snapshot==s.result` 不成立 → 不打开（`TestN30OldRowActionInvalid`）。
  - **历史前插**：已打开详情为值拷贝，前插新记录+重绘帧后详情仍为原记录（`TestN30HistoryInsertKeepsDetail`）；关闭回焦由 `restoreSQLHistoryFocus` 结构相等匹配/回退标签（D6 day-v28 已验）。
  - **Core 原值语义不变**：复制走 `rowOriginal`（NULL→NULL、空串空），未改。
- 结论：刷新/排序/切标签/历史前插下复制与详情归属正确、旧动作失效——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成结果/历史。

## 已验（INJECT，`checks/D2-copyattrib.log`，3 PASS）

- 见上：可见行复制、旧动作失效、历史前插保详情。

## 口径

- 复制：`visibleRowOrder` + `rowOriginal`；行动作：`resultRow{snapshot,sessionID,sourceIndex}` 派发前校验；历史：帧 `paintedRows` 快照 + 结构相等回焦。

## 参考（R03/R05 复制与历史）

- 参考 R03 行复制/R05 历史详情；采纳：可见行原值、身份化旧动作失效、历史前插保详情。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30CopyFollowsVisibleOrder|TestN30OldRowActionInvalid|TestN30HistoryInsertKeepsDetail' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（归属正确）。新增 `cmd/opstool/ui_night30_sql_copyattrib_windows_test.go`（3 用例）。
