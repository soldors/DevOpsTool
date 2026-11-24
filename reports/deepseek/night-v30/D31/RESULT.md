# D31 · 搜索框清空后焦点 · RESULT

Status: PASS

Evidence: INJECT|checks/D31-searchclear.log

## 结论

- 搜索/筛选清空后焦点归属（`ui_v6_sql_objactions_windows.go sqlObjSearchClear` + `interaction_windows.go` filter/backspace，本线所有权）：
  - **资源树搜索清除**：`sqlObjSearchClear` 置 `sidebarFilter=""`、scroll=0、invalidate；焦点仍在 `sql-obj-search` 输入，不触发其他控件（`TestN30SearchClearKeepsFocus`）。
  - **结果筛选清空**：filter 清空、焦点仍在 `filter` 输入（`TestN30FilterClearKeepsFocus`）。
  - 空态恢复全部（filter 空→全量，D27 已验）。
- 结论：清空回原输入、不误触发其他控件——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；默认 GDI。

## 已验（INJECT，`checks/D31-searchclear.log`，2 PASS）

- 见上：搜索清空保焦点、筛选清空保焦点。

## 口径

- 清除清 filter 字符串并保留 focusIndex 指向输入控件；输入路由按焦点 action kind（sql-obj-search/filter）。

## 参考（R05 输入焦点）

- 参考 R05 输入框清空/焦点；采纳：清空回原输入、不误触发。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30SearchClearKeepsFocus|TestN30FilterClearKeepsFocus' -v   # 0，2 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（正确）。新增 `cmd/opstool/ui_night30_sql_searchclear_windows_test.go`（2 用例）。
