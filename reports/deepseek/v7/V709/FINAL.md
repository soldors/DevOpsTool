# V709 · 窗口兼容、原型校准和交付验收 · FINAL（D531–D560）

## 摘要

- 工作树：`…\long-run-v7\deepseek-ui`，分支 `v7-deepseek`；起始 `v7-V709-start` = `676e831`（= V707-end）
- 结论：30 轮，PASS 25 / PARTIAL 5（D543 实机字体回退、D547 RDP/跨屏、D552 Win7 SDK 候选、D553 Win7 SP1 实机、D554 Win10/11 独立）/ BLOCKED 0。

## 参考出处与采纳（R09）

- DevTools `8970b93`：`internal/ui/theme/palette.go`、`size.go`（语义令牌/尺寸）、`layout/shell.go` 的 `layoutWindowButton`（窗口按钮测量）、`cmd/studio/window_transitions_windows_test.go` 的 `TestNativeWindowTransitions`——**采纳**「语义令牌 + 按钮测量 + 真实窗口转换测试」；外观以用户 HTML 原型为准，继续 GDI 图标 + 逻辑 DPI。

## 五包 150 轮总览（本线）

| 包 | 轮次 | PASS | PARTIAL | BLOCKED |
| --- | --- | --- | --- | --- |
| V701 | D411–D440 | 28 | 2 | 0 |
| V703 | D441–D470 | 29 | 1 | 0 |
| V705 | D471–D500 | 29 | 1 | 0 |
| V707 | D501–D530 | 26 | 4 | 0 |
| V709 | D531–D560 | 25 | 5 | 0 |
| 合计 | 150 | 137 | 13 | 0 |

## 命令与退出码

| 命令 | 退出码 | 关键输出 |
| --- | --- | --- |
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | — |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-smoke -render d2d` | 0/0 | PASS |
| `-paintprobe` | 0 | PASS（blank-moves=200 delta=0；gdi-handles 104→103） |
| `-keyboardprobe` | 0 | PASS（SQL 27 焦点区、0 空标签） |
| `GOARCH=amd64/386 go build` | 0/0 | x64 `987F10..8AB4A5`；x86 `ADCEB0..371E77` |

## 样本与锚点（Win11 内核 AMD64, Go1.26.1, 本机 150%）

- `shots/D531-1440-light.png`（1440×900@96 模拟）、`D531-1000-light.png`（1000×720）、`D531-1440-dark.png`（深色）
- `shots/D546-dpi144.png`（1000×720@144 模拟，实 1500×1000）、`D550-10k.png`（10k 宽表）
- 锚点（逻辑）：顶栏 46、会话条 40、SQL 工具行 32（共享 48）、侧栏 268/208、状态栏 28、行高 34、详情 320、圆角 6/8。

## 五包源码与证据摘录

- V701：`ui_v7_sql_catalogrefresh_windows.go` + `live_catalog`（局部刷新/去重/页夹紧）。
- V703：`ui_v7_sql_selection_windows.go`（稳定绝对行身份 + 冻结导出快照）。
- V705：`ui_v7_sql_find_windows.go` + `ui_v6_sql_find`（查找选区保存/恢复、run 忽略高亮）。
- V707：`ui_v7_a11y_windows.go`（实验开关 + UIAutomationCore 探针 + Invoke 映射 + 覆盖）。
- V709：窗口/DPI/样本矩阵、双架构构建、探针验收、本报告。

## 待实机清单（PARTIAL / 复现）

- **D543**：真实缺字回退（缺雅黑/等宽时）——目标机删字体或改字体后复看回退栈。
- **D547**：RDP/跨屏——RDP 会话/多屏下 `-render gdi` 核对位置/裁切/焦点/DPI。
- **D552/D553**：Win7 —— `.\scripts\build.ps1 -Win7` 产 x64/x86 → Win7 SP1 启动/窗口/主流程。
- **D554**：Win10/11 独立实机（本机为 Win11 内核，非独立 Win10）。
- 另：V701 D420/D435（真实 PG 回环/授权库）、V703 D465（前台剪贴板/另存为）、V705 D490（真实 IME）、V707 D517/D518/D519/D523（详情节点/Inspect/读屏/Win7 客户端）。

## 环境区分

- 模拟 DPI（`-forcedpi` 96/120/144）与本机实跑（GDI/D2D 冒烟、paintprobe/keyboardprobe）已记录；真实系统缩放、Win7/Win10 独立、RDP、跨屏、真实 IME/读屏、前台剪贴板——待实机。
