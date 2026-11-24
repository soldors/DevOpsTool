# D7 · SQL 导出选择文件期间关闭 · RESULT

Status: PASS

Evidence: INJECT|checks/D7-export-close-tests.log

## 结论

- 通过既有注入入口 `exportDialogTarget` 让保存选择"停留"期间触发关闭，验证导出在关闭场景下的安全性（R03/R10）：
  - **选择期间窗口关闭**（回调内置 `d.closed=true`）→ 导出不产生孤儿/目标文件、临时文件 0（`exportCSV` 在 `if d.closed { return }` 处安全退出）。
  - **选择期间取消（返回空串）+ 新结果再导出**：旧文件 SHA 不变；切到新结果(run-2)导出新目标内容正确(`FETCH2`)、`phase=exportDone`；新导出不影响旧文件；目录除两目标外无临时/遗留文件。
- 未发现共享路由缺陷（导出在 closed/取消/新结果路径均安全）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1。合成结果快照；`exportDialogTarget` 注入（不改共享 ops_windows.go）。

## 已验（INJECT，`checks/D7-export-close-tests.log`，2 PASS）

- `TestD7CloseDuringChoosingNoOrphan`：选择期间 `d.closed=true` → 无目标文件、目录 0 文件（无孤儿/临时）。
- `TestD7CancelThenNewExportCorrect`：取消→旧 SHA 不变、phase=canceled；新结果(run-2)导出→内容 `FETCH2`、phase=done、旧文件不变、仅两目标文件无临时。

## 保留 / 引用前序 + 本轮新增

- 复用 night-v9/v14 导出管道与 `exportDialogTarget` 注入。**本轮新增**：覆盖“选择期间关闭/取消后新结果导出”边界，核对 RunID(run-1→run-2)、旧/新文件哈希、临时计数。

## 预期 vs 实际

- 预期：注入使保存选择停留，模拟取消/关闭当前会话，再恢复导出新结果；检查旧选址和迟到事件对应用与磁盘影响；选择前后 RunID/终态/新旧文件哈希/临时文件计数。
- 实际：关闭无孤儿、取消保旧、新导出正确、临时 0、RunID 更新 全部成立（INJECT）。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD7CloseDuringChoosingNoOrphan|TestD7CancelThenNewExportCorrect' -v   # 0，2 PASS
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v19_sql_exportclose_windows_test.go`（2 用例）。无产品源码改动、无共享改动。
