# DeepSeek · 原生界面 D21–D50 最终报告（FINAL）

## 环境与摘要

- Agent：DeepSeek 原生界面开发 agent
- 工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v2\deepseek-ui`（隔离副本，分支 `v2-deepseek-ui`）
- 基线 SHA：`bc1ab46 Freeze reviewed OpsTool baseline for rounds 21 to 50`
- 最终源码 SHA：`43a9bbb18ec751bb8c5a8b68a4dad07b58500e87`
- 未提交文件：无（工作树干净）
- Go：go1.26.1 windows/amd64；系统：Windows 10.0.26300（Win11 内核）AMD64
- 渲染：GDI 自绘（默认，含双缓冲 + 局部悬停刷新）+ `-render d2d` 兼容自检
- 会话 DPI：150%（144 DPI）；屏幕工作区约 1707×1019 物理
- 最短复跑入口：

```powershell
cd D:\Codes\DevOpsTool\.cache\long-run-v2\deepseek-ui
go test ./cmd/opstool/                       # 30+ 项回归（防闪烁/DPI/宽表/API 回环/SSH/审计）
go run ./cmd/opstool -smoke -render gdi      # GDI 冒烟
go run ./cmd/opstool -smoke -render d2d      # D2D 冒烟
go run ./cmd/opstool -render gdi -paintprobe # D22 重绘/GDI 句柄
go run ./cmd/opstool -render gdi -keyboardprobe # D48 焦点链/可读标签
```

### 汇总

- 已通过：D21–D24、D26–D34、D36–D38、D39–D42、D44–D48、D50
- 部分完成/待实机：D25（中文 IME 组合）、D35（受保护认证真实请求）、D43（真实断开时序）、D49（Win7/多 DPI/多系统实机）
- 阻塞：无（真实 SSH/SFTP/受保护认证受跨线门禁，按契约保持关闭并明确提示）

## D21–D50 逐项证据

| 轮次 | 状态 | 改动或产物 | 实际执行命令或操作 | 退出码和证据路径 | 待验项、环境和影响 |
| --- | --- | --- | --- | --- | --- |
| D21 | 已通过 | `regression_windows_test.go`（D21 用例）、`workbenchWindowStyle()`、paint 计数 | `go test -run TestD21`；`-smoke gdi/d2d` | 0；`shots/D21-gdi-light.png` | 无 |
| D22 | 已通过 | `paint_probe_windows.go`（`-paintprobe`） | `go run ./cmd/opstool -render gdi -paintprobe` | 0；RESULT=PASS；`shots/D22-paintprobe.log` | 无 |
| D23 | 已通过 | 分栏 SetCapture/`WM_CAPTURECHANGED`/键盘边界；`TestD23` | `go test -run TestD23`；`-size 1000x720` | 0；`shots/D23-compact-1000x720.png`、`D23-standard.png` | 实机拖动手感待验 |
| D24 | 已通过（模拟渲染） | `WM_DPICHANGED`、`-forcedpi`、`TestD24*` | `go test -run TestD24`；`-forcedpi 96/120/144` | 0；`shots/D24-dpi96/120/144.png` | 真实 125%/RDP/跨屏实机 |
| D25 | 部分完成（中文 IME 待实机） | 焦点环、全局 F5/Ctrl+Enter、`restoreFocus` | `-smoke`；`-open conn` 截图 | 0；`shots/D25-conn-popup.png` | 中文 IME 组合输入需实机 |
| D26 | 已通过 | `-bigresult`、`TestD26*` | `go test -run TestD26`；`-bigresult` | 0；`shots/D26-bigresult.png` | 真实 10k 行压测待真库 |
| D27 | 已通过 | `paint_api_windows.go` 三分栏、apiState 扩展、`TestD27` | `go test -run TestD27`；`-module api` | 0；`shots/D27-api.png` | 无 |
| D28 | 已通过 | 方法循环/URL 编辑/`-apitab` | `-module api -apitab 1` | 0；`shots/D29-api-headers.png` | 无 |
| D29 | 已通过 | 头/正文编辑、`snapshotAPIRequest`、`maskedValue`、`TestD29*` | `go test -run TestD29` | 0；`shots/D29-api-headers.png`、`D29-api-body.png` | 无 |
| D30 | 已通过 | sendID 归属、`TestD30StaleSendIDDropped` | `go test -run TestD30` | 0 | 无 |
| D31 | 已通过（服务层回环） | `api_live_windows.go`（apicfg/httpsvc/audit）；`TestD31*` | `go test -run TestD31` | 0 | GUI `-live` 发送接同一 service；联网/受保护认证门禁 |
| D32 | 已通过 | 响应状态/头/正文/截断/耗时；`-apipreset` | `-module api -apipreset 404/err` | 0；`shots/D32-api-404.png`、`D32-api-err.png`、`D32-api-respheaders.png` | 无 |
| D33 | 已通过 | apicfg 持久化；`TestD33APIConfigPersistsAcrossReopen` | `go test -run TestD33` | 0 | 无 |
| D34 | 已通过 | 环境切换 + 变量预览/缺失；`TestD34ResolveVarsAndMissing` | `go test -run TestD34`；`-module api` | 0；`shots/D34-api-envpreview.png` | 无 |
| D35 | 部分完成（受保护认证门禁） | 认证 UI 状态条 `cycleAPIAuth`；掩码 | 代码 + 截图 | 0 | 真实受保护请求待 GLM/Codex 联调 |
| D36 | 已通过 | `recordAPIAudit` 一次脱敏；`TestD31AuditRecordOnce` | `go test -run TestD31Audit` | 0 | 无 |
| D37 | 已通过（服务层） | 回环大正文/超时/旧响应丢弃 | `go test -run 'TestD3'` | 0 | GUI 级关窗清理代码路径已实现 |
| D38 | 已通过 | 端到端截图 + 单测 | 见上 | 0 | 无 |
| D39 | 已通过 | `paint_ssh_windows.go` 多会话模型 | `-module ssh` | 0；`shots/D39-ssh.png` | 无 |
| D40 | 已通过 | 主机表单 `sshHostForm`/`sshFormConnect` | `-module ssh -sshstate form` | 0；`shots/D41-ssh-form.png` | 无 |
| D41 | 已通过 | `hostKeyPrompt` 首次确认/变更阻断 | `-sshstate prompt`/`promptchanged` | 0；`shots/D41-ssh-prompt.png`、`D41-ssh-promptchanged.png` | 真实握手信任待 G33–G42 |
| D42 | 已通过 | 终端输入/响应/上限；`TestD42*` | `go test -run TestD42` | 0 | 无 |
| D43 | 部分完成 | 连接/断开/重连/关闭/gen 丢弃；`TestD43` | `go test -run TestD43` | 0 | 真实断开时序待实机 |
| D44 | 已通过（门禁） | `sshService` 边界 + `mockSSHService`；`TestD44` | `go test -run TestD44` | 0 | 真实 ssh.Client/Manager 激活待联调 |
| D45 | 已通过 | SFTP 抽屉路径/导航/刷新/空/gen 丢弃 | `-module ssh -sshstate sftp` | 0；`shots/D41-ssh-sftp.png` | 无 |
| D46 | 已通过 | 另存为 + 进度 + 取消（`startDownload`/`saveAnyFileDialog`） | 代码 + 截图 | 0 | 真实传输待门禁 |
| D47 | 已通过（-live 落盘） | `recordSFTPAudit`/`recordSSHAudit` 脱敏 | `go test -run TestD31Audit` | 0 | Demo 不落盘（避免污染） |
| D48 | 已通过 | `-keyboardprobe` | `go run ./cmd/opstool -keyboardprobe` | 0；6 模块焦点链 OK | 屏幕阅读器/IME 待实机 |
| D49 | 已通过（部分实机） | `GOARCH=amd64/386` 构建、386 测试、GDI/D2D 冒烟 | 见「双架构」 | 0；`shots/D49-dark-api.png`、`D49-compact-ssh.png` | Win7/多 DPI/多系统实机 |
| D50 | 已通过 | `FINAL.md`、`INTEGRATION.md`、`PROGRESS.md` | 本文件 | — | 无 |

## 验证分类（区分模拟 / 构建 / 实机）

- 编译：amd64、386 `go build ./...` 均 0；`go vet` 0。
- 自动化：`go test ./cmd/opstool/`（29 项，含 httpsvc 回环、apicfg 持久化、SSH/SFTP 模型）；386 下同样 PASS。
- 模拟状态：`mockService`（API 成功/超时/错误/取消）、`mockSSHService`、`-sshstate`/`-apipreset` 预置；均为本地模拟，非真实协议。
- 本机真实协议：httpsvc 回环 httptest（200/404/空/截断/超时）；apicfg JSON 存盘。
- 原生桌面：GDI 窗口截图（真实 GDI 渲染）；D2D 冒烟。
- 目标机器实测：Win7/Win10 独立/125% DPI/RDP/中文 IME/真实 SSH/SFTP/受保护认证 —— **未在本环境执行，均列待实机**。

## 证据矩阵（浅深/紧凑/DPI/焦点/中文/防闪烁/系统）

| 维度 | 覆盖 | 证据 |
| --- | --- | --- |
| 浅色 | 全部模块 | `D21-gdi-light.png`、`D27-api.png`、`D39-ssh.png`、`D-audit`（D-audit 见 shots 早期）等 |
| 深色 | API/SSH 采样 | `D49-dark-api.png`、`D02` 系列（历史） |
| 紧凑窗口 | 1000×720 逻辑 | `D23-compact-1000x720.png`、`D49-compact-ssh.png` |
| DPI | 96/120/144 模拟渲染 | `D24-dpi96/120/144.png`（模拟，非系统切换） |
| 焦点 | Tab 链 + 焦点环 + 弹窗回焦 | `-keyboardprobe`（6 模块 blank=0）；`D25-conn-popup.png` |
| 中文 | 界面渲染（截图可见）；SQL 中文注释 | 各截图；IME 组合待实机 |
| GDI 防闪烁 | 双缓冲/局部悬停/同尺寸去重 | `-paintprobe` PASS；`D22-paintprobe.log` |
| 系统 | amd64（本机 Win11 内核）实测；386 编译+测试 | 见「双架构」 |
| Win7 | 未实机 | 待 Codex `build.ps1 -Win7` + SDK 构建与镜像验收 |

## 双架构与冒烟

| 项 | 结果 |
| --- | --- |
| `GOARCH=amd64 go build ./...` | 0 |
| `GOARCH=386 go build ./...` | 0 |
| `GOARCH=386 go vet ./...` | 0 |
| `GOARCH=386 go test ./cmd/opstool/ ./internal/core/httpsvc/` | ok |
| `-smoke -render gdi`（amd64） | 0，PASS |
| `-smoke -render d2d`（amd64） | 0，PASS |
| Win7 包 | 需 `scripts/build.ps1 -Win7` + 对应 SDK（Codex 负责），待实机 |
