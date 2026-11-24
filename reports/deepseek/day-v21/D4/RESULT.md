# D4 · SQL 原生另存为和焦点闭环 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D4-export-focus-pipeline.log
Evidence: LOOPBACK|checks/D4-loopback-csv.log
Evidence: LOCAL|shots/D4-export-anchor.png

## 结论

- 窗口与保存焦点闭环的**管道/文件/关闭安全性**以 INJECT 实测 PASS：取消→旧文件逐字节保留、焦点索引不变、无临时；覆盖→目标 SHA 变化+BOM；选择期间关闭→无孤儿；取消后新结果导出正确且不动旧文件。真库结果→CSV 往返 LOOPBACK PASS。结果页导出锚点 LOCAL 截图。
- **原生模态另存为对话框前台交互（测试 PID/owner 走取消/拒绝覆盖/确认保存 + 真实焦点回到导出源）需独占授权前台**；本会话桌面共用、无独占授予 → 该原生步骤 **PARTIAL**（仅窗口呈现/焦点/文件结果层，未含前台实拍）。
- **范围隔离**：本项仅验证窗口与保存焦点及文件结果；**结果排序、导出服务、CSV 行序、SQL 定位归仍在执行的 Core**（`internal/core/export`/`result`/`sqltext`），本线未改动/未越界验证。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环；合成数据。桌面共用、无独占前台。

## 已验（INJECT，`checks/D4-export-focus-pipeline.log`，4 PASS）

- `TestD18SaveCancelKeepsOldFileAndFocus`（取消保旧+焦点不变+无临时）、`TestD18SaveOverwriteChangesSha`（覆盖 SHA 变化+BOM）、`TestD7CloseDuringChoosingNoOrphan`（选择期关闭无孤儿）、`TestD7CancelThenNewExportCorrect`（取消后新导出正确、旧不变）。

## 真实真库（LOOPBACK，`checks/D4-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（7.70s）。

## 保留 / 引用前序 + 本轮新增

- 复用 v14/v18/v20 导出管道与回环（窗口/焦点/文件层）。**本轮新增**：day-v21 基线重跑 4 用例 + 回环 + 导出锚点截图；明确与 Core 导出/排序/定位隔离（不改 Core）。

## 预期 vs 实际 / 缺什么

- 预期：独占前台用正常导出入口验证取消/拒绝覆盖/确认保存，真实焦点回导出源；对话框打开时关窗或切结果归属不重复执行/无孤儿。
- 实际：管道/文件/关闭安全/回环 已验（INJECT+LOOPBACK+LOCAL）；**原生前台焦点闭环实拍未取得**。
- 缺/补测：**独占授权前台**（确认测试 PID/对话框 owner）：点导出→取消→拒绝→确认，核焦点回导出按钮与文件哈希；对话框打开时关窗验证无孤儿/不重复执行。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD18SaveCancelKeepsOldFileAndFocus|TestD18SaveOverwriteChangesSha|TestD7CloseDuringChoosingNoOrphan|TestD7CancelThenNewExportCorrect' -v   # 0，4 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v   # 0，PASS(7.70s)
```

## 源码改动（本线所有权）

- 无产品源码改动（复用既有 test）。证据：`checks/D4-export-focus-pipeline.log`、`checks/D4-loopback-csv.log`、`shots/D4-export-anchor.png`。
