# C3496–C3500 结果接口交接

## 可独立复跑

- 精度表：`internal/core/result/v33_handoff_example_test.go` 的 `ExampleCompareCells_precision`。
- 行列身份表：同文件 `ExampleView_rowColumnIdentity`，覆盖重复列名、短行、稳定 RowID 与原始 Index。
- 冻结样本：`internal/core/result/testdata/v33/frozen_sample.json` 与 `Example_frozenSample`。
- 资源指标：`internal/core/result/testdata/v33/resource_metrics.json` 记录同语义旧比较器与优化后的五组 ns/op、B/op、allocs/op。
- 复测脚本：在仓库根目录执行 `pwsh -NoProfile -File reports/core/v33/C33-03/checks/C3499-resource-metrics.ps1`。

## 本阶段结论

- C3451–C3499 的精确测试均通过；C3500 以本交接和阶段 FINAL 收口。
- 排序热路径按唯一值解析并共享等价秩；稳定排序、NULL、非法数值/时间、时区等值与过滤后重排语义保持不变。
- 万行排序同夹具测得 30.963811 ms 降至 2.277471 ms，分配由 122998 降至 40；原始前后证据为 `C3486-C3490-performance-before.jsonl` 与 `C3486-C3490-performance-after.jsonl`。
- 代码、证据与候选仅留本地，未推送、合并或部署。

## 未验条件

- 未操作前台结果网格、Scintilla 或系统剪贴板；可见选中、焦点和复制行为由 Codex/UI 线复核。
- 未在独立目标机或其他操作系统复跑；资源数字仅代表本机 Windows amd64 合成夹具。
- PG15.3/PG16.3 真库字段已在本机隔离回环验证，跨机器复跑需配置任务书中的二进制路径与环境开关。
