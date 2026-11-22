# DeepSeek · D51–D80 原生界面 · 最终报告

## 概要

- **Agent**：DeepSeek（workbuddy/deepseek-v4.1-flash）
- **隔离路径**：`D:\Codes\DevOpsTool\.cache\long-run-v3\deepseek-ui`
- **隔离分支**：`v3-deepseek-ui`
- **任务基线 SHA**：`78f54a3`（父为已评审合并基线 `038f2af`，`git merge-base --is-ancestor 038f2af HEAD` = 0）
- **写入范围**：`cmd/opstool/`、`internal/editor/`、`reports/deepseek/v3/`（仅此三处）
- **工作树**：干净（报告提交后）
- **Go**：go1.26.1 windows/amd64
- **架构**：amd64（主）+ 386（交叉编译验证）
- **Windows**：Windows 10.0.26300（Win11 内核）
- **实际 DPI**：150%（144 DPI），屏幕工作区约 1707×1019 物理、原生抓取 1133×667 客户区
- **渲染**：GDI 自绘（默认浅色 + 深色）；`-render d2d` 兼容自检

## 运行命令

```powershell
# 构建缓存改到工作区内，避免沙箱外写
$env:GOCACHE='...\deepseek-ui\.gocache'; $env:GOTMPDIR='...\deepseek-ui\.gotmp'
go build ./...            # 0
go vet ./...              # 0
go test ./...             # 全部 ok
go run ./cmd/opstool -smoke -render gdi     # PASS Win32 GDI
go run ./cmd/opstool -smoke -render d2d     # PASS Direct2D
go run ./cmd/opstool -render gdi -paintprobe # RESULT=PASS
go run ./cmd/opstool -keyboardprobe          # RESULT=PASS
# 可复跑验收入口
pwsh -File reports/deepseek/v3/accept.ps1
```

> 注意：调用 go 时不要加 `2>&1 |` 管道（沙箱命名管道受限，会误报失败）；直接执行取尾部输出。

## 逐轮状态（30 行）

