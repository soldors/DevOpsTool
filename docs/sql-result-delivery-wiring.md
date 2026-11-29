# SQL 结果快照、视图与 CSV 冻结导出接线

本稿面向 DeepSeek 的桌面 UI 接线。Core 负责接口、校验、统计与写入；UI 不直接改写冻结快照，不重跑 SQL。

## 1. 最小迁移示例

现有 `export.Prepare`、`Service.Start`、`Service.StartSync` 继续可用。需要“确认后导出”时，把当前视图一次性冻结：

```go
view := result.New(snapshot)
_ = view.Sort([]result.SortKey{{Column: 2, Desc: true}})
_ = view.Filter([]result.Filter{{Column: 0, Op: result.OpGe, Value: "10"}})
order := view.Order()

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
- 实际投影恰有一列时，空数据字段与空表头写成 `""`，避免独立 CSV 读取器忽略空白记录；多列空字段与显式零列保持原字节语义。

## 4. 状态、取消与重试

- 异步事件：`running`（可含进度）→ `succeeded/failed/canceled` 单一终态。
- 每个 TransferID 恰有一个终态；UI 按 TransferID 关联当前任务，不按窗口或标签。
- 提交边界前的取消、失败或超时保留既有目标并清理临时文件；原子替换开始后到达的取消可能按既有合同以 `succeeded` 收尾，成功后才完成目标替换。
- `Service.Close` 取消并等待全部任务。UI 不应在切换结果面板时关闭导出服务。

## 5. 统计口径

- `FrozenExport.Overview` 使用冻结行序和列投影，不构造中间可见行数组。
- 概览只基于已取回快照；`LoadedRows` 是冻结投影行数，`Truncated` 透传源快照截断，不声称数据库全表总数。
- 统计保持最多 20,000 行抽样；超限时 `Sampled=true`、`SampleLimit=20000`。

## 6. 万行宽表性能与复跑

M3 使用固定的 10,000 行 × 48 列夹具（bigint、decimal、zoned time、中文、逗号、引号、换行），同一份基准在任务起点 `6fc633a`、M3 优化前 `8683d1ec` 与当前分支运行。以下为 Windows amd64、`-benchtime=5x -count=5` 的中位数；时序受机器负载影响，分配结果更稳定。

| 阶段 | M3 优化前 | 当前 | 主要变化 |
| --- | --- | --- | --- |
| 排序 | 6.66 ms，8.50 MB，144 allocs | 9.07 ms，8.50 MB，144 allocs | 路径未改，不宣称时序提速 |
| 空筛选 | 1.20 ms，80 KB，1 alloc | 1.70 ms，80 KB，1 alloc | 路径未改，不宣称时序提速 |
| 高选择性筛选 | 1.19 ms，80 KB，1 alloc | 1.81 ms，80 KB，1 alloc | 路径未改，不宣称时序提速 |
| 全量概览 | 70.60 ms，8.6 KB，4 allocs | 82.15 ms，8.6 KB，4 allocs | 已消除中间可见行数组 |
| 空筛选概览 | 10.44 µs，8.6 KB，4 allocs | 7.98 µs，8.6 KB，4 allocs | 保持零行统计 |
| 高选择性概览 | 28.00 µs，8.6 KB，4 allocs | 21.20 µs，8.6 KB，4 allocs | 只统计可见行 |
| 冻结请求 | 6.18 ms，18.17 MB，10,004 allocs | 8.58 ms，18.17 MB，10,004 allocs | 深所有权成本保持显式 |
| `Prepare` | 21.57 ms，9.04 MB，10,009 allocs | 17.69 ms，1.5 KB，6 allocs | 不再展开全部行/列索引或逐行字段切片 |
| `StartSync` 实际写出 | 98.33 ms，72.26 MB，130,047 allocs | 86.77 ms，18.18 MB，10,043 allocs | 流式字段写入，消除整行切片与拼接 |
| 旧式 `Rows()` 提取行序 | 0.97 ms，722 KB，19,746 allocs | 1.06 ms，722 KB，19,746 allocs | 仅作旧入口对照 |
| 新式 `View.Order()` | — | 13.54 µs，80 KB，1 alloc | UI 迁移入口 |

相对任务起点，全量概览分配从约 892 KB / 19,747 allocs 降至 8.6 KB / 4 allocs；`StartSync` 时序中位数从约 173 ms 降至 87 ms，累计分配从约 72.26 MB 降至 18.18 MB。`StartSync` 仍包含深冻结成本；已冻结对象的 `StartSyncFrozen` 为约 61.39 ms、8.2 KB、38 allocs。

资源剖面另区分采样峰值与累计分配（50 µs 采样）：当前写出阶段采样 `HeapAlloc` 峰值约 63.82 MB、`TotalAlloc` 增量约 18.18 MB；M3 优化前分别约 97.12 MB、72.27 MB。峰值是含既有夹具的绝对堆值，不是单阶段净增；累计增量减去空运行剖面开销。

复跑入口：

```powershell
go test ./internal/core/export -run '^$' -bench '^BenchmarkDelivery' -benchmem -benchtime=5x -count=5
$env:OPSTOOL_DELIVERY_PROFILE = '1'
$env:OPSTOOL_DELIVERY_PROFILE_JSON = 'm3-resource.json'
go test ./internal/core/export -run '^TestDeliveryResourceProfile$' -count=1 -v
```

## 7. 双驱动正常入口验收

`internal/adapters/mssql/m4_delivery_live_test.go` 与 `internal/adapters/postgres/m4_delivery_live_test.go` 通过 `exec.Service.Run → ResultSnapshot → result.View → export.Freeze/Prepare → StartSyncFrozen → encoding/csv 独立读回` 验收。覆盖原始顺序、筛选后精确数值重排、重名列、bigint/decimal、zoned time、二进制/ROWVERSION、中文/引号/换行、大字段、NULL/空串、源截断通知、预检与成功行数/字节一致、取消保留旧文件及同冻结对象重试。

```powershell
$env:OPSTOOL_MSSQL_LIVE = '1'
$env:OPSTOOL_MSSQL_ALLOW_FIXTURE = '1'
go test ./internal/adapters/mssql -run '^TestM4LiveFrozenDelivery$' -count=1 -v

$env:OPSTOOL_PG_LIVE = '1'
go test -tags live ./internal/adapters/postgres -run '^TestM4LiveFrozenDelivery$' -count=1 -v
```

SQL Server 使用唯一 LocalDB 实例和独立数据库，清理后核对实例与数据库均不存在；PostgreSQL 使用嵌入式 PG16、临时数据/运行目录和回环端口，清理后核对进程停止、目录删除、端口关闭。测试只使用隔离夹具，不读取生产数据，不记录凭据。
