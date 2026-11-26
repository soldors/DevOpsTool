# D3836 补充 · 兼容回归（本轮修复）
- 回归：`TestD24ObjectInspectorReturnsFocusToPaintedTree`（demo object via Esc / live relation）在 D33-01 焦点回访改造后失败：
  解析器把 `sql-obj-search` 兜底优先于真实 `object` 命中，导致详情关闭后焦点落到搜索框。
- 修前：`painted focus = {kind:sql-obj-search}`（期望 `object/orders-prod/sales.orders`）。
- 修后：`v33ResolveFocus` 将 `sql-obj-search` 兜底单独排在 exact/sameKind/recalled 之后，object 命中优先；
  全量 `go test ./...` = 1430 pass / 0 fail / 10 skip；`go vet ./...`=0。
