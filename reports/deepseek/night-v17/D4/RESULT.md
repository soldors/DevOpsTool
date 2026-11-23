# D4 · 横向滚动后的表头和网格命中 · RESULT

Status: PASS

Evidence: INJECT|checks/D4-hscroll-hit-test.log

## 结论

- 在内存 DC（CreateCompatibleDC + 与 DC 兼容位图，可在无屏幕会话测文字）上，用紧凑窗绘制 20 列宽表，把**横向滚动推到右端**后实测 PASS：
  - `gridScrollLimit > 0`（宽表可横滚）；`scrollX` 夹到上限，内容推到右端。
  - **右端滚入的高序号列（c10+）标题仍登记 `sort` 命中**，命中矩形落在网格可见区内（不越界/不错位）。
  - **鼠标在可见区点击该高序号列标题中心**，`hits.at` 命中该列 `sort` 动作且 col.key 一致（滚出首屏的列仍可点、鼠标命中与列 ID 对齐）。
  - 用该高序号列排序后 `visibleRowOrder` 顺序与列值一致（排序标记→表头→网格数据对齐一致）。
- 键盘与鼠标命中分离：`sort` 头为鼠标 `hits.add`（非键盘焦点链），数据行 `row` 命中独立；二者 rect 不重叠（列头在 header 区，行在 body 区）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1；内存 GDI DC（`CreateCompatibleDC(0)` 可用，`CreateCompatibleBitmap(dc)` 提供位图）用于文字测量与命中注册。合成 20 列宽表数据。

## 已验（INJECT，`checks/D4-hscroll-hit-test.log`，PASS）

- 20 列 × 30 行宽表，紧凑 1000×720 布局，result body `{Left:220,Top:422,Right:987,Bottom:679}`；首帧 `gridScrollLimit>0`。
- 右端帧：收集 `sort` 命中，至少一个 `c10+` 列命中矩形 `[body.Left,body.Right]` 内；其中心 `hits.at` 返回同 `col.key` 的 `sort` 动作。
- 按 `c15` 升序 `visibleRowOrder` 非递减（表头排序→网格对齐一致）。

## 保留 / DevTools 适配（R03）

- 参考 DevTools R03。
- 本线落点：`paint_grid_windows.go` 表头绘制 `alignRight := col.typ==colNumber`、`colRect.Left/Right = max/min(~, r.Left/r.Right)` 裁剪到可见区后 `d.hits.add(colRect, act("sort", col.key,0))`；`gridScrollLimit = max(0, totalW+indexW-(r.Right-r.Left))`、`gridScrollX = min(gridScrollX, gridScrollLimit)`；`visibleRowOrder`（按 col.key 排序/SliceStable）。

## 预期 vs 实际

- 预期：紧凑窗宽表推到右端，点已滚出首屏的可见列标题，校验排序标记/表头/单元格对齐，隔离键盘与鼠标命中。
- 实际：右端高序号列标题 sort 命中 + 鼠标中心命中 + 排序顺序一致 全部成立（内存 DC 实测）。普通宽表/分页测试见前序（v14/v16）已覆盖，按任务单直接引用。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD4HScrollHeaderHit' -v   # exit 0，PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v17_sql_hscrollhit_windows_test.go`（1 用例，内存 DC 实测）。无产品源码改动、无共享改动。
