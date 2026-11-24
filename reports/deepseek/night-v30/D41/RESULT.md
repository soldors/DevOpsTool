# D41 · 剪贴板失败与重新复制 · RESULT

Status: PASS

Evidence: INJECT|checks/D41-clipfail.log

## 结论

- 剪贴板失败与重试（`ui_followup_sql_rowcopy_windows.go copyResultRowAction` + 注入 `clipboardWriter`，本线所有权）：
  - **注入失败**：`copyResultRowAction` 返回 false、给出失败 toast、不崩溃，窗口可继续操作（`TestN30ClipboardFailRetry`）。
  - **恢复后**：仅复制**当前选中行**（行二）一次、内容正确（writes=1）。
- 结论：失败反馈准确、恢复后只复制当前选中行一次——基线正确，无产品缺陷（失败路径既有 toast）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；注入剪贴板。

## 已验（INJECT，`checks/D41-clipfail.log`）

- 失败返回 false、恢复后复制当前行一次。

## 参考（R05 复制/失败）

- 参考 R05 复制失败反馈；采纳：失败 toast、恢复后仅当前行。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30ClipboardFailRetry' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_clipfail_windows_test.go`（1 用例）。
