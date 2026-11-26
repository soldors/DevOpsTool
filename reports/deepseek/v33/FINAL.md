# OpsTool v33 · DeepSeek 整线 FINAL
- 分支 `v33-deepseek`，基线 `v33-deepseek-baseline` = `41bbc911`。
- 250 轮：D33-01 50 + D33-02 50 + D33-03 50 + D33-04 50 + D33-05 50。
## 计数
| 包 | PASS | PARTIAL | BLOCKED |
| D33-01 | 42 | 8 | 0 |
| D33-02 | 42 | 8 | 0 |
| D33-03 | 44 | 6 | 0 |
| D33-04 | 42 | 8 | 0 |
| D33-05 | 37 | 13 | 0 |
| 合计 | 207 | 43 | 0 |
## 产品改动（所有权内）
1. 新增 `ui_v33_shell_focus_windows.go`：按 (hwnd,module,session) 记忆/回访键盘焦点；`chrome_windows.go paintFrame` 接入。
2. `live_catalog_windows.go`：`catalog-up` 读取中拒绝（父层误出栈修复）。
3. 焦点解析优先级修复：`sql-obj-search` 兜底置于 exact/sameKind/recalled 之后（修复 D24 回归）。
## 门禁
- `go test ./... -count=1`：1430 pass / 0 fail / 10 skip（skip 为环境门控）。
- x64/386 `go build ./...`=0；`go vet ./...`=0。
- 候选 conformance：GDI 冒烟 0、paintprobe PASS（104→103）、keyboardprobe 六模块 OK、外部 UIA dump ROOT 成功、关闭无残留。
## 候选（本地 dist/cand，源码 12508663）
| 候选 | 架构 | SHA256 |
| v33-win-x64 | x86-64 | D51AA4178401FD54FDA1DDA37936901C1E8B8031445ACB95E8E21FB77935ECE0 |
| v33-win-x86 | i386 | 0C92EE39D0FD90579E3D2BDC9331AE433CFB101FB13AFFBB9C20F35808574DA8 |
| OpsTool-Win7-x64 | x86-64 | 5C8CAC9C9BDB550475AD2D402AD523B360D9B3C76F374AC9FC78B2C3CBC39A3D |
| OpsTool-Win7-x86 | i386 | 7BD9DD1D618C638AAA651365E0676B81FE1D4D05F54CD71FA99AAAEDDED4F400 |
## 43 项 PARTIAL（全部环境缺项）
独占前台：实体双击/拖动、真实 IME、实体键、剪贴板、原生另存为、Narrator、Enter 打开目录项（需 live）。
目标机：Win7 x86/x64、Win10、Win11 独立机、异 DPI、负坐标屏、RDP。
跨线：Scintilla 原生子窗名暴露文档正文（交 Codex）。
## 交接
- 代码/证据/候选留本地；Codex 联审合并 3 个产品文件 + 新增 `ui_v33_*` 测试与 `tasks/long-run-v33/drivers/deepseek/*`。
