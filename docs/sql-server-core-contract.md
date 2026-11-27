# SQL Server Core 接线契约

本说明对应 `codex/core-sql-server-platform`，只描述 Go Core 与 UI 的接线，不修改 `cmd/opstool` 或 `internal/editor`。

## 1. 能力与生产入口

- MSSQL 目录适配器已实现 `browse.CompletionCatalogReader`：`internal/adapters/mssql/completion.go:24`。现有 `browse.Service` 的补全分派位于 `internal/core/browse/browse.go:341`，因此继续注册为 `core.CatalogReader` 即可使用表、视图、列、函数和过程补全。
- MSSQL 对象预览实现 `browse.ObjectPreviewRunner`：`internal/core/browse/preview.go:18`、`internal/adapters/mssql/preview.go:28`。
- MSSQL 同时实现 `core.QueryRunner`，但 `RunQuery` 只返回 `ErrInvalid`，不执行任意文本 SQL：`internal/adapters/mssql/preview.go:23`。
- DeepSeek/Codex 需在 `cmd/opstool/live_windows.go:79` 的 PostgreSQL 注册旁增加：

```go
b.queries.RegisterRunner(core.DriverMSSQL, ms)
```

这不是开放通用 T-SQL 执行；对象预览必须走下面的结构化 `exec.Request.Object` 入口。

能力探测使用类型断言：

```go
_, canComplete := any(reader).(browse.CompletionCatalogReader)
_, canPreview := any(reader).(browse.ObjectPreviewRunner)
```

## 2. 编辑器元数据补全

### 请求

```go
browse.BrowseRequest{
    Kind: browse.KindCompletion,
    Completion: &browse.CompletionRequest{
        List:   browse.CompletionRelations, // 或 functions / procedures / columns
        Schema: "sales",                    // 空串使用当前用户默认 schema，回退 dbo
        Table:  "orders",                   // columns 时必填
        Prefix: "ord",                      // 允许空串、Unicode、空格和通配符原字符
    },
}
id, err := catalog.Start(ctx, target, sessionID, generation, req)
```

- T-SQL 上下文必须调用 `sqltext.CompletionAtDialect(text, caret, sqltext.DialectTSQL)`：`internal/core/sqltext/completion.go:223`。
- PostgreSQL 继续调用 `sqltext.CompletionAt`，不要把方括号数组下标交给 T-SQL 规则。
- `cmd/opstool/sql_completion_windows.go:146` 和 `:159` 是两处需要按目标驱动选择方言的入口。
- 接受补全时，MSSQL 标识符使用 `mssql.QuoteIdentifier`：`internal/adapters/mssql/mssql.go:617`。`cmd/opstool/sql_completion_windows.go:524` 的 `sqlCompletionEdit` 需要接收目标驱动或显式 quoting mode；PostgreSQL 仍使用 `sqltext.CompletionIdentifier`。
- `CompletionItem.Key` 是稳定目录身份：`internal/core/sqltext/completion.go:39`。不要用显示名去重；同名对象可凭 `Key` 区分。

### 事件与失效

- 事件顺序：`loading → ready/failed/canceled`。
- 成功载荷是 `*browse.BrowseResult`，候选位于 `Suggestions`。
- 文本/光标 revision、会话、目标资产、驱动、数据库、主机、端口或凭据引用变化时，UI 丢弃旧候选并取消对应 BrowseID。
- 同一会话换到不同资产时，browse 服务即使 generation 不变也会取消旧补全：`internal/core/browse/browse.go:185`。
- 同一范围的新请求会取消旧请求；失败后可用同一范围重新 `Start`。
- 目录查询内部超时 5 秒，最多返回 512 项；筛选值全部参数化，排序交由 SQL Server collation。

## 3. 有界对象预览

### 请求

```go
ref := browse.ObjectRef{
    AssetID: target.AssetID, Driver: target.Driver,
    Database: target.Database, Schema: "dbo", Relation: "orders",
    Kind: browse.ObjectTable, OID: 42,
}
runID, err := queries.Start(ctx, exec.Request{
    SessionID: sessionID, Generation: generation, Target: target,
    Object: &browse.ObjectPreviewRequest{Object: ref, Limit: 100},
    Timeout: 5 * time.Second,
})
```

