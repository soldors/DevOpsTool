# D28 · 列详情长值与布局 · RESULT

Status: PASS

Evidence: INJECT|checks/D28-detail.log

## 结论

- 列详情数据/复制契约（`paint_inspector_windows.go` 用 `cellOriginal` 渲染，`result_cell_windows.go rowOriginal` 复制，本线所有权）：
  - **长列名/长值原值完整**：`cellOriginal` 返回完整原值（含中文/补充平面 𝕏😀/跨行 `\n第二行`），视觉层 `textLeft` 按框宽裁剪但不改数据（`TestD28DetailValues`）。
  - **NULL 显式**：详情 NULL 显示 `NULL`、空串显示空（`TestD28DetailValues`）。
  - **长订单号完整**：`ORD-2026-…000123456789` 不截断（数据层）。
  - **复制整行原值**：`rowOriginal` 以 `\t` 连接、NULL→NULL、长值/列名不影响（`TestD28DetailCopyRow`）。
  - **仅展示现有列**：详情列集合 = `s.result.columns`，无越权字段（脱敏/日志边界由显示字段集合约束）（`TestD28DetailOnlyAllowedColumns`）。
- 结论：详情长值/空/NULL/长列名/复制/可展示字段边界正确（数据契约层）；视觉换行/省略为 textLeft 裁剪（框内），实际像素渲染可用 D14 三 DPI 截图对照，未见稳定缺字/溢出缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成宽详情数据。

## 已验（INJECT，`checks/D28-detail.log`，3 PASS）

- 见上：长值完整/NULL/长单号、复制整行、仅展示现有列。

## 口径

- 详情逐列 `cellOriginal`（NULL→marker、否则原值）；复制 `rowOriginal`（\t 连接、NULL→marker、空串空）；展示列集合限定 `s.result.columns`（无额外敏感字段）。

## 参考（R05 结果详情/复制）

- 参考 R05 详情/原值复制；采纳：原值完整、NULL≠空、复制整行、限定展示字段。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28DetailValues|TestD28DetailCopyRow|TestD28DetailOnlyAllowedColumns' -v   # 0，3 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（详情/复制正确）。新增 `cmd/opstool/ui_v28_sql_detail_layout_windows_test.go`（3 用例）。
