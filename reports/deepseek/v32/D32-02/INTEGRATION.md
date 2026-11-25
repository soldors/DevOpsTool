# D32-02 · INTEGRATION
- 所有权：本包只新增 `cmd/opstool/ui_v32_sql_*_windows_test.go`，未改产品代码；`internal/editor` 只读调用。
- 依赖 D32-01 的两处修复：查找焦点保留（D3412/D3413 依赖）与图标缓存释放（无关）。
- 跨线：`sqltext.Locate`（Core）只读用于语句边界（D3419）；SQL 结果服务与 CSV 归 Core，本包不涉及。
- 建议：真实 IME/实体键/剪贴板缺项在专用前台复跑后回填 D3415/D3426–D3430/D3433/D3434，不改本包结论。
- 下一包 D32-03 从本包 end 继续。
