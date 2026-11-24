# D16 · 横向滚动的列坐标一致性 · RESULT

Status: PASS

Evidence: INJECT|checks/D16-hscroll.log

## 结论

- 横向滚动列坐标一致性（`paint_grid_windows.go paintGridTable`，本线所有权）：
  - **表头与正文共用同一 `scrollX` 与列宽 `widths`**：表头 `colRect` 与正文 `cell` 均 `cx=r.Left+indexW-scrollX` 并按 `widths[i]` 推进 → 列坐标对齐；排序箭头按 `col.key` 独立绘制、`sortKey==col.key` 仅一列（`TestD28HSortColumnIdentity`）。
  - **`gridScrollX` 夹紧**：`gridScrollLimit = max(0, totalW+indexW-viewportW)`，`gridScrollX=min(gridScrollX,limit)`——滚到末列/缩窗夹紧、回首列归零（`TestD28HScrollClamp`）。
  - **两会话独立**：`gridScrollX` 存于各会话 `view`，互不影响（`TestD28HScrollPerSessionIndependent`）。
- 结论：表头排序与正文列对应、滚动列坐标一致、页/滚动每会话独立——基线正确，无产品缺陷（共用 scrollX/widths + per-view 状态已正确）。工具提示按可见列（colRect 与视口相交才绘制）裁剪，具备。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成 10 列宽表。

## 已验（INJECT，`checks/D16-hscroll.log`，3 PASS）

- 见上：排序列身份、滚动夹紧/回首列、每会话独立。

## 口径

- 表头/正文同 `scrollX`+`widths`；`gridScrollLimit/gridScrollX` 在 `viewState`（每会话）；排序列 `sortKey`；可见列按 colRect 与视口相交裁剪。

## 参考（R03 宽表横向滚动）

- 参考 R03 宽表列坐标/横向滚动；采纳：表头正文共坐标、滚动夹紧、每会话独立。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28HSortColumnIdentity|TestD28HScrollClamp|TestD28HScrollPerSessionIndependent' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（已正确）。新增 `cmd/opstool/ui_v28_sql_hscroll_windows_test.go`（3 用例）。
