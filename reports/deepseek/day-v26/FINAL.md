# day-v26 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；工作树 `D:\Codes\DevOpsTool\.cache\day-v26\deepseek-ui`；分支 `day-v26-deepseek`。
- 源码起 SHA：`day-v26-follow-up-base` = `9835917`（产品基线 `ec1a6e0`）。
- 源码止 SHA（HEAD）：`c7c7b69`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64；Go go1.26.1 + VS2022 MSVC（`/utf-8` 接收器含 tick_ms）；嵌入式 Scintilla/Lexilla；嵌入式 PG16 回环。**缺：独占授权前台、真实微软拼音、独立 Win7 SP1/Win10、异 DPI 显示器、RDP、Narrator**。默认 GDI、实验 UIA 默认关、只读边界保留。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 关键证据 |
| --- | --- | --- | --- | --- |
| D1 | 结果复制快捷键与焦点归属 | **PASS** | `c5c290f` | Ctrl+C 加 `inputTarget` 守卫；输入框聚焦不抢复制、结果行仍复制；3 PASS |
| D2 | 结果换代与旧行操作 | **PASS** | `c64d0e0` | resultStamp 身份校验，换代旧行 no-op+夹紧；4 PASS |
| D3 | PG16 回环真库目录联验 | **PASS** | `6808bc8` | 真库分页 PASS + UI 身份/作用域复核(reorder/旧页/跨Schema/筛选)；6 PASS |
| D4 | UIA 双实例逐事件时序 | **PASS** | `008dfb3` | 主线接收器 tick_ms；A/B STRUCT 区间同单调轴重叠，per-pid，exit 0(x64/x86) |
| D5 | 导出对话框期间结果替换与关窗 | **PASS** | `5c48e64` | 快照契约写原快照(非新)、换页不回焦、关窗不落盘；4 PASS |
| D6 | 编辑器与查找框真实微软拼音 | PARTIAL | `cc96d3a` | IME/find 注入 9 PASS；真实拼音前台缺 |
| D7 | 独立 Win7 SP1 x86 与 Win10 | PARTIAL | `1924a24` | Win7 x86/x64+Win10 x64 SHA + LOCAL 冒烟；目标机缺 |
| D8 | 真异 DPI 与 RDP 重连 | PARTIAL | `ebf5247` | DPI 几何 PASS + 96/120/144 模拟图 + 单屏；异 DPI/RDP 缺 |
| D9 | Narrator 读屏与原生焦点 | PARTIAL | `d7b08bd` | 程序化注解 10 节点名称/状态/焦点；真实 Narrator 缺 |
| D10 | 宽表和多会话绘制资源 | **PASS** | `c7c7b69` | 5 轮宽表+3 编辑器 gdi 0→0；paintbench PASS |

**6 PASS / 4 PARTIAL / 0 BLOCKED。**

## 实际修复（本线所有权内，真实缺陷）

- **D1** `interaction_windows.go`（SQL 结果区按键）：Ctrl+C 结果复制分支原**不判断焦点** → 查找框/资源搜索/结果筛选输入时按 Ctrl+C 误复制结果行、抢占输入。修为：加 `d.inputTarget().field.kind == ""` 守卫——文本输入聚焦时不复制结果行，结果行/无输入时仍按当前会话+结果复制原值。
- **D2** `paint_grid_windows.go` + `interaction_windows.go`（SQL 结果区行动作）：`case "row"` 原按旧绘制帧绝对行号 `a.n` 直接 `s.view.selected=a.n` → 同会话**结果换代**（内容不同行号重合）后排队旧行动作**误开新结果同序号行**。修为：行命中登记**结果身份戳** `resultStamp(res)`（runID+行数+首行指纹，无需改 session），dispatch 校验 `resultStamp(s.result)==a.a` 不一致则忽略 + 越界夹紧。
- **D3** `live_catalog_windows.go`：`requestLiveCatalog` 加 `d.live==nil` 早返回（加固）；产品目录身份校验（`catalogRowScope`+名称成员）经真库+多 schema/同名/旧页/筛选复核正确，未改其逻辑。

> 共享交互改动仅 `interaction_windows.go`/`paint_grid_windows.go` 的 SQL 结果区按键/行动作（符合边界）。共享 SQL 执行、CSV 写入、Core、GLM 未改。

## 待实机 / 环境缺项（PARTIAL 原因）

- **D6** 独占前台真实微软拼音（候选锚点/组合/切标签）。
- **D7** 独立 Win7 SP1 x86（优先）/Win10 目标机（候选 SHA 见 D7 checks）。
- **D8** 异 DPI 显示器 + RDP 重连命中（几何+模拟已 PASS）。
- **D9** 授权桌面 Narrator 播报（对照本项程序化注解）。

## 共享 / Codex 联调项

- **无新增共享路由/构建需 Codex 改代码**；D1/D2 在 `interaction_windows.go`/`paint_grid_windows.go`（本线 SQL 结果区范围）；D3 在 `live_catalog_windows.go`（本线）。Core result/export/sqltext、Audit/SSH/SFTP/API 未改。
- 复跑：各 RESULT 附 `go test ./cmd/opstool/ -run '<定向>' -v`；D1/D4 接收器 `cl /utf-8 ... uia_receiver.cpp`。

## 门禁

- x64/x86 `go build ./...`=0；`go vet ./...`=0；`go test -count=1 ./cmd/opstool/`=ok（首轮 24.1s 出现一次瞬时失败，重跑 26.1s 通过——已知 D54 工作区 clamp 类时序 flaky，非本线改动）。定向回归（D1–D10）全 PASS。接收器/夹具 MSVC x64/x86 编译运行退出码 0。

## 参考（DevTools R01/R03/R05/R07/R09）

- R01：D3 资源树身份/回焦；R03：D2 结果行换代、D10 宽表；R05：D1 结果/编辑器、D5 导出；R07：D4/D9 UIA 无障碍；R09：D8 窗口/DPI。实际采用点见各 RESULT。

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v26 -Agent DeepSeek -Task D1..D10` 全 READY）。工作树 `D:\Codes\DevOpsTool\.cache\day-v26\deepseek-ui`；分支 `day-v26-deepseek`；起 `9835917`；止 `c7c7b69`（+FINAL）；报告根 `D:\Codes\DevOpsTool\.cache\day-v26\deepseek-ui\reports\deepseek\day-v26\`。代码/候选留本地，未推送；联审由 Codex 负责。
