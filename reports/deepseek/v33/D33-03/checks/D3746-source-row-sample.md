# D3746 · 宽表源行表（可复验样本）
样本构造：`ui_v33_sql_nav_windows_test.go` 的 `v33grid` —— 30 行 `id=0..29`、`名N`；
- 可见顺序：`visibleRowOrder`，页容量 `currentResultPageSize()`；
- 排序：`sortKey=id, sortAsc=false`；过滤：`filter="名1"`。
复验：运行 `定向运行 ./cmd/opstool -run 'TestV33SortKeepsSelection|TestV33FilterClearRestores|TestV33LastPageKeys' -json -count=1`，
观察 `Test` 的 run/pass 与断言中的源行号。

<!-- g10b -->
<!-- g10c -->
