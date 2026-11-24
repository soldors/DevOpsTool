# D26 · 高精度与时间列排序联验 · RESULT

Status: PASS

Evidence: INJECT|checks/D26-sortprecision.log

## 结论

- 表头排序经 `visibleRowOrder`（`paint_grid_windows.go`）从 `sortKey` 发起，`res.raw != nil` 时委托 **Core 冻结契约** `coreview.CompareCells(...,TypeName)`：
  - **数值/精确小数**（int8/numeric）：数值比较（9<10），原值不变（`TestD26NumericSort`）。
  - **带时区时间**（timestamptz）：按实际时刻（09:00<10:00），不可解析值最大、NULL 最小（`TestD26TimeAndNullSort`）。
  - **相同键稳定**：`sort.SliceStable` 保持原始相对顺序（`TestD26StableEqual`）。
- 结论：UI 排序正确委托 Core 契约、原值不变；UI 层无排序缺陷（绑定列类型，Core 负责比较）。

## 跨线发现（交 Codex · Core day-v27）

- **`bigint` 类型名未被 `isNumericType` 识别**：`internal/core/result/view.go isNumericType` 用 `HasPrefix(typeName,"int")`，而 PostgreSQL `bigint` 以 "big" 开头 → **不判为数值**，退化为文本比较：`"10" < "9"` 成立 → 大整数按字典序错误排序。
  - 最小复现：`CompareCells({Text:"10"},{Text:"9"},"bigint")` 期望 <0（数值），实测 >0（文本）。
  - 最小建议：`isNumericType` 增加 `typeName=="bigint"`（或 `HasPrefix(typeName,"big")` 仅含 bigint/bigserial；注意避免误判非数值 "big*"）。**本线不改 Core**，交 Codex。
  - 规避：驱动上报 TypeName 用 `int8` 时正确（本项 PASS 用 int8）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；核心快照 raw 列类型构造（合成）。

## 已验（INJECT，`checks/D26-sortprecision.log`，3 PASS）

- int8/numeric 数值、timestamptz 时刻+不可解析+NULL、text 稳定。

## 参考（R03 排序）

- 参考 R03 排序契约；采纳：UI 委托 Core CompareCells、绑定类型、稳定排序。实际采用点：`paint_grid_windows.go visibleRowOrder/displayNumericCell`。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD26NumericSort|TestD26TimeAndNullSort|TestD26StableEqual' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（UI 排序正确；Core 比较归 Core）。新增 `cmd/opstool/ui_v28_sql_sortprecision_windows_test.go`（3 用例）。
