# day-v21 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `day-v21-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\day-v21\deepseek-ui`。
- 源码起点：`day-v21-follow-up-base` = `92e2415`（产品代码基线 `6d90269`，day-v20 UIA 已由 Codex 修正合入）。
- 源码止点（HEAD）：`928064e`（+本 FINAL 提交后）。
- 环境：Windows 11 专业版 build 26300，Arch 64；Go go1.26.1 + VS2022 MSVC（夹具）；嵌入式 PG16 回环；外部 UIA 客户端（PowerShell 5.1 STA）。**缺：独占授权前台、真实交互 UIA 接收、独立 Win7 SP1/Win10、异 DPI 显示器、RDP、真实读屏器/Narrator（本会话桌面与 GLM 共用）**。实验 UIA 默认关。

## 各项结果（10/10 交付，结构机检全 READY）

| ID | 任务 | 结果 | 检查点 SHA | 关键证据 |
| --- | --- | --- | --- | --- |
| D1 | 可独立运行的 UIA 阳性对照 | PARTIAL | `b9fc668` | 夹具源码+构建+服务端 5 类 Raise S_OK(x64/x86)+clientslistening=1；客户端接收 0 |
| D2 | OpsTool UIA 真实投递与参数 | PARTIAL | `6bc1029` | 外部订阅 ok、x64 Invoke ok；客户端接收 0（S_OK 仅调用层） |
| D3 | 事件监听时引用回收和重入 | **PASS** | `c94e322` | churn 峰值9/基线0 无泄漏、外部持有/重开、关闭期 raise 安全 |
| D4 | SQL 原生另存为和焦点闭环 | PARTIAL | `23dea39` | 导出窗口层管道 4 用例+回环+锚点；原生前台缺；Core 隔离 |
| D5 | Scintilla 中文 IME 和自绘查找焦点 | PARTIAL | `bce1318` | IME/查找注入 9 PASS + Ctrl+F/F5 作用域核对；真实 IME 前台缺 |
| D6 | 跨 DPI 与远程桌面恢复 | PARTIAL | `b6faa15` | 双屏(同DPI)放置+负坐标居中+96/120/144 图；异DPI/RDP 缺 |
| D7 | Win7 x86 目标机验收 | PARTIAL | `c42696f` | Win7 x86 候选 SHA+buildGo+LOCAL 冒烟；目标机缺 |
| D8 | 真实读屏和前台焦点 | PARTIAL | `b0edbdd` | 程序化注解 10 节点名称/状态；真实 Narrator 缺 |
| D9 | 原型对齐与文字图标实像素 | **PASS** | `6d3f59c` | 96/120/144 三档截图+顶栏/状态栏/编辑器/图标尺寸对齐，无偏差 |
| D10 | SQL 客户工作区关闭重开压力 | **PASS** | `928064e` | 15 轮 churn sessions 2→2/pinned 0→0 无泄漏+GDI 104→103 |

**3 PASS / 7 PARTIAL / 0 BLOCKED。**

## 产品修复

- **本线未产生需修复的产品缺陷**（day-v20 的 UIA ABI/引用/结构修正已由 Codex 合入并在本基线可用）。D1/D2 的"接收 0"是**投递/环境缺项**（Raise/S_OK 正确、clientslistening=1 但外部客户端未收到），非本线产品代码缺陷；D3 证明引用回收/重入/关闭均无泄漏。测试与夹具均在本线所有权内新增（`ui_v21_a11y_*`、报告夹具）。

## 交 Codex（共享）

- **无新增共享代码变更需求**。Core 的 `result`/`export`/`sqltext` 保持隔离（D4 仅窗口/焦点层）。D1/D2 真实投递需独占前台阳性对照，属环境而非代码联调。

## 待实机 / 环境缺项（决定 PARTIAL）

- **独占授权前台 + 真实交互 UIA 接收**：D1 阳性对照拿到非零接收 → D2 OpsTool 逐类投递核对（接线/ABI 已就绪，脚本可复跑 `checks/d1-client.ps1`、`checks/d2-delivery.ps1`）。
- **独占前台**：D4 原生另存为焦点闭环、D5 真实微软拼音实输。
- **独立 Win7 SP1 x86 / Win10**：D7 目标机验收。
- **异 DPI 显示器 + RDP**：D6；**读屏器/Narrator**：D8。
- 仅测合成数据/隔离目录/授权回环；系统剪贴板未启用前台写入。

## 命令与退出码（抽）

```
GOARCH=amd64 go build ./... ; GOARCH=386 go build ./...                                       # 均 0
go test ./cmd/opstool/ -run 'TestD21EventProviderChurn|TestD21CloseDuringRaiseSafe|TestD21WorkspaceChurnNoLeak' -v   # 0
go run ./cmd/opstool -render gdi -paintprobe                                                  # 0，RESULT=PASS
OPSTOOL_PG_LIVE=1 go test -tags live ./internal/adapters/postgres -run TestLiveLoopbackCSVConsistency   # 0
# 夹具（VS2022 MSVC x64/x86）构建 d1-positive-control.exe；客户端 STA 订阅（server S_OK，client 0 收）
```

## 交接

- 十项独立提交、独立检查点过检（`check-follow-up.ps1 -Queue day-v21 -Agent DeepSeek -Task D1..D10` 全 READY）。代码/证据留本地分支 `day-v21-deepseek`（HEAD `928064e`），未推送/未发布；由 Codex 本地联审合并、用户转发分发。
