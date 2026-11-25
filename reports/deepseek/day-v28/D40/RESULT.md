# D40 · 候选交付与验收索引 · RESULT

Status: PASS

Evidence: BUILD|checks/D40-candidates.txt
Evidence: LOCAL|checks/D40-paintprobe.log
Evidence: LOCAL|checks/D40-keyboardprobe.log

## 候选（源 `0b2610c`，followup `day-v28-deepseek-main-followup`）

| 产物 | 架构 | SHA256 | 当前机冒烟 |
| --- | --- | --- | --- |
| ops-win-x64.exe | x86-64 | `BE3DB0E29997598AD9AE2B4678B8DA9387E9070EB4ACE986EFCCFB180EF5E320` | exit0 |
| ops-win-x86.exe | i386 | `D38437B8204706808581ABB7CE2B15E1352518A57AC216DB219CFCD13DF97A21` | exit0 |
| Win7-x86.exe | i386 | `8FDAA95699F18529E63045728375B4D662F00ECC81AAC9BED1B1EDEA08850C5E` | exit0 |
| Win7-x64.exe | x86-64 | `D9633D5689F338F184273C490C91D1CE89DE5193AB2CA0586D5EAF9E751852D3` | exit0 |

探针：paintprobe `RESULT=PASS`、keyboardprobe `RESULT=PASS`。

## 40 项状态索引（余项由原线各 RESULT 记录检查点；新基线复跑项标注）

- D1–D4 PASS；D5 PARTIAL（原生前台另存为）。
- D6–D10 PASS；D11 PARTIAL（双缓冲前台白帧）。
- D12–D16 PASS；D17 PARTIAL（UIA 外部屏幕坐标）。
- D18–D23 PASS；D24 PARTIAL（真实 IME）。
- D25–D30 PASS。
- **D31 PASS**（深浅主题，followup e89dadf）；**D32 PARTIAL**（异DPI/RDP，确定性几何 PASS）；**D33 PARTIAL**（Win7 目标机，候选哈希）；**D34 PARTIAL**（Win10 对照）；**D35 PARTIAL**（Narrator/Inspect）；**D36 PASS**（剪贴板重试，fb19a4c）；**D37 PASS**（CSV 互操作 6 行 sha=37ac041e…）；**D38 PASS**（双数据目录，c018d5e）；**D39 PASS**（多编辑器耐久，467b36f）；**D40 PASS**（本项）。

## 门禁（新基线 0b2610c / followup）
- `go test ./... -count=1`=ok；`go vet ./...`=0；x64/x86 `go build ./...`=0；paintprobe/keyboardprobe PASS。

## 最短补测路径
1. 目标机 Win7 SP1 x86 / Win10：跑候选+哈希核对 → 冷启/输入/另存为/关闭重开（D33/D34）。
2. 专用前台：原生另存为四路径（D5）、双缓冲白帧（D11）、UIA 外部屏幕坐标（D17）。
3. 真实 IME（D24）/ Narrator+Inspect（D35）。

## 需 Codex 联调
- 跨线未改：`interaction`/公共输入路由、Core（result/export/csv）、GLM。CSV 写入/执行语义归 Core（本线只读验证 D37）。

## 源码改动
- 候选由 followup 构建（无源码改动）；原线仅报告+证据。
