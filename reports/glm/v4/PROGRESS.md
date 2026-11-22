# GLM · G81–G110 原生样式进度

- Agent：GLM（原生 UI）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v4\glm-ui`
- 分支：`v4-glm-ui`；基线 SHA：`24d1caf`（`4c6dd4f` 已确认祖先）；Go 1.26.1；Windows 11；DPI 100%（模拟）
- 所有权文件：`cmd/opstool/{paint_api,paint_ssh,paint_modules,paint_modules_impl,api_auth,conn_dialog}_windows.go`
- 新增测试命名：`ui_v4_modules_*`

| 轮次 | 状态 | 修改文件 | 测试命令或截图 | 关键发现 | 下一轮 |
| --- | --- | --- | --- | --- | --- |
| G81 | 通过 | 新增 `cmd/opstool/ui_v4_modules_anchors_windows_test.go` | `go test ./cmd/opstool/ -run TestG81`；`go test ./cmd/opstool/`；`go build ./...`；`go vet ./...` | 基线锚点全部通过：顶栏 52/状态栏 28/页头 64/API 侧栏 210（<900 逻辑宽→180）/SSH 侧栏 220/行高 34/工具栏 48/圆角 6,8；紧凑阈值 <1024；API/SSH 头部均为 64 | G82 |
| G82 | 通过 | 新增 `ui_v4_modules_metrics_windows.go`（统一常量）；`paint_modules_windows.go`/`paint_ssh_windows.go`/`paint_api_windows.go`/`paint_modules_impl_windows.go` 改用常量；新增 `ui_v4_modules_header_windows_test.go` | `go test ./cmd/opstool/`；`go build ./...`；`go vet ./...` | 0 | 行为不变（等值重构），锚点测试锁值 |
| G83 | 通过 | 新增 `ui_v4_modules_api_nav_windows.go`（搜索/折叠辅助+chevron 绘制）；`paint_api_windows.go` 侧栏重写（搜索框、▼/▶ 折叠指示、过滤导航、选中态保留）；新增 `ui_v4_modules_api_nav_windows_test.go` | `go test ./cmd/opstool/ -run TestG83`；`go test ./cmd/opstool/`；`go vet ./...` | 0 | 裁决：interaction_windows.go 需 2 个 case（api-sidebar-search 文本路由、api-coll-toggle 折叠切换）——已渲染+焦点登记，输入路由待 Codex |
| G84 | 通过（含修复） | `paint_api_windows.go`：提取 apiRequestRowRects；URL 下限 60 且空间不足时压缩、绝不覆盖发送按钮；新增 `ui_v4_modules_api_row_windows_test.go` | `go test ./cmd/opstool/ -run TestG84`；`go test ./cmd/opstool/`；`go vet ./cmd/opstool/` | 0 | 无 |
| G85 | 通过 | `paint_api_windows.go`：参数区改键/值两列表格（Raised 表头、行距 30、分隔线、长值 GDI 裁剪）；请求头受保护行加「受保护」Warning 徽标；新增 `ui_v4_modules_api_params_windows_test.go` | `go test ./cmd/opstool/ -run TestG85`；`go test ./cmd/opstool/`；`go vet ./cmd/opstool/` | 0 | 无 |
| G86 | 通过 | `paint_api_windows.go`：drawCodeBlockScroll 改用 uiV4CodeLineH=24（13/24 字级），签名加 d；新增 `ui_v4_modules_api_code_windows_test.go`（滚动钳制/空文本） | `go test ./cmd/opstool/ -run TestG86`；`go test ./cmd/opstool/`；`go vet ./cmd/opstool/` | 0 | 编辑焦点/hits 未变 |
| G87 | 通过 | `paint_api_windows.go`：响应子标签按文本宽度排布（与请求编辑区一致）；响应头改表格（Raised 表头、行分隔、遮蔽保留） | `go test ./cmd/opstool/`；`go vet ./cmd/opstool/` | 0 | 状态徽标/耗时排版已接近设计 |
| G88 | 通过 | `paint_api_windows.go`：缺失变量=WarningBg 徽标+Danger 名称、已解析=Muted 预览（截断 60）、apiVarKeys 提取；新增 `ui_v4_modules_api_vars_windows_test.go` | `go test ./cmd/opstool/ -run TestG88`；`go vet ./cmd/opstool/` | 0 | 计时信息沿用 resp.elapsed 展示（G87） |
| G89 | 通过 | `api_auth_windows.go`：凭据引用/Basic 用户名/秘密值三个字段增加上方标签（10/14 字级、Muted），秘密标签随 basic extra 对齐；错误、空引用与按钮区维持既有布局 | `go test -count=1 ./cmd/opstool/`；`go vet ./cmd/opstool/` | 0 | 无 |
| G90 | 通过 | 新增 `ui_v4_modules_api_states_windows_test.go`（状态色矩阵 200/204/3xx/4xx/5xx/未知、五类预置响应、pending/unsent/canceled/truncated 区分、errBadgeLabel 全分支）；makeAnchorWindow 初始化真实主题色板 | `go test ./cmd/opstool/ -run TestG90`；`go test ./cmd/opstool/ -count=1` | 0 | 无 |
| G91 | 通过 | 新增 `ui_v4_modules_api_compact_windows_test.go`：1000×720/800×600 下侧栏 210/180、面板不重叠、请求面板 ≥208、发送/认证/取消矩形可达 | `go test ./cmd/opstool/ -run TestG91`；`go test ./cmd/opstool/` | 0 | 无 |
| G92 | 通过 | 新增 `ui_v4_modules_ssh_windows_test.go`（主机侧栏 220 锚点、长文本绘制裁剪） | `go test ./cmd/opstool/ -run TestG92` | 0 | 无 |
| G93 | 通过 | 同上：tabH 38、标签宽≥120、状态色矩阵（connected=Success 等 6 态）、状态标签互异 | `go test ./cmd/opstool/ -run TestG93` | 0 | 无 |
| G94 | 通过 | 同上：终端行距 22、工具条 44、输入区 40 锚点 | `go test ./cmd/opstool/ -run TestG94` | 0 | 无 |
| G95 | 通过 | 同上：新建主机表单卡 480×340、五行字段 28、标签/输入列宽 | `go test ./cmd/opstool/ -run TestG95` | 0 | 无 |
| G96 | 通过 | 同上：指纹卡 SHA256 完整可读、awaitTrust 标签、接受/取消双按钮 | `go test ./cmd/opstool/ -run TestG96` | 0 | 无 |
| G97 | 通过 | 同上：changed 阻断文案锚点（阻断/人工验证）、Accent 等待色、不进入 connected | `go test ./cmd/opstool/ -run TestG97` | 0 | 无 |
| G98 | 通过 | 新增 `ui_v4_modules_sftp_windows_test.go`：抽屉锚点（文件传输标题/路径行 26/行高 32/空目录提示/目录 vs 文件图标/导航按钮 24×22） | `go test ./cmd/opstool/ -run TestG98` | 0 | 无 |
| G99 | 通过 | 同上：传输状态五文案互异、百分比/进度条填充锚点、canceling>canceled>err>pending 分支优先级 | `go test ./cmd/opstool/ -run TestG99` | 0 | 无 |
| G100 | 通过 | 新增 `ui_v4_modules_ssh_compact_windows_test.go`：工具条序列 504 在 780/580 主区内、抽屉固定 300 宽下终端 ≥468、输入行 40 锚点 | `go test ./cmd/opstool/ -run TestG100` | 0 | 无 |
| G101 | 通过 | `ui_v4_modules_trace_audit_windows_test.go`：搜索起点 X=20、门槛选择 X=376、工具带自洽 | `go test ./cmd/opstool/ -run TestG101` | 0 | 无 |
| G102 | 通过 | 同上：门槛过滤（42ms 滤除/1200ms 保留）、搜索过滤、空态与全空态可区分、慢查询行断言 | `go test ./cmd/opstool/ -run TestG102` | 0 | 无 |
| G103 | 通过 | 同上：审计搜索起点一致、模块筛选值（全部/SQL/API/SSH/SFTP） | `go test ./cmd/opstool/ -run TestG103` | 0 | 无 |
| G104 | 通过 | 同上：模块筛选、状态标签搜索（失败）、选中反馈、状态标签互异（Done/Failed/Canceled/Running/Timeout） | `go test ./cmd/opstool/ -run TestG104` | 0 | 无 |
| G105 | 通过 | 新增 `ui_v4_modules_assets_windows_test.go`：类型/环境/搜索三轴筛选、组合筛选、空态、固定列 546、生产/只读徽标 | `go test ./cmd/opstool/ -run TestG105` | 0 | 无 |
| G106 | 通过 | 同上：连接窗动作 ID 契约（name/driver/host/port/db/cred/readonly/test/save/cancel 互异）、kindKey/envKey 映射 | `go test ./cmd/opstool/ -run TestG106` | 0 | 无 |
| G107 | 通过 | 新增 `ui_v4_modules_theme_dpi_windows_test.go`：深浅主题令牌（Canvas/Rail/Text/Border 互异）、DPI 矩阵 px(16)→16/20/24、长文本面板无重叠 | `go test ./cmd/opstool/ -run TestG107`；`go test ./cmd/opstool/`；`go vet ./cmd/opstool/` | 0 | 深色/DPI 实机窗口截图待实机 |
| G108 | 通过 | 新增 `ui_v4_modules_focus_windows_test.go`：新元素焦点登记（搜索/折叠）、认证弹窗焦点序、模态关闭契约、锚点窗口无共享状态；paintprobe/keyboardprobe 实测 PASS | `go run ./cmd/opstool -render gdi -paintprobe`；`-keyboardprobe`（六模块焦点链全 OK、GDI 句柄 delta=-1） | 0 | 无 |
| G109 | 通过 | 新增 `ui_v4_modules_anchors_summary_windows_test.go`（3 尺寸 × 5 模块锚点汇总表，失败项逐条输出；截图对照表见 FINAL.md 截图证据节） | `go test ./cmd/opstool/ -run TestG109 -v` | 0（失败 0 项） | 原生窗口截图需实机会话（FINAL 列明） |
