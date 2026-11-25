# day-v28 DeepSeek · 40 项 FINAL

## 基线与双工作树
- 原线 `day-v28-deepseek`（报告/证据）：起点标签 `day-v28-expanded-base`=`f3bc816`，产品基线 `5bdd45c`；D1–D30 于旧队列交付至 `755211f`；本批 D31–D40 报告提交至 **原线 HEAD 见下**。
- 产品复跑/修复工作树 `day-v28-deepseek-main-followup`：**从 main `0b2610c` 建立**，用于新基线复跑与产品修复/测试，HEAD 见下。
- 每项报告双 SHA：产品/测试（followup）+ 报告（原线）。

## 40 项状态（32 PASS / 8 PARTIAL / 0 BLOCKED）
- D1–D4 PASS；**D5 PARTIAL**（原生前台另存为）；D6–D10 PASS；**D11 PARTIAL**（双缓冲前台白帧）；D12–D16 PASS；**D17 PARTIAL**（UIA 外部屏幕坐标）；D18–D23 PASS；**D24 PARTIAL**（真实 IME）；D25–D30 PASS；**D31 PASS**（深浅主题）；**D32 PARTIAL**（异DPI/RDP，确定性几何 PASS）；**D33 PARTIAL**（Win7 目标机，候选哈希）；**D34 PARTIAL**（Win10 对照）；**D35 PARTIAL**（Narrator/Inspect）；**D36 PASS**（剪贴板重试）；**D37 PASS**（CSV 互操作）；**D38 PASS**（双数据目录）；**D39 PASS**（多编辑器耐久）；**D40 PASS**（候选+索引）。

## 本批（D31–D40）批次记录
- 批1 D31–D35：D31 PASS、D32 PARTIAL、D33/D34/D35 PARTIAL。
- 批2 D36–D40：D36/D37/D38/D39/D40 PASS。
- 起 SHA（原线）：`755211f`（D30 后）；followup 起 `0b2610c`。止 SHA 见末尾。
- 新基线复跑（followup，源 `0b2610c`）覆盖：主题对比(e89dadf)、剪贴板重试(fb19a4c)、CSV互操作(6行 sha=37ac041e…)、双数据目录(c018d5e)、多编辑器耐久(467b36f)；均 PASS。

## 候选（源 `0b2610c`）
| 产物 | 架构 | SHA256 |
| --- | --- | --- |
| ops-win-x64.exe | x86-64 | BE3DB0E29997598AD9AE2B4678B8DA9387E9070EB4ACE986EFCCFB180EF5E320 |
| ops-win-x86.exe | i386 | D38437B8204706808581ABB7CE2B15E1352518A57AC216DB219CFCD13DF97A21 |
| Win7-x86.exe | i386 | 8FDAA95699F18529E63045728375B4D662F00ECC81AAC9BED1B1EDEA08850C5E |
| Win7-x64.exe | x86-64 | D9633D5689F338F184273C490C91D1CE89DE5193AB2CA0586D5EAF9E751852D3 |

## 实际产品改动（本批）
- 本批为**新基线正向复跑验证**（主题/剪贴板/CSV/数据目录/耐久）——未发现需修复的产品缺陷；followup 仅新增测试（`ui_v28_shell_themecontrast|dualdatadir|durability`、`ui_v28_sql_clipfail`）。

## 门禁
- 原线与 followup 均：`go test ./... -count=1`=ok、`go vet ./...`=0、x64/x86 `go build ./...`=0；paintprobe/keyboardprobe PASS。
- 40 项 check-follow-up（-Queue day-v28 -Agent DeepSeek）全 READY。

## 缺项与最短补测
- 目标机 Win7 SP1 x86 / Win10（D33/D34）；专用前台：原生另存为(D5)、双缓冲白帧(D11)、UIA 外部坐标(D17)；真实 IME(D24)、Narrator/Inspect(D35)。候选哈希与复跑命令见各 RESULT 与 D40。

## 证据索引
- `reports/deepseek/day-v28/<ID>/RESULT.md` + `checks|shots/`；本 FINAL。
- 代码/候选/报告留本地，交 Codex 联审合并。
