# V705 · INTEGRATION（Scintilla 查找选区、键盘和中文 IME）

## 包起止与范围

- start：`v7-V705-start` = `39e9381`；end：`v7-V705-end`
- 新增 `cmd/opstool/ui_v7_sql_find_windows.go(+_test)`；改 `cmd/opstool/ui_v6_sql_find_windows.go`（选区保存/恢复）、`cmd/opstool/native_windows.go`（+findSavedSel/findHadUserSel 字段）；`reports/deepseek/v7/V705/`。

## 关键接口

- 纯函数：`selectionAfterFindClose(hadUserSel, saved) ([2]int,bool)`、`runUsesUserSelection(findActive, findSel, userSel) (int,int,bool)`、`utf8RangeValid(text, start, end) bool`。
- 既有（v6）：`findMatches(text,query) [][]int`、`findStep`、`sqlFindOpen/Close/Append/Backspace/Next/Prev/Refresh`、`sqlFindStatus`。

## 需 Codex 接线的最小 diff（共享 `interaction_windows.go`，v6 已列，本包复核）

1. `applyTextToFocus` 增：`case "sql-find-input": d.sqlFindAppend(text); return true`
2. `applyBackspaceToFocus` 增：`case "sql-find-input": d.sqlFindBackspace(); return true`
3. `dispatch` 增：`sql-find-next→sqlFindNext`、`sql-find-prev→sqlFindPrev`、`sql-find-close→sqlFindClose`
4. Ctrl+F → `d.sqlFindOpen()`；Esc 分支 `if d.find.open { d.sqlFindClose(); return true }`
5. 执行一致性：`runCurrent` 已 `clearFindSelection()`，查找高亮不会成为执行片段（本节无新增）。

## 兼容边界

- 选区/光标经 `Pane.SetSelection`（end=caret, anchor=start）；`clearFindSelection` 避免把高亮当显式选区。`runCurrent` 的 `clearFindSelection` 保证运行不受高亮影响。IME 桥（`ime_windows.go`）未改。

## 复验顺序

```powershell
go build ./...; go vet ./...; go test ./...
go test -run 'TestV705|TestD52|TestFollowupCopy' -v
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -keyboardprobe
```

## 待 Codex / 待实机

- Codex：接线查找条键盘路由（上述 1–4）。
- 待实机：真实中文 IME 组合/候选窗（D490）、Win7 输入法、屏幕阅读器。
