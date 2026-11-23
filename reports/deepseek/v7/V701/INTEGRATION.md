# V701 · INTEGRATION（SQL 对象树局部刷新与分页恢复）

## 包起止与范围

- start：`v7-V701-start` = `b6aea55`；end：`v7-V701-end`
- 新增 `cmd/opstool/ui_v7_sql_catalogrefresh_windows.go(+_test)`；改 `cmd/opstool/live_catalog_windows.go`（paintLiveCatalog 刷新入口、catalogAction `catalog-refresh`、onLiveBrowse 偏移钳制）；`reports/deepseek/v7/V701/`。未改 GLM 与共享 `interaction/app/main`。

## 关键接口

- `catalogLayerKey(liveCatalogState) string`、`freezeCatalogLevel(*session) catalogRefreshFreeze`、`clampCatalogOffset(total int64, offset, pageSize int) int`、`catalogRefreshRequested(*session) bool`、`refreshCatalogLevel(*session) bool`。
- 动作 ID：`catalog-refresh`（本线 addFocus 登记「↻ 刷新本层」，在途不登记忙态入口）。

## 需 Codex 接线的最小 diff（共享 `interaction_windows.go`）

- `dispatch` 增：
  ```go
  case "catalog-refresh":
      if s := d.app.currentSession(); s != nil { d.refreshCatalogLevel(s) }
  ```
- 键盘：对象树聚焦时给 Ctrl+R/F5（可选）→ 同上；不new增全局热键冲突。
- 兼容：`catalog-refresh` 只在 `-live` 且有选中资产的 catalog 内出现；Demo 静态树不受影响。

## 兼容边界

- 只读（`target.ReadOnly=true` 保留）、执行目标冻结（refresh 不动 `assetID`/`result`/`status`）、目录身份独立（`req` 单层替换）。`catalogPageSize=6` 不变。`layout.workArea`、共享表格未动。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run TestV701 -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -keyboardprobe
```

## 待 Codex / 待实机

- Codex：接线 `catalog-refresh` dispatch；如需 `-live` 授权库联合验收。
- 待实机：真实 PostgreSQL 回环（D420）、授权 live 库只读目录（D435）。
