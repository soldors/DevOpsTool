# V605 · INTEGRATION（Scintilla 编辑与键盘操作完善）

## 包起止与范围

- start：`v6-V605-start` = `32a2bbc`；end：`v6-V605-end`
- 文件：新增 `cmd/opstool/ui_v6_sql_find_windows.go(+_test)`；改 `cmd/opstool/native_windows.go`（+findState）、`cmd/opstool/paint_sql_windows.go`（查找条）、`internal/editor/editor_windows.go`（+Pane.SetSelection）；`reports/deepseek/v6/V605/`。未改 GLM 与共享 `interaction/app/main`。

## 关键接口

- 查找：`findMatches(text,query) []int`、`findStep(n,cur,forward) int`、`sqlFindOpen/Close/Append/Backspace/Next/Prev/Refresh() `、`sqlFindStatus()`；状态 `d.find`。
- 编辑器：`Pane.SetSelection(start,end)`（wParam=caret, lParam=anchor）。
- 动作 ID：`sql-find-input`、`sql-find-prev`、`sql-find-next`、`sql-find-close`（本线 addFocus 登记）。

## 需 Codex 接线的最小 diff（共享 `interaction_windows.go`）

1. `applyTextToFocus` 增：`case "sql-find-input": d.sqlFindAppend(text); return true`
2. `applyBackspaceToFocus` 增：`case "sql-find-input": d.sqlFindBackspace(); return true`
3. `dispatch` 增：
   ```go
   case "sql-find-next": d.sqlFindNext()
   case "sql-find-prev": d.sqlFindPrev()
   case "sql-find-close": d.sqlFindClose()
   ```
4. 打开查找：建议 Ctrl+F（`onKeyDown`）或工具栏入口 → `d.sqlFindOpen()`；Esc 分支加 `if d.find.open { d.sqlFindClose(); return true }`。
5. 注意：查找选区设置走 `Pane.SetSelection`，与 `CaretLineCol` 工具带刷新互不影响。

## 行为/边界

- 未接线前：查找条可绘制、处理器已单测（含渲染命中）；键盘输入不落库。编辑器 SetSelection 为新增方法，向后兼容。
- 共享输入路由（快捷键/Esc）属 Codex；本线不改 `interaction`。IME 真实设备待实机。

## 合并复验

```powershell
go build ./...; go vet ./...; go test ./...
go test -run TestV605 -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -keyboardprobe
```
