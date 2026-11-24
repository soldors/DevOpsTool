# G10 · 非 SQL 用户路径验收索引 · RESULT

Status: PASS

Evidence: LOCAL|checks/candidate-sha256.txt
Evidence: LOCAL|checks/G10-index.md

## 结论

- 稳定候选：本线源码构建 x64 exe，SHA256 记录于 candidate-sha256.txt（构建命令 `go build -o opstool-v18-glm-x64.exe ./cmd/opstool`，基线 day-v18-follow-up-base）。
- 验收索引（G10-index.md）：API/SSH/SFTP/资产/审计/关窗回收六段最短操作清单，逐条标注验证层——当前机真实桌面（G1 连接、G5 剪贴板实测 ✓）、回环（G1/G2/G4/G7/G8 ✓）、目标机待验（Win7 x86、真实 DPI——沿用 night-v17 FINAL 缺项口径）。
- 可复跑夹具：TestDayV18G1Serve/G2Serve/G3Serve（本线 ui_v18_modules_followup_windows_test.go）+ 驱动脚本 G1/G2/G3/G5（各任务 checks/ 内）。
- 供 Codex 次次收件逐项对照。
