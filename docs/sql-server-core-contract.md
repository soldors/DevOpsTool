# SQL Server Core 接线契约

本说明对应 `codex/core-sql-metadata-reliability`，基于 `71d8f8a2285eb3366ba0f98b04d03aa56957ab46`；只描述 Go Core 与 UI 的接线，不修改 `cmd/opstool` 或 `internal/editor`。

## 1. 能力与生产入口

- MSSQL 目录适配器已实现 `browse.CompletionCatalogReader`：`internal/adapters/mssql/completion.go:24`。现有 `browse.Service` 的补全分派位于 `internal/core/browse/browse.go:341`，因此继续注册为 `core.CatalogReader` 即可使用表、视图、列、函数和过程补全。
- MSSQL 对象预览实现 `browse.ObjectPreviewRunner`：`internal/core/browse/preview.go:18`、`internal/adapters/mssql/preview.go:42`。
- main 的 MSSQL 文本查询入口保留在 `internal/adapters/mssql/query.go:30`：`RunQuery` 执行经 `ValidateReadOnly` 校验的单条只读 SQL，`RunQueryWithProgress` 在首行到达时回调；写入操作在连接前拒绝。
- main 已在 `cmd/opstool/live_windows.go:81` 注册 MSSQL Runner，并在 `:76-77` 注册 Dialer/CatalogReader，无需重复注册。
- `exec.Request.Object != nil` 时，`exec.Service` 在 `internal/core/exec/service.go:167` 检查预览能力，并在 `:181-184` 分派到 `RunObjectPreview`；文本查询继续走 `RunQuery`。对象预览请求同时携带非空 `SQL` 时在 `:89` 被拒绝。
- Windows 下用户名和密码均为空时，`ConnString` 省略 `user id/password`，由 go-mssqldb 使用当前进程的 Windows 集成身份；非 Windows 仍要求 SQL 登录名：`internal/adapters/mssql/mssql.go:95`。显式 SQL 登录名的连接串行为不变。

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

- 稳定入口为 `browse.AnalyzeCompletion(target, text, caret)`：它把冻结 `Target` 与 `sqltext.CompletionAtDialect` 的方言上下文一起返回，未知驱动返回 `false`，不回退到 PostgreSQL。DeepSeek 应把同步触发和后台大文档分析两个入口都接到该方法，不能继续调用默认 `CompletionAt`。
- PostgreSQL 使用 `sqltext.DialectPostgres`，T-SQL 使用 `sqltext.DialectTSQL`。后台分析、同步元数据请求和异步 `catalog.Start` 必须复用同一个 `CompletionAnalysis.Target` 与 `Site`，不能各自重新推导目标或方言。
- `CompletionAnalysis.CatalogRequest(list)` 从同一上下文派生 schema/table/prefix；列补全遇到本地 CTE、派生表或多个来源时返回 `false`，由 UI 就地使用 `Site.LocalItems`，不得误查真实目录。
- 接受补全时使用 `analysis.Site.Identifier(name, forceQuote)`：T-SQL 输出 `[name]` 并转义 `]`，PostgreSQL 输出双引号标识符。不要调用 PostgreSQL 专属的 `sqltext.CompletionIdentifier` 处理 T-SQL。
- `CompletionItem.Key` 是稳定目录身份，不要用显示名去重；同名对象可凭 `Key` 区分。PostgreSQL 补全还返回 `ObjectOID` 与函数/过程 `Signature`，重载候选不会按名称折叠。
- 所有 MSSQL 目录 LIKE 条件统一使用 `LIKE @pattern ESCAPE @escape`，`@escape` 为单个反斜杠；参数值转义 `\ % _ [ ]`。补全和对象搜索保留现有包含匹配语义，`%`、`_` 等不再是通配符：`internal/adapters/mssql/mssql.go:217`。

### 事件与失效

