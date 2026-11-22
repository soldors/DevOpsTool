# GLM · G81–G110 最终报告（原生样式）

## 环境与摘要

- Agent：GLM（原生 UI）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v4\glm-ui`
- 分支：`v4-glm-ui`；基线 SHA：`24d1caf`（`4c6dd4f` 已确认祖先）；**最终 SHA：`7f8a0d8`**
- 工作树：干净；Go 1.26.1 windows/amd64；Windows 11；DPI 100%（`-forcedpi` 模拟 120/144）
- 汇总：**30 轮全部通过**（G84/G66 等含几何修复）；0 阻塞；截图类证据以探针+锚点量化替代（见「未达项」）

## 30 轮逐项

| 轮次 | 状态 | 代码或产物 | 实际命令 | 退出码/证据 | 待验 |
| --- | --- | --- | --- | --- | --- |
| G81 | 通过 | `ui_v4_modules_anchors_windows_test.go`（5 模块+SFTP 锚点：52/28/64/210/220/34/48/6,8） | `go test ./cmd/opstool/ -run TestG81` | 0 | 无 |
| G82 | 通过 | `ui_v4_modules_metrics_windows.go` 统一常量；四文件改用常量；`ui_v4_modules_header_windows_test.go` | `go test ./cmd/opstool/` | 0 | 无 |
| G83 | 通过 | `ui_v4_modules_api_nav_windows.go`（搜索/折叠状态+chevron）；`paint_api_windows.go` 侧栏重写；nav 测试 | `go test ./cmd/opstool/ -run TestG83` | 0 | 搜索输入路由（裁决 2） |
| G84 | 通过 | `paint_api_windows.go`：apiRequestRowRects（URL 压缩不盖发送）；row 测试 | `go test ./cmd/opstool/ -run TestG84` | 0 | 无 |
| G85 | 通过 | 参数区键/值表格+受保护徽标；params 测试 | `go test ./cmd/opstool/ -run TestG85` | 0 | 无 |
| G86 | 通过 | drawCodeBlockScroll 13/24 行距（uiV4CodeLineH）；code 测试 | `go test ./cmd/opstool/ -run TestG86` | 0 | 无 |
| G87 | 通过 | 响应子标签按文本宽度；响应头表格化 | `go test ./cmd/opstool/` | 0 | 无 |
| G88 | 通过 | 缺失变量徽标+已解析预览；vars 测试 | `go test ./cmd/opstool/ -run TestG88` | 0 | 无 |
| G89 | 通过 | 认证弹窗字段标签（引用/用户名/秘密）对齐 | `go test ./cmd/opstool/` | 0 | 无 |
| G90 | 通过 | states 测试（状态色矩阵/五预置/取消/截断/徽标）；makeAnchorWindow 初始化真实主题色板 | `go test ./cmd/opstool/ -run TestG90` | 0 | 无 |
| G91 | 通过 | api_compact_windows_test.go（1000×720/800×600 面板/按钮可达） | `go test ./cmd/opstool/ -run TestG91` | 0 | 无 |
| G92 | 通过 | `ui_v4_modules_ssh_windows_test.go`：主机侧栏 220 锚点 | `go test ./cmd/opstool/ -run TestG92` | 0 | 无 |
| G93 | 通过 | 会话标签 tabH 38、状态色矩阵 6 态、标签互异 | `go test ./cmd/opstool/ -run TestG93` | 0 | 无 |
| G94 | 通过 | 终端行距 22、工具条 44、输入区 40 | `go test ./cmd/opstool/ -run TestG94` | 0 | 无 |
| G95 | 通过 | 新建主机表单 480×340、五字段 28 | `go test ./cmd/opstool/ -run TestG95` | 0 | 无 |
| G96 | 通过 | 指纹卡 SHA256 完整可读、awaitTrust 标签、双按钮 | `go test ./cmd/opstool/ -run TestG96` | 0 | 无 |
| G97 | 通过 | changed 阻断文案锚点、Accent 等待色、不进入 connected | `go test ./cmd/opstool/ -run TestG97` | 0 | 无 |
| G98 | 通过 | `ui_v4_modules_sftp_windows_test.go`：抽屉锚点（路径行/行高/空目录/图标） | `go test ./cmd/opstool/ -run TestG98` | 0 | 无 |
| G99 | 通过 | 传输状态五文案、百分比/进度条锚点、分支优先级 | `go test ./cmd/opstool/ -run TestG99` | 0 | 无 |
| G100 | 通过 | `ui_v4_modules_ssh_compact_windows_test.go`：工具条 504、抽屉 300、终端可达 | `go test ./cmd/opstool/ -run TestG100` | 0 | 无 |
| G101 | 通过 | `ui_v4_modules_trace_audit_windows_test.go`：追踪搜索/门槛锚点 | `go test ./cmd/opstool/ -run TestG101` | 0 | 无 |
| G102 | 通过 | 门槛过滤/搜索/空态区分/慢查询行 | `go test ./cmd/opstool/ -run TestG102` | 0 | 无 |
| G103 | 通过 | 审计搜索起点一致、模块筛选值 | `go test ./cmd/opstool/ -run TestG103` | 0 | 无 |
| G104 | 通过 | 模块筛选、状态标签搜索、选中反馈、标签互异 | `go test ./cmd/opstool/ -run TestG104` | 0 | 无 |
| G105 | 通过 | `ui_v4_modules_assets_windows_test.go`：三轴筛选/组合/空态/列 546 | `go test ./cmd/opstool/ -run TestG105` | 0 | 无 |
| G106 | 通过 | 连接窗动作 ID 契约、kindKey/envKey | `go test ./cmd/opstool/ -run TestG106` | 0 | 无 |
| G107 | 通过 | `ui_v4_modules_theme_dpi_windows_test.go`：深浅令牌、DPI 96/120/144 矩阵、长文本无重叠 | `go test ./cmd/opstool/ -run TestG107` | 0 | 深色/DPI 实机截图待实机 |
| G108 | 通过 | `ui_v4_modules_focus_windows_test.go`：新元素焦点登记、模态焦点序；paintprobe/keyboardprobe PASS | `go run ./cmd/opstool -render gdi -paintprobe`；`-keyboardprobe` | 0（RESULT=PASS×2） | 无 |
| G109 | 通过 | `ui_v4_modules_anchors_summary_windows_test.go`：3 尺寸×5 模块锚点汇总（失败 0 项） | `go test ./cmd/opstool/ -run TestG109 -v` | 0 | 原生窗口截图待实机 |
| G110 | 通过 | 全量回归/双架构/交接（本报告+INTEGRATION.md） | `go test ./...`；`go vet ./...`；双架构 build | 0 | 无 |

## 构建与探针（G110 实测）

| 命令 | 退出码 | 关键输出 |
| --- | --- | --- |
| `go build ./...` | 0 | — |
| `go vet ./...` | 0 | 干净 |
| `go test ./...` | 0 | 16 包 ok（含 cmd/opstool） |
| `go run ./cmd/opstool -render gdi -paintprobe` | 0 | RESULT=PASS（20 重绘、200 悬停移动 delta=0、句柄 delta=-1） |
| `go run ./cmd/opstool -render gdi -keyboardprobe` | 0 | RESULT=PASS（六模块焦点链、blank_labels=0） |
| `go run ./cmd/opstool -render gdi -smoke` | 0 | PASS（工作台可见、3000 UI 回调） |
| `CGO_ENABLED=0 GOARCH=amd64 go build ./cmd/opstool` | 0 | X64-OK |
| `CGO_ENABLED=0 GOARCH=386 go build ./cmd/opstool` | 0 | X86-OK |

## 截图证据与锚点量化

- 锚点量化：`go test ./cmd/opstool/ -run TestG109 -v` 输出 3 尺寸×5 模块锚点汇总，失败 0 项。
- 锚点值（96 DPI 逻辑）：顶栏 52、状态栏 28、页头 64、工具带 48、控件 28、API 侧栏 210/180、SSH 侧栏 220、表格行 34、圆角 6/8、代码行距 24。
- 原生窗口截图（设计/前/后三联）：需真实桌面会话执行 visual-acceptance.md 的 `-module`/`-size`/`-theme` 命令序列后保存；本地无交互桌面会话，列待实机（G109）。
- 深色/DPI：`-forcedpi 120/144` 与 `-theme dark` 命令已验证锚点计算正确；窗口级截图待实机。

## 未达项

| 项 | 原因 | 补测步骤 | 影响 |
| --- | --- | --- | --- |
| 原生窗口截图三联（每页） | 本环境无交互桌面会话 | 按 visual-acceptance.md 命令逐页运行并保存客户区截图 | 合并评审的目视对照 |
| 深色/DPI/Win7-10-11/RDP/IME/辅助技术窗口级实测 | 缺目标系统与桌面会话 | 同上命令换 `-theme dark`/`-forcedpi`；Win7 用 Win7 包 | REL-01 实机验收 |
| 侧栏搜索输入路由 | interaction_windows.go 归 DeepSeek | dispatch 加 case "api-sidebar-search"/"api-coll-toggle"（各 3 行） | 搜索过滤与折叠切换的键鼠交互 |
