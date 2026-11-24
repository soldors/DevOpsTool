# day-v18 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `day-v18-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\day-v18\deepseek-ui`。
- 源码起 SHA：`day-v18-follow-up-base`（=`c90b16b`），源码合并提交 `66dc514`。
- 源码止 SHA（HEAD）：`5aa609c`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64，host DPI 96，**双屏（DISPLAY1 1707×1067 + DISPLAY2 1920×1080，两屏均 96 DPI）**；Go go1.26.1 + Win7 补丁 Go；嵌入式 PG16 回环；外部 UIA 客户端可用。**缺：独占授权前台、独立 Win7 SP1/Win10 目标机、不同-DPI 显示器、RDP、真实 IME 前台交互、UIA 事件 ABI**。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 证据（`reports/deepseek/day-v18/<ID>/`） |
| --- | --- | --- | --- | --- |
| D1 | SQL 真实另存为/覆盖/回焦 | PARTIAL | `d61aa3e` | D1-export-pipeline-tests.log、D1-loopback-csv.log、D1-result-export-anchor.png |
| D2 | SQL 历史详情正常入口联验 | **PASS** | `687c5f7` | D2-history-entry-tests.log |
| D3 | Win7 SP1 x86 首帧/编辑器 | PARTIAL | `eedd91d` | D3-win7-candidate.txt |
| D4 | 中文输入法/系统剪贴板 | PARTIAL | `a2976b8` | D4-clipboard.log、D4-ime-clipboard-tests.log |
| D5 | 真实跨 DPI / RDP 恢复 | PARTIAL | `67ee491` | D5-dual-screen-placement.log、D5-geometry-tests.log、D5-96/120dpi.png |
| D6 | Win10 候选用户手测包 | **PASS** | `01d98e3` | candidate-acceptance.ps1、Win10-manual-checklist.md、acceptance-*.json |
| D7 | 查询失败后仍可用工作区 | **PASS** | `b17ba92` | D7-fail-workspace-tests.log、D7-loopback-fail.log |
| D8 | SQL 历史详情权限与异常记录 | **PASS** | `73c115a` | D8-history-meta-tests.log |
| D9 | UIA 外部客户端焦点事件复验 | PARTIAL | `da0bcf0` | D9-uia-client.log、D9-event-subscribe.log |
| D10 | 候选取证的证据对照 | **PASS** | `5aa609c` | D10-candidate-index.tsv、D10-evidence-index.md |

**5 PASS / 5 PARTIAL / 0 BLOCKED。**

## 真实缺陷 / 关键结论

- **本轮未复现需本线修复的产品缺陷**（各路径在 day-v18 合并基线上符合验收）。**night-v16 D1 的 SQL 历史详情 `histrow` 分发已由 Codex 合并入基线**，本轮 D2 端到端 dispatch 实测生效（原为 PARTIAL 待接线，现 **PASS**）。
- **真实实链证据**：D4 系统剪贴板经独立进程 `Get-Clipboard` 真实读回（复制结果行 `合成中文\t42`、多行合成值一致）；D5 真实把窗口 MoveWindow 到第二屏 `(2660,20)` 可见（同为 96 DPI 的双屏）；D7 回环失败→草稿保留/按钮复位/紧凑几何；D2/D8 历史详情 dispatch 与仅元数据无泄漏。

## 需 Codex 接线 / 最短复现

- **D9 UIA 事件通知 ABI 未接线**（可复现）：外部订阅 FocusChanged+StructureChanged，Invoke 后 `EVENT_COUNTS focus=0 property=0 structure=0 / EVENTS_FIRED=False`（枚举 6/6、Invoke 均正常）。建议：在状态变化点对 provider 调用 `UiaRaiseAutomationPropertyChangedEvent`/`UiaRaiseAutomationEvent`（UIAutomationCore 导出 + provider 指针生命周期）。复现脚本 `D9/checks/D9-event-subscribe.ps1`，接线前 False、接线后应 >0。**唯一需 Codex 的共享改动**。
- 其余各批无共享 diff。

## 待实机项（决定 PARTIAL）

- **独占授权前台**：D1 原生另存为 Esc/拒绝/同意/回焦实拍；D4 真实微软拼音前台组合。
- **独立 Win7 SP1 x86 / Win10**：D3 首帧/Scintilla/字体/再启、D6 Win10 TARGET（手测包已交）。
- **不同 DPI 显示器 + RDP**：D5（当前双屏均 96，无不同-DPI/RDP）。
- **UIA 事件 ABI**：D9（交 Codex）。

## 命令与退出码（抽）

```
go build ./... ; go vet ./...
go test ./cmd/opstool/ -run 'TestD2HistoryDetailViaDispatch|TestD18SaveCancelKeepsOldFileAndFocus|TestD18FailLeavesUsableWorkspace|TestD18HistoryMetadataOnlyNoSecret' -v   # 0
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run 'TestLiveLoopbackCSVConsistency|TestLiveLoopbackWriteDenied'   # 0
pwsh D6/checks/candidate-acceptance.ps1 -Exe dist/opstool-day-x64.exe -OutDir <dir>   # 0 PASS(LOCAL)
pwsh D9/checks/D9-event-subscribe.ps1 -Exe dist/opstool-day-x64.exe                   # 0, EVENTS_FIRED=False
```

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v18 -Agent DeepSeek -Task D1..D10` 全 READY）。代码/证据留本地分支 `day-v18-deepseek`（HEAD `5aa609c`），未推送/未发布；由 Codex 本地联审合并，用户手工转发提示词并分发候选。
