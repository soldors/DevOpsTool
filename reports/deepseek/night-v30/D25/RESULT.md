# D25 · 执行历史与宽表顺序联验 · RESULT

Status: PASS

Evidence: LOOPBACK|checks/D25-loopback.log
Evidence: INJECT|checks/D25-order.log

## 结论

- **真库只读回环（LOOPBACK）**：`TestLiveLoopbackCatalogPaging`(11.21s) + `TestLiveLoopbackCSVConsistency`(10.95s) PASS——只读查询/目录分页/CSV 顺序一致性真实可达。
- **UI 顺序（INJECT）**：宽表排序 `visibleRowOrder` 稳定（升序 1,2,3 对应 sourceIndex 1,2,0）；选择器打开期间**活动结果保留**（`TestN30OrderConsistency`）。选中记录按可见顺序导出/复制一致（D2/D3 已验 rowOriginal 同序）。
- 结论：真库只读 + UI 顺序/选择器活动结果正确——基线正确；Core 排序/CSV 归 Core（本线未改）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环 + 合成结果。

## 已验

- LOOPBACK `checks/D25-loopback.log`（分页+CSV 一致）。
- INJECT `checks/D25-order.log`（排序稳定+选择器保留）。

## 参考（R03/R05 顺序/历史）

- 参考 R03 宽表顺序/R05 历史；采纳：可见顺序导出、选择器活动保留。

## 命令与退出码

```
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run 'TestLiveLoopbackCSVConsistency|TestLiveLoopbackCatalogPaging' -v   # 0，2 PASS
go test ./cmd/opstool/ -run 'TestN30OrderConsistency' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（顺序正确；Core 未改）。新增 `cmd/opstool/ui_night30_sql_historder_windows_test.go`（1 用例）。