- 事件顺序：`loading → ready/failed/canceled`。
- 成功载荷是 `*browse.BrowseResult`，候选位于 `Suggestions`。
- 文本/光标 revision、会话、目标资产、驱动、数据库、主机、端口或凭据引用变化时，UI 丢弃旧候选并取消对应 BrowseID。
- 同一会话换到不同资产时，browse 服务即使 generation 不变也会取消旧补全：`internal/core/browse/browse.go:185`。
- 同一范围的新请求会取消旧请求；失败后可用同一范围重新 `Start`。
- 目录查询内部超时 5 秒，最多返回 512 项；筛选值全部参数化，排序交由 SQL Server collation。

### 对象身份映射

- `ExplorerEntry.Key(assetID)` 保留为旧树节点键，行为不变；它包含 `Parent`，因此 MSSQL 树节点与搜索节点历史上可能不同。
- `ExplorerEntry.CatalogKey(assetID)` 是跨对象树、搜索和补全的统一目录键。表、视图、函数、过程、序列和同义词忽略树层 `Parent`；列、触发器、索引、约束和分区保留 `Parent`。列保留旧 `OID` 字段，同时使用 `ParentOID` 与 `Ordinal` 构造目录键，父对象重建后不会复用旧列键。
- `CompletionItem.Key` 使用 `CatalogKey`；`BrowseResult.Identities` 为 Explorer/Completion 成功结果回填同一键。`ObjectRef.Key` 与 `ColumnDetail.Key` 继续作为显式对象引用键，不替换旧契约。
- PostgreSQL 补全保留关系/例程 OID；函数和过程保留 identity arguments。MSSQL 对象树、搜索和补全按当前有效身份过滤：关系与列使用 `HAS_PERMS_BY_NAME` 的 `OBJECT`/`COLUMN` 有效 `SELECT` 权限，列级授权、角色继承和显式 `DENY` 由 SQL Server 统一判定；表值函数（`IF`/`TF`/`FT`）要求 `SELECT`，标量函数（`FN`/`FS`/`AF`）与存储过程要求 `EXECUTE`，序列要求可读权限。仅 `UPDATE` 授权不会泄露对象或列。跨库搜索逐库建立权限上下文，避免列授权和角色成员误用当前库身份。

```go
analysis, ok := browse.AnalyzeCompletion(target, text, caret)
if !ok {
    return
}
request, ok := analysis.CatalogRequest(browse.CompletionRelations)
if !ok {
    return
}
items, err := reader.Complete(ctx, analysis.Target, secrets, request)
ranked := analysis.Site.Suggest(items, 24)
if err != nil || len(ranked) == 0 {
    return
}
insert := analysis.Site.Identifier(ranked[0].Name, analysis.Site.Quoted)
```

可运行的最小消费者见 `internal/core/browse/completion_analysis_test.go` 的 `TestCompletionConsumerExample`；它同时执行同步读取、后台分析和异步 `catalog.Start`，校验目标、方言、代次与目录键保持一致。

### 对象树分页、搜索与刷新

