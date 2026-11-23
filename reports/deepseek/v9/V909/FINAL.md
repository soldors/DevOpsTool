# V909 · Windows 兼容与 SQL 候选版本 · FINAL（D911–D960）

## 摘要

- 工作树：`…\long-run-v9\deepseek-ui`，分支 `v9-deepseek`；起始 `v9-V909-start` = `da771d7`（= V907-end）
- 结论：50 轮，PASS 41 / PARTIAL 9（D921/D923/D924 Win7 构建/实机、D929 多屏/RDP、D931 顶栏截图、D936 授权回环、D941/D942 前台 IME/剪贴板、D943 UIA 客户端）/ BLOCKED 0。

## 五包 250 轮总览（本线）

| 包 | 轮次 | PASS | PARTIAL | BLOCKED |
| --- | --- | --- | --- | --- |
| V901 | D711–D760 | 46 | 4 | 0 |
| V903 | D761–D810 | 44 | 6 | 0 |
| V905 | D811–D860 | 46 | 4 | 0 |
| V907 | D861–D910 | 46 | 4 | 0 |
| V909 | D911–D960 | 41 | 9 | 0 |
| 合计 | 250 | 223 | 27 | 0 |

## 命令与退出码（同一 HEAD，Win11 内核 AMD64, Go1.26.1, 本机 150%=144DPI）

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | — |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-smoke -render d2d` | 0/0 | PASS |
| `-paintprobe` | 0 | PASS（gdi-handles 104→103） |
| `-keyboardprobe` | 0 | PASS |
| `go run ./cmd/opstool -uia-probe` | 0 | `UIAutomationCore provider API available: true` |
| `GOARCH=amd64 go build` | 0 | sha256=`A90F4852F8F8B111DA64AAAFFA6D9D2FCAB45C8A1CE4A533BCB7F81CDF17B12F` |
| `GOARCH=386 go build` | 0 | sha256=`CCCE05845A2BAB1D8B41C479CDB552DABE989A8060D7E5061890C0A1A84F5DA6` |
| `scripts\build.ps1 -Win7` | — | 需 `-GoExe`（补丁 Go），本机无 → PARTIAL |

## 构建 vs 实跑差异

- 已执行：标准 x64/x86 构建 + 本机 GDI/D2D 自检 + paint/keyboard/UIA 探针 + 全量测试。
- 未执行（环境缺失）：Win7 SDK 候选（需补丁 Go）、Win7 SP1 / Win10 独立实机、真实系统 DPI、RDP、跨屏、真实中文 IME、读屏、Inspect 客户端、授权 PostgreSQL 回环、前台原生对话框/剪贴板。
- **截图说明（如实）**：本会话桌面**锁屏**，前台原生截图被阻塞；有效 UI 截图来自本会话前序 V801/V805 的 `shots/`（真实渲染）；V909 矩阵重截为解锁后手测项，未虚增截图。

## 五包源码与证据摘录

- V901：`ui_v9_sql_ime_windows.go(+_test)`（IME append/empty/twice/surrogate/fullwidth）。
- V903：`ui_v9_sql_session_windows.go(+_test)`（active-after-remove/close-running/late-event）。
- V905：`ui_v9_sql_export_windows.go(+_test)`（进度/取消/终态 + reclick-no-restart）。
- V907：`ui_v9_a11y_windows.go(+_test)`（provider 导航/坐标/可见性/缩放）。
- V909：候选构建/探针/审计。

## 待实机清单（PARTIAL / 复现）

- **Win7**：`.\scripts\build.ps1 -Win7 -GoExe <patchGo>` 编译 x64/x86 → Win7 SP1 启动/窗口/SQL/取消/字体/剪贴板/只读绑定。
- **真实 DPI/RDP/跨屏**：目标系统 100/125/150%、RDP 重连、多屏负坐标。
- **真实中文 IME**：解锁桌面启用微软拼音，在 sql-obj-search/sql-find-input/filter 组合/提交/取消/候选位置。
- **读屏/Inspect**：Narrator/NVDA + Accessibility Insights 枚举 UIA 控件树（接线 WM_GETOBJECT 后）。
- **授权 PostgreSQL 回环**：`OPSTOOL_PG_LIVE=1 OPSTOOL_PG_HOST=… … go test -tags live ./internal/adapters/postgres`。
- **前台原生对话框/系统剪贴板**：交互桌面另存为/覆盖/取消 + 复制原值读回。
