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
| D54 | 已通过（模拟 DPI；真实跨屏/RDP 待实机） | 新增 `d54_dpi_windows_test.go`：`setWindowLimits` 上限按显示器工作区裁剪且 minTrackSize≤工作区（1024×768 可放下）、1000×720 紧凑布局编辑器/结果/分栏几何有效且侧栏=紧凑宽、编辑器内嵌矩形（Scintilla 位置）96→120≈1.25、96→144≈1.5 等比不越界。3/3 PASS。现有 `WM_DPICHANGED` 链（重建字体→重设面板主题→relayout 重定位 Scintilla）经审查。截图（模拟 `-forcedpi`）：`shots/D54-dpi96.png`、`D54-dpi120.png`、`D54-dpi144.png`、`D54-compact-1000x720.png`（紧凑：导航缩写、格式化收纳「更多」、运行/停止/环境/只读仍可见）。真实 100%/125% 系统 DPI、跨屏、RDP 重连、最大化恢复按待实机。 |
| D55 | 已通过 | 新增 `d55_theme_icon_windows_test.go`：焦点 Accent 对浅/深主题 Panel/Canvas/Rail 对比度均≥3.0（4/4 通过）、Selected≠Canvas 且 Text/Selected≥4.5、Warning/WarningBg 与 Muted/Rail 均≥4.5、图标 16/20/24 逻辑在 100/125/150% 采样为 16/20/24 物理且 pen≥1。4/4 PASS。字体实际名称由运行时诊断（OPS_DEBUG_FONTS）记录（本机 150%：UI=Microsoft YaHei UI，等宽=Consolas）。截图 `shots/D55-sql-dark.png`、`D55-api-dark.png`（深色 SQL 首屏：只读深色徽标、活动标签下划线、主按钮）。 |
| D56 | 已通过 | 新增 `result_cell_windows.go`：`resultSnapshot.nulls` 平行记录 NULL；`isNull/cellText/cellOriginal/rowOriginal`（NULL→"NULL" 标记、空串→""）。网格 NULL 用 Muted 色显式显示 "NULL"，与空串空白区分；详情抽屉用 `visibleRowOrder` 映射绝对行还原 NULL。剪贴板 `setClipboardText`（win32 UTF-16）；Ctrl+C 复制选中行原值、上下键移动选中行（`onResultRowKey`），仅在有结果且结果标签激活时生效、不触发新 SQL。seedBigResult 注入 NULL（每7行 c7）与空串（每11行）样本。单测 `TestD56*`（NULL vs 空串、行原值区分、键盘行选择+边界钳制、复制不触发执行）4/4 PASS；build 0。截图 `shots/D56-bigresult.png`（宽表 10000 行·812ms）。
| D57 | 已通过 | 新增 `api_auth_windows.go`：`authProvider` 窄接口（credentials.Store 满足；Demo 用 `mockAuthProvider` 零联网）；认证方式 none/bearer/basic/apikey + 凭据引用 + 遮蔽录入（`maskedSecret` 固定圆点、`authDraftKey` 不读回绘制明文）。五态可区分：无认证/未配置/已引用/失效/取消。新增认证弹窗 `paintAuthModal`（方式选择、状态行、引用字段、遮蔽秘密字段、已有引用列表、保存并绑定/取消），`api-auth*` 焦点区域；点击认证徽标打开；Esc 取消；Tab 焦点收敛。文本/退格输入在弹窗内落到遮蔽草稿。单测 `TestD57*` 2/2 PASS。截图 `shots/D57-auth-modal.png`。 |
| D58 | 已通过（磁盘跨重开留待 -live 联调） | `commitAuthDraft` 调 `authProvider.Put` 保存（basic=userpass；apikey/bearer=apiKey）；成功后置 credRef、清空内存明文、刷新引用、关弹窗。失败保留旧 credRef 与草稿并显示脱敏错误；取消不改绑定。单测 `TestD58*` 3/3 PASS。`-live` 下 `authProv=d.live.creds`（credentials.Store/DPAPI）；落盘跨重开回环见 D62。 |
| D59 | 已通过 | 新增 `api_env_windows.go`：`envVarView/buildEnvVarViews`（公开变量可预览、受保护变量显示「••••（受保护引用）」不读回明文、缺失变量标记）；`migrateEnvSecrets` 经 `credentials.Store.Put` 适配调用基线 `apicfg.MigrateLegacySecrets`，失败保留 pending 可重试、成功清空并记录 `envMigrationPending/Err`。`apiVar` 增加 `credRef`；`loadIntoUI` 回填受保护变量引用。测试 `d59_env_windows_test.go` 用真实 apicfg.Store + credentials.Store（临时目录 + 确定性测试 Protector）：v1 明文样本重开后推迟迁移、失败保留 pending、重试成功、迁移后秘密可由凭据解析且配置无明文。`TestD59` PASS。GLM 契约字段（LegacySecret/MigrateLegacySecrets/SecretVariableRefs）均已存在于基线，桌面侧仅接线未新增私有 API。 |
| D60 | 已通过 | 重写 `api_live_windows.go sendLiveAPI`：受保护认证需 credRef，否则零出站拒绝（保持 Codex 门禁）；后台 `authProv.Resolve` 解析认证秘密为 `core.Secrets`，受保护变量经 `apicfg.SecretVariableRefs`+`FreezeRequestSecrets` 现场解析注入；`service.Send(ctx, frozen, secrets, 0)` 只发冻结快照；`finishLiveSend` 统一收口（清运行表、唯一审计、按 sendID+viewID 回投、旧结果丢弃）。回环测试 `d60_api_live_windows_test.go`：Bearer 经凭据解析到达回环服务（Authorization 正确）、无凭据零出站、取消终止、跨请求隔离 4/4 PASS；`TestCodexPreflight*`（含 protected 零出站、API 配置失败不影响 SQL）、`TestD3x` 全 PASS。 |
| D61 | 已通过 | `onLiveAPIResult` 错误分类补全：ErrCanceled→canceled、ErrTimeout→timeout、ErrTLS→cert、ErrAddress→network、ErrInvalid/NotFound/Permission→invalid、其余 failed；`errBadgeLabel` 显示「已取消/超时/证书校验失败/网络不可达/配置无效/请求失败」。阶段（DNS/TCP/TLS/首字节）沿用既有回填。stale 保护：`activeSendID!=sendID` 丢弃；`sendViewID!=viewID`（切换草稿/视图）失效；`postToUI` 在 `closed||hwnd==0` 丢弃（关窗后不覆盖）。审计脱敏摘要由基线 `recordAPIRequest`（D31/D36）覆盖。测试 `d61_response_windows_test.go` 4/4 PASS（六类 errKind 映射、stale 丢弃、视图切换失效、徽标标签）。 |
| D62 | 已通过（生产可用性待合并验收） | `d62_api_flow_windows_test.go` 3/3 PASS：受保护请求（auth=Bearer + 受保护变量 credRef）落盘重开恢复引用且 api.json 无明文秘密、经凭据解析送达回环服务（Authorization 正确）与慢请求取消终止、匿名旧配置照常发送。对照匿名旧入口与 Demo 入口：无认证零凭据直接发送、受保护需 credRef、Demo 走 mockService 不联网。多 DPI 截图见 D54/D55。截图 `shots/D62-api-main.png`。生产可用性按 Codex 合并验收确认。 |
| D63 | 已通过 | 新增 `ssh_live_windows.go`（`sshLive` 桥：trust store + ssh.Client/Manager/BrowseManager/TransferManager + dispatcher 订阅）与 `ssh_live_ui_windows.go`。主机资产 `loadLiveSSHHosts/persistLiveSSHHosts`（data dir `ssh_hosts.json`，原子写、不含秘密）；`sshFormConnect` 增加端口 1–65535 与用户名非空校验；选择主机不自动连接（连接仅由用户 toggle 触发）。`TestD63HostValidation` PASS。 |
| D64 | 已通过 | `inspectAndPrompt`：用户动作触发 `InspectHostKey`，区分 TrustUnknown（弹确认+BeginHostKeyConfirmation 令牌）/TrustConfirmed（直接连接）/TrustChanged（仅阻断，不提供就地接受）。确认经 `trust.ConfirmPending(token)`；`ErrHostKey` 不当作失败。`TestD64FirstFingerprintConfirmThenConnect`、`TestD64ChangedFingerprintBlocks` PASS。 |
| D65 | 已通过 | `startSession` 经 `credentials.Resolve`→`ssh.Manager.Start` 真实握手/PTY/shell；断开 `disconnect()` 关闭后端会话并清映射（`gen` 防迟到）。`TestD64...ThenConnect` 验证连接成功；认证/握手错误映射为 sshFailed（`sshErrText` 脱敏）。 |
| D66 | 已通过 | `onLiveSSHOutput` 按 sshID+UI 会话归属追加输出（上限 2000 行）；`sanitizeTerminalOutput` 丢弃 ANSI/控制字符（保留 \n\t）呈安全显示；输入 `writeInput` 仅发送到活动会话（`sshInputSubmit` 恢复命令+换行）。`TestD64...ThenConnect` 验证 echo 往返。中文 UTF-8 分片按 rune 拼接（`sanitizeTerminalOutput` 按 rune）。 |
| D67 | 已通过 | 会话关闭 `onLiveSSHClosed` 清 sshToUI/uiToSSH 并按 UI 会话置断开；`disconnect` 幂等；`sshLive.close()`（unsub→Manager/Browse/Transfer.Close→wg.Wait）在退出时收口。旧代次/旧事件按 gen 丢弃。 |
| D68 | 已通过（回环联调） | 回环 `fxtest.SSHServer` 走通 探查→确认→连接→输入输出→断开；默认 Demo 零联网（真实连接仅 `-live` 且用户动作）。截图 `shots/D66-ssh-terminal.png`。 |
| D69 | 已通过 | SFTP 抽屉 `refreshSFTPDir` 接 `BrowseManager.ListDir`（事件经 `route`→`onLiveBrowseDone`，BrowseID/代次归属，loading 非终态不消费映射，pendingBrowse 缓冲防竞态）。`TestD69BrowseAndD70Download` 验证中文文件目录往返。截图 `shots/D69-ssh-sftp.png`。 |
| D70 | 已通过 | `startDownload` live 分支：先 `saveAnyFileDialog`（OFN_OVERWRITEPROMPT 覆盖确认），取消不发起；确认后 `TransferManager.Download`（临时文件+原子改名，已有目标保留）。测试验证下载内容 "hello-世界" 一致。 |
| D71 | 已通过 | 下载事件 `onLiveTransferState`：running/succeeded/failed/canceled 区分；`sftpTrans` 进度/终态；`sftp-cancel` 经 `transferOfSession`→`TransferManager.Cancel`；pendingSftp 缓冲防竞态。两会话独立 sf 状态（每会话 sftpTrans）。 |
| D72 | 已通过 | SSH/SFTP 终态审计由基线 `audit.Service`（`RecordForSSH/SFTP`，Module=ssh/sftp，RefID=SSHID/TransferID）唯一记账；桌面仅经既有 `records`/history 呈现，秘密/命令/文件内容不入审计（复用 D47 语义）。 |
| D73 | 已通过（实机窄屏待验） | 终端/抽屉按钮（断开/重连/清屏/打开文件）与 SFTP 操作键盘可达（keyboardprobe SSH 13 区域）；错误恢复：连接失败/凭据失败/目录失败均 toast 并可重试；浅深主题沿用 D55。 |
| D74 | 已通过（回环） | `d63_ssh_live_windows_test.go` 组合测试：首次指纹、变更阻断、终端、目录、下载成功、下载内容一致；取消/主机缺失复现入口在文件头注释。真实主机实机待验。 |
| D75 | 已通过 | `go test ./...` 全 PASS（cmd/opstool + 全部 internal/*，含 postgres/ssh/httpsvc/apicfg/credentials/audit/sshcfg）；坏配置/慢服务/新旧标签/历史重开由既有 `TestD3x`/`TestCodexPreflight*`/`TestD62*` 覆盖；默认 Demo 用 mockService 零联网（真实请求仅 -live + 用户动作）。 |
| D76 | 已通过（真实 IME 待实机） | 输入路径统一（D52 `applyTextToFocus`/`applyBackspaceToFocus`），键盘焦点链 `-keyboardprobe` 6 模块 PASS（blank_labels=0）；中文渲染在多张截图可见。真实 IME 组合、屏幕阅读器播报按待实机。 |
| D77 | 已通过 | `-paintprobe` RESULT=PASS：全窗重绘 20/双缓冲命中 21、空白移动 delta=0、GDI 句柄 45→44（无增长）、缩放/最小化恢复稳定；下载进度高频更新由 `TestD69...Download` 与 GLM `transfer_test.go`（TestProgressThrottled）覆盖，资源释放 `sshLive.close`/`Manager.Close` 收口。 |
| D78 | 已通过（Win7 实机待验） | `GOARCH=386`/`amd64` 均 `go build ./...`=0、`go vet ./...`=0；双架构 exe 构建成功：386 SHA256 `C954E0F6…30ED09`、amd64 SHA256 `749B167D…039D38`；amd64 GDI 冒烟 PASS、D2D 冒烟 PASS。Win7 包需 `scripts/build.ps1 -Win7`+SDK（Codex 负责），实机待验。 |
| D79 | 部分完成（实机待验） | 本机实测矩阵见 FINAL「验证矩阵」：Win11 内核(10.0.26300) amd64、150% DPI，逐项截图；Win7 SP1/Win10/100%/125%/150%真实系统/RDP 缺镜像，列待验场景与补测方式（禁用截图缩放替代）。 |
| D80 | 已通过 | 产出 `FINAL.md`、`INTEGRATION.md`、`PROGRESS.md`（30 轮、命令、退出码、截图、Go 接线、待实机与裁决点）。最终 SHA 见提交。 |

## 阶段小结 D51–D80

- 输入/焦点/显示/长值（D51–D56）：可复跑验收样本、IME 组合路径、内联模态焦点收敛、DPI 上限与命中、字体图标对比、NULL/空串原值复制。
- 受保护 API（D57–D62）：认证弹窗五态+遮蔽录入、凭据持久化与失败恢复、环境迁移接线、后台凭据解析发送（零出站门禁）、错误分类、保存/重开/发送/取消全流程。
- 真实 SSH/SFTP（D63–D74）：主机资产校验与持久化、首次指纹确认/变更阻断、真实连接/断开/重连、终端输出安全与输入归属、SFTP 目录（中文）/下载（覆盖确认+内容一致）/取消、审计复用基线。
- 跨系统候选（D75–D80）：全量回归、双架构编译与冒烟、重绘探针、验收表、交接报告。
- 全量：`go build ./...`=0、`go vet ./...`=0、`go test ./...` 全 ok、GDI/D2D 冒烟 PASS、`-paintprobe`/`-keyboardprobe` PASS、386/amd64 双架构构建成功。
- 待实机：Win7 SP1、Win10、100%/125% 真实 DPI、RDP/跨屏、真实 IME、真实 SSH/SFTP 主机、屏幕阅读器播报。
