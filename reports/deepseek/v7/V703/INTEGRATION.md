# V703 · INTEGRATION（SQL 结果导航与 CSV 快照一致性）

## 包起止与范围

- start：`v7-V703-start` = `66360fb`；end：`v7-V703-end`
- 新增 `cmd/opstool/ui_v7_sql_selection_windows.go(+_test)`；`reports/deepseek/v7/V703/`。未改共享 `exportCSV/writeCSV`（`ops_windows.go`，Codex）。

## 关键接口

- `absRowAt(order,visibleIdx) int`、`visibleIndexOfAbs(order,abs) int`、`relocateSelection(order,abs,fallback) int`、`buildExportSnapshot(res,view) exportSnapshot{Columns,Rows,Order,RunID,Total}`。

## 需 Codex 接线（共享导出，可选增强）

- `exportCSV` 已用 `snap:=*s.result` + 调用时 `order`（不重跑），语义正确。若需“发起时冻结顺序”（D454 强化），可改为在建对话框前调用 `snap := buildExportSnapshot(s.result, s.view)` 并以其 `Rows/Order` 写入（最小 diff）：
  ```go
  es := buildExportSnapshot(s.result, s.view)
  // 后续用 es.Rows / es.Order / es.Columns 写文件，RunID 仅用于提示
  ```
- 选择稳定身份：若要把 UI 选择持久为绝对行，需在共享 `viewState`（`app_windows.go`，Codex）增加 `SelectedAbs int`；本线已提供 `relocateSelection` 供重排后恢复。

## 兼容边界

- 只读/结果快照不可变；`visibleRowOrder` 语义不变；`paintHistoryTable`（审计/SQL 历史共享）未改。原值复制（`resultRowCopyText`）与导出分别走原值，不受省略影响。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV703|TestCSV|TestWriteCSV|TestD26' -v
go run ./cmd/opstool -smoke -render gdi
```

## 待 Codex / 待实机

- Codex：按需采用 `buildExportSnapshot` 冻结顺序；如需绝对行选择持久化，`viewState` 增字段。
- 待实机：真实前台剪贴板与另存为（D465）。
