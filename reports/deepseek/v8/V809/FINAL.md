# V809 · Windows 候选包与 SQL 发布前联审 · FINAL（D681–D710）

## 摘要

- 工作树：`…\long-run-v8\deepseek-ui`，分支 `v8-deepseek`；起始 `v8-V809-start` = `bf80c7c`（= V807-end）
- 结论：30 轮，PASS 25 / PARTIAL 5（D686 Win7 SDK 构建、D688 Win7 SP1 实机、D689 Win10 独立、D696 原生对话框/剪贴板、D699 IME/RDP/跨屏）/ BLOCKED 0。

## 五包 150 轮总览（本线）

| 包 | 轮次 | PASS | PARTIAL | BLOCKED |
| --- | --- | --- | --- | --- |
| V801 | D561–D590 | 27 | 3 | 0 |
| V803 | D591–D620 | 26 | 4 | 0 |
| V805 | D621–D650 | 28 | 2 | 0 |
| V807 | D651–D680 | 27 | 3 | 0 |
| V809 | D681–D710 | 25 | 5 | 0 |
| 合计 | 150 | 133 | 17 | 0 |

## 构建 / 探针台账（同一 HEAD，Win11 内核 AMD64, Go1.26.1, 本机 150%=144DPI）

| 命令 | 退出码 | 关键输出 |
| --- | --- | --- |
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | — |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `-smoke -render gdi` / `-smoke -render d2d` | 0/0 | PASS |
| `-paintprobe` | 0 | PASS（blank-moves=200 delta=0；gdi-handles 104→103） |
| `-keyboardprobe` | 0 | PASS（SQL 27 焦点区、0 空标签） |
| `-uia-probe` | 0 | `UIAutomationCore provider API available: true` |
| `GOARCH=amd64 go build` | 0 | sha256=`4A241CB1D61FD6E94094506A1A6F36230BFC2BBC7B0D3840DF81DD0EF1862032` |
| `GOARCH=386 go build` | 0 | sha256=`EFC10B6DA7DBCB021D71DDB8C27AA57592A15BF8FCE0506E04E721D309FA7375` |
| `scripts\build.ps1 -Win7` | — | 需 `-GoExe`（补丁 Go），本机无 → PARTIAL |

## 输入 / 反馈联审

- 输入(键盘/文本)走共享 `interaction_windows.go`（v7 已接线 `sql-find-input`/`filter`/`sql-obj-search`）。V805 新增组合态判定（beginCompose/commitCompose/shouldCancelComposition/dedupWMChar）供其调用。
- 导出走共享 `ops_windows.go`（exportCSV/writeCSV）；V803 以真实临时目录验证其 BOM/转义/公式保护/取消保留旧文件/行序/不重跑。
- UIA：V807 提供 provider 可枚举模型；真实 provider `WM_GETOBJECT` 属 Codex（最小 diff 见 V807 INTEGRATION）。

## 构建 vs 实跑差异

- 已执行：标准 amd64/386 构建 + 本机 GDI 自检 + paint/keyboard/UIA 探针。
- 未执行（环境缺失）：Win7 SDK 候选构建（需补丁 Go）、Win7 SP1 实机、Win10 独立实机、真实系统 DPI、RDP、跨屏、真实 IME、读屏、原生另存为对话框、真实系统剪贴板。
- **截图说明**：本 pass 桌面会话处于**锁屏**状态（锁屏时钟 12:37–12:38 截到），前台原生截图被阻塞；有效 UI 截图已在本会话前序 V801/V803/V805 的 `shots/` 捕获（真实渲染）。V809 窗口/DPI/紧凑矩阵重截为解锁后台的手测步骤，未虚增截图。

## 五包源码与证据摘录

- V801：`ui_v8_shell_geometry_windows_test.go`（居中/负坐标/超尺寸/单次 DPI）。
- V803：`ui_v8_sql_export_windows_test.go`（CSV BOM/引号/公式/取消/行序）。
- V805：`ui_v8_sql_input_windows.go(+_test)`（组合 append-once/cancel/WM_CHAR 去重）。
- V807：`ui_v8_a11y_windows.go(+_test)`（provider 可枚举模型 + sanitize + toggle）+ `native_windows.go` uiaExperimental 字段。
- V809：构建/探针/审计证据。

## 待实机清单（PARTIAL / 复现）

- **D686**：`scripts\build.ps1 -Win7 -GoExe <patchGo>` 构建候选。
- **D688**：Win7 SP1 实机 x64/x86 启动/窗口/主流程。
- **D689**：Win10 独立实机窗口/编辑器。
- **D696**：交互桌面另存为（覆盖/取消旧文件字节）+ 系统剪贴板复制。
- **D699**：真实 IME/RDP/跨屏。
- 另：V801 D582/583/584（多屏/Win7/Win10 真缩放/RDP）、V803 D592/607/615/616（授权 PG/对话框）、V805 D639/640（真实 IME）、V807 D667/668/675（Inspect/读屏/Win7）。
