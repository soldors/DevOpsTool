# D33-05 · FINAL
轮次 D3801–D3850 · start = `v33-D33-05-start`（D33-04 end）。
## 状态（50/50：37 PASS / 13 PARTIAL / 0 BLOCKED）
- 候选身份 D3801–D3805：全 PASS（四候选 PE/SHA256/尺寸/smoke，源码 12508663）。
- 离线诊断 D3806–D3810：全 PASS（OK=0/MISSING=3/HASH=4/ARCH=5/SMOKE_FAIL=6 实测）。
- Win7 用户路径 D3811–D3815：D3811 PASS（历史范围）；D3812–D3815 PARTIAL（TARGET）。
- 标准系统 D3816–D3820：全 PARTIAL（Win10/Win11 独立机/125%）。
- 远程跨屏 D3821–D3825：D3825 PASS（模拟样本对应表）；其余 PARTIAL（TARGET）。
- 用户操作 D3826–D3830：全 PASS（复用本线真实入口）。
- 兼容探针 D3831–D3835：全 PASS（GDI 冒烟/paintprobe/keyboardprobe/UIA dump/无残留）。
- 证据差异 D3836–D3840：全 PASS（含本轮修复的焦点解析回归说明）。
- 整线查验 D3841–D3845：全 PASS（1430 pass/0 fail/10 skip、vet=0、双架构 build=0、四候选哈希、锚点摘要）。
- 最终交接 D3846–D3850：全 PASS（路径/源码与报告 SHA/计数/FINAL/末标签）。
## 产品改动（本包）
`ui_v33_shell_focus_windows.go` 焦点解析优先级修复：`sql-obj-search` 兜底移到 exact/sameKind/recalled 之后。
- 修前：`TestD24ObjectInspectorReturnsFocusToPaintedTree` 两子用例失败（焦点落搜索框）。
- 修后：全量 1430 pass / 0 fail。
## 门禁
`go test ./...`=1430 pass、0 fail、10 skip；x64/386 build=0；vet=0；候选探针全 PASS。
## 实机缺项（13 项 PARTIAL）
Win7 x86 新候选/x64（4）、Win10/Win11 独立/125%（5）、跨 DPI/负坐标/RDP（4）、Narrator（0 本包）、以及 D3811 外的前台项。
## 交接
- 末包 end `v33-D33-05-end`；整线 FINAL：`reports/deepseek/v33/FINAL.md`。
