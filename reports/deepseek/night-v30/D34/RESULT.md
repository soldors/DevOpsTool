# D34 · 结果历史行溢出 · RESULT

Status: PASS

Evidence: INJECT|checks/D34-histoverflow.log

## 结论

- 结果历史行溢出（`ui_v16_sql_historydetail_windows.go`，本线所有权）：
  - 多条长结果历史：**长标题在数据层完整保留**（视觉省略）。
  - 打开详情 `sqlHistoryOpenByIndex` 用帧快照身份；**关闭回焦原行**（`restoreSQLHistoryFocus` 结构相等匹配 `sql-histrow` 命中），记录离可见列表回退 `restab(2)`（`TestN30HistoryOverflow`）。
- 结论：长历史行省略/展开/详情关闭回焦正确——基线正确，无产品缺陷。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成历史。

## 已验（INJECT，`checks/D34-histoverflow.log`）

- 长标题保留、详情打开、关闭回焦原行。

## 参考（R05 历史详情）

- 参考 R05 历史行/详情回焦；采纳：帧快照身份、关闭回原行/回退标签。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30HistoryOverflow' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_histoverflow_windows_test.go`（1 用例）。
