# D24 · 消息与历史详情匿名样本 · RESULT

Status: PASS

Evidence: INJECT|checks/D24-histanon.log

## 结论

- 历史详情匿名样本（`ui_v16_sql_historydetail_windows.go`，本线所有权）：
  - 四种终态（成功/空/失败/取消）+ 同名执行：历史条目为**脱敏摘要**（title/status/detail），**长消息在数据层完整保留**（`testN30HistoryAnon`）。
  - 打开详情（帧快照身份）→ 长消息详情完整；**前插新记录**后已打开详情值不变。
  - **关闭回焦**：`restoreSQLHistoryFocus` 匹配原行（`sql-histrow`）命中，否则回退 `restab(2)`。
- 结论：脱敏摘要、长消息、前插保详情、关闭回焦正确——基线正确，无产品缺陷（详情显示字段受既有脱敏摘要约束）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；合成历史。

## 已验（INJECT，`checks/D24-histanon.log`，1 PASS）

- 四终态+长消息保留、前插保详情、关闭回原行。

## 参考（R05 历史/脱敏）

- 参考 R05 历史详情脱敏；采纳：脱敏摘要、长消息完整、前插保详情、关闭回焦。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestN30HistoryAnon' -v   # 0，PASS
```

## 源码改动（本线所有权）

- 无产品源码改动。新增 `cmd/opstool/ui_night30_sql_histanon_windows_test.go`（1 用例）。
