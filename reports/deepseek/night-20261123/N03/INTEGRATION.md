# N03 · INTEGRATION（SQL 完整操作与宽表回归）

## 基线与交付引用

- 起始：`night-20261123-N03-start` = `bd6fb18`（= N01-end）
- 结束：`night-20261123-N03-end`（本包最终提交 HEAD）

## 本包改动（`git diff --name-status --no-renames <start>...HEAD`）

| 文件 | 说明 |
| --- | --- |
| `reports/deepseek/night-20261123/N03/PROGRESS.csv` | 30 轮进度 |
| `reports/deepseek/night-20261123/N03/FINAL.md`、`INTEGRATION.md` | 报告 |
| `reports/deepseek/night-20261123/N03/shots/*` | 运行/空/失败/宽表/详情/紧凑截图 |
| `reports/deepseek/night-20261123/N03/checks/night_capture.ps1` | 截图辅助（可配等待，捕捉 autorun 终态） |

无生产源码改动：SQL 工作流在既有实现与测试套件上验证通过，未复现状态/焦点/数据归属回归。

## 行为与接口变化

- 无。动作 ID、主题令牌、`toolbarHeight=48`/`sqlToolStripHeight=32` 隔离不变；会话/结果/筛选/分栏按会话隔离语义沿用。

## 已有测试覆盖（复用）

`TestRunEventsKeepCancellationAndIgnoreDuplicateTerminal`（取消/迟到/重复终态）、`TestD26BigResultFilterSortExportOrder`、`TestD26TabSwitchKeepsIndependentView`、`TestV4ResultPaginationUsesVisibleRows`、`TestCSVEscaping`、`TestWriteCSVPreservesDestinationOnCancel`、`TestD23SplitterClampAndCaptureRecovery`、`TestD53ModalFocusScopeTrapsTab`、`TestD54CompactLayoutAt1024x768` 等均 PASS。

## 已知共享修改与建议

- 无跨线接口变化。`night_capture.ps1` 属本包证据脚本，不入共享构建。
- 待实机：真实外部库、IME、RDP。结果原值入口沿用详情，待 Codex 裁决是否单列。

## 合并复验

```powershell
go build ./...; go vet ./...; go test ./...
go run ./cmd/opstool -smoke -render gdi
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
.\reports\deepseek\night-20261123\N03\checks\night_capture.ps1 -Exe .\opstool_test.exe -Out x.png -Module sql -Size 1440x900 -Dpi 96 -Wait 1400 -Extra @('-autorun','fail')
```
