# night-v14 · DeepSeek · FINAL（夜间后续长任务汇总）

## 本线与基线

- Agent：DeepSeek；分支 `night-v14-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\night-v14\deepseek-ui`。
- 源码起 SHA：`night-v14-follow-up-base` = `3af770ea62246f134815d04205bbbc5abd78769b`（含 v14 联审；v14 原标签/证据保留）。
- 源码止 SHA（本线 HEAD）：`1623b79eeea325b178402cca864807305bcd1abb`。
- 实际环境：Windows 11 专业版 build 26300，Arch 64 位，主屏 1707×1067（host DPI≈150%），Go go1.26.1；嵌入式 PostgreSQL 16 回环可用；外部 UIA 客户端（PowerShell UIAutomationClient）可用；**无独占授权前台、无独立 Win7/Win10、无双屏、无 RDP、无真实 IME/读屏**。

## 各项状态（6/6 交付，结构机检全部 READY）

| 任务 | 状态 | 检查点 SHA | 证据路径（`reports/deepseek/night-v14/<任务>/`） |
| --- | --- | --- | --- |
| D1 SQL 原生保存与焦点恢复 | **PARTIAL** | `1ed73ab` | checks/D1-export-pipeline-tests.log, checks/D1-loopback-csv.log, shots/D1-sql-result-export-anchor.png, checks/D1-env.txt |
| D2 顶栏与真实跨屏 | **PARTIAL** | `7567c82` | checks/D2-window-geometry-tests.log, D2-paintprobe.log, D2-keyboardprobe.log, shots/D2-1440.png / D2-760.png / D2-dpi120.png |
| D3 实验 UIA 外部事件 | **PARTIAL** | `1623b79` | checks/D3-uia-client.log, D3-nodes-dump.log, D3-default-off.log, D3-uiaprobe.log |
| D4 回环 SQL 双目标与迟到事件 | **PASS** | `a333b6d` | checks/D4-dual-target-tests.log, D4-loopback.log |
| D5 宽表 CSV 原子提交 | **PASS** | `a5bd15a` | checks/D5-csv-atomic-tests.log |
| D6 目标机离线验收工具 | **PASS** | `5d4ce03` | checks/candidate-acceptance.ps1, acceptance-opstool-night-x64-*.json, acceptance-OpsTool-Win7-x64-*.json |

## 源码改动（仅本线所有权；无共享入口 diff）

- 新增 owned 测试（不改产品行为、不改共享 ops/interaction/service）：
  - `cmd/opstool/ui_v14_sql_savefocus_windows_test.go`（D1，提交 `1ed73ab`）
  - `cmd/opstool/ui_v14_sql_dualtarget_windows_test.go`（D4，`a333b6d`）
  - `cmd/opstool/ui_v14_sql_csvatomic_windows_test.go`（D5，`a5bd15a`）
  - D2/D3/D6 无产品源码改动（D6 工具为 PowerShell 脚本，置于任务 checks/）。
- **无需交 Codex 的共享最小 diff**（共享 `ops_windows.go`/`interaction_windows.go` 未改；UIA 事件桥若落地属共享 ABI，见 D3 备注）。

## 修复提交

- 无产品缺陷修复（各路由按现有入口复核均符合预期）。工具自身稳健性修复：D6 `candidate-acceptance.ps1` 对 GUI 子系统 exe 改用 `Start-Process -Wait -PassThru` 取真实退出码（避免 `&`/`$LASTEXITCODE` 返回 null 误判）。

## 关键实证（真实层）

- **D4 PASS（INJECT+LOOPBACK）**：双目标可重放时序——A 慢/B 先完成、A 取消后重跑新 RunID、A 旧 RunID 迟到回包被丢弃不串页；`TestLiveLoopbackWideAndRetry/Ping` 真库通过。
- **D5 PASS（INJECT）**：真实临时文件——10k 行原子写入、写入中取消保留旧文件、目标独占锁致提交失败保旧文件+释放后重试成功、临时零残留、SHA 前后比对。
- **D6 PASS（TARGET 当前机）**：离线工具在 std x64（SHA `F0C707E0…F4E735A6`）与 Win7 x64（SHA `7A75D80F…9A9422D18DF9E503`）各实跑一次，均 exit 0 / smoke PASS，采集 OS/arch/DPI/PE/SHA/exit。

## 剩余环境缺项（决定 PARTIAL 的项，逐条含补测）

- **独占授权前台**：D1 原生另存为的 Esc/覆盖拒绝/同意/关闭回焦真实按键（文件层/管道/回环已验，仅模态前台未取得）。补测见 D1 §补测。
- **双屏/不同 DPI/负坐标实拍 + 真实 125%/150% + RDP**：D2 跨屏/多缩放实拍（居中含负坐标、夹取、紧凑、DPI 比例已用几何测试验证）。补测见 D2。
- **UIA 事件桥 + Narrator/Inspect + 稳定 x86**：D3 属性/结构事件通知订阅、关闭后 ElementNotAvailable 并发断言、真实读屏播报（x64 三路径与 9 节点已 PASS）。补测见 D3；事件桥属共享 ABI，交 Codex 评估。
- **独立 Win7 SP1 / Win10**：D6 已在当前机两候选实跑；目标机首帧/字体/编辑器线下取证步骤已写（D6 §线下取证）。

## 复跑命令汇总（退出码）

```
# D1 文件层+管道
go test ./cmd/opstool/ -run 'TestD1Save|TestV905DemoExportActionFreezesAndCancelsWithoutRequery|TestV905ExportEventsBelongToTransfer' -v   # 0
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency -v                                     # 0
# D2 几何 + 探针
go test ./cmd/opstool/ -run 'TestV801CenterInNormalArea|TestV801CenterInNegativeCoordArea|TestD54CompactLayoutAt1024x768|TestD54EditorRectProportionalAcrossDpi|TestD54WindowLimitsClampToWorkArea' -v   # 0
go run ./cmd/opstool -render gdi -paintprobe ; go run ./cmd/opstool -render gdi -keyboardprobe                                              # 0/0
# D3 外部 UIA 客户端
pwsh tasks/long-run-v11/check-uia-fragments.ps1 -X64 dist/opstool-night-x64.exe -X86 dist/opstool-night-x86.exe                            # x64 3/3 + x86 default PASS
# D4 双目标+迟到
go test ./cmd/opstool/ -run 'TestD4DualTargetLateEventsIsolated|TestD4RunIdOwnershipMatrix' -v ; OPSTOOL_PG_LIVE=1 go test -tags live ... -run TestLiveLoopbackWideAndRetry  # 0/0
# D5 原子提交
go test ./cmd/opstool/ -run 'TestD5WideTableRealFile|TestD5MidWriteCancelLeavesOldAndNoTemp|TestD5CommitFailureLockedTargetKeepsOldAndRetries' -v   # 0
# D6 离线工具（每候选）
pwsh reports/deepseek/night-v14/D6/checks/candidate-acceptance.ps1 -Exe <candidate.exe> -OutDir <dir>                                        # 0 PASS
```

## 交接顺序（Codex）

- 六项均已独立提交、独立检查点过检（`check-follow-up.ps1 -Agent DeepSeek -Task D1..D6` 全 READY，见上表 SHA）。
- 建议优先级：① D1 独占授权前台复测原生另存为；② D2 双屏/真实 DPI/RDP 实拍；③ D3 事件桥（共享 ABI，Codex 评估）+ 读屏；④ D6 目标机线下取证。
- 代码与产物本地留存于分支 `night-v14-deepseek`（HEAD `1623b79`），未推送/未发布；由 Codex 联审、用户外部分发。
