# D3 · SQL 原生另存为与回焦 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D3-export-pipeline-tests.log
Evidence: LOOPBACK|checks/D3-loopback-csv.log
Evidence: LOCAL|shots/D3-export-anchor.png

## 结论

- 导出管道（对话框返回→写文件/取消/覆盖）与文件语义以 INJECT 实测 PASS：**取消**（对话框返回空串）→旧文件逐字节保留、无临时残留、`phase=exportCanceled`、焦点索引不变；**同意覆盖**→目标 SHA256 改变、BOM 起始、`phase=exportDone`。真库结果→CSV 往返 LOOPBACK PASS。结果页导出锚点 LOCAL 截图确认。
- **真实 Win32 另存为模态对话框前台交互（点导出→GetSaveFileName→实做取消/拒绝/同意/键盘关闭+回焦实拍）需独占授权前台**；本会话无独占授权前台（共用桌面，仅做回环/注入），故该前景交互 **PARTIAL**（与已通过的底层导出回归区分：底层管道 PASS，原生模态前台未做）。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch 64；Go go1.26.1；嵌入式 PG16 回环；合成数据。无独占授权前台。

## 已验（INJECT，`checks/D3-export-pipeline-tests.log`，3 PASS）

- `TestD18SaveCancelKeepsOldFileAndFocus`：取消→旧文件 SHA 不变、目录仅 1 文件（无临时）、`focusIndex` 不变。
- `TestD18SaveOverwriteChangesSha`：覆盖→目标 SHA 变化、`phase=exportDone`、UTF-8 BOM 起始。
- 复用 `TestV905DemoExportActionFreezesAndCancelsWithoutRequery`（冻结快照、取消保旧、不重跑、无临时泄漏）。

## 真实真库（LOOPBACK，`checks/D3-loopback-csv.log`）

`TestLiveLoopbackCSVConsistency` PASS（11.40s）：真库结果→CSV 往返一致。

## 保留 / 引用前序 + 本轮新增

- 复用 v14/v18 导出管道与回环。**本轮新增**：在 day-v19 集成基线上重跑导出管道 3 用例 + 回环 CSV + 导出锚点截图，确认未回归。

## 预期 vs 实际

- 预期：独占桌面真实结果页发起导出，实做取消/拒绝覆盖/接受覆盖/焦点回落，记录对话框归属/三态/文件哈希/焦点，与底层回归区分。
- 实际：底层管道/SHA/回环/锚点 已验（INJECT+LOOPBACK+LOCAL）；**原生模态前台交互与回焦实拍未取得**（缺独占前台）。

## 失败条件 / 缺什么 / 补测步骤

- 缺：**独占授权前台** + 临时目录初始不同内容旧文件。补测：独占会话 `-bigresult` 点导出→截图 GetSaveFileName→覆盖「否/是」读回旧/新 SHA→Esc/键盘关闭核焦点回「导出」按钮→附句柄/日志/SHA。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD18SaveCancelKeepsOldFileAndFocus|TestD18SaveOverwriteChangesSha|TestV905DemoExportActionFreezesAndCancelsWithoutRequery' -v   # 0，3 PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v   # 0，PASS(11.40s)
```

## 源码改动（本线所有权内）

- 无产品源码改动（复用既有 test）。证据：`checks/D3-export-pipeline-tests.log`、`checks/D3-loopback-csv.log`、`shots/D3-export-anchor.png`。
