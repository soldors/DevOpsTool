# C34-01 列目录与只读预览消费说明

状态：契约已实现；PG15/PG16 真库验收随 C3626/C3627 提交。本文不把文本生成视为执行授权。

## 正常消费顺序

1. UI 以资产、驱动、数据库、schema、关系名和对象类型构造 `browse.ObjectRef`。`AssetID` 是连接身份；同名跨库、跨 schema、跨连接必须使用不同引用。定义见 `internal/core/browse/object.go:21`，稳定键不拼接未转义名称。
2. 调 `browse.Service.StartColumns(ctx, target, sessionID, generation, ref, page)`。入口见 `internal/core/browse/browse.go:180`。事件仍为 `browse/loading → ready|failed|canceled`；每个事件的 `Payload` 都是 `*browse.ColumnPage`，其 `object` 与请求引用相同，失败时 `columns` 为空。
3. UI 按 `SessionID + Generation + BrowseID` 归属事件。换代或同层新请求会取消旧任务，旧任务不得携带 ready 列数据。分页跨页时引用不变，`page.offset/limit/total` 只描述当前页。
4. 列详情保留 `ColumnInfo` 的序号、可空、显示类型、默认表达式和注释，并增加原始类型名、域基类型、类型 OID、类型 modifier、类型类别与生成列标记，见 `internal/core/browse/object.go:53`。`TypeName` 是 `format_type` 的显示值；`RawTypeName` 是 `pg_type.typname`；`TypeModifier` 是不透明整数，不由 UI 解析精度。
5. 取得当前对象完整可见列后调 `postgres.BuildPreview(ref, details, selected, limit)`，见 `internal/adapters/postgres/preview.go:21`。`selected == nil` 表示按列序号选择全部可见列；非 nil 空切片表示空集合，按现行约定返回 `ErrInvalid`；明确集合保留调用方顺序。重复列、不存在/不可见列、NUL 名称均拒绝。
6. 生成的 SQL 只有 `SELECT <quoted columns> FROM <quoted schema.relation> LIMIT <n>`，不含数据库名、注释、分号或写语句。标识符内双引号翻倍。`limit <= 0` 采用 10,000，超过 10,000 拒绝。结果中的 `readOnly` 是文本能力标记，不是已执行证明。
7. 只有用户明确执行时，UI 才把 `preview.sql` 放入现有 `exec.Request.SQL` 并调 `exec.Service.Run/Start`，入口见 `internal/core/exec/service.go:82`。真实 `RunID`、冻结目标、只读权限和结果快照由执行服务产生；不得由预览生成器伪造。

## 错误与能力边界

- `ErrInvalid`：引用不完整、对象类型不支持、驱动不支持列详情、预览列集合非法。
- `ErrNotFound`：对象不存在或当前账号不可见；事件仍回显原引用。
- `ErrPermission`：对象可见但无 schema USAGE 或任一列 SELECT 权限。
- `ErrState`：引用资产/驱动与目标不一致、同名对象类型已变化、驱动返回其他对象。
- `ErrCanceled/ErrTimeout`：取消或超时；终态不返回列数据。
- 普通表、视图、物化视图、外部表、分区表支持列详情。其他 `relkind` 返回不支持诊断。列级 SELECT 权限只暴露授权列。

## 最小样本

```go
ref := browse.ObjectRef{
    AssetID: target.AssetID, Driver: target.Driver,
    Database: target.Database, Schema: "public", Relation: "servers",
    Kind: browse.ObjectTable,
}
id, err := columns.StartColumns(ctx, target, sessionID, generation, ref, core.Paging{Limit: 200})
// 从 id 对应的 ready 事件取得 *browse.ColumnPage 后：
preview, err := postgres.BuildPreview(ref, page.Columns, nil, 100)
// 展示/复制/插入 preview.SQL；执行必须另发 exec.Request。
```

## 采用参考

- DevTools R01 `internal/modules/sql_query/schema_refresh.go:210` 的 `startNodeRefresh`：局部刷新与全树刷新分离；本契约用显式对象引用和代数取消落实同层刷新。
- PostgreSQL 真实目录查询在 `internal/adapters/postgres/column_catalog.go:29`；参数绑定对象名，标识符仅用于限定 `regclass` 与生成的 SELECT 文本。
