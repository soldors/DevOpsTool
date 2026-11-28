# SQL Server Core 接线契约

本说明对应 `codex/core-sql-server-integration`，基于 main `94b745ab` 合入 Core `8d64ddd9`；只描述 Go Core 与 UI 的接线，不修改 `cmd/opstool` 或 `internal/editor`。

## 1. 能力与生产入口

- MSSQL 目录适配器已实现 `browse.CompletionCatalogReader`：`internal/adapters/mssql/completion.go:24`。现有 `browse.Service` 的补全分派位于 `internal/core/browse/browse.go:341`，因此继续注册为 `core.CatalogReader` 即可使用表、视图、列、函数和过程补全。
- MSSQL 对象预览实现 `browse.ObjectPreviewRunner`：`internal/core/browse/preview.go:18`、`internal/adapters/mssql/preview.go:42`。
- main 的 MSSQL 文本查询入口保留在 `internal/adapters/mssql/query.go:73`：`RunQuery` 执行经 `ValidateReadOnly` 校验的单条只读 SQL，`RunQueryWithProgress` 在首行到达时回调；写入操作在连接前拒绝。
- main 已在 `cmd/opstool/live_windows.go:81` 注册 MSSQL Runner，并在 `:76-77` 注册 Dialer/CatalogReader，无需重复注册。
- `exec.Request.Object != nil` 时，`exec.Service` 在 `internal/core/exec/service.go:128` 检查预览能力，并在 `:145-148` 分派到 `RunObjectPreview`；文本查询继续走 `RunQuery`。对象预览请求同时携带非空 `SQL` 时在 `:85` 被拒绝。
- Windows 下用户名和密码均为空时，`ConnString` 省略 `user id/password`，由 go-mssqldb 使用当前进程的 Windows 集成身份；非 Windows 仍要求 SQL 登录名：`internal/adapters/mssql/mssql.go:41`。显式 SQL 登录名的连接串行为不变。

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

- T-SQL 上下文必须调用 `sqltext.CompletionAtDialect(text, caret, sqltext.DialectTSQL)`：`internal/core/sqltext/completion.go:224`。方言存入 `CompletionContext.Dialect`，`Suggest` 据此排除 PostgreSQL 专属候选并提供 T-SQL 候选（如 `GETDATE`、`ISNULL`、`TOP`）。
- PostgreSQL 继续调用 `sqltext.CompletionAt`，不要把方括号数组下标交给 T-SQL 规则；PostgreSQL 原候选保持不变。
- `cmd/opstool/sql_completion_windows.go:146`（同步触发）和 `:159`（异步刷新）都必须按当前目标驱动选择方言；刷新时不能沿用 PostgreSQL 上下文。
- 接受补全时优先使用当前上下文的 `site.Identifier(name, forceQuote)`：`internal/core/sqltext/completion.go:738`。T-SQL 输出 `[name]` 并转义 `]`，PostgreSQL 输出双引号标识符；也可对 MSSQL 直接调用 `mssql.QuoteIdentifier`：`internal/adapters/mssql/mssql.go:629`。`cmd/opstool/sql_completion_windows.go:524` 的 `sqlCompletionEdit` 需要接收目标驱动或显式 quoting mode。
- `CompletionItem.Key` 是稳定目录身份：`internal/core/sqltext/completion.go:39`。不要用显示名去重；同名对象可凭 `Key` 区分。
- 所有 MSSQL 目录 LIKE 条件统一使用 `LIKE @pattern ESCAPE @escape`，`@escape` 为单个反斜杠；参数值转义 `\ % _ [ ]`。补全和对象搜索保留现有包含匹配语义，`%`、`_` 等不再是通配符：`internal/adapters/mssql/mssql.go:217`。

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
- 服务端先核对目录对象身份、实际类型与 `HAS_PERMS_BY_NAME(..., 'OBJECT', 'SELECT')`，再生成固定 `SELECT TOP (limit+1) <projection> FROM [db].[schema].[object]`。普通列保持原列序；大字段先投影，隐藏截断标志列位于所有原列之后。
- `ReadOnly` 和 `ApplicationIntent=ReadOnly` 只作为连接意图，不作为权限证明。
- 快照保留 `RunID`、冻结 `Target`、生成 SQL、真实列顺序和 `PermissionReadOnly`。
- `Truncated=true` 表示确实探测到额外行、字段达到服务端预算或达到快照字节上限；恰好等于行数上限且没有额外行、字段截断或字节截断时为 `false`。原因见 `Snapshot.Notice`。