- `Page.Total` 是当前可见目录对象的精确总数；MSSQL 使用 `COUNT_BIG(*) OVER()` 随结果行返回总数。当 `offset>0` 且页为空时，适配器再用同一过滤条件执行独立 `COUNT_BIG(*)`，因此 offset 达到或越过末尾不会把总数误写为 0。空首页的精确总数仍为 0，不额外查询。
- PostgreSQL 单库查询使用独立总数行左侧连接分页结果，空页仍返回精确总数。跨库搜索在输出页已满且提前停止遍历时返回 `Total=-1`，表示总数未知，不是估计值；遍历到末尾时返回已访问库的精确合计。不可连接数据库由数据库列表权限过滤，不进入搜索结果。
- 搜索保持字面包含匹配和参数绑定。MSSQL 全局顺序为数据库名、schema 名、对象名、object_id；PostgreSQL 全局顺序为数据库名及库内稳定排序。对象键继续使用 `ExplorerEntry.Key(assetID)`，同名对象依赖数据库、schema、类型、parent 和 OID 区分，不能按显示名去重。
- 同一 generation 内的不同对象节点可以并行加载；同一 scope 的新请求取消该 scope 的旧请求。刷新整棵对象树时，UI 必须提高该 SessionID 的 generation，再重新发起所有打开节点。新一代会取消旧代全部加载，旧代终态只发布 `canceled` 且不带载荷，不能覆盖新页。
- Core 不提供跨请求目录快照。同一 generation 内若数据库发生 DDL/删除，页间顺序可能随目录变化；需要稳定刷新语义时，先完成变更再提高 generation 重建页面顺序。末页对象删除后，刷新请求必须重新读取总数，不能沿用旧总数或旧页。
- 分页与刷新回归见 `internal/adapters/mssql/explorer_paging_test.go`、`internal/adapters/mssql/explorer_paging_live_test.go`、`internal/core/browse/v33_generation_test.go`；PostgreSQL 搜索末页回归见 `internal/adapters/postgres/explorer_live_test.go`。

### 浏览与补全归属、失效和资源上限

- Core 不增加补全结果缓存。桌面现有 90 秒成功缓存、3 秒失败缓存和每窗口在途上限保持不变；Core 只保存活跃 BrowseID 的生命周期索引，不保存已完成候选。
- 每个浏览事件的 `Target`、`SessionID`、`Generation` 与 `BrowseID` 一同标识归属；成功 `BrowseResult` 和列详情 `ColumnPage` 也回显同一归属。`Target` 只含冻结连接配置与 `CredentialRef`，不含密码、token 或连接串。
- 连接身份只包含资产、驱动、主机、端口、规范化 TLS 模式、显式连接用户和凭据引用，不包含数据库；数据库属于各操作自己的 scope。同一会话内同一资产的 endpoint、登录身份或凭据引用变化时会取消旧身份加载；仅对象树与补全使用不同数据库不会互相取消。列详情 scope 还包含 `ObjectRef.Kind` 与 OID，相同显示名、不同数据库/对象身份不会共用 `latest` 归属。
- Explorer 的实际查询库优先取 `Explorer.Parent.Database`；`ExplorerSearch` 的父库为空表示跨库搜索，其他空父库回退到 `Target.Database`。MSSQL 适配器只复制当前读取的 `Target` 并替换 `Database`，不修改编辑器执行目标。对象树、限定库搜索、列/索引/约束/分区等子节点与该库补全使用同一权限上下文。
- 编辑器补全的数据库取查询标签绑定的 `Target.Database`。同一标签改绑数据库时，旧库补全被取消且只发布无载荷 `canceled`；对象树请求和其他会话不受影响。对象树按库刷新仍通过 `Invalidate(sessionID, target, database)` 取消该库请求及覆盖它的跨库搜索。
- 资产、数据库、生效登录身份、权限或凭据代次变化时，UI 先清理自己的补全/目录缓存，再调用 `Invalidate` 取消该资产仍在途的加载；随后提高 generation 重新 `Start`。`database` 为空表示该资产全部数据库，非空取消该库的显式请求以及覆盖该库的跨库搜索；其他数据库和其他会话的合法加载不受影响。会话为空表示该资产的全部会话。

```go
canceled := catalog.Invalidate(sessionID, target, "") // 资产、身份、权限或凭据变化
// 仅数据库切换时可传 "sales"，保留其他数据库的合法兄弟加载。
generation++
id, err := catalog.Start(ctx, target, sessionID, generation, req)
```

