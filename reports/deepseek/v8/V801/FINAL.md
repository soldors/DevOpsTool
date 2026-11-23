# V801 · 窗口外壳与跨 DPI 绘制 · FINAL（D561–D590）

## 摘要

- 工作树：`…\long-run-v8\deepseek-ui`，分支 `v8-deepseek`；起始 `v8-V801-start` = `9fbe2c6`（= `v8-ui-baseline`，v7 合并 `ae96c89` 为祖先）
- 结论：30 轮，PASS 27 / PARTIAL 3（D582 多屏/跨屏 DPI、D583 Win7/Win10 真实缩放、D584 RDP）/ BLOCKED 0。

## 参考出处（R09）

- DevTools `8970b93`：`internal/ui/theme/palette.go`、`size.go`（语义令牌/尺寸）、`layout/shell.go` `layoutWindowButton`（窗口按钮测量）、`cmd/studio/window_transitions_windows_test.go` `TestNativeWindowTransitions`——**采纳**：语义令牌 + 按钮测量 + 真实窗口转换测试法。外观以用户 HTML 原型为准，保持 GDI 图标 + 逻辑 DPI。

## 本线实现（可独立测试）

- `cmd/opstool/ui_v8_shell_geometry_windows_test.go`（新增）：
  - `TestV801CenterInNormalArea`：工作区居中且不越界。
  - `TestV801CenterInNegativeCoordArea`：负坐标副屏工作区居中不越界。
  - `TestV801OversizeClampedVisible`：超尺寸请求（3000×2000）被夹到工作区内整体可见。
  - `TestV801SingleDpiConversion`：96/120/144 单次换算 `px(1280)` 且受物理上限 1700×1000 夹紧、不越界。
- 复用验证：`TestWindowCaptionKeepsTopBarControlsClickable`（96/120/144 × maximized：控件区=`hitClient`，标题空白=`hitCaption`，顶沿=HTTOP）、`TestInitialWindowRectCenteredInWorkArea`、`initialWindowRect` 居中/夹紧逻辑。

## 命令与退出码

| 命令 | 退出码 | 结果 |
| --- | --- | --- |
| `go build ./...` / `go vet ./...` | 0/0 | 通过 |
| `go test ./...` | 0 | 全 ok（0 FAIL） |
| `go test -run 'TestV801|TestWindowCaption|TestInitialWindowRect'` | 0 | 全 PASS |
| `-smoke -render gdi` | 0 | PASS |
| `-paintprobe` | 0 | PASS（blank 200 delta=0；gdi-handles 104→103） |
| `-keyboardprobe` | 0 | PASS（6 模块、0 空标签） |

## 证据与锚点（Win11 内核 AMD64, Go1.26.1, 本机 150%=144DPI）

- 截图：`shots/D561-1440.png`（1440×900@96 模拟）、`D561-1000.png`（1000×720）、`D561-dark.png`（深色）、`D575-dpi120.png`（1500×950@120 模拟）、`D575-dpi144.png`（1500×1000@144 模拟）。
- 锚点（逻辑，未变）：顶栏 46、会话条 40、SQL 工具行 32（共享 48）、侧栏 268/208、状态栏 28、行高 34、详情 320、圆角 6/8。
- 六组证据 SHA：`db64699`(D561-565)、`7912676`(D566-570)、`9ff8794`(D571-575)、`fd02cb5`(D576-580)、`9d0c5b8`(D581-585)、`536ff51`(D586-590)。

## 待验（PARTIAL / 复现）

- **D582**：多屏/跨屏 DPI 变化——无授权多屏环境；复现：双屏不同 DPI 拖动窗口跨屏，核对 `onDpiChanged` 重排/命中。
- **D583**：Win7/Win10 真实 100/125/150%——本机仅 `-forcedpi` 模拟；复现：目标机系统缩放 100/125/150% 启动并截图。
- **D584**：RDP 重连/缩放工作区——无 RDP 环境；复现：RDP 会话重连与缩放后核对窗口位置/边界。
