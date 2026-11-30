# SQL 批量导入 Core 接线契约

本文件对应 `codex/core-sql-import-reliability` 的 Core 入口。桌面 `runImport`、向导和事件展示仍由 UI 线接入；Core 不修改 `cmd/opstool` 或 `internal/editor`。

## 1. 生产入口

- 预检：`datatransfer.Preflight(ctx, inspector, secrets, options)`，返回不可变 `*datatransfer.Plan`。
- 目标表检查：`datatransfer.TargetInspector`。SQL Server 与 PostgreSQL 适配器分别实现 `InspectImportTable`。
- 确认：`plan.Confirm(target, clearApproved)`；清空模式必须得到明确批准，确认绑定计划 ID、目标和模式。
- 运行前复核：`plan.ValidateTarget`、`plan.ValidateSource`、`plan.ValidateTable` 与 `plan.ValidateConfirmation`。

预检只读取源文件和数据库元数据，不执行建表、清空或插入。

## 2. 冻结内容

计划冻结以下内容，并通过 SHA-256 形成 `Plan.ID()`：

- 源文件绝对路径、内容 SHA-256、大小、格式、工作表、编码和分隔符。
- 表头顺序、源列到目标列的映射、预览、实际导入的数据行范围和空行计数。
- 目标驱动、资产、主机、端口、数据库、TLS、连接用户、凭据引用和只读标志。
- schema、表名、新建/追加/清空模式、建表 SQL、目标表结构指纹、批大小、空字符串模式和事务模式。

访问器返回副本；调用方不能通过修改返回的切片来改变计划。目标、源内容、表结构或确认选项变化后，旧计划或确认失效，必须重新预检或确认。

## 3. 源文件语义

- CSV 支持 UTF-8、UTF-8 BOM 和 GB18030；GB18030 通过流式解码器读取。
- CSV 保留引号、内嵌换行和物理起始行号；尾行解析错误会返回，不会被预览逻辑吞掉。
- XLSX 按单元格坐标还原列位置，短行补空、空行保留；超过表头列数的行拒绝。
- 全空行跳过并计入 `BlankRows`，不写入数据库。
- `FirstDataRow`/`LastDataRow` 以表头后的数据行序号为单位，冻结在 `RowRange` 中。
- 预览最多保留 1000 行，默认 50 行；类型推断在流式扫描时聚合，不保留完整源数据。
- 空字符串可冻结为 SQL NULL 或空字符串；短行缺失单元格始终按缺失值处理。

## 4. 目标与列校验

- 只读目标、非 SQL Server/PostgreSQL 目标、空数据库/schema/表名直接拒绝。
- 新建模式要求目标不存在，并使用结构化标识符与白名单类型生成 `CREATE TABLE`。
- 追加和清空模式要求目标存在且为基表；标识列、生成列、无 INSERT 权限列和重复映射拒绝。
- 未映射的非空、无默认值列拒绝；映射列出现 NULL/缺失且目标不允许时拒绝。
- 空源新建表必须提供显式列类型；空源追加/清空允许零行导入。
- 单语句目标列数超过驱动参数预算时在预检阶段拒绝。

## 5. 源码证据

- `internal/core/datatransfer/import_plan.go`：计划、预检、指纹、确认和源文件扫描。
- `internal/core/datatransfer/transfer.go`：CSV/XLSX 流式读取、列坐标、类型与参数预算。
- `internal/adapters/mssql/import.go`：SQL Server 表结构、可写列和有效 INSERT 权限检查。
- `internal/adapters/postgres/import.go`：PostgreSQL 表结构、可写列和有效 INSERT 权限检查。

## 6. 安全边界

- 计划与确认不包含密码、token 或连接串；秘密只传给适配器。
- 导入不放宽目标只读标志，不修改用户实例授权。
- 源文件指纹在预检读取前后复核；运行前再次校验。该边界防止静默使用变化后的文件，但不把本地文件系统变成数据库事务的一部分。
- 表结构指纹在预检和运行前复核；并发 DDL 的最终原子性由后续事务入口的锁与同连接检查落实。

