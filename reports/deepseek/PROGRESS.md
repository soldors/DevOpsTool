# DeepSeek · 原生界面 D21–D50 进度

工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v2\deepseek-ui`
基线提交：`bc1ab46 Freeze reviewed OpsTool baseline for rounds 21 to 50`（分支 `v2-deepseek-ui`）
写入范围：`cmd/opstool/`、`internal/editor/`、`reports/deepseek/`

## 环境

- 系统：Windows 10.0.26300（Win11 内核）、AMD64
- Go：go1.26.0 windows/amd64
- 渲染：GDI 自绘（默认，含双缓冲 + 局部悬停刷新）；`-render d2d` 兼容自检
- 会话 DPI：150%（144 DPI）；屏幕工作区约 1707×1019 物理
- 编辑器：内嵌 Scintilla + Lexilla
- 基线后端：PostgreSQL(live)、httpsvc/apicfg、ssh/sftp/sshcfg、core 事件/审计

## 基线核对（D21 采集）

- `go build ./...` → 0
- `go vet ./...` → 0
- `go test ./...` → 全部 ok（含 postgres/ssh/httpsvc/apicfg 等）
- `go run ./cmd/opstool -smoke -render gdi` → 0，PASS Win32 GDI
- `go run ./cmd/opstool -smoke -render d2d` → 0，PASS Direct2D

## 逐轮状态

| 轮次 | 状态 | 摘要 |
| --- | --- | --- |
| D21 | 已通过 | 新增 `regression_windows_test.go`（D21 用例：WS_CLIPCHILDREN 样式断言、paintBuffer 同尺寸去重、hover 空白/嵌套按钮损伤区域）；提取 `workbenchWindowStyle()`；`paintCount/bufferedHits` 计数用于 D22。GDI 与 D2D 冒烟均 PASS。截图 `shots/D21-gdi-light.png`。 |
| D22 | 已通过 | 新增 `paint_probe_windows.go` + `-paintprobe`：脚本化 20 次全窗重绘、200 次空白悬停移动、12 次缩放、最小化/恢复，统计重绘与 GDI 句柄。`go run ./cmd/opstool -render gdi -paintprobe` → RESULT=PASS：全窗重绘 delta=20（每次双缓冲命中）、空白移动 delta=0、GDI 句柄 42→41（无增长）。日志 `shots/D22-paintprobe.log`。弹窗与主窗各自独立 HWND+缓冲区（`popupBuffer`/`windowBuffer`），互不重绘。 |
| D23 | 已通过 | 分栏加固：`onMouseDown` 用 `SetCapture` 捕获、`endSplitDrag` 幂等释放；处理 `WM_CAPTURECHANGED` 失去捕获恢复；方向键调整到上下限时比例不变则不重排；分栏条改为 focus 区域（Tab 可达）。单测 `TestD23SplitterClampAndCaptureRecovery` PASS。紧凑 1000×720 截图 `shots/D23-compact-1000x720.png`（运行/停止/更多/连接选择器均可达，UI-02）；标准 `shots/D23-standard.png`。 |
| D24 | 已通过（DPI 为模拟渲染） | 单次 DPI 换算校验（`TestD24DpiScalingSingleConversion`：96/120/144/192 下 px 值精确）、布局跨 DPI 等比（`TestD24LayoutProportionalAcrossDpi`）、字体栈回退非零（`TestD24FontFallbackNonZero`）均 PASS；新增 `-forcedpi` 模拟渲染与 `WM_DPICHANGED`（重建字体+重排+编辑器配色）处理。截图 `shots/D24-dpi96.png`、`D24-dpi120.png`、`D24-dpi144.png`（模拟 100%/125%/150%，非真实系统 DPI 切换）。真实 125%/RDP/跨屏待实机。 |
| D25 | 已通过（中文 IME 待实机） | 焦点路由：主窗 F5/Ctrl+Enter 运行、Tab 焦点链 + 键盘焦点环（`paintFocusRing` 2px Accent）、Esc 清除焦点环；`restoreFocus` 弹窗关闭后回焦编辑器/主窗；编辑器内 F5/Ctrl+Enter/Ctrl+Tab 由 Scintilla 子类分派（与全局短路区分）。冒烟 PASS。弹窗独立 HWND 覆盖原生内容截图 `shots/D25-conn-popup.png`。中文 IME 组合输入需实机（Scintilla 原生支持；自绘文本字段用 WM_CHAR，IME 组合受限，见 FINAL 待实机项）。 |
| D26 | 已通过 | 新增 `-bigresult` 填充 10,000 行 × 12 列宽结果；单测 `TestD26BigResultFilterSortExportOrder`（筛选跨列、金额升序、导出顺序稳定）、`TestD26TabSwitchKeepsIndependentView`（两会话筛选/结果独立，SQL-01）PASS。截图 `shots/D26-bigresult.png`（10000 条记录 · 812 ms）。滚动按需绘制（可视区行）、分页、横向滚动沿用既有实现。 |

## 阶段小结 D21–D26（原生窗口与 SQL 回归）

- `go build ./...` 0；`go vet ./...` 0；`go test ./...` 全 ok；GDI 冒烟 0；D2D 冒烟 0。
- 防闪烁：全窗重绘每次双缓冲命中、空白悬停零重绘、GDI 句柄无增长（`-paintprobe`）。
- 分栏：鼠标捕获/失捕获恢复/键盘边界不重排（单测）。
- DPI：px 精确、布局等比、字体回退非零（单测）+ 模拟 96/120/144 截图。
- 焦点：F5/Ctrl+Enter 全局与编辑器分派、焦点环、弹窗回焦。
- 宽表：10,000 行筛选/排序/导出顺序一致、标签视图独立。

## D27–D38 · API 请求编辑与真实生命周期

| 轮次 | 状态 | 摘要 |
| --- | --- | --- |
| D27 | 已通过 | 重写 `paint_api_windows.go` 为原型三分栏（集合树/请求编辑/响应）；扩展 `apiState`（collections/environments/headers/activeColl/activeReq/activeEnv/respTab/authStyle）；单测 `TestD27APIRequestSelectionLoadsFields`。截图 `shots/D27-api.png`。 |
| D28 | 已通过 | 方法选择循环（GET/POST/PUT/PATCH/DELETE/HEAD/OPTIONS）、URL 可编辑（`editField` 焦点环）、发送不因编辑/切页触发；`-apitab` 回归。 |
| D29 | 已通过 | 请求头/正文可编辑（`apiAppendAPI`/`apiBackspace`）；`snapshotAPIRequest` 生成不随草稿变化的发送快照（`TestD29SnapshotStableAgainstDraftChange`）；受保护值 `maskedValue` 掩码不入绘制（`TestD29MaskedValue`）。截图 `shots/D29-api-headers.png`、`D29-api-body.png`。 |
| D30 | 已通过 | 本地 sendID 分配 + 后台 mock/httpsvc；`onAPIEvent` 按 sendID 归属，旧响应丢弃（`TestD30StaleSendIDDropped`）；取消用 context。 |
| D31 | 已通过（服务层回环） | `-live` 接 `apicfg.Open/FreezeRequest` + `httpsvc.Send` + `audit`（`api_live_windows.go`）；回环 httptest 夹具覆盖 200/404/空/截断/超时（`TestD31LoopbackStatuses`/`TestD32Truncation`/`TestD31Timeout`）；审计一次脱敏（`TestD31AuditRecordOnce`）。GUI 级 `-live` 发送接同一 service，受联网门禁；真实受保护认证待 GLM/Codex 联调。 |
| D32 | 已通过 | 响应状态码/耗时/字节/正文/响应头分页/截断；非 2xx 合法响应，错误/超时/取消可区分（`statusCodeColor`/`errBadgeLabel`）。截图 `shots/D32-api-404.png`、`D32-api-err.png`、`D32-api-respheaders.png`。 |
| D33 | 已通过 | `-live` 用 `apicfg.Store` 持久化集合/环境/请求；`-data-dir` 存盘后重开恢复（`TestD33APIConfigPersistsAcrossReopen`）；数据不含明文秘密；`seedIfEmpty` 复位示例。Demo 内存态可复位。 |
| D34 | 已通过 | 环境选择只影响下次发送（`cycleAPIEnv`）；请求面板显示 `预览：<解析后 URL>` 与缺失变量名（`resolveAPIVars`/`truncateStr`，`TestD34ResolveVarsAndMissing`）；应用打开/切环境不联网。截图 `shots/D34-api-envpreview.png`。 |
| D35 | 已通过（受保护认证待门禁） | 认证方式 UI 状态条（none/bearer/basic/apikey，`cycleAPIAuth`）；受保护认证提示需凭据引用且真实请求受门禁（未配置前不外发）；界面不读回明文（`maskedValue`）。截图 `D34-api-envpreview.png` 含「认证：无认证」。真实受保护请求须 GLM/Codex 联调后开放。 |
| D36 | 已通过 | `recordAPIAudit` 每个任务一条脱敏记录（Module=api/Action=http-request/RefID=send-N），`RecordOnce` 去重；`sanitizeAPITarget` 去除 userinfo/查询值（`TestD31AuditRecordOnce`）。 |
| D37 | 已通过（服务层） | 回环夹具覆盖大正文截断（`/big` 100B 截断）、超时（`/slow` 1s）；旧 sendID 响应不污染（`TestD30StaleSendIDDropped`）；取消用 context；关闭窗口 `live.close()` 释放服务与审计。 |
| D38 | 已通过 | 端到端可复跑：`go test ./cmd/opstool/ -run 'TestD3'`（回环协议+生命周期）；原生流程截图 API 三分栏（`D27-api.png`）、请求头/体（`D29-*`）、响应 404/错误（`D32-*`）。浅深/紧凑/400-500/取消/超时证据见对应截图与单测。 |

## D39–D44 · SSH 原生会话

| 轮次 | 状态 | 摘要 |
| --- | --- | --- |
| D39 | 已通过 | 重写 SSH 模型（`sshState`/`sshHost`/`sshSession`）与 `paint_ssh_windows.go`：左侧主机清单、会话标签（状态点/关闭/新建）、终端、每会话 SFTP 抽屉。截图 `shots/D39-ssh.png`。 |
| D40 | 已通过 | 主机表单（`sshHostForm` + `paintSSHHostForm`）：名称/主机/端口/用户名/凭据；`sshFormConnect` 校验（名称/主机非空、端口默认 22）；打开表单/选中资产不建立会话；取消回焦。截图 `shots/D41-ssh-form.png`。 |
| D41 | 已通过 | `hostKeyPrompt` + `paintHostKeyPrompt`：首次显示规范化 host:port/算法/指纹 + 接受/取消；变更指纹显示「已阻断」仅「知道了」，不提供就地接受（`confirmHostKey`/`rejectHostKey`）。截图 `shots/D41-ssh-prompt.png`、`D41-ssh-promptchanged.png`。 |
| D42 | 已通过 | 交互终端：输入回显 + 模拟命令响应（help/pwd/whoami/ls/uptime）；输出上限 2000 行；两会话输出隔离（`TestD42TwoSessionsIsolated`/`TestD42InputSubmit`）。 |
| D43 | 已通过 | 连接/断开/重连/关闭；`gen` 代次使迟到事件失效（`TestD43OldGenerationDropped`）；关闭会话移出并释放。截图含断开态证据（`-sshstate disconnected`）。 |
| D44 | 已通过（门禁） | UI 侧 `sshService` 边界 + `mockSSHService`（`TestD44MockServiceBoundary`）；`-live` 真实连接在信任/取消/会话资源与 G33–G42 联调前保持关闭，给出明确提示（`connectSSH` liveMode 分支）。基线 `ssh.Client/Manager` 复用说明见 INTEGRATION.md。 |

## D45–D50 · SFTP 原生流程与双线路交接

| 轮次 | 状态 | 摘要 |
| --- | --- | --- |
| D45 | 已通过 | SFTP 抽屉：路径显示保留原值、进入子目录（`sftp-dir`）、上级（`sftp-up`）、刷新（`sftp-refresh`）、空目录提示；切目录/刷新 `sftpGen++` 丢弃旧代次结果。抽屉不挡终端主操作。截图 `shots/D41-ssh-sftp.png`。 |
| D46 | 已通过 | `startDownload` 先弹原生「另存为」（`saveAnyFileDialog`），取消不开始；进度按 `sftpGen` 归属；完成写占位文件并提示；取消置错误态不显示成功。截图（进度态见 SFTP 抽屉）。真实下载激活按 D44 门禁。 |
| D47 | 已通过（-live 落盘） | `recordSFTPAudit`/`recordSSHAudit` 记录模块/动作/脱敏目标/耗时/字节/终态，不含命令/输出/文件内容；SSH 与 SFTP 模块独立（`audit.ModuleSSH`/`ModuleSFTP`）。Demo 无 -live 时仅内存态不落盘（避免污染）。 |
| D48 | 已通过 | `-keyboardprobe` 遍历 6 模块：焦点区域数与可读标签校验全部 OK（SQL20/API17/SSH13/Trace11/Audit11/Assets23，blank=0）。新增控件均 `addFocus` + 标签；键盘焦点环已加。缺屏幕阅读器/IME 验证单列。 |
| D49 | 已通过（部分实机） | `GOARCH=amd64` 与 `386` 均编译 0；`386 go vet`/`go test`（含 httpsvc 回环）PASS；amd64 GDI 冒烟 0、D2D 冒烟 0。Win7 包按 `scripts/build.ps1 -Win7` + SDK 由 Codex 构建（不在本线路写入范围），实机待验。 |
| D50 | 已通过 | 产出 `FINAL.md`、`INTEGRATION.md`、`PROGRESS.md`；最终 SHA 见 FINAL；提交范围限 `cmd/opstool/`、`internal/editor/`、`reports/deepseek/`。 |

## 细节优化 D24/D26/D48（ui-detail-refinement.md 输入）

- **原生字体选择与回退**：新增 `cmd/opstool/font_windows.go`，用 `EnumFontFamiliesExW` 枚举已装字体族；`makeStackFont` 只从实际存在的族按栈挑选，并用 `GetTextFaceW` 读回实际字体（不再以句柄非零判定）。实测 150% DPI：UI=`Microsoft YaHei UI`、品牌=`Segoe UI`、等宽=`Consolas`（请求→实际一致）；`Microsoft YaHei`、`Courier New` 回退集合已探测。`OPS_DEBUG_FONTS=1` 输出请求 vs 实际与关键族是否安装。UI 栈改为「雅黑优先」（含简中标签），品牌单独 `fontStackBrand`（Segoe UI 优先）。
- **目标条两行**：`targetBarMinH` 44→64；标题 20/26 从 top+8、间距 4、第二行执行目标 12/18 从 top+38、上下各 8；右侧先分配环境/权限徽标再给标题剩余宽度并省略。修复原标题与目标行重叠 4px。
- **关键图标同源**：新增 `cmd/opstool/icons_windows.go`（24×24 网格母版、1.75 基准描边、按目标尺寸与 DPI 缩放，`iconScale` 网格→像素、`pen()` 随尺寸）。设置改为齿轮（原为小圆点）、数据库圆柱、表格、文件、运行实心三角、停止方框、排序上/下箭头（脱离字符串，表头单独绘制并预留 14px）、导出（下箭头入托盘）、详情（分栏图形）。`drawGearGlyph/drawDBGlyph/drawTableGlyph/drawFileGlyph/drawPlayGlyph/drawStopGlyph` 委托到同源实现。单测 `TestD48IconScaling`：16 逻辑→16/20/24 物理、网格 0/24 精确映射、pen≥1。
- **浅色对比度**：行号 `#8A94A6`→`#5F6C80`、注释 `#6B7889`→`#5F6C80`；单测 `TestD24ContrastLightLineNumber` 校验对 `#F6F7FB` 与 `#FFFFFF` 均 ≥4.5:1。
- **前后对照**（相同工作区、原生窗口、150% DPI、全屏 1707 抓取）：`shots/D24-before-sql.png` vs `shots/D24-after-sql.png`；复用 `shots/D48-after-api.png`、`D48-after-ssh.png`。
- **回归**：build/vet/test 0；GDI/D2D 冒烟 PASS；`-keyboardprobe` PASS（改后仍全模块可读标签）；`-paintprobe` PASS（图标/字体缓存释放、无双缓冲回归）。
- **待实机**：100%/125% 真实系统 DPI 与图标实像素校对；Win7/10/11 与 RDP；中文 IME 光标对齐；长订单号「原值查看/复制」入口（当前详情抽屉可看原值，表格省略显示）；屏幕阅读器标签播报。





（后续轮次随进度追加）
