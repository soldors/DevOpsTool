# V601 · INTEGRATION（SQL 对象浏览与连接选择闭环）

## 包起止与范围

- start：`v6-V601-start` = `8ae23c8`；end：`v6-V601-end`
- 文件范围：`cmd/opstool/native_windows.go`（+connPicker 字段）、`cmd/opstool/paint_sql_windows.go`（搜索框命中/清除/空态、下拉按钮、picker 叠加）、新增 `ui_v6_sql_objactions_windows.go(+_test)`、`ui_v6_sql_connpicker_windows.go(+_test)`、`reports/deepseek/v6/V601/`。未改 GLM 文件与 `interaction_windows.go`/`app_windows.go`。

## 关键接口（本线）

- 对象搜索：`sqlObjSearchAppend(text)`、`sqlObjSearchBackspace()`、`sqlObjSearchClear()`、`sqlObjVisibleAssets(env)`、`sqlObjSearchHasResults()`、`sqlObjObjectMatches(obj,filter)`、`sqlObjSearchScopeNote(filter)`；状态 = `d.app.sidebarFilter`。
- 连接下拉：`connPickerOpen/Close/Toggle()`、`connPickerChoose(idx) bool`（绑定+重置，运行冻结拒绝）、`paintConnPicker(dc)`、`connPickerRect()`；状态 = `d.nativeWindow.connPicker`。
- 动作 ID：`sql-obj-search`、`sql-obj-search-clear`、`conn-open`、`conn-pick(idx)`、`conn-close`（均由本线登记为 focus/hit，带可读标签）。

## 需 Codex 接线的最小 diff（共享 `interaction_windows.go`）

1. 文本追加：`applyTextToFocus` 的 switch 增
   ```go
   case "sql-obj-search":
       d.sqlObjSearchAppend(text)
       return true
   ```
2. 退格：`applyBackspaceToFocus` 的 switch 增
   ```go
   case "sql-obj-search":
       d.sqlObjSearchBackspace(); return true
   ```
3. dispch 动作：`dispatch` 增
   ```go
   case "sql-obj-search":
       // 聚焦搜索框（无需额外状态，focus 已登记）
   case "sql-obj-search-clear":
       d.sqlObjSearchClear()
   case "conn-open":
       d.connPickerToggle()
   case "conn-pick":
       d.connPickerChoose(a.n)
   case "conn-close":
       d.connPickerClose()
   ```
4. Esc/失去焦点关闭下拉（可选）：`onKeyDown` 的 Esc 分支加 `if d.connPicker.open { d.connPickerClose(); return true }`。

> 现有 `conn` 选择器与 `cycleConnection` 保持不变，接线后下拉按钮 `conn-open` 与选择器并存，互不冲突。

## 行为/边界

- 未接线前：搜索框可聚焦但字符不落库、下拉按钮点击无 dispatch；本线处理器/绘制已单测通过（含内存 DC 渲染断言）。接口兼容：`toolbarHeight=48`/`sqlToolStripHeight=32`、`layout.workArea`、`paintHistoryTable`、共享按钮不变。
- 待实机：真实库对象按需加载、IME、读屏。

## 合并复验

```powershell
go build ./...; go vet ./...; go test ./...
go test -run TestV601 -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
```
