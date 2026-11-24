# D5 · 宽表 CSV 原子提交 · RESULT

Status: PASS

Evidence: INJECT|checks/D5-csv-atomic-tests.log

## 结论

- 驱动共享 `writeCSV`（`ops_windows.go`，**未改**；临时文件→Sync→`MoveFileEx(REPLACE_EXISTING|WRITE_THROUGH)` 原子提交），用真实临时文件验证宽表 CSV 原子提交时序：一万行快照成功写入、写入中取消不发提交且旧目标不变、目标被独占锁占用致提交失败时旧文件逐字节保留、释放后重试成功。属 INJECT（真实文件 IO，合成数据，10k 行）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；Go go1.26.1。

## 关键结果（`checks/D5-csv-atomic-tests.log`，3 PASS）

- `TestD5WideTableRealFile`：10000 行（含 `中文,值"x` 引号逗号转义、`=SUM(A1)` 公式前置 `'`）写入成功；目标非空；**临时文件计数 0**。
- `TestD5MidWriteCancelLeavesOldAndNoTemp`：context 取消 → 返回错误、**旧目标 SHA 不变**、临时文件 0。
- `TestD5CommitFailureLockedTargetKeepsOldAndRetries`：用 `CreateFile` 独占(share=0) 锁住目标 → `MoveFileEx` 提交失败、**旧目标 SHA 不变**、临时 0；释放句柄后重试 → 成功且 SHA 改变、临时 0。

## 行序 / 编码 / 目标哈希 / 临时计数

- 行序：按冻结快照 `rows` 顺序写出；编码：UTF-8 BOM(`EF BB BF`) + `\r\n` 行结束；公式防护：`= + - @` 前置 `'`。
- 目标哈希：成功前后 SHA256 不同；失败/取消前后 SHA256 相同（逐字节保留）。
- 临时文件：成功、取消、失败、重试后均 **0** 残留（`writeCSV` defer Remove 保证）。

## 预期 vs 实际

- 预期：提交原子、失败/取消保旧文件、无临时残留、可重试。实际：全部满足。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD5WideTableRealFile|TestD5MidWriteCancelLeavesOldAndNoTemp|TestD5CommitFailureLockedTargetKeepsOldAndRetries' -v   # exit 0，3 PASS
```

## 源码改动

- 仅新增 owned 测试 `cmd/opstool/ui_v14_sql_csvatomic_windows_test.go`（3 用例）；不改产品行为、不改共享 `writeCSV`。无共享 diff 需交 Codex。

## 备注

- 真实原生另存为对话框中的“写入中取消/提交失败”交互仍需独占前台（归 D1/FINAL 缺项）；本项以真实临时文件+锁的可控时序为独立实证。
