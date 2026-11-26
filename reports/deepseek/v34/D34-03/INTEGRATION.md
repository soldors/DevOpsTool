# D34-03 · INTEGRATION
- 无产品代码改动；新增测试 `ui_v34_sql_summary_windows_test.go`、`ui_v34_sql_export2_windows_test.go`、`ui_v34_sql_export3_windows_test.go`、`ui_v34_sql_hist2_windows_test.go`。
- 复用：`cellOriginal`/`rowOriginal`/`visibleRowOrder`/`exportDialogTarget`/`waitExport`/`sqlHistory*`。
- 跨线：Core C34-03/04 审定后，概要与导出准备信息可直接替换 `visibleRowOrder` 与导出参数来源，UI 断言不变。
