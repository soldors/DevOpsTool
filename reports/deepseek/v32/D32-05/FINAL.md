# D32-05 · FINAL

轮次 D3551–D3600 · start `v32-D32-05-start` = `ba299bb3`（D32-04 end）。

## 状态（50/50：33 PASS / 17 PARTIAL / 0 BLOCKED）
- 候选溯源与构建 D3551–D3555：全 PASS（源提交/四候选 PE/SHA256/尺寸/冒烟/键盘探针）。
- 候选运行时 D3556–D3560：全 PASS（四候选启动几何一致、x64/x86 一致、Win7 候选本机可运行、关闭无残留、候选 UIA 枚举）。
- Win7/Win10 目标 D3561–D3568：D3561/D3569/D3570 PASS（历史范围、本机路径、手测序列）；**D3562–D3568 PARTIAL**（TARGET 缺目标机）。
- 跨屏/RDP D3571–D3575：D3575 PASS（模拟/真实分列）；**D3571–D3574 PARTIAL**（异 DPI/负坐标/RDP）。
- 前台收口 D3576–D3580：**全 PARTIAL**（原生另存为、覆盖、真实 IME、系统剪贴板、Narrator）。
- 本地端到端 D3581–D3585：D3582–D3585 PASS（筛选→复制→CSV→历史、失败重试、冷重开契约、时间线）；**D3581 PARTIAL**（回环结果需 PG 环境）。
- 探针与对照 D3586–D3590：全 PASS（双架构 paintprobe/keyboardprobe、x64/x86 外部 Invoke、资源峰值、模型/真实边界）。
- 终验 D3591–D3600：全 PASS（49 项映射、D3108/3127/3146 补验、Win7 分别入账、缺口最小复现、对照表、全量门禁、skip 核对、五包链与计数、候选清单、封存）。

## 门禁
- `go test ./... -count=1`：1444 pass / 0 fail / 10 skip；x64/386 build=0；vet=0；候选 paintprobe PASS、keyboardprobe 六模块 OK。

## 实机缺项（17 项 PARTIAL）
Win7 SP1 x64、独立 Win10、异 DPI 双屏、负坐标屏、RDP；原生另存为/覆盖/真实 IME/系统剪贴板/Narrator；UI 回环全链路。
均附已验层级与复跑步骤（D3562–D3580、D3581）。

## 交接
- 整线 FINAL：`reports/deepseek/v32/FINAL.md`；末包 end 为整线终点。
