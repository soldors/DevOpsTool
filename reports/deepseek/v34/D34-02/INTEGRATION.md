# D34-02 · INTEGRATION
- 改动文件：`cmd/opstool/ui_v34_sql_timeline_windows.go`（新增）、`cmd/opstool/paint_sql_windows.go`（结果区顶部内嵌）。
- 未改共享入口：dispatch、窗口过程、全局状态、依赖未动；状态条按钮复用既有动作（`run`/`restab` 2/`inspector`），因此点击真实可用。
- 关键约束：不要把状态条放进 `layout.targetBar`（会回归 conn-picker 与 v31 页签用例）；按钮用 `hits.add` 而非 `addFocus`（避免打乱焦点链索引）。
- 新增测试：`ui_v34_sql_timeline2/3/4_windows_test.go`、`ui_v34_sql_sleep_windows_test.go`。
- Core C34-02 接通后仅替换阶段与诊断数据来源。
