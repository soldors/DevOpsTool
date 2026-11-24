# night-v16 · DeepSeek · FINAL

## 本线与基线

- Agent：DeepSeek；分支 `night-v16-deepseek`；工作树 `D:\Codes\DevOpsTool\.cache\night-v16\deepseek-ui`。
- 源码起 SHA：`night-v16-follow-up-base` = `69c447e7e6fc942d0ffa8f4e3606ae6f1c9a4aef`。
- 源码止 SHA（HEAD）：`09980dac91fe5f9e02d75334b2a61c0e6fb0be33`（+本 FINAL 提交后）。
- 实际环境：Windows 11 专业版 build 26300，Arch 64 位，DPI≈150%；Go go1.26.1；嵌入式 PostgreSQL 16 回环；外部 UIA 客户端（PowerShell UIAutomationClient）可用。**无独占授权前台、无真实 Scintilla 前台加载、无读屏器**。

## 各项结果（6/6 交付，结构机检全 READY）

| 任务 | 结果 | 检查点 SHA | 证据（`reports/deepseek/night-v16/<ID>/`） |
| --- | --- | --- | --- |
| D1 SQL 执行历史详情 | **PARTIAL** | `4c0755c` | checks/D1-history-detail-tests.log |
| D2 设置主题菜单与多编辑器一致性 | **PARTIAL** | `a214038` | checks/D2-theme-tests.log、shots/D2-light.png、D2-dark.png |
| D3 实验 UIA 双进程隔离 | **PASS** | `09980da` | checks/D3-two-process.log、D3-two-process-uia.ps1、D3-uiaprobe.log |
| D4 结果值呈现与长字段详情 | **PASS** | `363f2ea` | checks/D4-cell-presentation-tests.log |
| D5 多编辑器会话标签溢出 | **PASS** | `5b8a958` | checks/D5-tabs-tests.log |
| D6 CSV 内容互操作与安全转义 | **PASS** | `8d4ba8b` | checks/D6-csv-interop.log、D6-loopback-csv.log |

## 实际缺陷与源码修复（本线所有权）

- **D4 真实缺陷（已修）**：`paint_grid_windows.go formatNumber` 原用 `parseFloat`(float64)+`%.2f` 强补两位小数，破坏 DECIMAL/大整数/极小负数精度（`0.123456→0.12`、`9999999999999999999.5→1e19`、`-0.001→-0.00`）。**最小修复**：改纯字符串处理——仅整数部分加千分位、保留原始小数位、不 parseFloat/不四舍五入；`isNumericLiteral` 保护时间等非数值文本。全量 `go test ./cmd/opstool/` 无回归。
- **D1 真实缺陷（本线实现 + 共享接线）**：SQL 历史行原为 `setToast("查看历史详情（模拟）")`。本线实现只读执行历史详情（`ui_v16_sql_historydetail_windows.go` + `paint_sql_windows.go paintResultHistory` 右侧只读抽屉 + `native_windows.go sqlHistory` 字段），覆盖成功/空/失败/取消、前插保原记录、关闭回焦。**端到端真实点击需 Codex 接线 `interaction_windows.go` `case "histrow"`（非审计分支改调 `d.sqlHistoryOpenByIndex(a.n)`）+ 新增 `case "hist-detail-close"` 并入白名单**（2–3 行最小 diff，见 D1 RESULT §最小共享接线）。未接线前端到端 PARTIAL。

## 首次实测证据 / 真实层

- **D3（LOCAL 双进程真实）**：两独立实例（PID 85724/83904、各自 HWND、各 9 控件）；**A Run → A Stop 启用、B Stop 禁用（跨进程无误串）**；关 A 后 B 继续可用；默认模式 0 虚拟控件（实验默认关）。旧元素失效在内联客户端表现 UIA 代理缓存可读（特性非缺陷）。
- **D6（INJECT+LOOPBACK）**：合成网格换行/双引号/中文/空值/前导空白/公式防护经共享 `writeCSV` 导出，标准 CSV 读取器逐字段核回；SHA256 `37ac041e…`；真库 CSV 往返一致。
- **D4（INJECT）**：数字精度修复回归 + NULL/空/长值详情/表头数据一致。**D5（INJECT）**：激活/Ctrl+Tab 环绕/前中后关闭回落/每编辑器草稿光标保留/会话计数。**D2（INJECT+LOCAL）**：主题状态/菜单勾选/切换幂等/200 次往返稳定 + 浅深截图一致。

## 未验条件 / 环境缺项（决定 PARTIAL）

- **独占授权前台 + 真实 Scintilla 加载会话**：D1 真实点击端到端（待 Codex 接 `histrow`）；D2 两编辑器切主题后各自草稿/光标/选区保留；D5 真实 Scintilla 实例数随关闭递减与标签溢出视觉。
- **读屏器（Narrator/Inspect）**：D3 实读播报（双进程隔离 API 已 PASS，播报单列）。
- **UIA 事件通知 ABI**（RaiseAutomationEvent）未接线，交 Codex 评估。

## 最小共享建议（交 Codex）

1. `interaction_windows.go`：`case "histrow"` 非审计分支 → `d.sqlHistoryOpenByIndex(a.n)`；新增 `case "hist-detail-close": d.sqlHistoryDetailClose(true)` 并加入动作白名单（约 224/231 行），`Esc` 分支可加详情关闭。实现体已在本线文件，接线 2–3 行即可，无核心/构建/其它模块改动。

## 复跑命令（退出码）

```
go build ./...                                   # 0
# D1
go test ./cmd/opstool/ -run 'TestD1HistoryDetail|TestFollowupSQLHistoryKeepsOriginalMouseAction' -v          # 0
# D2
go test ./cmd/opstool/ -run 'TestD2NewTheme|TestD2NativeThemeToggle|TestD2RepeatedToggle|TestD2MenuOption' -v  # 0
# D3
pwsh reports/deepseek/night-v16/D3/checks/D3-two-process-uia.ps1 -Exe dist/opstool-v16-x64.exe                # 0 D3_TWO_PROCESS PASS
# D4
go test ./cmd/opstool/ -run 'TestD4NumberPrecision|TestD4NullVsEmpty|TestD4LongValueDetail|TestD4HeaderData' -v # 0
# D5
go test ./cmd/opstool/ -run 'TestD5Activate|TestD5Close|TestD5PerEditor|TestD5SessionCount' -v                 # 0
# D6
go test ./cmd/opstool/ -run 'TestD6CSVInteropAndFormulaGuard' -v ; OPSTOOL_PG_LIVE=1 go test -tags live . -run TestLiveLoopbackCSVConsistency  # 0/0
```

## 待 Codex

- 六项独立提交、过检（`check-follow-up.ps1 -Queue night-v16 -Agent DeepSeek -Task D1..D6` 全 READY）。代码与证据留本地分支 `night-v16-deepseek`（HEAD `09980da`），未推送/未发布；由 Codex 联审合并、用户分发。
- 优先：D1 接 `histrow` 共享分发后复跑端到端；前台实机补 D2/D5 编辑器草稿保留与实例数；读屏机补 D3 播报。
