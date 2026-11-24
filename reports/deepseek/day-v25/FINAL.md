# day-v25 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；工作树 `D:\Codes\DevOpsTool\.cache\day-v25\deepseek-ui`；分支 `day-v25-deepseek`。
- 源码起 SHA：`day-v25-follow-up-base` = `f4b7185`（产品基线 `09b5c08`）。
- 源码止 SHA（HEAD）：`8cb1510`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64；Go go1.26.1 + VS2022 MSVC（`/utf-8` 修正版原生 MTA 接收器，含预枚举）；嵌入式 Scintilla/Lexilla；嵌入式 PG16 回环。**缺：独占授权前台、真实微软拼音、独立 Win7 SP1/Win10、异 DPI 显示器、RDP、Narrator**。默认 GDI、实验 UIA 默认关、只读边界保留。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 关键证据 |
| --- | --- | --- | --- | --- |
| D1 | UIA 完整 ID 与双实例并发 | **PASS** | `0e24833` | 接收器预枚举 rt[..,1..9]；ChildRemoved 末项 8 匹配预枚举 item8(x64/x86)；双实例并发 TIME_OVERLAP=True 按 PID |
| D2 | 查找与执行后的编辑器状态 | **PASS** | `dbf4e9a` | 用户选区优先于查找高亮、执行后保留、Esc 恢复（真实子窗；行为正确） |
| D3 | 真库资源树过期行与回焦 | **PASS** | `b9a888b` | 修前按旧行号误开；修后按身份解析/过期 no-op；目标/RunID 保持 |
| D4 | 宽表焦点/原值复制/结果换代 | **PASS** | `acce9d4` | NULL≠空串/长CJK、可视顺序复制、换代失效、双会话独立（行为正确） |
| D5 | SQL 原生另存为完整交互 | PARTIAL | `d34be6b` | 取消/拒绝/确认/Enter再开/页守卫 注入+loopback；原生前台缺 |
| D6 | 微软拼音多标签组合/候选锚点 | PARTIAL | `073f559` | IME/find 注入 9 PASS + 多标签会话归属；真实拼音前台缺 |
| D7 | 紧凑窗口跨 DPI 实际命中 | **PASS** | `75de218` | 9 紧凑配置×96/120/144 几何在窗内/不重叠/分栏/编辑区缩放 + 截图；真实 RDP 前台缺 |
| D8 | 独立 Win7/Win10 候选 | PARTIAL | `32c8045` | Win7 x86/x64+Win10 x64 SHA + LOCAL 冒烟；目标机缺 |
| D9 | Narrator 状态播报 | PARTIAL | `4890b98` | 程序化注解 10 节点名称/状态/焦点；真实 Narrator 缺 |
| D10 | SQL 工作区资源与候选交接 | **PASS** | `8cb1510` | 3 编辑器 HWND/选区独立、中关隔离、GDI 0→0；paintprobe PASS |

**6 PASS / 4 PARTIAL / 0 BLOCKED。**

## 实际修复（本线所有权内，真实缺陷）

- **D3** `live_catalog_windows.go`：`catalogAction` 的 `catalog-item` 原**按旧行号 `a.n`** 解析 → 异步分页/筛选/刷新重排后打开错误对象。修为：绘制帧登记**稳定身份(名称)**（relations 层带 browse），`catalogAction` **按身份在当前结果解析**、过期(不在结果)则 **no-op**、无身份才回退行号；`requestLiveCatalog` 加 `d.live==nil` 早返回加固。修前 stale 行误开复现（打开 items 而非移除项），修后不误开、reorder 按身份正确、目标/RunID 保持。
- **D1** `tasks/day-v22/drivers/deepseek/uia_receiver.cpp`：新增触发前**RuntimeID 预枚举**（`--invoke` 先 PRE_ENUM 再 INVOKE），实现同一实例移除前后完整 RuntimeID 对照（末项 8 与预枚举 item 8 一致，x64/x86）+ 双实例并发（重叠时间窗、按 PID 归属）。

> D2/D4/D7/D10 为**行为已验证正确**（无需产品修复），交付真实子窗/几何/资源定向回归。共享交互/Core 改动：D3 仅 `live_catalog_windows.go`（本线）；未改 Core result/export/sqltext，未改 GLM 的 interaction。

## 待实机 / 环境缺项（PARTIAL 原因）

- **D5** 独占前台原生另存为四路径（PID/HWND/owner 绑定 + 被拥有对话框枚举）。
- **D6** 独占前台真实微软拼音（候选锚点/组合/切标签）。
- **D8** 独立 Win7 SP1 x86（优先）/Win10 目标机（候选 SHA 见 D8 `checks`）。
- **D9** 授权桌面 Narrator 播报（对照本项程序化注解）。
- **D7** 真实异 DPI 跨屏/RDP 重连命中（几何+模拟 DPI 已 PASS）。

## 共享 / Codex 联调项

- **无新增共享路由/构建需 Codex 改代码**；D3 改动在 `live_catalog_windows.go`（本线所有权）。Core result/export/sqltext、Audit/SSH/SFTP/API 归各自线路（未改）。
- 复跑命令（各 RESULT 附）：`go test ./cmd/opstool/ -run '<定向>' -v`；接收器 `cl /utf-8 ... uia_receiver.cpp` + `uia_receiver-x64.exe OpsToolWorkbench <pid> --invoke`。

## 门禁

- x64/x86 `go build ./...`=0；`go vet ./...`=0；`go test -count=1 ./cmd/opstool/`=ok(23.6s)；定向回归（D1–D10）全 PASS。参考夹具/接收器 MSVC x64/x86 编译运行退出码 0。

## 参考（DevTools R01/R05/R07/R09）

- R01：D3 对象树身份刷新/回焦；R05：D2 编辑器状态、D4 结果、D10 会话资源；R07：D1/D9 UIA 无障碍/MTA 接收；R09：D7 窗口/紧凑/DPI。实际采用点见各 RESULT。

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v25 -Agent DeepSeek -Task D1..D10` 全 READY）。工作树 `D:\Codes\DevOpsTool\.cache\day-v25\deepseek-ui`；分支 `day-v25-deepseek`；起 `f4b7185`；止 `8cb1510`（+FINAL）；报告根 `D:\Codes\DevOpsTool\.cache\day-v25\deepseek-ui\reports\deepseek\day-v25\`。代码/候选留本地，未推送；联审由 Codex 负责。