- `ObjectRef` 必须来自当前授权目录；数据库与目标一致，只允许 `ObjectTable` 或 `ObjectView`。
- `Limit` 默认 100，最大 `core.PreviewRowLimit`（10,000）；`SQL` 必须为空。
- 服务端生成固定 `SELECT TOP (limit+1) * FROM [db].[schema].[object]`，并先核对目录对象身份、实际类型与 `HAS_PERMS_BY_NAME(..., 'OBJECT', 'SELECT')`。
- `ReadOnly` 和 `ApplicationIntent=ReadOnly` 只作为连接意图，不作为权限证明。
- 快照保留 `RunID`、冻结 `Target`、生成 SQL、真实列顺序和 `PermissionReadOnly`。
- `Truncated=true` 表示确实探测到额外行或达到 1 MiB 字节上限；恰好等于行数上限且没有额外行时为 `false`。原因见 `Snapshot.Notice`。

### 事件、取消与重试

- 事件顺序：`connecting → running →（cancel-requested）→ succeeded/failed/canceled/timed-out`。
- 成功终态载荷是 `*exec.Result`；`result.RunID == runID == result.Snapshot.RunID`。
- 失败/取消终态携带 `*core.Error`；诊断同时位于终态 Diagnostic 或 `result.Diagnostic`。
- 取消：`queries.Cancel(runID)`。
- 显式重试：`queries.Retry(ctx, runID, req)`，创建新 RunID，并设置 `Attempt` 与 `RetryOf`。
- 全局同时只允许一条运行任务；不同目标不会共享结果归属。
- UI 在连接切换后必须丢弃旧 RunID 的展示，但不得修改已冻结快照。

## 4. 快照、视图与 CSV

```go
view := result.New(result.Snapshot)
_ = view.Filter([]result.Filter{{Column: 2, Op: result.OpContains, Value: "keep"}})
rows := view.Rows()
order := make([]int, len(rows))
for i := range rows { order[i] = rows[i].Index }

transferID, err := exporter.Start(ctx, export.Request{
    TargetPath: path, Snapshot: result.Snapshot, Order: order,
    IncludeHeader: true,
})
```

- 常用映射：`bigint→int64`，`decimal/numeric→精确字符串`，`datetime2→time.Time`，`datetimeoffset→带偏移 time.Time`，`bit→bool`，`nvarchar→string`。
- SQL NULL 为 `Value=nil, Text=""`；空串为 `Value="", Text=""`。未知二进制类型安全降级为 `0x...` 文本并保留原始 `[]byte`。
- 导出事件：`running → succeeded/failed/canceled`，成功载荷为 `*export.Outcome`。
- 导出复用 UTF-8 BOM、CRLF、RFC 4180、公式防护和原子替换；失败或取消保留既有目标文件。
- 已验证“预览快照 → 稳定行身份筛选视图 → 实际 CSV 字节 → 独立 `encoding/csv` 回读”：`internal/adapters/mssql/preview_export_test.go:18`。
- 已验证导出故障、取消和连接切换后的冻结行：`internal/core/export/mssql_preview_test.go:26`、`:71`。

## 5. 最小消费者

可运行示例位于 `internal/core/exec/object_preview_example_test.go:30`，由 `go test` 执行并校验输出。生产消费者只需把示例中的 fake runner 换成已注册的 `mssql.New()`，并复用现有凭据解析器。

## 6. 验证边界

- 离线夹具覆盖查询参数化、默认 schema、括号转义、稳定身份、取消、重试、权限拒绝、断连、超时、截断、类型精度与导出字节。
- 真实实例测试为 opt-in：`OPSTOOL_MSSQL_LIVE=1`，并读取既有 `OPSTOOL_MSSQL_HOST/USER/PASSWORD/DB`。未设置时明确跳过，不写入夹具、不打印凭据。
- 未修改依赖、`cmd/opstool`、`internal/editor` 或其他任务文件。
