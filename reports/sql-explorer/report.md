# SQL 对象资源浏览器 · SQL Server 只读接入（DeepSeek 交付）

分支 `codex/deepseek-sql-object-browser`，基线 `23902f7c`。

## 参考 → OpsTool → 验证
| 参考入口（db_ops_studio_ui/internal/modules/sql_query） | OpsTool 入口 | 验证 |
| --- | --- | --- |
| `schema_tree.go` SchemaNode 层级（库/schema/表/视图/过程/函数/触发器/序列） | `internal/adapters/mssql` 的 `Explore` + 现有 `sql_explorer` 树 | `TestExplorerMSSQLAssetExpand`、截图 |
| `loadNodeChildrenData` / `paging`（惰性 + 分页） | 现有 `loadExplorer`/`explorerPageSize` + `OFFSET/FETCH` 服务端分页 | `TestSQLExplorerSidebarPagingSearchAndIsolation`（分页/加载更多） |
| `schema_search`（服务端过滤、作用域、清空回树） | 现有 `startExplorerSearch`/`scope` + adapter 的 `LIKE @pattern ESCAPE` | 同套 explorer 测试 + `TestLikePatternEscapes` |
| `schema_table_children`（列/索引/约束/触发器） | `sys.columns`/`sys.indexes`/`sys.key_constraints`+`sys.foreign_keys`/`sys.triggers` | 截图（列/索引/约束/触发器分组）、`TestLiveCatalog`（opt-in） |
| `quoteMSSQLIdentifier` / `SELECT TOP` | `explorerQualifiedFor` / `explorerSQLTemplateFor`（按资产驱动分支） | `TestExplorerDialectTemplates` |
| 连接入口（MSSQL 只读） | `connDialogState.connectionInput` 驱动映射 + `live_windows` 注册 Dialer/CatalogReader | `TestConnDialogMSSQLDriver` |

## 改动及必要性
1. **新增 `internal/adapters/mssql`**（约 600 行）：go-mssqldb（纯 Go，无 cgo）只读目录适配器，实现 `core.Dialer`、`core.CatalogReader`、`browse.ExplorerCatalogReader`。
   - `ConnString`：TCP 默认 1433；`np:\\.\pipe\...` 或 `\\.\pipe\...` 走命名管道（本机默认实例）；TLSMode 映射 encrypt/TrustServerCertificate；密码只进连接串。
   - 目录查询：`sys.databases`（state=0、HAS_DBACCESS）、`sys.schemas`、`sys.objects`（U/V/P/FN/IF/TF…）、`sys.sequences`、`sys.columns`+`TYPE_NAME`（NULL/IDENTITY 标注）、`sys.indexes`、`sys.key_constraints`∪`sys.foreign_keys`、`sys.triggers`、`sys.partitions`。
   - 分页：`ORDER BY … OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY`，`COUNT_BIG() OVER()` 返回总数；搜索：`LIKE @pattern ESCAPE '\'`（`% _ [ ] \` 全转义）。
   - 错误分类映射 auth/permission/timeout/address/tls；所有错误文案对凭据做 `***` 替换。
2. **`core.DriverMSSQL = "mssql"`**、`assets.supportedDrivers` 放行、**命名管道主机校验**（允许 `\` `$` `.`，仍拒绝空白/控制字符）。
3. **`live_windows.go`** 注册 MSSQL 的 Dialer 与 CatalogReader；**`live_connection_windows.go`** 连接弹窗按驱动名映射（SQL Server → mssql，空库默认 `master`，命名管道端口占位 1433）。
4. **`sql_explorer_actions_windows.go`**：`explorerQualifiedFor`/`explorerSQLTemplateFor` 按资产驱动产出方言——SQL Server 用 `[schema].[name]`（`]` 双写）与 `SELECT TOP 100`，过程/函数/触发器只给只读提示不生成 EXEC；PostgreSQL 原路径不变（`ALTER … RENAME TO`）。
5. **资产副标题**按真实驱动显示（此前固定 “PostgreSQL”）。

未新增任何写入/DDL 执行路径；执行目标与浏览目标继续独立（既有 `TestSQLExplorerSidebarPagingSearchAndIsolation` 断言覆盖）。

## 实跑结果
```
go test ./... -count=1   → 17 包 ok / 0 FAIL
go vet ./...             → 0
go build ./... (amd64)   → 0
go build ./... (386)     → 0
```
新增用例：`internal/adapters/mssql`（8 个单元测试 + opt-in 真库 `TestLiveCatalog`）、`cmd/opstool` 三个接线/方言/展开测试、`TestExplorerShot`。

## 截图（生产 GDI 绘制路径，96 DPI，展开到列并选中表）
- `reports/sql-explorer/shots/light-1440.png`（浅色 1440 宽）
- `reports/sql-explorer/shots/dark-1440.png`（深色）
- `reports/sql-explorer/shots/light-760.png` / `dark-760.png`（窄窗）
截图使用可控目录夹具（4 张表/2 列/视图/函数/过程/触发器/序列），标题区标注 “SQL Server”“master” 为真实资产字段；目录内容为夹具数据，非真实实例。

## 待 Codex 复验
1. **真实 SQL Server 2019**（本机默认实例，命名管道）：`OPSTOOL_MSSQL_LIVE=1 OPSTOOL_MSSQL_HOST='np:\\.\pipe\sql\query' OPSTOOL_MSSQL_USER=… OPSTOOL_MSSQL_PASSWORD=… go test ./internal/adapters/mssql -run TestLiveCatalog -v`（凭据只从环境读取，未写入仓库/日志/截图）。
2. 未在真实实例上验证：`sys.*` 各查询的权限可见性（低权限账号）、大目录分页性能。
3. 右键菜单为 Win32 原生菜单，无法用 DIB 截图；菜单项由 `explorerNodeMenu` 生成，已由既有 explorer 测试覆盖可用性。

## 仍存在的视觉差异
- 参考项目行的 “loading 占位/骨架” 与展开动画在 OpsTool 用文字 “加载中…” 与即时展开替代；
- 参考的图标集为 SVG，OpsTool 使用现有 GDI 字形，个别类型（同义词、聚合函数）复用通用对象图标；
- 参考的右键菜单含 DDL 入口，OpsTool 仅保留只读（属性/查看定义/复制标识符/只读预览）。

## Codex 联审与本机复验

- 交付点 dd5d29d2 的命名管道在 SQL Server 2019 首次实跑失败。修复驱动注册、连接参数转义、跨库对象限定和 SQL Server 位类型读取后，真实管道目录探测通过。本机默认实例管道为 `np:\\.\pipe\sql\query`，以实例实际配置为准。
- Windows amd64 和 386 的真库适配器与工作台集成用例均通过，覆盖驱动切换、测试连接、保存临时连接资产、展开数据库和表、列详情、只读预览草稿、搜索结果与对象 ID 一致。
- 查看定义、表列结构和对象搜索均调用真实目录。SQL Server 连接用于只读元数据与预览 SQL 草稿；查询编辑器当前的实时执行支持 PostgreSQL。
- 前述四张截图采自交付夹具。缺少已有低权限账号、大目录压力数据和 Win7 目标机，右键菜单尚无实际桌面截图。复验没有更改数据库或 SQL Server 服务配置。
