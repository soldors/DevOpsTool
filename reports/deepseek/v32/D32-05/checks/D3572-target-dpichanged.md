# D3572 · 异 DPI 两屏跨越与 WM_DPICHANGED — PARTIAL(TARGET)
已备：DPI 变化时字体/图标重建路径（rebuildFonts 释放缓存，D3379）、负坐标平移不变（D3358）。
缺项：第二块异 DPI 屏上的真实 WM_DPICHANGED 与窗口矩形。
复跑：双异 DPI 屏→拖动跨屏→记录 WM_DPICHANGED 建议矩形与实际矩形→检查字体/图标重建。
<!-- handoff 3571 -->
