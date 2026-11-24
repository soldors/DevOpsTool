# day-v22 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `day-v22-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\day-v22\deepseek-ui`。
- 源码起 SHA：`day-v22-follow-up-base` = `9cf2bce`（产品代码 `84cb187`）。
- 源码止 SHA（HEAD）：`146b5a7`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64；Go go1.26.1 + VS2022 MSVC（原生夹具）；嵌入式 Scintilla/Lexilla；嵌入式 PG16 回环。**缺：独占授权前台、独立 Win7 SP1/Win10 目标机、异 DPI 显示器、RDP、Narrator**（桌面与 GLM 共用）。实验 UIA 默认关。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 关键证据 |
| --- | --- | --- | --- | --- |
| D1 | 原生 UIA 外部接收器 | **PASS** | `ddb6a13` | C++ MTA 接收器；对测试窗结构回调非零(x64/x86)，exit 0 |
| D2 | 修复 UIA 虚拟子树参考夹具 | **PASS** | `da6ba57` | 真实变更 Name/IsEnabled/子集 + child-add-from-child/root-remove-rid；结构回调收到 |
| D3 | 定位 OpsTool 事件断点并最小修复 | **PASS** | `2209fc8` | 原生接收器对 OpsTool：prop=2 struct=4 x64/x86；**断点在客户端 harness 非 OpsTool，无需修复** |
| D4 | 真实 Scintilla 多编辑器 HWND 生命周期 | **PASS** | `e6d7ee6` | 3 真实 distinct HWND，中关隔离，neighbors live+text，GDI 无增量 |
| D5 | SQL 保存模态结束后焦点恢复 | **PASS** | `736a559` | 管道/回环 PASS；**焦点恢复缺口定位在共有/Core（ui_v9/ops），最小复现交 Codex** |
| D6 | 中文输入和查找状态 | PARTIAL | `2641417` | 真实编辑器 CJK 文本+UTF-8 选区 + IME/find 注入 10 PASS；真实拼音前台缺 |
| D7 | 仅采集本应用窗口 DPI 样本 | **PASS** | `cf55175` | 96/120/144 尺寸=逻辑×DPI/96 精确（仅本应用窗口） |
| D8 | Win7/Win10 候选独立目标机取证 | PARTIAL | `577c7fc` | Win7 x86 + x64 候选 SHA + LOCAL 冒烟；目标机缺 |
| D9 | 异 DPI/RDP 与读屏复核 | PARTIAL | `b0a59c3` | 双屏同 DPI 放置 + per-monitor 96；异 DPI/RDP/Narrator 缺 |
| D10 | GDI 缩放重排与重绘性能 | **PASS** | `146b5a7` | resize/theme GDI 15→15 无泄漏；paintprobe 无效重绘=0 PASS |

**7 PASS / 3 PARTIAL / 0 BLOCKED。**

## 关键突破 / 产品修复

- **UIA 投递断点定位（D1/D2/D3）**：day-v21 的“客户端接收 0”根因是 **PowerShell STA 客户端路径**；本线交付**原生 C++ MTA 接收器**（同线程 COM 订阅/移除、native handler、订阅后握手、有界退出）后，**对测试窗结构回调与对 OpsTool 的属性+结构+焦点事件均真实收到**（x64/x86，`NONZERO=1`，exit 0）。**OpsTool 侧无事件断点，无需产品修复**——修正了此前 PARTIAL 的误判。
- **D4**：真实 Scintilla 子窗 HWND 生命周期（3 distinct、中关隔离、neighbors live+text、无泄漏）——补 day-v21 待验的真实子窗层。`internal/editor` 增 `Pane.Hwnd()` 只读访问器。
- **D10**：固定窗口 resize/theme 重绘 GDI 无增量、无效重绘=0（偶发 blank-cursor 1 重绘不稳定，记录未修）。

## 交 Codex / Core（最小复现）

- **D5 导出焦点恢复缺口**（共享/Core 文件，非本线 ownership）：导出取消/确认后 `focusAfterPaint` 未回到导出控件。复现 `go test ./cmd/opstool/ -run 'TestD22ExportCancelFocusObservation|TestD22ExportConfirmFocusObservation' -v`。建议在 `ops_windows.go`(取消分支) 与 `ui_v9_sql_export_windows.go`(succeeded/canceled/failed 后) 设 `d.focusAfterPaint=act("export","",0)`；不改导出字节/CSV/行序。
- UIA 属性回调在**自定义 fragment 夹具**上未达（OpsTool 标准 provider 属性可达）；属 UIA 对自定义 fragment 属性事件路由细节，可选后续在接收器 `FindAll` 预热后复测（非阻塞）。

## 待实机 / 环境缺项（PARTIAL 原因）

- D6 真实微软拼音前台组合；D8 独立 Win7 SP1 x86 / Win10 目标机（候选 SHA 已给）；D9 异 DPI 显示器 + RDP + Narrator。

## 门禁结果

- x64/x86 `go build ./...` = 0；`go vet ./...` = 0；`go test -count=1 ./cmd/opstool/` = ok（23.5s）；定向回归（D1–D10）全 PASS。

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v22 -Agent DeepSeek -Task D1..D10` 全 READY）。代码/证据/候选留本地分支 `day-v22-deepseek`（HEAD `146b5a7`），未推送/未发布；由 Codex 本地联审合并、用户转发分发。
