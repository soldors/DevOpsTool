# C1 · 短结果行与空值的安全排序、筛选和分页

Status: PASS
Evidence: INJECT|checks/c1-before-amd64.log
Evidence: BUILD|checks/c1-after-amd64.log
Evidence: BUILD|checks/c1-after-386.log
Evidence: BUILD|checks/c1-package-amd64.log
Evidence: BUILD|checks/c1-vet-amd64.log
Evidence: LOCAL|checks/c1-env.txt

## 缺陷与修复

`View.Sort` 与 `View.Filter` 直接读取 `row[column]`。快照列数为 3、首行为空行时，`View.Sort` 在 `internal/core/result/view.go:111` 触发 `index out of range [0] with length 0`；修前证据见 `checks/c1-before-amd64.log`。

新增 `cellAt(row, column)`：列不存在时返回零值 `core.Cell{}`，按 NULL 参与比较和筛选，不补写快照。Sort/Filter 统一经该入口取单元格。缺失字段在 CSV 中仍沿用现有空字段输出。

明确语义：

- 缺少单元格与显式 NULL 等同：排序最小，`IsNull` 命中，`IsNotNull` 不命中，具体值筛选不命中。
- 显式空串不是 NULL：文本空串参与正常文本排序与等值筛选。
- 数值/时间列空串仍按既有不可解析文本规则处理。
- 多列排序、重复值稳定顺序、Page 的 Index/RowID 和快照内容不变。

## 验证

新增 `internal/core/result/short_row_test.go`：

- `TestC1ShortRowsSortFilterPageAndExport`：空行、尾部缺列、显式 NULL、空串、重复 id；按 id/label 多列排序，核对 Page 身份、真实 CSV 行序与空字段，并断言快照未变。
- `TestC1MissingCellsBehaveAsNull`：缺列与显式 NULL 的 IsNull/等值差异。
- `TestC1AmountSortTreatsMissingAsNull`：缺列、NULL、有效数值、空串混合排序。

## 命令与退出码

```text
go test ./internal/core/result -run '^TestC1' -count=1 -v   # 修前 amd64: 1（预期 panic）
go test ./internal/core/result -run '^(TestC1ShortRowsSortFilterPageAndExport|TestC1MissingCellsBehaveAsNull|TestC1AmountSortTreatsMissingAsNull)$' -count=1 -v   # amd64: 0
GOARCH=386 go test ./internal/core/result -run '^(TestC1ShortRowsSortFilterPageAndExport|TestC1MissingCellsBehaveAsNull|TestC1AmountSortTreatsMissingAsNull)$' -count=1 -v   # 0
go test ./internal/core/result -count=1   # 0
go vet ./internal/core/result   # 0
```

环境：Windows、Go 1.26.1；分别运行 amd64 与 386。

## DevTools 参考

参考 `8970b93` 的 `internal/ui/components/datagrid.go:1052` `Row.Cell`：越界列返回空串而不是下标越界；`internal/ui/components/datagrid_filter.go:183` `VisibleDataIndices`：视图只返回原始行下标置换。C1 采用同样的“安全取单元格 + 稳定原始 Index”原则，但 OpsTool 需区分 NULL 与空串，因此缺列返回 NULL 单元格，而非简单空字符串。

## Codex 联调清单

- 窗口结果网格应继续使用 `View.Rows/Page` 提供的原始 Index/RowID，不直接按显示行访问快照。
- 导出已具备短行空字段处理，本次未修改 export 生产代码。
