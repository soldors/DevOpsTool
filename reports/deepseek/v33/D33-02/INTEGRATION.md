# D33-02 · INTEGRATION
- 改动文件：`cmd/opstool/live_catalog_windows.go`（所有权内，`catalog-up` 读取中拒绝）；其余为新增 `ui_v33_sql_*_windows_test.go`。
- 未改共享入口（dispatch/窗口过程/全局状态/依赖）。
- 与 D33-01 的关系：D3601 的会话稳定焦点在本包切标签用例（D3660/D3672）中复用，未回归。
- 跨线：Enter 打开目录项需要 `d.live != nil`（Codex 的 live 工作台接线），本包以动作层（catalogAction）验证并登记 PARTIAL。
- 下一包 D33-03 从本包 end 继续。
