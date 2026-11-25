# D31-05 · 原生 SQL 候选与手测收口 · FINAL

轮次 D3301–D3350 · start `v31-D31-05-start`=`6e944241`。

## 状态（50/50：42 PASS / 8 PARTIAL / 0 BLOCKED）
- 候选产物溯源 D3301–D3310：全 PASS（产品/报告 SHA、四构建 PE+工具链、四 SHA256、干净树、报告绑定、GDI 冒烟、目标索引）。
- 目标机器手册 D3311–D3320：D3312/D3313/D3315/D3316/D3317/D3318/D3319 PARTIAL（需目标机/前台）；D3311/D3314/D3320 PASS。
- 离线探针可复用 D3321–D3330：全 PASS（退出码 0/3/4/5/6/7 实测、超时仅清本进程、不夺前台、输出 os/arch/dpi、实/模拟 DPI 分列、空目录可用）。
- 产品正常链路 D3331–D3340：D3334 PARTIAL（IME 配对需前台）；余 PASS（链路/焦点/主题/分栏/另存为回焦/关窗重启/耐久/GDI 正计数）。
- 五包收尾 D3341–D3350：全 PASS（全量+双架构、五包链、250 计数、改动与修前复现、原型差异、接口、缺项复跑、报告范围、四哈希、合并建议）。

## 证据
- `checks/`：候选四构建与 SHA（D3301-3310-candidates.txt、D3306-four-sha.md）、目标手册 D3311–D3319、
  探针诊断 D3321–D3330、链路测试 JSON（D3331-3335/D3336-3338）、收尾 D3341–D3350。
- `PROGRESS.csv` 50 行。

## 门禁
- `go test ./... -count=1` = ok；`go vet ./...` = 0；x64/386 `go build ./...` = 0；paintprobe PASS。

## 候选
四份哈希与冒烟见 `D3349-four-hashes.md`；离线校验 `tasks/long-run-v31/drivers/deepseek/verify_candidate.ps1`。

## 实机缺项
Win7 SP1 x64、Win10、异 DPI 双屏、RDP、真实 IME、Narrator/Inspect、原生另存为四路径、系统剪贴板。
复跑清单 `D3347-gaps-retry.md`。

## 交接
- 整线 FINAL：`reports/deepseek/v31/FINAL.md`；本包 end 为整线末标记，end = 分支 HEAD。
