# D3350 · FINAL 与交给 Codex 的合并建议
## 本包与整线
- 五包 250 轮：D31-01 50/50、D31-02 50/50、D31-03 50/50、D31-04 50/50、D31-05 50/50。
- 分支 `v31-deepseek`，起点 `v31-baseline`(5e55a30b)，产品基线 bf5bc496。
## 交付物
- 每包 `PROGRESS.csv` 50 行 + FINAL/INTEGRATION + checks/shots 证据；整线 `reports/deepseek/v31/FINAL.md`。
- 四候选（x64/x86/Win7x64/Win7x86）哈希与冒烟见 D3349；候选二进制留本地 dist，不进 Git。
## 产品改动（2 处）
1. `font_windows.go pickAvailable` 空栈 panic 守卫。
2. `chrome_windows.go paintFrame` 缩放重排后保留查找输入焦点。
## 合并建议（Codex）
1. 仅需审核 `cmd/opstool/ui_v31_*_windows_test.go`（新增测试）与上述 2 个产品文件；
2. 其余为 reports/ 证据，合并时保留；
3. 未改动公共窗口过程/Core/GLM，冲突面小；
4. 实机缺口（Win7x64/Win10/异DPI/RDP/IME/Narrator/原生另存为）继续按 D3347 清单复跑。
## 结论
本线交付可收件（READY_WITH_GAPS，PARTIAL 均为环境缺项，非产品缺陷）。
