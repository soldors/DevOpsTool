# D27 · 筛选输入边界 · RESULT

Status: PASS

Evidence: INJECT|checks/D27-filter.log

## 结论

- 结果筛选边界（`paint_grid_windows.go visibleRowOrder` filter 逻辑，本线所有权）：
  - **空 filter** → 全部行（`TestD27EmptyFilterAll`）。
  - **长中文 / 补充平面**（𝕏😀）→ 正确匹配（大小写不敏感 substring）（`TestD27CJKSupplementaryFilter`）。
  - **NULL / 空串不误匹配**：非空 filter 下 NULL(文本空)/空串行不命中（`TestD27NullEmptyNotMatched`）。
  - **清除 filter** → 恢复全部（含先前被筛除行）（`TestD27ClearRestores`）。
  - **选中被筛除**：可见顺序不含该行时 selected 越界，由 UI 上下键/复制夹紧/拒绝（`TestD27SelectedOutOfOrder` 记录语义）。
- 结论：空白/中文/补充平面/NULL/空串 筛选与清除行为正确、选中越界语义由 UI 处理——无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成结果。

## 已验（INJECT，`checks/D27-filter.log`，5 PASS）

- 见上：空/中文/补充平面/Null-empty/清除/越界语义。

## 口径

- filter：`strings.ToLower(TrimSpace)`, 行内任一列 `strings.Contains(lower(cellText), filter)`；NULL 文本空 → 不匹配非空 filter；清除=空串→全部。选中越界由 `onResultRowKey`/复制入口 `selected>=len(order)` 拒绝。

## 参考（R03 筛选）

- 参考 R03 筛选边界；采纳：大小写不敏感 substring、NULL/空不误匹配、清除恢复。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD27EmptyFilterAll|TestD27CJKSupplementaryFilter|TestD27NullEmptyNotMatched|TestD27ClearRestores|TestD27SelectedOutOfOrder' -v   # 0，5 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（筛选正确）。新增 `cmd/opstool/ui_v28_sql_filterboundary_windows_test.go`（5 用例）。