- `Invalidate` 只取消在途任务，不自动提高 generation，也不产生新的浏览结果。旧任务即使忽略 context 并在稍后返回成功，也只会发布一个无载荷的 `canceled` 终态；已被接受的每个 BrowseID 只会发布一个终态。
- Core 进程级默认最多同时执行 8 个目录/补全读取；需要对齐部署资源时可调用 `browse.NewServiceWithLimit(events, resolver, limit)`。等待槽位的请求保持 `loading`，取消会在进入驱动前退出并归还槽位。该限制不是缓存，也不合并不同身份的请求。
- 浏览错误和 MSSQL 注释查询降级日志在进入事件/日志前按已解析秘密脱敏；不得记录 `core.Secrets`、密码、token 或 DSN。
- 归属、失效、权限撤销、并发上限、取消回收、无 Core 缓存和单终态回归见 `internal/core/browse/ownership_test.go`；MSSQL 降级日志脱敏见 `internal/adapters/mssql/completion_comment_test.go`。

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

## 6. 执行可靠性与 DeepSeek 接线

### 连接归属与关闭

- MSSQL 文本查询和执行计划共用按规范化 endpoint、数据库、TLS、有效认证身份和凭据指纹隔离的池：`internal/adapters/mssql/pool.go:23`、`:57`、`:114`。键只含 SHA-256 结果，不含用户名、密码或 DSN。结构化预览和目录读取仍使用独立连接并在调用结束时关闭。
- 池上限为全局 32 个；每池最多 4 个打开连接、2 个空闲连接，空闲 60 秒、连接寿命 10 分钟。同作用域凭据轮换只退休旧凭据池；容量超限按单调使用序号淘汰最久未用池。创建在锁外进行，但完成后、复用已有池或登记候选池之前，先复核全局关闭代次与请求上下文，再核对作用域最新凭据；跨关闭、请求取消/超时或慢于新凭据的候选连接被关闭并返回 `ErrState`、`ErrCanceled`/`ErrTimeout` 或 `ErrAuth`，不能复用关闭后新代次的池、重开已关闭池或反转轮换：`internal/adapters/mssql/pool.go:162`、`:168`、`:174`、`:182`、`:236`。
- 失效连接只在尚未输出首行时自动重试一次；已有部分结果时直接返回分类错误，不重放查询。
- `exec.Service.Close` 先取消并等待异步任务和同步 `Run`/`Explain`，再调用 runner 的 `Close`：`internal/core/exec/lifecycle.go:109`。MSSQL `Adapter.Close` 关闭全局池，不中断已执行查询，在途连接归还后关闭。UI 只能在应用退出时调用一次，不能在切换资产或关闭结果面板时调用。

### 文本查询结果预算与精度

