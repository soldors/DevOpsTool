# C34-03 · INTEGRATION
- 新增：`internal/core/result/stats.go`、测试 `v34_overview_test.go`、`v34_stats_test.go`、`v34_isolation_test.go`。
- 未改现有快照结构或视图语义；新增函数为纯增量。
- 跨线：DeepSeek UI 结果概要/列概览可直接消费 `Overview`；CSV 导出保持 `Cell.Text`。
