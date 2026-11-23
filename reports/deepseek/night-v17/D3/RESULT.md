# D3 · 列字段详情与对象归属 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D3-column-detail-tests.log

## 结论

- 列字段详情与对象归属以 INJECT 实测 PASS：列类型/可空性/对象全名(schema.table)按 `core.ColumnInfo` 协议字段逐一核对正确；**快速切表后旧对象迟到列响应（旧 columnID）被 `onLiveBrowse` 丢弃**，不覆盖新对象列、不改 `object/objectAsset` 绑定；收起面板后迟到响应不复活已收起对象的列。列响应按 `BrowseID == s.catalog.columnID` 归属守卫（切表时 `requestLiveCatalog` 取消旧 columnID 并发新 ID）。
- 真实前台在授权库快速切表/收起面板的实拍（含同名表/带引号名）需独占授权前台；本机共用桌面未取得独占，该前台路径 **PARTIAL**（归属/迟到守卫已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。合成列夹具（`core.ColumnInfo`），无真库前台依赖。

## 已验（INJECT，`checks/D3-column-detail-tests.log`，3 PASS）

- `TestD3ColumnDetailFields`：`sales.orders` 两列——`id integer not-null`、`total numeric(12,2) nullable`，Schema/Table 全名正确。
- `TestD3LateColumnResponseDropped`：A(sales.orders, colA) 列已载→切 B(sales.customers, colB) 清列→A 旧 colA 迟到响应被丢弃（`columns==nil`、`object/objectAsset` 仍 B）→B 正常响应才应用。
- `TestD3CollapseDropsLate`：清 columnID/columns（收起）后迟到响应不复活列。

## 保留 / DevTools 适配（R01）

- 参考 DevTools R01。
- 本线落点：`live_catalog_windows.go onLiveBrowse`（`case s.catalog.columnID` 按 ID 匹配、列/错误回填；relations 层 `s.object` 不存在时清绑定）、`requestLiveCatalog`（KindColumns 取消旧 columnID）、`paint_inspector_windows.go` 列详情展示。归属与迟到守卫现有实现符合预期，未发现需修缺陷。

## 预期 vs 实际

- 预期：逐个对象打开列详情，实际列类型/可空性/对象全名核对；快速切表/收起面板，迟到字段响应不覆盖新对象。
- 实际：字段明细 + 迟到丢弃 + 收起丢弃 全部成立（INJECT）；真实前台同名表/带引号名快速切换实拍待独占前台。

## 失败条件 / 缺什么

- 缺：**独占授权前台**，在含同名表、带引号名称、多字段类型的授权库中快速切表/收起面板，实拍列详情与切换前后 object ID。

## 补测步骤

1. 独占前台 `-live` 连授权库，建 `a.orders`/`b.orders` 同名表、`"weird name"` 带引号表、多种类型列。
2. 逐个打开列详情核对类型/可空性/全名；快速在 A↔B 切表，观察旧对象迟到列响应不覆盖新对象；收起面板再展开核对。
3. 记录两次切换前后的 object/objectAsset（对象 ID）与列清单。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD3ColumnDetailFields|TestD3LateColumnResponseDropped|TestD3CollapseDropsLate' -v   # exit 0，3 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v17_sql_columndetail_windows_test.go`（3 用例）。无产品源码改动、无共享改动。