- 文本查询的 `limit<=0` 使用默认 10,000 行，超过 `core.PreviewRowLimit` 在连接前返回 `ErrInvalid`。读取时先探测额外一行，只有确实还有数据才标记行数截断；恰好等于上限且无额外行时为 `false`：`internal/adapters/mssql/query.go:63`。
- 文本查询使用独立的 `core.TextQueryByteLimit`（1 MiB），不同于结构化预览的 `core.PreviewByteLimit` 和执行计划的 512 KiB 文本预算：`internal/core/model.go:73`。计量口径为列名 UTF-8 字节、`Cell.Text` UTF-8 字节，以及二进制 `Cell.Value` 保留的前缀字节；不把 Go 容器和固定值开销计入文本预算。
- 任意文本 SQL 不在服务端改写投影。驱动先解码并格式化整行，预算检查后才保留；超限行不进入快照，`Notice` 明确写出“已由驱动解码但未保留”、已保留行数和字节数。超大列名在读取行前直接拒绝。
- 只有行数或总字节预算确实触发停读时，才取消内部查询上下文并忽略该动作产生的预期中断；单个二进制字段的显示截断不会停读。成功返回前复核调用方上下文，调用方取消/超时仍返回 `ErrCanceled`/`ErrTimeout` 且不返回成功快照：`internal/adapters/mssql/query.go:142`。
- 大字段内存观测只覆盖客户端测试进程，不包含 SQL Server 服务进程；隔离真库测试记录 `runtime.MemStats` 的 `HeapAlloc/TotalAlloc` 前后值，以及查询前、查询后、关闭后的池计数/打开/空闲/在途连接，用于区分“解码已发生”与“快照仍被保留”。
- 二进制超过 64 字节时显示前 32 字节的 hex 前缀，原生 `Value` 也只保留该前缀，并标记字段截断，避免显示文本截断后快照仍持有完整大字段。未知类型若不是合法 UTF-8，也安全降级为同一 hex 投影。
- `bigint` 保留 `int64`，`decimal/numeric/money` 保留精确字符串，`datetime2` 保留最多 9 位小数，`datetimeoffset` 使用 RFC3339Nano 保留偏移；SQL NULL 为 `Value=nil, Text=""`，空串为 `Value="", Text=""`，列序保持不变：`internal/adapters/mssql/query.go:325`。
- 结果视图的数字和时间类型判断统一转小写，兼容 MSSQL 驱动返回的大写类型名；MSSQL `TIMESTAMP`/`ROWVERSION` 的二进制值不按时间排序或筛选，`DATETIME2`/`DATETIMEOFFSET`/`SMALLDATETIME` 按时间处理，PostgreSQL 的 `timestamp`/`timestamptz` 行为不变：`internal/core/result/view.go:404`、`:415`、`:424`。
- 离线行边界、字节边界、进度、取消/超时终态、类型和 CSV 回归见 `internal/adapters/mssql/query_budget_test.go:44`、`:86`、`:104`、`:144`、`:238`，以及 `internal/adapters/mssql/query_export_test.go:19`；隔离真库联调见 `internal/adapters/mssql/query_budget_live_test.go:22`。

### 同步执行与状态

- 异步 `Start` 与同步 `Run`、`Explain` 共享全局单任务槽位；后三者之间以及它们与 `Start` 并发时返回 `ErrState`：`internal/core/exec/service.go:120`、`internal/core/exec/lifecycle.go:25`。
- 同步 `Run`/`Explain` 不发布 Run 事件，也不生成 `Diagnostic`；调用方直接处理返回的 `*core.Error`。成功快照由 Core 回填独立 `RunID`、冻结 `Target` 和 SQL：`internal/core/exec/service.go:151`、`:260`。
- 异步查询仍使用 `connecting → running →（cancel-requested）→ 单一终态`；首行回调只发布一次。显式 `Retry` 创建新 RunID 并保留 `RetryOf`。UI 不得为同步 `Explain` 伪造异步终态。
- `Service.Explain` 使用默认 30 秒执行超时；关闭服务会取消同步解释器并等待其结束。回归见 `internal/core/exec/sync_lifecycle_test.go:28`、`:52`、`:92`、`:124`。

### SHOWPLAN 会话回收与诊断

- `Explain` 使用独占 `*sql.Conn`，顺序为 `SET SHOWPLAN_TEXT ON → 只读查询 → 关闭结果集 → SET SHOWPLAN_TEXT OFF`：`internal/adapters/mssql/query.go:176`。
- 清理使用独立 5 秒超时，不继承已取消的执行上下文。只有清理成功且连接状态未可疑时才归还池；启用失败、断流、非上下文关闭错误或清理失败会关闭该物理连接，其他池和在途查询不受影响。
- 计划最多保留 2,000 行、512 KiB UTF-8 文本；行数限制与字节限制分别记录，`Notice` 按实际触发原因生成。字节截断提示同时列出预算、实际保留字节数和保留行数；为保持 UTF-8 完整可能少保留若干字节，不新增空文本行。计划单元格同时填充字符串 `Value` 与 `Text`，不会被结果视图、统计或 CSV 误判为 SQL NULL：`internal/adapters/mssql/query.go:208`、`:234`、`:287`。驱动在扫描时已物化单行计划文本，因此该预算限制快照保留量，不限制驱动解码前的单行分配。
- 错误阶段为 `mssql.explain`、`mssql.explain.scan`、`mssql.explain.rows`、`mssql.explain.cleanup`；取消/超时/认证/权限/地址/TLS 分类保留。清理失败且原执行也有错误时，保留原错误分类并在消息中附加清理失败。
- 真库首行取消后重试并关闭服务：`internal/adapters/mssql/query_live_test.go:44`；计划后立即执行普通 SELECT 并关闭服务：`internal/adapters/mssql/query_live_test.go:84`。取消、超时、扫描失败、断流、清理失败与计划预算的离线回归见 `internal/adapters/mssql/explain_test.go:22`。

