# D4 · 宽表焦点、原值复制与结果换代 · RESULT

Status: PASS

Evidence: INJECT|checks/D4-widetable.log

## 结论

- 以**合成宽表 + 双会话**验证结果行/可见列焦点与复制入口（`result_cell_windows.go` / `ui_followup_sql_rowcopy_windows.go`，本线所有权；Core 排序/CSV 不动）：
  - **NULL 与空串可区分**：`rowOriginal` 行0 c2(NULL)→`NULL` 标记、行1 c2(空串)→空；**超长中文 + 补充平面 𝕏😀 原值完整不截断**。
  - **复制按可视顺序**：排序后选中可视第 0 行，`resultRowCopyText` 复制的原值 == `visibleRowOrder` 解析的真实行（非原始行号），横向滚动/列不影响按身份取原值。
  - **结果换代失效**：新结果到达（`onRunEvent evtResult`）→ `view.selected=-1`、`page=1`，复制接口返回 `ok=false`（不复制旧行、不越界）。
  - **双会话独立**：两会话各自 `selected`（0 与 2）互不影响。
- 结论：**09b5c08 行为已正确**（NULL/空串、可见顺序复制、换代失效、双会话独立均成立），本项交付定向回归证据，无产品修复。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成结果（无真库依赖）。

## 已验（INJECT，`checks/D4-widetable.log`，4 PASS）

- `TestD25RowOriginalNullVsEmpty`（NULL≠空串 + 长中文/补充平面完整）、`TestD25CopyUsesVisibleOrder`（可视顺序复制）、`TestD25ResultReplacementInvalidatesSelection`（换代失效）、`TestD25DualSessionSelectionIndependent`（双会话独立）。

## 口径

- 复制/原值走 `rowOriginal`（NULL→`NULL`、空串→空、`\t` 连接）；选中行由 `visibleRowOrder`（排序/筛选）→ `s.view.selected` 索引取真实行，避免用原始行号。
- 结果替换（新 result/runID）→ `view.selected=-1, page=1`，旧行失效。

## 保留 / 引用前序 + 本轮新增

- 复用既有 `result_cell` 原值/NULL 逻辑与 `visibleRowOrder`。**本轮新增**：宽表 NULL/空/长文本/排序复制/换代失效/双会话独立定向回归。

## 缺什么 / 补测

- 真实宽表绘制命中（横向滚动后可见列标题/行点击）需真实绘制窗口，可用离屏有效 DC 补；本轮聚焦原值/焦点/换代逻辑。Core 排序/CSV 归 Core（未改）。

## 参考（DevTools R05/R09 结果）

- 参考结果/导出语义；采纳：NULL≠空串显式、按可视顺序取原值、换代失效旧选择。实际采用点：`cmd/opstool/result_cell_windows.go`（cellOriginal/rowOriginal）、`ui_followup_sql_rowcopy_windows.go`（resultRowCopyText）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD25RowOriginalNullVsEmpty|TestD25CopyUsesVisibleOrder|TestD25ResultReplacementInvalidatesSelection|TestD25DualSessionSelectionIndependent' -v   # 0，4 PASS
go vet ./cmd/opstool/   # 0
```

## 源码改动（本线所有权）

- 无产品源码改动（行为已正确）。新增 `cmd/opstool/ui_v25_sql_widetable_windows_test.go`（4 用例）。