## 7. 事务执行入口

```go
result, err := adapter.RunImport(ctx, datatransfer.ImportRequest{
    Plan: plan, Confirmation: confirmation, Secrets: secrets,
}, func(progress datatransfer.ImportProgress) {
    // 仅更新非终态进度；RunImport 返回时由调用方发布唯一终态。
})
```

- `RunImport` 复用适配器连接生命周期；完整事务在同一连接上依次完成加锁、表结构复核、建表/清空、批量 INSERT 和提交。
- 新建与清空模式只允许 `TransactionFull`。追加模式可选择完整事务或 `TransactionPerBatch`。
- 完整事务在首行前、批次间、提交前和源文件读取后检查取消；提交前失败使用独立超时回滚。
- `TransactionPerBatch` 仅用于追加。失败批次可能已到达服务端，Core 将其记为 `RowsUnknown`，不自动重放；之前已确认的批次保留为部分提交。
- 提交返回错误时统一为 `TransactionCommitUnknown`；回滚失败为 `TransactionRollbackUnknown`。这两种状态都必须提示独立核对目标表，不能声称已回滚。
- `continueOnError` 在新入口中不提供；旧 `ImportRows` 入口也在连接前明确拒绝，避免 PostgreSQL aborted transaction 或 SQL Server 不可提交事务被误报为可继续跳过。
- `RowsRead`、`RowsAttempted`、`RowsStaged`、`RowsCommitted`、`RowsSkipped`、`RowsFailed`、`RowsUnknown` 分别对账；完整事务提交前 `RowsCommitted` 保持为 0。
- `FailedBatch` 保留批次号、行数和源文件起止行；进度与结果带 `RunID`、`PlanID` 和冻结目标。

## 8. UI 消费示例

```go
target := rec.Target() // 必须是显式可写目标；只读资产在预检阶段拒绝
plan, err := datatransfer.Preflight(ctx, adapter, secrets, datatransfer.PreflightOptions{
    Source: datatransfer.SourceOptions{Path: path, Sheet: sheet},
    Target: target, Schema: schema, Table: table, Mode: datatransfer.ModeReplace,
    Mapping: mapping, FirstDataRow: firstRow, LastDataRow: lastRow,
    PreviewLimit: 50, BatchRows: 500, EmptyStrings: datatransfer.EmptyAsNull,
    Transaction: datatransfer.TransactionFull,
})
if err != nil { return err }
confirmation, err := plan.Confirm(target, userApprovedClear)
if err != nil { return err }
result, err := adapter.RunImport(ctx, datatransfer.ImportRequest{
    Plan: plan, Confirmation: confirmation, Secrets: secrets,
}, func(progress datatransfer.ImportProgress) {
    ui.ShowImportProgress(progress)
})
ui.ShowImportTerminal(result, err) // 唯一终态；不要用 progress 伪造成功
```

UI 线需要移除“建表/清空单独执行”和“全量读入 `[][]string`”的旧路径，改为保存 `Plan` 与 `Confirmation`，在运行前调用四个 `Validate*` 入口，并在 `RunImport` 返回后发布一次终态。`TransactionPerBatch` 只应作为追加导入的显式高级选项，并展示部分提交/未知状态。

## 9. M3 资源与批次验收

- 每批同时受驱动参数预算和 4 MiB 值字节预算约束；单行超预算时单独成批，不拆坏字段。
- 10,000 行 × 32 列、请求批大小 500 的客户端测量：20 批，最大 16,000 个参数，最大批值字节 171,000。
- 同次测量预检 `TotalAlloc` 229,716,920 字节、结束后 `HeapAlloc` 1,890,168 字节；运行 `TotalAlloc` 61,196,560 字节、结束后 `HeapAlloc` 954,016 字节。预览始终只保留 50 行。
- SQL Server 真库以 500 行 × 10 列验证 3 批；PostgreSQL 真库以 700 行 × 100 列验证 2 批。
- 复跑：`OPSTOOL_IMPORT_BENCH=1 go test ./internal/core/datatransfer -run '^TestImportWideTableResourceMeasurement$' -count=1 -v`。
