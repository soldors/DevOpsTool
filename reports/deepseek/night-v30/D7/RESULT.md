# D7 · 查找选区在文档编辑后的失效 · RESULT

Status: PASS

Evidence: INJECT|checks/D7-findedit.log

## 结论

- 查找选区在编辑后的失效（`ui_v6_sql_find_windows.go findHighlightPane/restoreFindView/finishSQLFind`，本线所有权）：
  - **编辑文档后关闭**：`findHighlightPane` 因 `GetText()!=find.document` 返回 nil → 不恢复 → **不覆盖用户新光标/选区**（`TestN30FindEditKeepsUser`）。
  - **未改(文档==originalText)且选区仍为高亮**：恢复 `originalSel`（3,7）——恢复原光标**适用条件**成立于才恢复（`TestN30FindUndoRestores`）。
  - **越界夹紧**：文档缩短后关闭不越界/不 panic（`TestN30FindShrinkBounds`）。
- 结论：临时高亮失效判定、恢复原光标条件、越界夹紧正确——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；默认 GDI。

## 已验（INJECT，`checks/D7-findedit.log`，3 PASS）

- 见上：编辑保用户、未改恢复原光标、缩短越界安全。

## 口径

- `findHighlightPane` 有效 = `pane==find.pane && SelectionEndpoints()==find.selection && GetText()==find.document`；`restoreFindView` 仅当 `document==originalText && utf8RangeValid(originalSel)` 恢复 originalSel，否则把光标移到高亮末端；`SetFirstVisibleLine(top)`。

## 参考（R05 查找/编辑）

- 参考 R05 查找/编辑失效；采纳：三重校验、恢复条件、越界安全。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30FindEditKeepsUser|TestN30FindUndoRestores|TestN30FindShrinkBounds' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（机制正确）。新增 `cmd/opstool/ui_night30_sql_findedit_windows_test.go`（3 用例）。
