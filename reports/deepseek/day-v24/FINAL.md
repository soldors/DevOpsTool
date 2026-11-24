# day-v24 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；工作树 `D:\Codes\DevOpsTool\.cache\day-v24\deepseek-ui`；分支 `day-v24-deepseek`。
- 源码起 SHA：`day-v24-follow-up-base` = `e6e955e`（产品基线 `77047bd`）。
- 源码止 SHA（HEAD）：`8a8b62c`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64；Go go1.26.1 + VS2022 MSVC（修正版原生 MTA 接收器）；嵌入式 Scintilla/Lexilla；嵌入式 PG16 回环。**缺：独占授权前台、独立 Win7 SP1/Win10、异 DPI 显示器、RDP、Narrator**（桌面与 GLM 共用）。实验 UIA 默认关、默认 GDI、只读边界保留。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 关键证据 |
| --- | --- | --- | --- | --- |
| D1 | OpsTool UIA ChildRemoved 身份闭环 | **PASS** | `9daac87` | 修正接收器：夹具校准 rt末=42；OpsTool ChildRemoved rt末=8/10 源pid，x64/x86 |
| D2 | 双实例事件隔离+关闭隔离 | **PASS** | `8494400` | A(prop2/struct4)/B(prop2/struct4)各归属；A关后B继续 |
| D3 | 查找栏保原选区/光标/视口 | **PASS** | `786a2e3` | 修前反向→正向复现；修后反向/光标/视口恢复、用户改动不覆盖 |
| D4 | 长 SQL F5/Ctrl+Enter 送达与归属 | **PASS** | `d7091ba` | 2596B 草稿无截断、光标语句送达、跨语句拒绝、会话/RunID |
| D5 | SQL 另存为回焦/页切换 | PARTIAL | `e7c33fc` | 取消/确认/拒绝覆盖/页失效守卫 INJECT+loopback；原生前台缺 |
| D6 | 微软拼音与查找会话隔离 | PARTIAL | `1dbcd05` | IME/find 注入 9 PASS；真实拼音前台缺 |
| D7 | 资源树刷新/分页/回焦 | **PASS** | `921dafa` | 详情关闭 Esc 回焦对象行/搜索；浏览保执行目标/RunID |
| D8 | Win7/Win10 候选首帧与输入 | PARTIAL | `b035d92` | Win7 x86/x64+Win10 x64 SHA + LOCAL 冒烟；目标机缺 |
| D9 | 异 DPI、RDP 与 Narrator | PARTIAL | `ffce029` | 双屏同 DPI(96)放置+几何；异DPI/RDP/Narrator 缺 |
| D10 | 多编辑器重排与 GDI 资源回归 | **PASS** | `8a8b62c` | 3 编辑器 HWND/文本/选区/中关隔离/GDI 0→0；paintbench PASS |

**6 PASS / 4 PARTIAL / 0 BLOCKED。**

## 实际修复（本线所有权内，真实缺陷）

- **D3** `ui_v6_sql_find_windows.go`：`sqlFindOpen` 保存 **anchor/caret（保方向）+ 首可见行**；`finishSQLFind` 在**同一文档 & 原查找高亮仍归属**（`clearFindSelection` 真）时恢复：反向选区保反向、无选区回原光标、恢复视口；用户后续修改/切会话不覆盖。修前把反向(9,5)恢复成正向(5,9)已复现。
- **D7** `interaction_windows.go`（inspector-close 分支）：对象详情 Esc 关闭后**回焦原对象行**（不可见则回搜索框），修复关闭后键盘焦点丢失；浏览/刷新不动执行目标/RunID。
- **D1/D2 结论**：OpsTool UIA **无产品缺陷**——修正 SAFEARRAY 维度(0→1)后，ChildRemoved 携带真实 RuntimeID（末项 8/10）、双实例 PID 隔离均正常；“空 RuntimeID”为旧接收器工具缺陷。

> 共享交互改动：`interaction_windows.go` `onKeyDown` 的 `d.app.inspector` 分支（D7 回焦，列函数+原因如上）。Core result/export/sqltext 未改。

## 待实机 / 环境缺项（PARTIAL 原因）

- **D5** 独占前台原生另存为四路径（取消/拒绝/确认/Enter重开）+ Esc/关窗（含被拥有对话框枚举）。
- **D6** 独占前台真实微软拼音组合/候选/查找。
- **D8** 独立 Win7 SP1 x86（优先）/Win10 目标机首帧与输入（候选 SHA 已给）。
- **D9** 异 DPI 显示器 + RDP + Narrator。

## 共享 / Codex 联调项

- 无新增共享路由/构建需 Codex 改代码；D7 改动在共享 `interaction_windows.go` 的 inspector-close 分支（已列）。无 Core/GLM 路径改动。
- D1 记录：平台标准 provider 结构回调不回填额外参数（修正接收器已按 SAFEARRAY 正确维度解码真实 runtime id）；如需窗口结束期事件身份，客户端可经 `sender->GetRuntimeId()` 自取。

## 门禁

- x64/x86 `go build ./...`=0；`go vet ./...`=0；`go test -count=1 ./cmd/opstool/`=ok(23.1s)；定向回归（D1–D10）全 PASS。

## 参考（DevTools R01/R05/R07）

- R07：D1/D2 原生 MTA 接收器/结构回调/焦点；R05：D3 查找状态恢复、D4 会话归属；R01：D7 资源树刷新/回焦。实际采用点见各 RESULT。

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v24 -Agent DeepSeek -Task D1..D10` 全 READY）。代码/证据/候选留本地分支 `day-v24-deepseek`（HEAD `8a8b62c`），未推送；联审由 Codex 负责。
- 工作树：`D:\Codes\DevOpsTool\.cache\day-v24\deepseek-ui`；分支 `day-v24-deepseek`；起 `e6e955e`；止 `8a8b62c`（+FINAL）；报告根：`D:\Codes\DevOpsTool\.cache\day-v24\deepseek-ui\reports\deepseek\day-v24\`。