### 大字段预算

- 读取 `sys.columns` 元数据后，`nvarchar(max)`、`varbinary(max)` 等大字段通过 `LEFT(CONVERT(...), N)` 在服务端限制传输值，并追加 `DATALENGTH` 截断标志；完整字段不会先交给驱动物化：`internal/adapters/mssql/preview.go:160`。
- 服务端读取预算按列元数据预留普通列空间，再分配给大字段；UTF-8 `varchar` 按每字符最多 4 字节预留，普通与大字段二进制都计入 `0x` 前缀和每字节两个 hex 字符。文本截断标志比较 `LEFT(..., N)` 与 `LEFT(..., N+1)`，避免按编码字节数误判。该预算限制单次快照的投影值，不表示原始表字段的最大长度。
- 快照预算是独立的口径：列名 UTF-8 字节数加各 `Cell.Text` 的 UTF-8 字节数，总计 1 MiB。逐行检查后才保留结果；超限行不进入快照。
- `Snapshot.Notice` 分别列出服务端读取预算、快照预算，以及字段截断／快照字节截断／行数截断。CSV 只导出已保留的投影前缀，不重新读取原表；隐藏标志列不导出。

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
- 已验证“预览快照 → 稳定行身份筛选视图 → 实际 CSV 字节 → 独立 `encoding/csv` 回读”：`internal/adapters/mssql/preview_export_test.go:20`。
- 已离线验证大字段投影前缀与二进制 hex 的 CSV 字节一致：`internal/adapters/mssql/preview_export_test.go:88`；真库夹具同时回读 CSV 对照快照：`internal/adapters/mssql/preview_budget_live_test.go:27`。
- 已验证导出故障、取消和连接切换后的冻结行：`internal/core/export/mssql_preview_test.go:26`、`:71`。

## 5. 最小消费者

可运行示例位于 `internal/core/exec/object_preview_example_test.go:30`，由 `go test` 执行并校验输出。生产消费者只需把示例中的 fake runner 换成已注册的 `mssql.New()`，并复用现有凭据解析器。

## 6. 验证边界

- 离线夹具覆盖主线只读文本查询、首行进度回调、写入拒绝、对象预览混入 SQL/跨目标拒绝、LIKE 字面量参数化、默认 schema、括号转义、方言候选、稳定身份、取消、重试、权限拒绝、断连、超时、服务端字段预算、恰好 1 MiB、类型精度与导出字节。
- 真实实例测试为 opt-in：`OPSTOOL_MSSQL_LIVE=1`，并读取既有 `OPSTOOL_MSSQL_HOST/USER/PASSWORD/DB`。Windows 下不提供 `USER/PASSWORD` 时使用当前进程集成身份。
- 需要建夹具的 LIKE 与大字段测试还要求 `OPSTOOL_MSSQL_ALLOW_FIXTURE=1`；只在独立临时数据库写入，结束后删除，不打印凭据。未设置时明确跳过。
- 本次真库使用 SQL Server 2019 `15.0.2000.5`、go-mssqldb `v1.11.2`、TCP `localhost,1433` 和 Windows 集成身份；记录命令：

```powershell
$env:OPSTOOL_MSSQL_LIVE = "1"
$env:OPSTOOL_MSSQL_ALLOW_FIXTURE = "1"
$env:OPSTOOL_MSSQL_HOST = "localhost"
$env:OPSTOOL_MSSQL_DB = "master"
go test ./internal/adapters/mssql -run '^TestLiveMSSQL(ReadOnlyQuery|LikeLiteralMatching|PreviewBudget)$' -count=1 -v
```

- 未修改依赖、`cmd/opstool`、`internal/editor` 或其他任务文件。
