# OpsTool v34 · GLM 整线 FINAL
- 分支 `v34-glm`，基线 `v34-glm-baseline` = `dd161c05`。
- 250 轮：G34-01..G34-05 各 50 轮。
## 计数
| 包 | PASS | PARTIAL | BLOCKED |
| G34-01 | 45 | 5 | 0 |
| G34-02 | 47 | 3 | 0 |
| G34-03 | 19 | 31 | 0 |
| G34-04 | 48 | 2 | 0 |
| G34-05 | 40 | 10 | 0 |
| 合计 | 199 | 51 | 0 |
## 产品改动（GLM 所有权内）
1. `cmd/opstool/ui_v34_modules_api_flow.go`（新增）：集合检索、选择收敛、按稳定 ID 复制请求、脱敏摘要、磁盘↔UI 规格映射。
2. `cmd/opstool/ui_v34_modules_api_compare.go`（新增）：响应最小摘要、可比性判定、差异维度、会话清空/释放、最新发送胜出。
3. 测试：`ui_v34_modules_api_flow_test.go`、`ui_v34_modules_api_save_windows_test.go`、`ui_v34_modules_api_compare_test.go`。
## 候选（本地 dist/cand）
| 候选 | 架构 | SHA256 |
| glm34-win-x64 | x86-64 | F7A7B98A42EE21BBC608EFA319287C86FAE3D382F6A46393A713836941E4DFA5 |
| glm34-win-x86 | i386 | B1C87C391AB19EDB3FE376FBEEF1E1FF7CFE9035819906A224210109FA9A4A35 |
| GLM34-Win7-x64 | x86-64 | DC7393B46B6AF49FA6E7C3594903860DC6147574A4A248266F8737F413BE9D4E |
| GLM34-Win7-x86 | i386 | C1CC7D90C3E35BECC764FCBD0C73F00F188E6004DB4E8A0528869DBE200B175B |
## 门禁
全仓 16 包 ok / 0 FAIL；vet=0；build amd64=0、386=0；paintprobe RESULT=PASS（GDI 104→103）；keyboardprobe 6 模块 OK。
## 51 项 PARTIAL（环境缺项）
真实 SFTP/SSH 回环服务（G34-03 大量）、独占桌面实体输入/剪贴板/IME/原生对话框（G3881–G3885、G3935、G3939–G3940、G3968–G3969、G3984–G3985、G4014、G4045、G4076–G4080）、目标系统（Win7 x86/x64、Win10、异 DPI、RDP：G4081–G4085）。
## 交接
- 报告：本文件、`RESUME.md`、`RECONCILIATION.csv`（250 行），各包 `FINAL.md`/`INTEGRATION.md`/`checks/`。
- 复跑：`status.ps1 -Agent GLM -RequireComplete`，各包 `-Package G34-0X -RequireComplete`。
