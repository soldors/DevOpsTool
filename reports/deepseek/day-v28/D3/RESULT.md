# D3 · 宽表翻页与布局变化 · RESULT

Status: PASS

Evidence: INJECT|checks/D3-widepage.log

## 结论

- 10000 行宽表验证页大小/页号夹紧与键盘跨页（`paint_grid_windows.go` 页大小重算 + `result_cell_windows.go onResultRowKey`，本线所有权）：
  - **布局变化页夹紧**：常规 1440×900 perPage=6、紧凑 760×560 perPage=3；paintGrid 逻辑 `start=(page-1)*old; page=start/perPage+1; clamp[1,pages]` 复算——最后页(1667)在缩窗后夹紧到 3333/3334 合法范围（不越界）。
  - **键盘跨页**：连续 Down 跨过一页边界（selected 7 / page 2），选中记录按**原始行身份 sourceIndex=7**（`visibleRowOrder` 稳定）保留。
- 结论：页大小随布局变化一致、页号夹紧、键盘翻页与选中身份保持——基线正确（paintGrid 已含 `gridPageSize` 变更重算），本项交付定向回归，无产品缺陷。
- **旧按下动作在新页释放失效**：由结果行 `resultRow{snapshot,sessionID,sourceIndex}` + 页号校验（D2）覆盖，翻页后旧行 sourceIndex 与当前页 order 不符即失效。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成 10000 行宽表；默认 GDI。

## 已验（INJECT，`checks/D3-widepage.log`，2 PASS）

- `TestD28WidePageClampOnResize`（perPage 6→3，页夹紧 1667→3333/3334）、`TestD28KeyboardCrossPage`（selected=7 page=2 sourceIndex=7）。

## 口径

- 页大小 `currentResultPageSize()` 由 layout.results 高度派生；paintGrid 在 `gridPageSize` 变化且 page>1 时 `start/perPage+1` 重算并 clamp。选中行由 `visibleRowOrder` + sourceIndex 身份保持。

## 参考（R03 行导航/可见索引）

- 参考 R03 可见行/翻页；采纳：页大小重算夹紧、键盘跨页身份保持。实际采用点：`paint_grid_windows.go`（gridPageSize 重算/夹紧）、`result_cell_windows.go`（onResultRowKey page 更新）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28WidePageClampOnResize|TestD28KeyboardCrossPage' -v   # 0，2 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（页夹紧/键盘翻页已正确）。新增 `cmd/opstool/ui_v28_sql_widetable_page_windows_test.go`（2 用例）。
