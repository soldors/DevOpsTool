# D3329 · 系统实测与模拟 DPI 分列
- 系统实测（本机）：AppliedDPI=144（150%）——见 D3328 os/dpi 输出。
- 模拟 DPI：D31-01 D3120（96/120/144/192 图标边界 SIM_DPI）、D31-04 D3292/D3293（同/异 DPI 文档）。
- 分列原则：实测=当前机注册表 AppliedDPI；模拟=forcedpi 构造 painter；二者不混用。
