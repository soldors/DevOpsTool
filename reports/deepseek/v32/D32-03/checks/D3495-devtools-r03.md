# D3495 · DevTools R03 原始行/可见行/导出顺序参考
| 项 | DevTools R03 | 本应用采用 | 依据 |
| 原始行身份 | 行 ID 与数据分离 | resultSnapshot.rows + sourceIndex | D3451/D3458 |
| 可见行 | 排序+筛选后的索引视图 | visibleRowOrder(view) | D3453/D3454 |
| 导出顺序 | 按可见顺序写出 | 导出走同一 order（D3470 读回验证） | D3470 |
| 换代替换 | 快照指针比较 | 动作携带 snapshot 指针，换代即失效 | D3456 |
未采用：R03 的列级虚拟化缓存（本应用按页渲染，见 D3451 页容量）。
入口：`cmd/opstool/result_cell_windows.go`、`cmd/opstool/paint_grid_windows.go`、`cmd/opstool/ui_v9_sql_export_windows.go`。
