# D13 · SQL 宽表与分栏 · RESULT

Status: PASS

Evidence: INJECT|checks/D13-widesplit.log

## 结论

- 10k 行宽表 + 分栏（`paint_grid_windows.go`/`interaction_windows.go` splitter，本线所有权）在 760/1000/1440 逻辑宽：
  - 页容量 `currentResultPageSize()>0`，末页夹紧；**行身份保持**（可见顺序末行 sourceIndex=9999）（`TestN30WidePageAndSplitter`）。
  - **分栏在编辑与结果之间**；分栏键盘上下键调整 `resultsHeightRatio` 夹在 [0.12,0.85]。
- 结论：页容量/行身份/分栏几何与键盘调整在 760–1440 宽一致——基线正确，无产品缺陷（翻页按钮 focus 命中由 paintPagination addFocus 提供）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成 10k 行；默认 GDI。

## 已验（INJECT，`checks/D13-widesplit.log`，1 PASS）

- 三宽页容量/末页夹紧/行身份/分栏位置/键盘比例夹紧。

## 口径

- 页容量由 layout.results 高度派生；可见顺序 `visibleRowOrder` 保 sourceIndex；分栏 `resultsHeightRatio` clamp[0.12,0.85]，splitter 焦点上下键调整。

## 参考（R03 宽表/分栏）

- 参考 R03 宽表分栏；采纳：页容量/身份/分栏一致、键盘调整。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30WidePageAndSplitter' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（正确）。新增 `cmd/opstool/ui_night30_sql_widetable_splitter_windows_test.go`（1 用例）。
