# D5 · SQL 导出真实对话框与关闭回焦 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D5-export-pipeline-tests.log
Evidence: LOOPBACK|checks/D5-loopback-csv.log
Evidence: LOCAL|shots/D5-export-anchor.png

## 结论

- 导出管道（对话框返回→写文件/取消/覆盖/关闭期安全）与文件结果以 INJECT 实测 PASS：**取消**旧文件逐字节保留无临时；**覆盖**目标 SHA 变化+BOM；**选择期间关闭**无孤儿、**取消后新结果导出**正确且不影响旧文件。真库结果→CSV 往返 LOOPBACK PASS。结果页导出锚点 LOCAL 截图。
- **真实 Win32 另存为模态对话框前台交互（测试 PID/HWND 走导出→取消/拒绝/同意覆盖+回焦实拍）需独占授权桌面**；本会话桌面为共用（无独占授予），按约定不改动真实桌面 → 该原生步骤 **PARTIAL**（底层管道/回环 PASS 与原生前台分开记）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环；合成数据。桌面共用、无独占授权。

## 已验（INJECT，`checks/D5-export-pipeline-tests.log`，4 PASS）

- 取消保旧文件+SHA 不变+焦点索引不变；覆盖 SHA 变化+BOM+exportDone；选择期关闭无孤儿/临时 0；取消后新结果(run-2)导出正确、旧文件不变。

## 真实真库（LOOPBACK，`checks/D5-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（7.15s）：真库结果→CSV 往返。

## 保留 / 引用前序 + 本轮新增

- 复用 v14/v18/v19 导出管道与回环。**本轮新增**：day-v20 基线重跑 4 用例 + 回环 + 导出锚点截图（未回归）。

## 预期 vs 实际 / 缺什么 / 补测

- 预期：独占桌面用测试 PID/HWND 走 SQL 导出、取消/拒绝/同意覆盖；文件哈希 + 目标是否创建核对；证明对话框与焦点属本次测试进程。
- 实际：底层管道/哈希/回环已验证（INJECT+LOOPBACK+LOCAL）；**原生前台对话框与回焦实拍未取得（缺独占桌面）**。
- 缺/补测：**独占授权桌面**（先确认测试 PID/HWND）：点导出截图 GetSaveFileName、拒绝/同意覆盖读回 SHA、Esc 关闭核焦点回导出按钮；附窗口/句柄日志。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD18SaveCancelKeepsOldFileAndFocus|TestD18SaveOverwriteChangesSha|TestD7CloseDuringChoosingNoOrphan|TestD7CancelThenNewExportCorrect' -v   # 0，4 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v   # 0，PASS(7.15s)
```

## 源码改动（本线所有权）

- 无产品源码改动（复用既有 test）。证据：`checks/D5-export-pipeline-tests.log`、`checks/D5-loopback-csv.log`、`shots/D5-export-anchor.png`。
