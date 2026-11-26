# C34-01 SQL UI 交接样本

## 最小输入

```go
ref := browse.ObjectRef{
    AssetID: target.AssetID, Driver: target.Driver,
    Database: target.Database, Schema: "catalog", Relation: "metadata",
    Kind: browse.ObjectTable,
}
browseID, err := columns.StartColumns(ctx, target, sessionID, generation, ref, core.Paging{Limit: 100})
// ready 事件：*browse.ColumnPage；failed/canceled 也回显 page.object。
preview, previewErr := postgres.BuildPreview(ref, page.Columns, []string{"id"}, 25)
// 展示/复制/插入 preview.SQL；用户明确执行时另发 exec.Request。
```

期望 SQL：`SELECT "id" FROM "catalog"."metadata" LIMIT 25`。数据库名不进入 SQL；执行目标仍由 `exec.Request.Target` 冻结。

## 独立复跑

```text
go test -json -count=1 -run '^TestC3646ConsumerHandoff$' ./internal/adapters/postgres
OPSTOOL_PG_LIVE=1 CGO_ENABLED=0 go test -json -tags=live -count=1 -timeout=180s -run '^TestC3646ConsumerHandoff$' ./internal/adapters/postgres
go test -json -count=1 ./internal/core/browse ./internal/adapters/postgres
```

真库测试只启动本次临时目录上的 PG15.3/PG16.3 回环实例，监听 `127.0.0.1`，使用合成角色与数据。二进制路径可用 `OPSTOOL_V34_PG15`、`OPSTOOL_V34_PG16` 覆盖。

## 稳定字段

- 对象：`assetId/driver/database/schema/relation/kind`，见 `internal/core/browse/object.go:21`。
- 列：嵌入 `ColumnInfo`，另有 `rawTypeName/baseTypeName/typeOid/baseTypeOid/typeModifier/typeCategory/generated/object`，见 `internal/core/browse/object.go:53`。
- 事件：`ID=BrowseID`、`SessionID`、`Generation`、`State`、`Payload=*ColumnPage`、`Err`，见 `internal/core/browse/browse.go:180`。
- 预览：`object/sql/columns/limit/sourceColumnCount/readOnly`，见 `internal/adapters/postgres/preview.go:13`。

## 错误枚举

`invalid`（引用/列集合/对象类型）、`not-found`（对象不存在或不可见/旧预览对象失效）、`permission`（无 USAGE 或 SELECT）、`state`（目标绑定或对象类型变化）、`canceled`、`timeout`。错误事件始终携带原 `ObjectRef`。

## 原始双版本结果

`checks/C3646-C3650-consumer-handoff.jsonl` 的 `C3647_dual_version_raw` 输出包含 PG15/PG16 的完整列页与预览 JSON；`checks/C3626-C3630-preview-consumption.jsonl` 记录现有执行入口的 RunID 与终态。
