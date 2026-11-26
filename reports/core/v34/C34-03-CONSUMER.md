# C34-03 结果概览、预览与列统计消费说明

状态：消费契约先行，具体实现与证据在 C34-03/C3701–C3750 提交。统计只读既有快照，不发起数据库请求。

## 计数口径

- `Overview.RunID` 必须等于快照 `RunID`。切换标签、异步旧结果或重连不能改变概览归属。
- `snapshotRows = len(snapshot.Rows)` 是已取回行数；`readRows` 是快照记录的实际读取行数；`truncated = snapshot.Truncated`。截断时禁止把 `readRows` 或可见行数显示成数据库总行数。
- `visibleRows` 是当前 `result.View` 筛选后的行数，不是当前页行数。分页只影响 `Page`，见 `internal/core/result/view.go:267`；全部可见行由 `Rows` 提供，见 `internal/core/result/view.go:290`。
- 概览范围固定为 `visible` 或 `snapshot`。每个输出都带 `scope`、`rowIndices` 或稳定 `RowID` 范围说明；隐藏列通过列索引选择，重复列名不合并。

## 列统计字段

- 输入是 `core.ResultSnapshot` 与可选 `*result.View`，见 `internal/core/model.go:94` 和 `internal/core/result/view.go:73`。不持有连接、凭据或 runner。
- 每列按索引标识：`index/name/typeName`、`rowCount`、`nullCount`、`emptyCount`、`nonNullCount`、`shortRowCount`。
- 文本长度同时给 UTF-8 rune 数与字节数；空串不是 NULL。短行缺字段按 NULL 参与统计，但不修改快照。
- 数值列给 `parseableCount/invalidCount` 与最小/最大原值文本；比较沿用精确十进制，不把超大整数或高精度 numeric 转 float64。
- 时间列给可解析/不可解析计数与最早/最晚原值文本；时区文本保持不透明，不改变快照显示值。
- JSON 只按文本统计长度、NULL 与空串，不解释业务结构。
- `complete` 表示本次统计是否处理完所选行；`sourceTruncated` 表示快照本身截断；取消或异常通过分类错误和已处理行数反馈，不返回伪装完整的统计。

## 正常消费

```go
overview, err := result.Summarize(ctx, snapshot, view, result.OverviewRequest{
    Scope: result.ScopeVisible,
    Columns: []int{0, 2}, // nil = 全部；按索引，重复列名安全
})
// UI 显示 overview.SnapshotRows/ReadRows/Truncated/VisibleRows
// CSV 导出仍使用 snapshot 与 view.Rows()，不消费统计值代替原值。
```

## 当前基础与采用参考

- 排序/筛选不重跑 SQL：`internal/core/result/view.go:98`、`internal/core/result/view.go:236`。
- DevTools R03 `internal/ui/components/datagrid_filter.go:183` 的 `VisibleDataIndices` 交回可见行在原始 Rows 中的下标；Core 用 `PageRow.Index/RowID` 保持同一边界。
- `internal/modules/sql_query/result_nav.go:52` 的 `shiftResultSet` 区分结果代次与显示导航；本契约要求旧 RunID 的概览不能覆盖新结果。
