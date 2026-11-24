# D4 · 横向滚动表头与正文 · RESULT

Status: PASS

Evidence: INJECT|checks/D4-hscroll-hit.log

## 结论

- 横向滚动表头/正文命中（`paint_grid_windows.go`，本线所有权验证）：
  - **表头与正文列左偏移一致**：两者均 `r.Left+indexW-scrollX + Σwidths[前缀]`，同 index 列 left 相同 → 表头排序/正文命中对应列（`TestN30HeaderBodyColumnAlign`）。
  - **窄窗滚动夹紧**：`gridScrollLimit=max(0,totalW+indexW-viewportW)`，窄窗(600)比宽窗(1200)允许更大滚动；`gridScrollX` 夹紧到 limit（`TestN30ScrollClampNarrow`）。
  - **每会话独立**：`gridScrollX/page` 存于各会话 `view`（`TestN30ScrollPerSession`）。
- 结论：表头正文同坐标、滚动夹紧/窄窗裁剪、列顺序/页每会话独立——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成 10 列宽表。

## 已验（INJECT，`checks/D4-hscroll-hit.log`，3 PASS）

- 见上：表头正文列对齐、窄窗夹紧、每会话独立。

## 口径

- 共用 `scrollX`+`widths`；limit=max(0,totalW+indexW-viewportW)；可见列按 colRect 与视口相交裁剪；滚动/页在 `viewState`（每会话）。

## 参考（R03 宽表横向滚动）

- 参考 R03 横向滚动/列坐标；采纳：表头正文同坐标、夹紧、每会话独立。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30HeaderBodyColumnAlign|TestN30ScrollClampNarrow|TestN30ScrollPerSession' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（正确）。新增 `cmd/opstool/ui_night30_sql_hscroll_hit_windows_test.go`（3 用例）。
