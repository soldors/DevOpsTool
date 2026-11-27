# 主窗口 1px 外边框 + 原生 DWM 阴影（v4）

分支 `codex/deepseek-sql-editor`，工作树 `D:/Codes/DevOpsTool/.cache/long-run-v4/codex-integration`。

## 实现
1. **1px 物理像素外框**（`cmd/opstool/chrome_border_windows.go`）
   - `paintOuterBorder`：在客户区最外圈用 `fillRect` 画四条 1 物理像素边（不经 `px()` 缩放，96/144/192 DPI 均保持单像素）。
   - 颜色：浅色聚焦 `#C5CBD6` / 失焦 `#E2E8F0`；深色聚焦 `#3B4252` / 失焦 `#2B303B`。
   - 边框在 `paintFrame` 末尾、焦点环之后绘制，覆盖在所有 GDI 自绘内容之上；Scintilla 子窗水平内缩 12px、底部内缩 8px，不会遮挡边框。
2. **激活态联动**：`WM_ACTIVATE` / `WM_NCACTIVATE` → `setActive()` 切换颜色并 `InvalidateRect` 重绘；窗口创建时用前台窗口状态初始化。
3. **最大化隐藏**：`d.maximized`（`WM_SIZE` 维护）为真时 `outerInset()==0` 且不绘制外框；还原后恢复。
4. **DWM 阴影**：窗口创建后 `enableDWMShadow(hwnd)` → `DwmIsCompositionEnabled` 检查 + `DwmExtendFrameIntoClientArea`（上/下/左/右 1px margin）；DWM 不可用或缺导出时静默降级，仅依赖 1px 外框。
5. **缩放热区**：沿用既有 `hitTestClient` 的 6px 边缘判定，未改动；新增测试确认四边/四角返回 10–17。

## 初次交付验证
```
go test ./... -count=1 -timeout 900s → 17 包 ok / 0 FAIL
go vet ./...                          → 0
go build ./... (amd64/386)            → 0 / 0
```
新增用例 `chrome_border_windows_test.go`：
- `TestV4OuterBorderActiveAndInactiveColors`：浅/深 × 聚焦/失焦四组颜色精确匹配；
- `TestV4OuterBorderIsOnePhysicalPixel`：96/144/192 DPI 四边均为 1px，第 2 像素不是边框色；
- `TestV4OuterBorderHiddenWhenMaximized`：最大化时不画边框、inset 归零，还原后恢复；
- `TestV4ResizeHitZonesAfterBorder`：四边 + 四角命中仍为缩放。

## 截图（生产 paintFrame 路径，离屏内存 DIB，96 DPI，1100×700）
- `reports/window-border/shots/light-active.png`
- `reports/window-border/shots/light-inactive.png`
- `reports/window-border/shots/dark-active.png`
- `reports/window-border/shots/dark-inactive.png`

## 未实测（如实记录）
- 真实屏幕上的「叠放在纯白窗口上」对比与 DWM 投影肉眼确认：当前桌面会话锁定，无法截屏验证；DWM 调用为 best-effort，失败自动降级。
- 物理 150% DPI 显示器未接入（已用 144/192 DPI 离屏渲染覆盖单像素断言）。
- 拖拽缩放的真实鼠标手势未注入（命中返回值已断言）。

## 主线联审

- 将主窗口的 WM_ACTIVATE、WM_NCACTIVATE 和 WM_SIZE 接到边框状态。描边在焦点环之后绘制。最大化恢复时按显示状态重新应用 DWM 边距。
- 通过 DWMWA_NCRENDERING_POLICY 启用主窗口的合成器非客户区渲染，WM_DWMCOMPOSITIONCHANGED 会重新应用边距。合成不可用时继续绘制客户区边框。参考 [Microsoft DWM 文档](https://learn.microsoft.com/en-us/windows/win32/api/dwmapi/nf-dwmapi-dwmsetwindowattribute)。
- x64 和 x86 在隐藏的原生主窗口上都通过消息链验证，DWM 接受框架延伸且读回非客户区渲染已启用。96、120、144、192 DPI 均逐边核对第 1 和第 2 个物理像素。新增 150% 离屏截图。
- 离屏截图从生产绘制路径采集客户区边框。桌面投影观感、真实鼠标缩放和 Win7 目标机仍待验证。
