# D9 · 查找命中在文档编辑后的有效性 · RESULT

Status: PASS

Evidence: INJECT|checks/D9-find-edit.log

## 结论

- 查找命中在编辑后的有效性（`ui_v6_sql_find_windows.go findHighlightPane/finishSQLFind`，本线所有权）：
  - **编辑文档后（高亮失效）关闭查找**：`findHighlightPane` 因 `pane.GetText()!=find.document` 返回 nil → `clearFindSelection` no-op → **不覆盖用户新光标/选区**（`TestD28FindEditThenCloseKeepsUser`）。
  - **高亮≠用户主动选区**：用户改选其它区间 → 选区端点 ≠ `find.selection` → 关闭不清除用户选区（`TestD28FindActiveSelectionNotCleared`）。
  - **UTF-8 字节边界**：中文高亮后文档缩短，关闭查找不越界（光标夹在合法边界、不 panic）（`TestD28FindUTF8Bounds`）。
- 结论：临时高亮与主动选区区分、编辑后旧高亮失效、用户编辑后的光标不被覆盖——基线正确，无产品缺陷（`findHighlightPane` 的 pane+选区+文档三重校验已覆盖）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；真实嵌入式 Scintilla；默认 GDI。

## 已验（INJECT，`checks/D9-find-edit.log`，3 PASS）

- 见上：编辑后保用户、主动选区不清、UTF-8 边界。

## 口径

- 高亮有效性 = `pane==find.pane && SelectionEndpoints()==find.selection && GetText()==find.document`；任一不符（编辑/改选/换标签）→ 高亮失效，关闭不恢复、不覆盖用户状态。

## 参考（R05 编辑器/查找）

- 参考 R05 查找/编辑；采纳：三重校验区分临时高亮与主动选区、编辑后失效、边界安全。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28FindEditThenCloseKeepsUser|TestD28FindActiveSelectionNotCleared|TestD28FindUTF8Bounds' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（机制正确）。新增 `cmd/opstool/ui_v28_sql_find_edit_windows_test.go`（3 用例）。
