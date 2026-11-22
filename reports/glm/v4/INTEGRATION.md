# GLM · G81–G110 集成契约（原生样式）

## 文件清单

| 文件 | 状态 | 模块 |
| --- | --- | --- |
| `cmd/opstool/ui_v4_modules_metrics_windows.go` | 新增 | 页头/工具带统一度量常量 |
| `cmd/opstool/ui_v4_modules_api_nav_windows.go` | 新增 | API 侧栏搜索/折叠状态与 chevron 绘制 |
| `cmd/opstool/ui_v4_modules_anchors_windows_test.go` | 新增 | G81 布局锚点 |
| `cmd/opstool/ui_v4_modules_header_windows_test.go` | 新增 | G82 度量回归 |
| `cmd/opstool/ui_v4_modules_api_nav_windows_test.go` | 新增 | G83 导航 |
| `cmd/opstool/ui_v4_modules_api_row_windows_test.go` | 新增 | G84 请求行 |
| `cmd/opstool/ui_v4_modules_api_params_windows_test.go` | 新增 | G85 参数/头 |
| `cmd/opstool/ui_v4_modules_api_code_windows_test.go` | 新增 | G86 代码 |
| `cmd/opstool/ui_v4_modules_api_states_windows_test.go` | 新增 | G90 状态 |
| `cmd/opstool/ui_v4_modules_api_compact_windows_test.go` | 新增 | G91 紧凑 |
| `cmd/opstool/ui_v4_modules_ssh_windows_test.go` | 新增 | G92–G97 SSH |
| `cmd/opstool/ui_v4_modules_sftp_windows_test.go` | 新增 | G98–G99 SFTP |
| `cmd/opstool/ui_v4_modules_ssh_compact_windows_test.go` | 新增 | G100 紧凑 |
| `cmd/opstool/ui_v4_modules_trace_audit_windows_test.go` | 新增 | G101–G104 |
| `cmd/opstool/ui_v4_modules_assets_windows_test.go` | 新增 | G105–G106 |
| `cmd/opstool/ui_v4_modules_theme_dpi_windows_test.go` | 新增 | G107 |
| `cmd/opstool/ui_v4_modules_focus_windows_test.go` | 新增 | G108 焦点 |
| `cmd/opstool/ui_v4_modules_anchors_summary_windows_test.go` | 新增 | G109 汇总 |
| `cmd/opstool/paint_api_windows.go` | 修改 | 侧栏搜索/折叠/参数表/响应表/代码行距/请求行几何/变量状态 |
| `cmd/opstool/paint_ssh_windows.go` | 修改 | 常量替换（ctx/侧栏） |
| `cmd/opstool/paint_modules_windows.go` | 修改 | moduleContext 常量替换 |
| `cmd/opstool/paint_modules_impl_windows.go` | 修改 | 工具带常量替换 |
| `cmd/opstool/api_auth_windows.go` | 修改 | 字段标签对齐 |

## 公共契约（沿用，未破坏）

- `nativePainter`（fillRect/textLeft/textRight/textCenter/roundRect/roundFrame/hLine/vLine/stroke/dot）——签名未变；drawCodeBlock(Scroll) 新增首参 `d *nativeWindow`（行距取 DPI）。
- 常量：topBarHeight 52、statusBarHeight 28、toolbarHeight 48、tableRowHeight 34、radiusControl 6、radiusPanel 8 —— 未改值。
- 布局：computeLayout/layoutSQL/apiLayout/workArea —— 矩形语义未变（apiRequestRowRects 为提取重构）。
- 动作 ID：既有 ID 全保留；新增 `api-sidebar-search`、`api-coll-toggle`（需 Codex 在 interaction_windows.go 加 dispatch case，各 3 行）。
- 主题令牌：light/dark colorToken 未改值；G107 断言互异性。

## 设计差异

| 位置 | 设计来源 | 实现 | 依据 |
| --- | --- | --- | --- |
| API 侧栏搜索框 | OpsMaster 原图集合页搜索 | 侧栏顶部 28 高搜索框（drawSearchField） | OpsTool 品牌复用 drawSearchField |
| 折叠指示 | 原型集合树 ▼/▶ | stroke 双段线 chevron 6px 臂 | GDI 无字体箭头，几何等价 |
| 受保护头徽标 | 契约"受保护标签层级明确" | maskedValue + "受保护" Warning 徽标 | 视觉可辨优于仅遮蔽 |
| 代码行距 24 | ui-design-spec 13/24 | uiV4CodeLineH=24 | 原为 20 |

## 合并复验（Codex 复制即用）

```powershell
cd D:\Codes\DevOpsTool\.cache\long-run-v4\glm-ui
go test ./...
go vet ./...
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
go run ./cmd/opstool -render gdi -smoke
go run ./cmd/opstool -render gdi -module api -apipreset ok -apitab 2
go run ./cmd/opstool -render gdi -module api -apiauth basic
go run ./cmd/opstool -render gdi -module ssh -sshstate prompt
go run ./cmd/opstool -render gdi -module ssh -sshstate sftp
$env:CGO_ENABLED='0'; go build ./...
```

## 兼容与边界

- 已核对：桌面冒烟（GDI 工作台+3000 回调）、双缓冲/局部重绘（paintprobe delta=0）、
  键盘焦点链（六模块 blank_labels=0）、SQL Demo 样本、匿名 API、
  凭据遮蔽（maskedValue）、SSH 指纹语义（changed 阻断）、SFTP 覆盖/取消（TransferManager 未改）。
- 边界：原生窗口截图（设计/前/后三联）需交互桌面会话；Win7/RDP/IME/辅助技术未环境化；
  `interaction_windows.go` 需 Codex 加 2 个 case（api-sidebar-search/api-coll-toggle）。
