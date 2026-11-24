# day-v19 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `day-v19-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\day-v19\deepseek-ui`。
- 源码起 SHA：`day-v19-follow-up-base` = `18561fe`（基于 day-v18 集成线 `7fb145b`）。
- 源码止 SHA（HEAD）：`ec56fc2`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64，双屏（均 96 DPI），Go go1.26.1 + Win7 补丁；嵌入式 PG16 回环；外部 UIA 客户端。**缺：独占授权前台、真实交互焦点终端、独立 Win7 SP1/Win10、不同-DPI 显示器、RDP、真实 IME 前台组合**。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 关键证据 |
| --- | --- | --- | --- | --- |
| D1 | 修复 UIA 外部事件探针 | PARTIAL | `892e47f` | 订阅 API 修复→两架构 subs=ok；阳性对照不可得（无真实焦点迁移） |
| D2 | 实验 UIA 通知接线 | PARTIAL | `5b509cb` | 实现 Raise(property/structure/focus)+diff 单测 3 PASS+GDI 无回归；投递环境受限 |
| D3 | SQL 原生另存为与回焦 | PARTIAL | `9ef9a41` | 导出管道 3 PASS+回环 CSV+导出锚点；原生前台未做 |
| D4 | 独立 Win7 SP1 x86 启动 | PARTIAL | `89a6ed6` | Win7 x86 候选 SHA+LOCAL 冒烟 PASS；目标机缺 |
| D5 | 中文 IME 候选窗与 SQL 编辑 | PARTIAL | `fcf587b` | IME/查找 INJECT 9 PASS；剪贴板默认 SKIP；真实 IME 前台缺 |
| D6 | UIA 提交前后视图去重回归 | **PASS** | `cece9ea` | view-diff 去重/切换/关闭/ID 变化 4 断言 PASS |
| D7 | SQL 导出选择文件期间关闭 | **PASS** | `649e9fa` | 选择期关闭无孤儿/取消保旧/新导出正确 2 PASS |
| D8 | SQL 历史详情回焦与记录失效 | **PASS** | `7b641d4` | 前插/同名替换/窄窗关闭 3 PASS |
| D9 | 候选启动失败诊断复跑 | **PASS** | `c4b0ada` | 两候选 SHA+干净目录首启 PASS+损坏失败诊断 |
| D10 | 真实跨 DPI 与 RDP 恢复 | PARTIAL | `ec56fc2` | 真实双屏(同DPI)放置+负坐标居中+96/120 截图；异DPI/RDP 缺 |

**4 PASS / 6 PARTIAL / 0 BLOCKED。**

## 真实缺陷 / 源码改动（本线所有权）

- **D2 实现实验 UIA 事件通知接线**（新功能，非缺陷修复）：`cmd/opstool/ui_v19_a11y_events_windows.go`（`UiaRaiseAutomationEvent`/`UiaRaiseAutomationPropertyChangedEvent` + `UiaClientsAreListening` 门禁 + recover + 默认关 + GDI 回退 + provider 稳定缓存）+ `ui_v11_a11y_fragment_windows.go publish` 钩子 + `uiaWindow.providers` 字段。**diff 逻辑单测通过、`-paintprobe` GDI 104→103 无回归**。
- **D1 修复探针**：`checks/D1-event-probe.ps1` 修正属性订阅重载（原 3 参错→4 参正确），两架构订阅成功。
- 其余无产品源码改动（仅测试/证据）。

## 需 Codex / 真实环境（最短复现）

- **D1/D2 事件投递实链**：本 headless/shared 会话无有效 `UiaClientsAreListening`+真实焦点迁移 → 探针阳性对照不可得、投递 0 计数不结论。**接线实现已完成且自测**；复现脚本 `D1/checks/D1-event-probe.ps1`、`D2/checks/D2-run-event-probe.ps1`。需交互终端复验前后事件顺序/数量（x64/x86）。
- **D3 原生另存为前台**、**D5 真实微软拼音前台组合**、**D4/D9 独立 Win7 SP1/Win10 目标机**、**D10 不同-DPI 显示器 + RDP**：均环境缺项，附补测步骤于各 RESULT。系统剪贴板仅授权独占显式 `OPSTOOL_TEST_SYSTEM_CLIPBOARD=1`。

## 命令与退出码（抽）

```
go build ./... ; go vet ./...
go test ./cmd/opstool/ -run 'TestD2NoChangeNoEvents|TestD6RepeatedSameStateNoEvents|TestD7CloseDuringChoosingNoOrphan|TestD8PrependKeepsDetail' -v   # 0
go run ./cmd/opstool -render gdi -paintprobe                                                                                                       # 0，RESULT=PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency                                             # 0
pwsh reports/deepseek/day-v19/D1/checks/D1-event-probe.ps1 -Exe dist/opstool-day19-x64.exe                                                         # 0，subs=ok，投递 0（环境限制）
```

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v19 -Agent DeepSeek -Task D1..D10` 全 READY）。代码/证据留本地分支 `day-v19-deepseek`（HEAD `ec56fc2`），未推送/未发布；由 Codex 本地联审合并、用户转发 + 分发候选。
