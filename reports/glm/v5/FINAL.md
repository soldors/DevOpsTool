# GLM · v5 原型简化最终报告（非 SQL 五页）

## 环境与摘要

- Agent：GLM / ZCode（原生 UI）；工作目录：`D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui`
- 分支：`v5-glm-ui`；基线 SHA：`276f5fe`（`v5-ui-baseline`，已确认祖先含 `263a27a`）；**最终 SHA：见结项回报**
- Go 1.26.1 windows/amd64；Windows 11；CGO_ENABLED=0；96 DPI 实机，`-forcedpi` 模拟 120/144
- 汇总：API/SSH/追踪/审计/资产五页按原型完成删减与重组；`go test ./...`、`go vet ./...`、双架构、探针全部通过；深色 paintprobe 失败为基线预存（见「未达项」）。

## 逐页删减与锚点

### API（`paint_api_windows.go`）

| 删减 | 保留/新入口 |
| --- | --- |
| 64px 大页头（「订单服务 · 健康检查」标题 + URL 副标题） | 环境选择 → 侧栏顶部下拉（真实环境名）；保存 → 请求行「保存」按钮 |
| 页头「详情」按钮 | 响应面板标签行「详情/收起」单入口（切换整高右列详情） |
| 页头重复展示 URL | URL 只在请求行录入处显示完整值；变量预览仍截断 60 |
| 响应空态重复「取消」按钮 | 取消合并进请求行：pending 时发送按钮原位变「取消」 |

锚点：① 页头 0（旧 64）② 侧栏 210（<900 → 180）、整高 820 ③ 请求行 = 方法 96 / URL 弹性（≥60）/ 发送 84 / 保存 64 ×32 ④ 面板间距 12、请求响应并排等高 ⑤ 窄面板 <268 保存整体隐藏（焦点/命中同步撤下）。

### SSH（`paint_ssh_windows.go`）

删减：大标题「SSH 终端」+ 说明行「主机清单 · 多会话终端 · 文件传输」；live 门禁页头空态改为就地占满。
保留：主机列表（220 侧栏）、会话条（tab 38、状态点、关闭、+）、终端（行距 22、输入行 28）、工具条（状态徽标/断开重连/清屏/打开文件）、按需 SFTP 抽屉（300 宽）、指纹确认/阻断卡片。
锚点：① 无页头（主视图顶 = 工作区顶）② 侧栏 220 ③ 会话条 38 ④ 工具条 44 ⑤ 终端输入行 28。证据：`after-ssh*.png`（含 prompt/sftp 状态）。

### 追踪（`paint_modules_impl_windows.go`）

删减：页头 + 30px 说明带（「本地执行事件 · 模拟适配器提供…」）。
保留/新增：单行工具带 = 搜索 300×28 + 耗时门槛 120×28 + 右对齐「数据来源：本地执行记录」标注（真实描述，非按钮）；表格行 34；选中行走既有 inspector 详情。
锚点：① 工具带 48 单行 ② 搜索/门槛相邻 12 ③ 来源标注 200×20 右对齐 ④ 表行 34。

### 审计

删减：页头（标题+副标题「查询、请求和终端会话的操作记录」）。
保留：单行 = 搜索 320×28 + 既有模块筛选 120×28；表格；详情按需。
锚点：① 工具带 48 ② 控件相邻 12 ③ 表行 34。

### 资产（`ui_v5_modules_assets_windows.go` 新增）

删减：页头；工具条「类型/环境」文字标签与下拉（重复呈现）；未加假在线数、云/中间件占位分类、空白详情、无实现导出、卡片/列表切换。
新结构：左侧 210 侧栏 = 搜索 + 分类（全部/数据库/API 集合/SSH 主机，带真实计数）+ 环境（全部/生产/测试）+ 底部「新建连接」（复用既有弹窗）；右侧卡片总览 300×104、间距 12，宽屏 3 列、1000 窗 2 列、800 窗 1 列；卡片 = 图标+名称+环境徽标+驱动+主机:端口+只读徽标+详情/打开按钮；行选择/编辑/弹窗全复用既有动作。
锚点：① 侧栏 210 ② 卡片 300×104 / 12 间距 ③ 列数 3/2/1 随宽度 ④ 新建连接 32 高底置。分类/环境行使用新动作 `inv-kind-pick`/`inv-env-pick`（Codex dispatch 2 case，见 INTEGRATION）。

## 测试命令与结果（实测）

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | 0 |
| `go vet ./...` | 0（干净） |
| `go test ./...` | 0（16 个含测试包全部 ok，含 cmd/opstool、postgres、ssh、httpsvc 等） |
| `go run ./cmd/opstool -render gdi -smoke` | PASS（工作台可见、3000 回调） |
| `go run ./cmd/opstool -render gdi -paintprobe` | RESULT=PASS（浅色：20 全重绘、200 悬停 delta=1、句柄 delta=-1） |
| `go run ./cmd/opstool -render gdi -keyboardprobe` | RESULT=PASS（六模块 focus_regions 非空、blank_labels=0；资产 27 个焦点区） |
| `-theme dark -keyboardprobe` / `-forcedpi 144 -keyboardprobe` | PASS / PASS |
| `-theme dark -paintprobe` | RESULT=FAIL —— **基线预存**：在 276f5fe 基线同样 FAIL（blank-cursor delta=1，期望 0）；与本轮改动无关 |
| `CGO_ENABLED=0 GOARCH=amd64 / 386 go build` | X64-OK / X86-OK |

单元回归：`ui_v5_modules_windows_test.go` 七个测试（页头移除/请求行锚点/紧凑可达/SSH 顶对齐/工具带单行/资产网格列数/筛选语义/新动作安全/删减文案防回归）全部 PASS；G81/G84/G91/G109 已按新锚点更新（契约允许）。

## 截图证据（reports/glm/v5/shots/，Demo 数据）

- 改前（基线 exe）：`before-{api,ssh,trace,audit,assets}.png` 1440×900 浅色。
- 改后浅色常规：五页 `after-*.png` 1440×900。
- 深色：五页 `after-*-dark.png`。
- 紧凑：`after-api-compact.png`、`after-ssh-compact.png`、`after-assets-compact.png`（1000×720）。
- DPI 模拟：`after-api-dpi120.png`（120）、`after-assets-dpi144.png`（144，模拟缩放；实机待验）。
- 状态样本：`after-ssh-prompt.png`（指纹确认卡，示例指纹）、`after-ssh-sftp.png`（SFTP 抽屉）、`after-api-auth.png`（Basic 认证弹窗）。截图捕获脚本 `capture.ps1` 沿用 Codex v4 版本，客户区尺寸/主题/DPI 在每张输出行标注。无真实凭据。

## 未达项 / 待验

| 项 | 状态 | 说明 |
| --- | --- | --- |
| 深色 paintprobe blank-cursor delta=1 | 基线预存 | 276f5fe 复现；建议 paint_buffer 归属方跟进，本轮未触碰重绘路径 |
| 资产卡片滚轮滚动 | 跨线建议 | 超可视高度截断 + 真实计数说明；wheel 路由建议见 INTEGRATION |
| inv-kind-pick / inv-env-pick dispatch | 待 Codex | 各 1 case（3 行），未接线时点击 no-op 不 panic |
| 实机 Win7/10/11、RDP、IME、真实 125%/150% DPI | 待实机 | 与 v4 相同环境限制；模拟 DPI 已验证锚点计算 |
| 键鼠复跑 | 探针覆盖 | keyboardprobe 六模块焦点链 + paintprobe 悬停/缩放；分类行点击需 Codex 接线后人工复点 |
