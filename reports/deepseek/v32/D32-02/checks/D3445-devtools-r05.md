# D3445 · DevTools R05 选区/视口/焦点采用范围
参考 `D:/Codes/DevTools/db_ops_studio_ui @ 8970b93` R05（编辑器状态）。
| 项 | DevTools R05 | 本应用采用 | 依据 |
| 选区端点 | anchor/caret 双向 | SelectionEndpoints/SetSelection 保留方向 | D3402 |
| 视口 | 首可见行每标签独立 | FirstVisibleLine 每 pane | D3402/D3408 |
| 焦点恢复 | 关闭查找回原光标 | originalSel/originalTop + finishSQLFind | D3408/D3413 |
| 重排后焦点 | 按动作种类重定位 | paintFrame 后按 sql-find-input 定位(D32-01 修正) | D3412/D3415 |
未采用：R05 的多光标模型（本应用单光标，超出本线范围）。
入口：`internal/editor/editor_windows.go`、`cmd/opstool/ui_v6_sql_find_windows.go`、`cmd/opstool/ui_v8_sql_input_windows.go`。
