# D3395 · DevTools R09 对照入口与差异
参考：`D:/Codes/DevTools/db_ops_studio_ui @ 8970b93`，索引 `tasks/long-run-v7/devtools-reference.md` R09（窗口/标题栏/DPI）。
| 项 | DevTools R09 | 本应用 | 差异 |
| 标题栏命中 | 自绘顶栏 + 空白拖动区 | `hitTestClient` 返回 hitCaption/hitClient/resize | 一致 |
| 最大化 | 无边框、角落属标题栏 | D3368 断言同语义 | 一致 |
| DPI | 逻辑→物理换算 | `px(logical*dpi/96)`，`rebuildFonts` 重建 | 一致 |
| 图标缓存 | 按 (shape,edge,color) 缓存位图 | 同键模型；本次修主题切换释放 | 本应用更严格 |
入口：`cmd/opstool/chrome_windows.go paintFrame/hitTestClient`、`layout_windows.go computeLayout`、`icon_antialias_windows.go paintIcon`。