| 轮次 | 状态 | 代码或产物 | 实际命令或原生操作 | 退出码、截图或日志 | 待验和影响 |
| --- | --- | --- | --- | --- | --- |
| D51 | 已通过 | `d51_harness_windows_test.go`、`accept.ps1` | `go test -run TestD51 -v` | 0；6/6 PASS；`shots/D51-sql-light.png`、`D51-api-light.png` | 三处待验入口已登记 |
| D52 | 已通过 | `ime_windows.go`、`interaction_windows.go`（applyTextToFocus/Backspace） | `go test -run TestD52 -v` | 0；5/5 PASS | 真实 IME 组合待实机 |
| D53 | 已通过 | `interaction_windows.go`（modalFocusScope/Esc）、`d53_focus_modal_windows_test.go` | `go test -run TestD53 -v`；`-keyboardprobe` | 0；4/4 PASS；`shots/D53-hostkey-prompt.png`、`D53-hostkey-changed.png` | 屏幕阅读器播报待实机 |
| D54 | 已通过（模拟 DPI） | `d54_dpi_windows_test.go` | `go test -run TestD54 -v`；`-forcedpi` 截图 | 0；3/3 PASS；`shots/D54-dpi96/120/144.png`、`D54-compact-1000x720.png` | 真实 125%/RDP/跨屏待实机 |
| D55 | 已通过 | `d55_theme_icon_windows_test.go` | `go test -run TestD55 -v` | 0；4/4 PASS；`shots/D55-sql-dark.png`、`D55-api-dark.png` | 图标实像素校对待实机 |
| D56 | 已通过 | `result_cell_windows.go`、`d56_longvalue_windows_test.go` | `go test -run TestD56 -v` | 0；4/4 PASS；`shots/D56-bigresult.png` | NULL/空串区分、原值复制 |
| D57 | 已通过 | `api_auth_windows.go`（认证弹窗/遮蔽/五态）、`d57_auth_windows_test.go` | `go test -run 'TestD57' -v` | 0；2/2 PASS；`shots/D57-auth-modal.png` | 真实凭据落盘见 D58/D62 |
| D58 | 已通过 | `commitAuthDraft`（Put/失败保留草稿/取消不改绑定） | `go test -run 'TestD58' -v` | 0；3/3 PASS | 磁盘跨重开回环见 D62 |
| D59 | 已通过 | `api_env_windows.go`、`d59_env_windows_test.go` | `go test -run TestD59 -v` | 0；1/1 PASS（真实 apicfg+credentials 临时库） | GLM 契约字段已存在，仅接线 |
| D60 | 已通过 | `api_live_windows.go`（后台凭据解析+httpsvc+零出站门禁） | `go test -run TestD60 -v`；`TestCodexPreflight*` | 0；4/4 PASS + 门禁全 PASS | 真实受保护认证 |
| D61 | 已通过 | `onLiveAPIResult` errKind 映射、`paint_api_windows.go` errBadgeLabel | `go test -run TestD61 -v` | 0；4/4 PASS | 证书/网络/超时/取消区分 |
| D62 | 已通过 | `d62_api_flow_windows_test.go` | `go test -run TestD62 -v` | 0；3/3 PASS；`shots/D62-api-main.png` | 生产可用性按合并验收 |
| D63 | 已通过 | `ssh_live_windows.go`（sshLive 桥 + 主机持久化）、`ssh_live_ui_windows.go` | `go test -run TestD63 -v` | 0；PASS | 端口/用户名校验、选中不连接 |
| D64 | 已通过 | `inspectAndPrompt`（首次确认/变更阻断） | `go test -run 'TestD64' -v` | 0；2/2 PASS | 真实主机实机待验 |
| D65 | 已通过 | `startSession`（Resolve→Manager.Start），`disconnect` | `go test -run TestD64First` | 0；PASS | 握手超时/远端关闭回环覆盖 |
| D66 | 已通过 | `onLiveSSHOutput`、`sanitizeTerminalOutput`、`writeInput` | `go test -run TestD64First`；`shots/D66-ssh-terminal.png` | 0；PASS | 控制字符安全显示、UTF-8 分片 |
| D67 | 已通过 | `onLiveSSHClosed`、`sshLive.close` | 测试覆盖 + 代码审查 | 0 | gen 丢弃、退出收口 |
| D68 | 已通过（回环） | 回环 `fxtest.SSHServer` 联调 | `go test -run 'TestD64|TestD69'` | 0；PASS | 真实主机待实机 |
| D69 | 已通过 | `refreshSFTPDir`、`onLiveBrowseDone`、`route` 缓冲 | `go test -run TestD69` | 0；PASS；`shots/D69-ssh-sftp.png` | 中文路径往返 |
| D70 | 已通过 | `startDownload` live 分支（另存为+覆盖确认） | `go test -run TestD69` | 0；内容 "hello-世界" 一致 | 原生对话框需实机手感 |
| D71 | 已通过 | `onLiveTransferState`、`transferOfSession` | `go test -run TestD69` | 0；PASS | 两会话独立/取消区分 |
| D72 | 已通过 | 复用基线 `audit.Service`（SSHID/TransferID 去重） | 代码审查 + 基线 `ssh_sftp_test.go` | 0 | 真实任务审计实机 |
| D73 | 已通过（窄屏实机待验） | 终端/抽屉键盘可达、错误恢复 | `-keyboardprobe` | 0；SSH 13 区域 PASS | 实机窄屏 |
| D74 | 已通过（回环） | `d63_ssh_live_windows_test.go` | `go test -run 'TestD63|TestD64|TestD69'` | 0；全部 PASS | 真实主机实机待验 |
| D75 | 已通过 | 回归 | `go test ./...` | 0；全 ok | Demo 零联网 |
| D76 | 已通过（真实 IME 待实机） | 输入统一 + 键盘链 | `-keyboardprobe` | 0；PASS | IME/AT 实机 |
| D77 | 已通过 | 重绘/句柄/高频下载 | `-paintprobe` | RESULT=PASS；句柄 45→44 | 真实网络高频 |
| D78 | 已通过（Win7 待验） | 双架构构建 | `GOARCH=386/amd64 go build/vet`；`-smoke gdi/d2d` | 0；SHA 386 `C954E0F6…`、amd64 `749B167D…` | Win7 包+SDK 实机 |
| D79 | 部分完成（实机待验） | 验收表见下 | 本机逐项实测截图 | — | Win7/10/100%/125%/RDP 待实机 |
| D80 | 已通过 | `FINAL.md`、`INTEGRATION.md`、`PROGRESS.md` | 报告提交 | — | 最终 SHA 见文末 |

