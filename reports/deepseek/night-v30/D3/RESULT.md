# D3 · 长值、NULL 和空串布局 · RESULT

Status: PASS

Evidence: INJECT|checks/D3-longvalue.log

## 结论

- 长值/NULL/空串显示与复制一致（`result_cell_windows.go cellOriginal/rowOriginal`，本线所有权）：
  - **长中文 + 补充平面(𝕏😀)**：`cellOriginal`/`rowOriginal` 原值完整，显示与复制一致（`TestN30LongValueDisplayCopy`）。
  - **大数精确**：`12345678901234567890.123456789` 不丢位（原值为字符串，显示/复制一致）。
  - **换行**：`第一行\n第二行\n第三行` 保留（数据层完整，视觉 textLeft 裁剪）。
  - **NULL vs 空串**：NULL→`NULL` 标记（显示+复制），空串→空（`TestN30NullVsEmpty`）。
  - 同一格显示值 == 复制值（非 NULL）；`\t` 分隔整行。
- 结论：长值/数字/换行/NULL/空串显示→复制口径一致——基线正确，无产品缺陷（`cellOriginal/rowOriginal` 统一口径）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成数据。

## 已验（INJECT，`checks/D3-longvalue.log`，2 PASS）

- 见上：长值显示/复制一致、NULL≠空。

## 口径

- `cellOriginal`（NULL→marker、否则原值）、`rowOriginal`（\t 连接、NULL→marker、空串空）；长数字/中文/换行不截断数据，仅视觉裁剪。

## 参考（R05 长值布局/复制）

- 参考 R05 长值/详情/复制；采纳：原值完整、NULL≠空、显示=复制。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30LongValueDisplayCopy|TestN30NullVsEmpty' -v   # 0，2 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（口径正确）。新增 `cmd/opstool/ui_night30_sql_longvalue_windows_test.go`（2 用例）。
