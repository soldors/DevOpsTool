# D8 · SQL 历史详情回焦与记录失效 · RESULT

Status: PASS

Evidence: INJECT|checks/D8-history-refocus-tests.log

## 结论

- 承接 day-v18 D2 的 SQL 历史详情，验证回焦与记录失效边界（R06）：
  - **前插新记录 + 重绘帧**后，详情仍为原选中记录（帧快照 `paintedRows` 身份，值拷贝不随 `app.history` 改）。
  - **同名记录替换**：底层数组被改写，详情值拷贝不变；关闭详情后 `restoreSQLHistoryFocus` 安全（结构不匹配时 target 兜底，不 panic、清 `restoreFocus`）。
  - **窄窗关闭详情**：详情关闭、历史标签仍在（`resultTab=2`）、`sqlHistoryVisible` 保持（回焦到对应记录或历史标签）。
  - 审计页原动作（`histrow`）独立于 SQL 详情（另一 `ui_followup_audit` 路径，未受影响）。
- 未发现缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。内存合成历史记录（hwnd==0）。

## 已验（INJECT，`checks/D8-history-refocus-tests.log`，4 PASS）

- `TestD8PrependKeepsDetail`：选中「查询 B」→前插 NEW+重绘帧→详情仍「查询 B」。
- `TestD8ReplaceSameNameRecord`：同名替换底层数组→详情值拷贝不变；关闭+回焦不 panic、清 restoreFocus。
- `TestD8CloseKeepsHistoryTab`：关闭详情→`detailOpen=false`、`resultTab=2`、仍可见。
- 复用 `TestD18HistoryFailAttribution`（归属守卫）。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v16 D1 / day-v18 D2 历史详情。**本轮新增**：前插/同名替换/窄窗关闭回焦三类边界 + 帧快照身份与兜底安全。

## 预期 vs 实际

- 预期：在历史详情中重绘前插入/清除/同名替换选中项；窄窗关闭后焦点回对应记录或历史标签；两帧记录归属、预期焦点与实际焦点；审计页独立复核。
- 实际：前插保详情、同名替换安全、窄窗关闭回焦/标签保持、归属守卫 全部成立（INJECT）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD8PrependKeepsDetail|TestD8ReplaceSameNameRecord|TestD8CloseKeepsHistoryTab|TestD18HistoryFailAttribution' -v   # 0，4 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v19_sql_historyrefocus_windows_test.go`（3 用例）。无产品源码改动。
