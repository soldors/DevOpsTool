# D2 · 设置主题菜单与多编辑器一致性 · RESULT

Status: PARTIAL

Evidence: INJECT|checks/D2-theme-tests.log
Evidence: LOCAL|shots/D2-light.png
Evidence: LOCAL|shots/D2-dark.png

## 结论

- 设置主题来源：顶栏「设置」→ `showThemeSettings` 弹出原生 `TrackPopupMenu`（浅色/深色两项，当前主题项 `MF_CHECKED`），选择→`setNativeTheme(dark)`；Esc/取消 TrackPopupMenu 返回 id=0 → 不改主题。`theme` 图标的快速切换走 `setNativeTheme(!dark)`。`setNativeTheme` 对**所有 pane** 调 `ApplyTheme(dark,dpi)`，可见/隐藏编辑器随主题一致变化（仅改配色，不动文本）。
- 以 INJECT 验证主题状态/选项标记/切换幂等/反复开关稳定；以 LOCAL 取得浅深同尺寸原生截图（外壳 + 编辑器区一致切换）。**真实两 Scintilla 编辑器的草稿/光标/选区在切换后各自保留** 需加载 Scintilla HWND 的前台会话实测（本机无法构造真实 Pane），该前台项 **PARTIAL**。

## 实际环境

- OS：Windows 11 专业版 build 26300；Arch：64 位；DPI≈150%。浅深截图 96 逻辑 dpi。真实 Scintilla 前台受限于需加载编辑器库与真实窗口交互。

## 已验（INJECT，`checks/D2-theme-tests.log`，4 PASS）

- `TestD2NewThemeTokens`：浅/深 `newTheme` 的 `dark` 标志与颜色 token 不同。
- `TestD2NativeThemeToggleIdempotent`：`setNativeTheme` 同步 `app.theme` 与 `painter.theme`；同主题再设幂等、`panes=nil` 安全不 panic。
- `TestD2RepeatedToggleStable`：200 次深浅往返后回到浅色且 painter/app 不漂移。
- `TestD2MenuOptionMark`：菜单勾选语义 `(index==1)==dark` 正确（深色勾深色项、浅色勾浅色项）。

## LOCAL（截图）

- `shots/D2-light.png`、`shots/D2-dark.png`（同 1440×900）：浅/深主题下顶栏、侧栏、编辑器、结果区配色一致切换，无残留混色。

## 保留 / DevTools 适配（R09）

- 参考 DevTools R09。
- 本线落点：`topbar_menu_windows.go setNativeTheme/showThemeSettings`（原生菜单 + MF_CHECKED + Esc 取消不改）、`theme_windows.go newTheme`、`interaction_windows.go`（`case "theme"/"settings"`）。`editor.Pane.ApplyTheme` 仅改配色不动文本（草稿保留的底层保证）。

## 预期 vs 实际

- 预期：设置菜单切浅深、选项标记、Esc 取消、反复开关，可见/隐藏两 Scintilla 随主题一致且各保草稿/光标/选区。
- 实际：状态/菜单/切换/幂等/反复开关/截图一致 已验（INJECT+LOCAL）；**真实两编辑器草稿/光标/选区切换后保留** 待前台实测（PARTIAL）。

## 失败条件 / 缺什么

- 缺：可加载 Scintilla 的**独占授权前台会话**，创建两个真实编辑器会话，填不同草稿/光标/选区，反复切主题，核对各自保留且视觉随主题一致。

## 补测步骤

1. 独占前台启动（加载编辑器库），开两个 SQL 会话各填不同中文 SQL，设不同光标/选区。
2. 顶栏设置→切深色→核对两编辑器配色一致、各自草稿/光标/选区不变；切浅色再核对；Esc 打开菜单后取消→主题不变。
3. 反复开关 20 次截图；观察 GDI/字体句柄无异常增长。

## 命令与退出码

```
go test ./cmd/opstool/ -run 'TestD2NewThemeTokens|TestD2NativeThemeToggleIdempotent|TestD2RepeatedToggleStable|TestD2MenuOptionMark' -v   # exit 0，4 PASS
night_capture.ps1（light/dark 1440×900）   # exit 0，两图归档
```

## 源码改动（本线所有权内）

- 新增 `cmd/opstool/ui_v16_sql_theme_windows_test.go`（4 用例）。无产品源码改动、无共享改动（主题切换现有实现符合预期）。
