# GLM · v5 原型简化 集成契约（非 SQL 五页）

## 文件清单（`git diff --name-only v5-ui-baseline...HEAD`）

| 文件 | 状态 | 说明 |
| --- | --- | --- |
| `cmd/opstool/paint_api_windows.go` | 修改 | API 页头移除；侧栏环境选择；紧凑请求行（方法/URL/发送或取消/保存）；详情入口移入响应标签行；取消合并到请求行；apiDetailsRect 整高 |
| `cmd/opstool/paint_ssh_windows.go` | 修改 | SSH 页头与说明行移除；live 门禁空态就地占满工作区 |
| `cmd/opstool/paint_modules_impl_windows.go` | 修改 | 追踪/审计页头与说明带移除，单行工具条；资产页入口改两栏 |
| `cmd/opstool/ui_v5_modules_assets_windows.go` | 新增 | 资产左侧搜索/分类/环境 + 右侧卡片总览；`assetCardGrid` 助手 |
| `cmd/opstool/ui_v4_modules_metrics_windows.go` | 修改 | 新增常量 `uiV5AssetsSidebar = 210`（其余常量未改值） |
| `cmd/opstool/ui_v4_modules_anchors_windows_test.go` | 修改 | G81 API 锚点更新：ctx 0x0、侧栏整高 820 |
| `cmd/opstool/ui_v4_modules_api_row_windows_test.go` | 修改 | G84 更新：发送 84 / 保存 64、窄面板 <268 保存隐藏 |
| `cmd/opstool/ui_v4_modules_api_compact_windows_test.go` | 修改 | G91 更新：无页头工作区、保存可达断言 |
| `cmd/opstool/ui_v4_modules_anchors_summary_windows_test.go` | 修改 | G109 更新：发送/保存宽度锚点 |
| `cmd/opstool/ui_v5_modules_windows_test.go` | 新增 | v5 回归：页头移除、请求行锚点、紧凑可达、卡片网格列数、删减文案防回归、新动作 dispatch 安全 |
| `reports/glm/v5/shots/` | 新增 | before/after 截图 22 张 + 捕获脚本 |

**非本方文件**：已核对 `git diff v5-ui-baseline...HEAD` 仅含上表。工作区曾预置 8 个非本方文件（font/ime/main/api_live/ssh_live/paint_probe/两个测试）的 gofmt+CRLF 批注噪声，无语义变化，已还原到基线版本（提交 `2027cae`），避免合并混入。

## 公共契约（沿用，未破坏）

- `nativePainter`、`colorToken`、`paintModule`、`paintHistoryTable`、`drawSearchField`、`drawSecondaryButton`、`drawSelect`、`drawEmptyState`、`drawMiniBadge`、`drawPlusGlyph`、`drawChevronIcon`、`drawModuleGlyph` —— 签名与语义未变。
- 常量：topBarHeight 52、statusBarHeight 28、uiV4ContextHeight 64（API/SSH/追踪/审计/资产不再使用，仅 SQL 线继续用）、uiV4ToolbarH 48、tableRowHeight 34、radiusControl 6、radiusPanel 8 —— 未改值。
- 布局：`layout.workArea` 继续收到完整非 SQL 客户区；每页自行应用一次内边距（符合契约）。
- 动作 ID：既有全部保留（api-env/api-req-save/api-details/api-cancel 只换位置）；新增 **2 个**：
  - `inv-kind-pick`（a=分类键 "all"/"sql"/"api"/"ssh"）—— 资产侧栏分类行，触发矩形=分类行（30 高），焦点标签=行文本，语义=直接设置类型筛选；
  - `inv-env-pick`（a="all"/"prod"/"test"）—— 资产侧栏环境行，同上。
- 主题令牌：light/dark 未改值。

## 需要 Codex 在 interaction_windows.go 补的 dispatch case（合并后生效）

```go
case "inv-kind-pick":
    d.app.inventory.kind = a.a
    d.invalidate()
case "inv-env-pick":
    d.app.inventory.env = a.a
    d.invalidate()
```

未接线前点击分类/环境行为 no-op（不 panic，`TestV5NewActionsDispatchSafe` 已验证）；搜索、新建连接、卡片选择/详情/打开均走既有动作，本地已可用。

## 跨线建议（非本轮实现）

- `asset-grid-scroll`：资产卡片超过可视高度时截断显示（右上角真实计数说明「共 N 项，当前显示前 M 项」），建议 Codex 在 onMouseWheel 加模块 case（参照 API 侧栏滚动实现）。
- 基线预存问题：`-theme dark -paintprobe` 的 blank-cursor-moves delta=1（期望 0），在 `v5-ui-baseline`（276f5fe）同样复现，与本轮无关，属 paint_buffer/主题 hover 归属方。

## 合并复验（Codex 复制即用）

```powershell
cd D:\Codes\DevOpsTool\.cache\long-run-v5\glm-ui
go build ./...
go vet ./...
go test ./...
go run ./cmd/opstool -render gdi -paintprobe
go run ./cmd/opstool -render gdi -keyboardprobe
go run ./cmd/opstool -render gdi -smoke
go run ./cmd/opstool -render gdi -theme dark -keyboardprobe
go run ./cmd/opstool -render gdi -forcedpi 144 -keyboardprobe
$env:CGO_ENABLED='0'; go build ./...    # amd64 / 386
```

## 安全边界复核

- 凭据遮蔽（maskedValue、受保护头徽标、响应头 secret 遮蔽）路径未动；详情面板仍只展示元数据。
- SSH 指纹确认/变更阻断 UI（hostkey-confirm/reject）未动，见 `after-ssh-prompt.png`。
- 截图全部为 Demo/本地夹具数据（示例域名、示例指纹），无真实凭据。
