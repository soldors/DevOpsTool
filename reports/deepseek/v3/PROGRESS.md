# DeepSeek · 原生界面 D51–D80 进度

工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v3\deepseek-ui`
隔离分支：`v3-deepseek-ui`
任务基线：`78f54a3 Prepare independent agent tasks for rounds 51 to 80`（其父 `038f2af` 已评审合并基线）
写入范围：`cmd/opstool/`、`internal/editor/`、`reports/deepseek/v3/`

## 环境

- 系统：Windows 10.0.26300（Win11 内核）、AMD64，2026-11-22 采样
- Go：go1.26.1 windows/amd64
- 渲染：GDI 自绘（默认，双缓冲 + 局部悬停刷新）；`-render d2d` 兼容自检
- 会话 DPI：150%（144 DPI）
- 构建缓存：为避免沙箱外写，使用工作区内 `.gocache`、`.gotmp`（`$env:GOCACHE`/`$env:GOTMPDIR`）
- 原生断言：调用 go 时不得使用 `2>&1 |` 管道（沙箱命名管道限制），直接执行取尾部输出

## 基线核对（D51 采集）

- `git branch --show-current` → `v3-deepseek-ui`；`git log -1` → `78f54a3`；`git merge-base --is-ancestor 038f2af HEAD` → 0
- `go build ./...` → 0
- `go vet ./...` → 0
- `go test ./...` → 全部 ok（postgres/ssh/httpsvc/apicfg/credentials/audit 等）
- `go run ./cmd/opstool -smoke -render gdi` → 0，PASS Win32 GDI（3000 UI callbacks）
- `go run ./cmd/opstool -smoke -render d2d` → 0，PASS Direct2D
- `go run ./cmd/opstool -render gdi -paintprobe` → RESULT=PASS（全窗重绘 20/双缓冲命中 21，空白移动 0，句柄 45→44）
- `go run ./cmd/opstool -keyboardprobe` → RESULT=PASS（6 模块焦点链，blank_labels=0）

## 逐轮状态

| 轮次 | 状态 | 摘要 |
| --- | --- | --- |
| D51 | 已通过（三处待实机入口已复现登记） | 新增 `cmd/opstool/d51_harness_windows_test.go`（6 用例：SQL 样本可复跑、匿名 API 无认证且 idle、字体图标锚点 96/120/144、双缓冲重绘锚点、焦点注册表标签、三处待验入口登记），`go test -run TestD51` 6/6 PASS。新增可复跑验收入口 `reports/deepseek/v3/accept.ps1`。原生对照样本截图（150% DPI 实机抓取）：`shots/D51-sql-light.png`（SQL 首屏：订单状态核验 / orders-prod / PostgreSQL / 只读徽标 / 运行停止）、`shots/D51-api-light.png`（API：集合/GET/环境预览/认证 无认证）。build/vet/test 全 0；GDI↔D2D 冒烟 PASS；paintprobe/keyboardprobe PASS。三处待验入口：真实 IME、真实 100%/125% DPI 与多系统、屏幕阅读器+长值原值查看/复制。 |
| D52 | 已通过（真实 IME 待实机） | 新增 `cmd/opstool/ime_windows.go`：WM_IME_STARTCOMPOSITION/COMPOSITION/ENDCOMPOSITION/SETCONTEXT 处理、`imm32` 读组合串（GCS_COMPSTR/RESULTSTR）、组合窗口定位、`imeCompose` 纯逻辑（update/commit/cancel）。重构 `interaction_windows.go`：抽出 `applyTextToFocus`/`applyBackspaceToFocus`，WM_CHAR 与 IME 提交共用同一路径，覆盖 filter/api-url/api-body/api-hkey/api-hval/ssh-form-field/ssh-input/trace/audit/inv 搜索框。单测 `TestD52*`（组合更新/提交/回退/取消、提交写入 api.url、退格按 rune 删除）5/5 PASS。build/vet 0、GDI 冒烟 PASS。真实输入法组合态/候选窗/中英混排按待实机。 |
| D53 | 已通过（屏幕阅读器播报待实机） | 新增内联模态键盘焦点收敛：`interaction_windows.go` 增加 `modalFocusScope()`，主机指纹确认/变更阻断打开时 Tab 焦点只在 `hostkey-*` 按钮内循环（不再逃到被遮罩的底层控件）；Esc 优先 `rejectHostKey()` 并 `restoreFocus()` 回到发起处。三流程可读名称复核：认证（conn-save/cancel/test/popup-cancel）、指纹确认（接受指纹/取消/关闭）、下载（原生另存为 OS 对话框天然可访问）。单测 `TestD53*`（Tab 收敛、变更仅关闭无就地接受、标签非空、Esc 关闭）4/4 PASS；keyboardprobe 6 模块 PASS。截图 `shots/D53-hostkey-prompt.png`、`D53-hostkey-changed.png`（变更阻断态，危险红、完整指纹、无就地接受）。真实讲述人/NVDA 播报覆盖待实机。 |
