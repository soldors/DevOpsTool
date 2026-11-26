# 顶栏按原型复刻（追加项）

基准：用户原型 `deepseek_html_20261121_a12ad3.html` 的 `.titlebar` 区块（标题栏 52px、胶囊页签、右侧图标/窗控）。

## 已复刻
| 元素 | 原型 | 现行实现（paint_shell_windows.go） |
| 品牌标 | `.logo` 27×27、圆角 8、白字 `>_` | 20×20、圆角 6、Accent 底 + 白 `>_`（尺寸受 v31 像素边界用例锁定，见下） |
| 品牌名 | `.brand-name` 13.5/650 | 13px/600（`bodyStrong`）+ 10px 间距 |
| 页签 | `.tb-tab` 高 33、左右 11、圆角 8、图标 15、文字 12.5 | 满高点击区 + 图标 18（+6）、文字 12（+30）；活动页签 `Panel` 底 + 文字 Accent 600 |
| 活动指示 | `::after` 左右内缩 9、2px 渐变 | 左右内缩 9、2px Accent（贴顶栏底边） |
| 悬停 | `.tb-tab:hover` surface-3 圆角 | 圆角 8（`radiusPanel`）Hover 底 |
| 右侧图标 | `.tb-icon` 32×32、图标 16、圆角 8 | 32×32、图标 18、圆角 8 |
| 分隔线 | `.tb-sep` 1×20 | 1×20（窗控左侧 3px） |
| 窗控 | `.win-btn` 43×全高 | 43×全高，关闭悬停 `#E81123` 白字 |
| 排序 | 品牌 → 页签（间距 2）→ 右侧图标 → 分隔线 → 窗控 | 同左 |

## 受约束未复刻（需跨线改动）
- 品牌标 27×27 与活动页签 33 高圆角胶囊：`ui_v31_shell_restore_windows_test.go`（非本线所有权）用像素采样锁定了
  「品牌标 20×20 @ x=14」「活动页签底色为整块 Panel」「窗控图标 16 居中」，改动会使其失败。
  若 Codex 同意更新该用例，可把品牌标放大到 27、活动页签改为 33 高圆角胶囊 + 渐变内嵌指示条。
- 顶栏高 46（原型 52）：`topBarHeight` 在 `theme_windows.go`（Codex 所有权），未改。

## 证据
- `shots/v33-topbar-light.png` / `v33-topbar-light-crop.png`（浅色、API 活动）
- `shots/v33-topbar-dark.png` / `v33-topbar-dark-crop.png`（深色、API 活动）
- 回归：`go test ./cmd/opstool` 880 pass / 0 fail（含 v31 顶栏像素边界、v33 标题栏命中/互斥/还原）。
