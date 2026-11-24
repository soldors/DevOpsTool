# D6 · SQL 历史详情记录身份 · RESULT

Status: PASS

Evidence: INJECT|checks/D6-history-identity.log

## 结论

- 历史详情**记录身份**（`ui_v16_sql_historydetail_windows.go`，本线所有权）验证正确：
  - `sqlHistoryOpenByIndex` 用**绘制帧快照 `paintedRows`** 定位（非当前 history 数组索引），打开值为历史记录，**前插新记录 + 重绘帧后详情仍为原记录**（`TestD28HistInsertKeepsDetail`）。
  - **同名替换**底层数组：详情为值拷贝，不变（`TestD28HistSameNameReplaceKeeps`）。
  - **关闭回焦**：`restoreSQLHistoryFocus` 按结构相等匹配原 `sql-histrow` 行 → 焦点回原行；原记录离开可见列表（paintedRows 不含 detail）→ **回退历史标签 restab=2**（`TestD28HistCloseRestoreFocus`）。
  - **四状态**（成功/空/失败/取消）各一条：打开显示该记录只读摘要、无语句正文（`TestD28HistStatusesSummaries`）。
- 结论：记录身份/迟到插入/同名替换/关闭回焦均正确，无产品缺陷（现有 `paintedRows` 帧快照 + 结构相等回焦机制已覆盖）。真实绘制的鼠标/键盘打开与详情脱敏摘要由既有 paintSQLHistoryDetail（只读元数据）提供，本项以帧/状态模型级断言 + 既有绘制路径复核。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成历史记录（4 状态）。

## 已验（INJECT，`checks/D6-history-identity.log`，4 PASS）

- 见上：插入保详情、同名替换保、关闭回焦/回退、四状态摘要。

## 口径

- 打开：`sqlHistoryOpenByIndex(i)` 取 `paintedRows[i]`（帧快照身份）；详情 `historyEntry` 值拷贝。关闭：`restoreSQLHistoryFocus` 遍历焦点链匹配 `paintedRows[idx]==detail` 结构相等，否则 fallback `restab(2)`。

## 参考（R01/R03 记录身份）

- 参考记录身份与回焦；采纳：帧快照定位 + 结构相等回焦 + 缺失回退标签。实际采用点：`cmd/opstool/ui_v16_sql_historydetail_windows.go`（sqlHistoryOpenByIndex/restoreSQLHistoryFocus）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD28HistInsertKeepsDetail|TestD28HistSameNameReplaceKeeps|TestD28HistCloseRestoreFocus|TestD28HistStatusesSummaries' -v   # 0，4 PASS
```

## 源码改动（本线所有权）

- 无产品源码改动（记录身份机制正确）。新增 `cmd/opstool/ui_v28_sql_history_identity_windows_test.go`（4 用例）。
