# C33-03 INTEGRATION · Codex 联审交接

## 变更范围

- `internal/core/result/view.go`：仅优化 `View.Sort` 内部实现，新增私有秩排序辅助类型。
- `internal/core/result/v33_*_test.go`：原值、十进制、时间、稳定排序、过滤分页、投影、双版本字段、性能、失败边界和交接示例。
- `internal/core/result/testdata/v33/`：冻结样本与资源指标 JSON。
- `internal/adapters/postgres/v33_result_fields_live_test.go`：PG15/PG16 真库结果字段回归。
- `reports/core/v33/C33-03/`：50 行台账、证据、FINAL 与本交接。
- 未修改 `cmd/opstool`、公共窗口过程、输入分发、全局状态、依赖或其他线路代码。

## 消费端影响

- `New`、`Sort`、`Filter`、`Page`、`Rows`、`RowIndexOf`、`CompareCells`、`MatchCell` 签名不变。
- `RowID` 仍是原始快照行号生成的稳定标识；`PageRow.Index` 仍是原始行号，排序与筛选不改变源数据。
- 排序稳定规则不变：NULL 最小；可解析数值/时间先于非法文本；数值按精确十进制，时间按时刻；非法值按 UTF-8 字节序。
- 等价数值表示（如 `1`、`1.0`、`1e0`）和同一时刻不同时区表示共享秩，保持原比较器的等值语义。
- 非法列号仍在任何视图变更前拒绝；空排序键为无操作。
- 排序临时秩与唯一值表不驻留在 `View`，不会跨快照或跨视图复用。

## 复验

- 全量回归：`CGO_ENABLED=0 go test -json -count=1 ./...`，原文 `checks/C3500-full-tests.jsonl`。
- 结果包回归：`CGO_ENABLED=0 go test -count=1 ./internal/core/result`。
- 双版本字段：`OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -count=1 -tags=live -run '^TestV33C3481ProtocolFields$' ./internal/adapters/postgres`。
- 性能复测：`pwsh -NoProfile -File reports/core/v33/C33-03/checks/C3499-resource-metrics.ps1`。
- 对外示例：`ExampleCompareCells_precision`、`ExampleView_rowColumnIdentity`、`Example_frozenSample`、`Example_resourceMetrics`。

## 联审关注点

1. 唯一值解析按原始文本去重，随后按总序合并等价秩；请重点复核极端指数、正负零、非法数值和时间等值边界。
2. `rankedOrder.Swap` 必须同步交换 `order` 与每个键的秩；测试覆盖筛选后重排和连续多键排序。
3. 性能收益来自消除比较器重复解析；高基数列会保存更多唯一值，仍需按真实资产数据观察内存峰值。
4. C3492/C3493 通过正常导出入口验证过期行和取消，未新增跨层 API；文件阶段与同目标竞争留待 C33-04。
5. 前台网格选择、复制、焦点和独立目标机未验；本线不改变共享 UI。

## 收件

- 台账：50/50 PASS，`-RequireCheckpoint` 退出 0。
- 全量回归：16 包、1,447 命名 pass、0 fail；vet 退出 0。
- 候选：PE32+ AMD64 与 PE32 x86 均构建并 GDI 冒烟通过，SHA 见 `FINAL.md`。
- 分支：`v33-core`；end 标签：`v33-C33-03-end`；下一包 start：`v33-C33-04-start`。
- 未推送、合并或部署。
