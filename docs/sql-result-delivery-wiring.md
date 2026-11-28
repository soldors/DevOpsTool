# SQL 结果快照、视图与 CSV 冻结导出接线

本稿面向 DeepSeek 的桌面 UI 接线。Core 负责接口、校验、统计与写入；UI 不直接改写冻结快照，不重跑 SQL。

## 1. 最小迁移示例

现有 `export.Prepare`、`Service.Start`、`Service.StartSync` 继续可用。需要“确认后导出”时，把当前视图一次性冻结：

```go
view := result.New(snapshot)
_ = view.Sort([]result.SortKey{{Column: 2, Desc: true}})
_ = view.Filter([]result.Filter{{Column: 0, Op: result.OpGe, Value: "10"}})
rows := view.Rows()
order := make([]int, len(rows))
for i, row := range rows {
    order[i] = row.Index
}

frozen, err := export.Freeze(export.Request{
    TargetPath: path, Snapshot: snapshot, Order: order,
    Columns: []int{2, 0}, IncludeHeader: true,
})
if err != nil { /* 展示 *core.Error */ }
prep, err := frozen.Prepare()       // 确认行数、列、字节、截断与目标诊断
overview := frozen.Overview()       // 与导出行列投影相同的可见行统计
transferID, err := exporter.StartFrozen(ctx, frozen)
// 命令行/测试可改用 exporter.StartSyncFrozen(ctx, frozen)
```

确认后若切换标签、修改筛选/排序、修改原快照或产生新 RunID，`frozen` 仍只导出冻结时的数据。重试可再次对同一 `frozen` 调用 `StartFrozen`；每次生成新的 TransferID。

## 2. 数据所有权与不可变性

- `Freeze` 深拷贝快照列、行、行单元和可变的 `[]byte Cell.Value`，并复制行序、列序。
- `FrozenExport` 不导出可变字段；`RunID`、`Target`、`Truncated`、`Rows`、`Columns`、`IncludeHeader`、`TargetPath`、`Timeout` 均为只读访问。
- 同一冻结投影驱动 `Prepare`、`Overview`、同步与异步写入；UI 不再分别维护三套行序/列序。
- CSV 格式固定为 UTF-8 BOM + RFC 4180 + CRLF；表头与单元格公式防护、NULL/空串、短行和重复列名规则保持一致。

## 3. nil、空切片与索引

- `Order == nil`：快照原始全部行；`Order == []int{}`：零行。
- `Columns == nil`：全部列；`Columns == []int{}`：零列。
- 重复的有效行号或列号保留，按给定顺序写出；重复列名按列索引区分。
- 非法行号/列号在创建临时文件或接触目标前拒绝。短行按空字段写出并在预检中标记 `short-row`。
- `Preparation.EstimatedBytes` 按实际 CSV 编码规则计算；目标存在性、大小和可写性诊断只是客户端预检，不构成原子提交保证。

## 4. 状态、取消与重试

- 异步事件：`running`（可含进度）→ `succeeded/failed/canceled` 单一终态。
- 每个 TransferID 恰有一个终态；UI 按 TransferID 关联当前任务，不按窗口或标签。
- 取消、失败或超时保留既有目标并清理临时文件；成功后才原子替换目标。
- `Service.Close` 取消并等待全部任务。UI 不应在切换结果面板时关闭导出服务。

## 5. 统计口径

- `FrozenExport.Overview` 使用冻结行序和列投影，不构造中间可见行数组。
- 概览只基于已取回快照；`LoadedRows` 是冻结投影行数，`Truncated` 透传源快照截断，不声称数据库全表总数。
- 统计保持最多 20,000 行抽样；超限时 `Sampled=true`、`SampleLimit=20000`。