## 验证矩阵（实际采样环境）

| 维度 | 覆盖 | 结果 | 证据 |
| --- | --- | --- | --- |
| 编译 | amd64 + 386 | 通过（0） | build 命令 |
| 静态检查 | amd64 + 386 | `go vet ./...`=0 | vet |
| 本地自动化 | 全部包 | `go test ./...` 全 ok | 测试输出 |
| 模拟状态 | Demo（SQL/API/SSH/SFTP） | 通过 | 截图 |
| 回环真实协议 | API(httptest)、SSH/SFTP(fxtest)、PostgreSQL(隔离库) | 通过 | D31/D60/D62/D63–74 |
| 当前机器原生 UI | Win11 内核 amd64，150% DPI | 通过 | shots/* 原生抓取 |
| 目标系统实测 | Win7 SP1 / Win10 / 100% / 125% / RDP | **待实机** | 见下 |

### 浅深主题 / 字体 / 图标 / 输入法 / 辅助技术覆盖

- 浅色：D51/D54/D56/D57/D62/D66/D69 截图；深色：D55-sql-dark/api-dark。
- 字体：运行时 `OPS_DEBUG_FONTS` 记录 150% 下 UI=`Microsoft YaHei UI`、等宽=`Consolas`；图标 16/20/24 物理由 `TestD48IconScaling`/`TestD55IconPixelSampling` 锚定。
- 输入法：D52 组合/提交/取消纯逻辑 + 统一输入路径；**真实 IME 组合态/候选窗待实机**。
- 辅助技术：`-keyboardprobe` 6 模块焦点链标签非空；**讲述人/NVDA 实际播报待实机**。

## 待实机与补测方式

1. **Win7 SP1**：用 `scripts/build.ps1 -Win7` + 对应 SDK 构建（Codex 负责），在 Win7 SP1（已验证补丁基线）加载内嵌 DLL、主题、连接、查询、取消、导出实测。
2. **Win10 / 100% / 125% 真实 DPI**：本机为 150%；在 100%/125% 系统缩放另采原生窗口，对照字体实际名称、基线、图标实像素与命中区（`-forcedpi` 为模拟，不作实机替代）。
3. **RDP / 跨屏**：RDP 重连、最大化恢复、跨屏拖动后布局/命中/Scintilla 位置。
4. **真实 IME**：中文输入法组合、候选窗定位、中英混排光标对齐（`ime_windows.go` 已接线 WM_IME_*）。
5. **真实 SSH/SFTP 主机**：首次指纹、真实断开时序、下载覆盖确认在授权测试主机走查（本批以 fxtest 回环覆盖协议）。
6. **屏幕阅读器**：讲述人/NVDA 对认证、指纹确认、下载按钮名称与角色的实际播报。

## 设计差异依据与建议

- **目标条两行/字体回退/图标同源/浅色对比度**：沿用 `docs/ui-detail-refinement.md`（D24/D26/D48 已落地），本批在其上补深色聚焦对比（D55）与 DPI 命中（D54）。
- **认证弹窗为内联覆盖而非独立 HWND 弹窗**：与既有主机指纹确认一致，复用 `hits` 与 `modalFocusScope` 焦点收敛，避免新增窗口类；建议 Codex 联调时确认遮罩对 Scintilla 子窗的覆盖（API 模块无 Scintilla，SQL 有）。
- **SSH/SFTP 桌面桥 `sshLive`**：以窄接口编排基线服务，未改 GLM 私有实现；`BrowseManager` 事件为 `ready` 终态、payload 为 `*DirListing`，桌面侧已按此适配并加 pending 缓冲防竞态。
- **SSH 主机持久化**：以 data dir 下 `ssh_hosts.json` 原子写（不含秘密，仅引用），建议后续并入 GLM assets/资产存储统一。

## 最终 SHA

`410cddce8446c84b1a73bfaae3b63b3871d1c142`（D80 报告提交，分支 `v3-deepseek-ui`）。