### 只读边界

- 客户端 `sqltext.ValidateReadOnly` 在连接前拒绝写关键字和多语句；它是前置保护，不是数据库权限证明。
- `Target.ReadOnly` 与 `ApplicationIntent=ReadOnly` 只是连接意图。适配器不会修改用户实例的登录、角色、数据库权限或服务配置。
- 独立 LocalDB 夹具创建唯一临时实例、数据库、SQL 登录和最小角色，对照客户端拒绝、最小角色 229、可写角色直连 INSERT 并回滚、真实密码轮换及只读 SELECT，随后删除并复查：`internal/adapters/mssql/authorization_live_test.go:44`。SQL Server 没有由该适配器强制开启的会话只读模式，服务器端保证来自最小权限角色；默认用户实例是 sysadmin 且关闭包含数据库认证，不作为最小权限对照。

## 7. 验证边界

- 离线夹具覆盖主线只读文本查询、首行进度回调、写入拒绝、对象预览混入 SQL/跨目标拒绝、LIKE 字面量参数化、默认 schema、括号转义、方言候选、稳定身份、取消、重试、权限拒绝、断连、超时、服务端字段预算、恰好 1 MiB、类型精度与导出字节。
- 执行可靠性离线回归还覆盖池身份/轮换/容量/并发/在途保护、慢建池不反转轮换、关闭期间建池不重开、旧请求不能复用关闭后新代次池、建池请求取消、首行前失效重试、同步与异步单任务互斥、关闭幂等、SHOWPLAN 独立清理、可疑连接丢弃、计划行列预算、中文跨字节截断提示、恰好字节上限与额外行、字段截断后取消/超时终态、文本行边界/总字节预算/精度/同快照 CSV 和扫描/断流错误。
- 真实实例测试为 opt-in：`OPSTOOL_MSSQL_LIVE=1`，并读取既有 `OPSTOOL_MSSQL_HOST/USER/PASSWORD/DB`。Windows 下不提供 `USER/PASSWORD` 时使用当前进程集成身份。
- 需要建夹具的 LIKE、大字段、双库池和 LocalDB 授权测试还要求 `OPSTOOL_MSSQL_ALLOW_FIXTURE=1`；只写唯一临时数据库或唯一临时 LocalDB 实例，结束后删除并复查，不打印凭据。未设置时明确跳过。
- 本次真库使用 SQL Server 2019 `15.0.2000.5`、go-mssqldb `v1.11.2`、TCP `localhost,1433` 和 Windows 集成身份；记录命令：

```powershell
$env:OPSTOOL_MSSQL_LIVE = "1"
$env:OPSTOOL_MSSQL_ALLOW_FIXTURE = "1"
$env:OPSTOOL_MSSQL_HOST = "localhost"
$env:OPSTOOL_MSSQL_DB = "master"
go test ./internal/adapters/mssql -run '^TestLiveMSSQL(ReadOnlyQuery|ExplainThenSelect|PoolDatabaseOwnership|LikeLiteralMatching|PreviewBudget)$' -count=1 -v
go test ./internal/adapters/mssql -run '^TestLiveLocalDB(ReadOnlyBoundariesAndCredentialRotation|TextQueryBudgetPrecisionAndCSV)$' -count=1 -v
```

- 未修改依赖、`cmd/opstool`、`internal/editor` 或其他任务文件。
