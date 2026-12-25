package main

// D01 · 主题数据基线。
//
// 本文件集中维护浅色 / 深色主题的颜色令牌、字号、行高、字体栈、图标尺寸和命中状态，
// 供 chrome_windows.go、workbench_windows.go 等绘制代码共用同一套数值。
// 规格来源：docs/ui-design-spec.md（颜色令牌、字体与排版、图标与原生绘制）。

// 逻辑像素（96 DPI）常量。绘制时统一经 px() 换算为物理像素。
const (
	// 布局阈值
	topBarHeight       = 52 // 顶栏高（原型 .titlebar：52 逻辑像素）
	sessionBarHeight   = 40 // SQL、API、SSH 和追踪共用工作区标签栏高度
	statusBarHeight    = 28 // 底部状态栏高
	targetBarMinH      = 0  // v5 合并入会话条，不再单独目标条
	toolbarHeight      = 48 // 共享工具带基准高（其他模块沿用；不改动以保持公共契约）
	sqlToolStripHeight = 38 // SQL 工具栏（v5：38 逻辑像素）
	hairlineWidth      = HairlineWidth
	editorMinHeight    = 180
	resultsMinHeight   = 160
	resultsDefaultH    = 350
	resultsShortH      = 295
	detailsWidth       = 320 // 执行详情抽屉宽
	sidebarDefault     = SidebarDefaultWidth
	sidebarCompact     = SidebarCompactWidth
	// 三个核心模块共用同一紧凑阈值，切换模块时分割线 0px 跳动。
	sidebarCompactAt = 1024
	buttonHeight     = 32
	iconButtonHeight = 28
	tableRowHeight   = 34

	// 间距刻度
	space4  = 4
	space8  = 8
	space12 = 12
	space16 = 16
	space24 = 24

	// 圆角
	radiusControl = RadiusControl
	radiusPanel   = RadiusMenu
)

// colorToken 是一组语义颜色。字段命名与 ui-design-spec 颜色令牌一一对应。
type colorToken struct {
	WorkspaceSurface                            uint32 // 平铺主工作区
	EditorGutter, PaneDivider, PaneDividerHover uint32
	SegmentActive                               uint32
	SidebarSurface                              uint32 // 对象、集合和主机浏览器
	Search                                      uint32 // 搜索外壳和原生 EDIT 的共同底色
	Canvas                                      uint32 // 编辑器 / 表格底色
	Rail                                        uint32 // 顶栏、对象浏览器、状态栏
	Panel                                       uint32 // 工具带和详情卡片
	Raised                                      uint32 // 表头、次级按钮
	Border                                      uint32 // 可见边界
	Text                                        uint32 // 正文
	Muted                                       uint32 // 辅助文字
	Text3                                       uint32 // 占位符/低优先级
	BorderStrong                                uint32 // 输入框/表头底线
	Accent                                      uint32 // 活动态与焦点
	AccentHover                                 uint32 // 主按钮悬停
	AccentPressed                               uint32 // 主按钮按下
	AccentSoft                                  uint32 // 激活导航/选区浅底
	AccentText                                  uint32 // 浅底上的强调文字
	AccentOnFill                                uint32 // 实心强调色上的文字/图标
	Primary                                     uint32 // 主按钮底色
	PrimaryText                                 uint32 // 主按钮文字
	Selected                                    uint32 // 实体选中底色
	Success                                     uint32 // 成功文字
	SuccessBg                                   uint32 // 成功底色
	Warning                                     uint32 // 生产 / 注意文字
	WarningBg                                   uint32 // 生产 / 注意底色
	Danger                                      uint32 // 错误文字
	DangerBg                                    uint32 // 错误底色
	Hover                                       uint32 // 悬停
	Pressed                                     uint32 // 按下
	DisabledText                                uint32 // 禁用文字
	DisabledBg                                  uint32 // 禁用底色
	// SoftBorder 用于面板内部/表格行的轻分隔线，比 Border 更弱，营造参考图的浅层留白节奏。
	SoftBorder uint32
	// Three-tier material tokens: page canvas, raised cards and top highlights.
	PageCanvas       uint32
	CardSurface      uint32
	CardBorder       uint32
	CardHoverBorder  uint32
	CardTopHighlight uint32
	CardBottomEdge   uint32
	TabStripBg       uint32
	GridStripe       uint32
	NullBadgeBg      uint32
}

// rgb 组装 0xRRGGBB 颜色值，与 GDI 绘制内部使用的 chrome* 常量保持同一格式
// （这些常量以 0xRRGGBB 存储，绘制时经 colorRef 转换为 COLORREF）。
func rgb(r, g, b uint32) uint32 { return r<<16 | g<<8 | b }

func blendColor(a, b uint32, t float64) uint32 {
	ar, ag, ab := float64(a>>16&0xFF), float64(a>>8&0xFF), float64(a&0xFF)
	br, bg, bb := float64(b>>16&0xFF), float64(b>>8&0xFF), float64(b&0xFF)
	return rgb(uint32(ar+(br-ar)*t), uint32(ag+(bg-ag)*t), uint32(ab+(bb-ab)*t))
}

var lightTheme = colorToken{
	WorkspaceSurface: 0xFFFFFF,
	SidebarSurface:   0xF0F2F6,
	SegmentActive:    0xFFFFFF,
	EditorGutter:     0xFAFBFD, PaneDivider: 0xCBD2DE, PaneDividerHover: 0x4F46E5,
	Search:           0xFFFFFF,
	Canvas:           rgb(0xFF, 0xFF, 0xFF),
	Rail:             rgb(0xF6, 0xF7, 0xFB),
	Panel:            rgb(0xFF, 0xFF, 0xFF),
	Raised:           rgb(0xF0, 0xF2, 0xF8),
	Border:           rgb(0xD8, 0xDE, 0xE9),
	Text:             rgb(0x0F, 0x17, 0x2A),
	Muted:            rgb(0x33, 0x41, 0x55),
	Text3:            rgb(0x47, 0x55, 0x69),
	BorderStrong:     rgb(0xCB, 0xD5, 0xE1),
	Accent:           rgb(0x4F, 0x46, 0xE5),
	AccentHover:      rgb(0x43, 0x38, 0xCA),
	AccentPressed:    rgb(0x37, 0x30, 0xA3),
	AccentSoft:       rgb(0xED, 0xEE, 0xFF),
	AccentText:       rgb(0x43, 0x38, 0xCA),
	AccentOnFill:     rgb(0xFF, 0xFF, 0xFF),
	Primary:          rgb(0x4F, 0x46, 0xE5),
	PrimaryText:      rgb(0xFF, 0xFF, 0xFF),
	Selected:         rgb(0xED, 0xEE, 0xFF),
	Success:          rgb(0x16, 0x73, 0x56),
	SuccessBg:        rgb(0xE0, 0xF5, 0xED),
	Warning:          rgb(0x8A, 0x4D, 0x18),
	WarningBg:        rgb(0xF9, 0xED, 0xDB),
	Danger:           rgb(0xA9, 0x2E, 0x42),
	DangerBg:         rgb(0xFC, 0xE9, 0xEC),
	Hover:            rgb(0xEC, 0xEF, 0xF6),
	Pressed:          rgb(0xDF, 0xE4, 0xF0),
	DisabledText:     rgb(0x9C, 0xA3, 0xAF),
	DisabledBg:       rgb(0xEE, 0xF1, 0xF6),
	SoftBorder:       rgb(0xE5, 0xEA, 0xF1),
	PageCanvas:       rgb(0xF6, 0xF7, 0xFB),
	CardSurface:      rgb(0xFF, 0xFF, 0xFF),
	CardBorder:       rgb(0xE2, 0xE8, 0xF0),
	CardHoverBorder:  rgb(0xA5, 0xB4, 0xFC),
	CardTopHighlight: rgb(0xFF, 0xFF, 0xFF),
	CardBottomEdge:   rgb(0xDB, 0xE2, 0xEC),
	TabStripBg:       rgb(0xF2, 0xF4, 0xF8),
	GridStripe:       rgb(0xFA, 0xFB, 0xFD),
	NullBadgeBg:      rgb(0xF1, 0xF5, 0xF9),
}

var darkTheme = colorToken{
	WorkspaceSurface: 0x161B23,
	SidebarSurface:   0x0D1117,
	SegmentActive:    0x334155,
	EditorGutter:     0x1B2230, PaneDivider: 0x39465B, PaneDividerHover: 0x7C78F8,
	Search:           0x202733,
	Canvas:           rgb(0x10, 0x14, 0x1F),
	Rail:             rgb(0x15, 0x1A, 0x27),
	Panel:            rgb(0x18, 0x1E, 0x2D),
	Raised:           rgb(0x1D, 0x25, 0x36),
	Border:           rgb(0x2A, 0x34, 0x49),
	Text:             rgb(0xE6, 0xEC, 0xF8),
	Muted:            rgb(0xA1, 0xAF, 0xC7),
	Text3:            rgb(0x8A, 0x97, 0xAC),
	BorderStrong:     rgb(0x2F, 0x3A, 0x4E),
	Accent:           rgb(0x7C, 0x78, 0xF8),
	AccentHover:      rgb(0x8B, 0x87, 0xFF),
	AccentPressed:    rgb(0x63, 0x5F, 0xE8),
	AccentSoft:       rgb(0x22, 0x26, 0x43),
	AccentText:       rgb(0xC7, 0xD2, 0xFE),
	AccentOnFill:     rgb(0xFF, 0xFF, 0xFF),
	Primary:          rgb(0x6D, 0x6A, 0xDA),
	PrimaryText:      rgb(0xFF, 0xFF, 0xFF),
	Selected:         rgb(0x22, 0x26, 0x43),
	Success:          rgb(0x67, 0xD7, 0xAD),
	SuccessBg:        rgb(0x16, 0x36, 0x2F),
	Warning:          rgb(0xEF, 0xC1, 0x84),
	WarningBg:        rgb(0x3A, 0x2E, 0x23),
	Danger:           rgb(0xFF, 0x9D, 0xA1),
	DangerBg:         rgb(0x48, 0x29, 0x32),
	Hover:            rgb(0x22, 0x2B, 0x3D),
	Pressed:          rgb(0x2A, 0x35, 0x4A),
	DisabledText:     rgb(0x5A, 0x66, 0x7C),
	DisabledBg:       rgb(0x1B, 0x21, 0x2F),
	SoftBorder:       rgb(0x22, 0x2B, 0x3B),
	PageCanvas:       rgb(0x15, 0x1B, 0x23),
	CardSurface:      rgb(0x1C, 0x23, 0x30),
	CardBorder:       rgb(0x28, 0x33, 0x45),
	CardHoverBorder:  rgb(0x8B, 0x87, 0xFF),
	CardTopHighlight: rgb(0x2C, 0x35, 0x46),
	CardBottomEdge:   rgb(0x11, 0x16, 0x1F),
	TabStripBg:       rgb(0x10, 0x15, 0x1E),
	GridStripe:       rgb(0x1A, 0x20, 0x2B),
	NullBadgeBg:      rgb(0x23, 0x2B, 0x3A),
}

// fontSpec 描述一个文本级别的字号 / 行高 / 字重。
type fontSpec struct {
	size   int32 // 逻辑像素字号
	line   int32 // 逻辑像素行高
	weight int32
}

// 文本级别取自 ui_tokens_windows.go 的语义角色；字重只有 400 / 700 两档。
var (
	fontPageTitle  = uiFontSpec(FontModalTitle)
	fontPanelTitle = uiFontSpec(FontPanelTitle)       // 面板标题
	fontBody       = uiFontSpec(FontBody)             // 控件和正文
	fontBodyStrong = uiFontSpec(FontBodyBold)         // 主操作 / 活动标签
	fontTable      = uiFontSpec(FontSub)              // 表格、次要标签
	fontTableHead  = fontSpec{12, 18, fontWeightBold} // 表头
	fontStatus     = uiFontSpec(FontSub)
	fontCode       = uiFontSpec(FontMono)
	fontMetric     = fontSpec{20, 26, fontWeightBold} // 详情指标
)

// 字体栈：中文优先雅黑，缺失时走系统回退。
var (
	// UI 栈：含简中标签优先雅黑；Segoe UI 作为英文/品牌与雅黑缺失时的回退。
	fontStackUI = []string{"Microsoft YaHei UI", "Microsoft YaHei", "Segoe UI"}
	// 品牌/纯英文栈：优先 Segoe UI。
	fontStackBrand = []string{"Segoe UI", "Microsoft YaHei UI"}
	fontStackMono  = []string{"Cascadia Mono", "Consolas", "Courier New"}
)

// themeState 保存当前生效的主题，绘制代码从 d.theme 取色。
type themeState struct {
	dark   bool
	accent AccentMode
	color  colorToken
}

func newTheme(dark bool) themeState { return newThemeAccent(dark, AccentIndigo) }

func newThemeAccent(dark bool, accent AccentMode) themeState {
	t := lightTheme
	if dark {
		t = darkTheme
	}
	t = applyAccentScale(t, dark, accent)
	if accent != AccentBlue && accent != AccentGreen {
		accent = AccentIndigo
	}
	return themeState{dark: dark, accent: accent, color: t}
}

// nativePainter 持有 GDI 字体、画刷与画笔句柄，以及当前主题。
type nativePainter struct {
	text, title, small, strong                                  uintptr
	pageTitle, panelTitle, body, bodyStrong                     uintptr
	table, tableHead, tableMono, status, code, codeBold, metric uintptr
	brand, badge, countNum                                      uintptr
	emptyTitle, nav, navActive, keycap                          uintptr
	menu, menuStrong, menuHeader, menuSection                   uintptr
	brush, pen                                                  uintptr
	iconPens                                                    map[iconPenKey]uintptr
	iconBitmaps                                                 map[iconBitmapKey]paintBuffer
	topBarLabelWidths                                           [len(moduleOrder)]int32
	theme                                                       themeState
	fontQuality                                                 byte
}

func newNativePainter(dpi int32, theme themeState) nativePainter {
	return newNativePainterWithQuality(dpi, theme, defaultFontQuality)
}

func newNativePainterWithQuality(dpi int32, theme themeState, quality byte) nativePainter {
	quality = normalizeFontQuality(quality)
	brush, _, _ := getStockObject.Call(18) // DC_BRUSH
	pen, _, _ := getStockObject.Call(19)   // DC_PEN
	p := nativePainter{
		brush: brush, pen: pen, theme: theme, fontQuality: quality,
		iconPens: make(map[iconPenKey]uintptr), iconBitmaps: make(map[iconBitmapKey]paintBuffer),
		text:        makeFaceFontQuality("Segoe UI", 14, fontWeightRegular, dpi, quality),
		title:       makeFaceFontQuality("Segoe UI", 17, fontWeightBold, dpi, quality),
		small:       makeFaceFontQuality("Segoe UI", 13, fontWeightRegular, dpi, quality),
		strong:      makeFaceFontQuality("Segoe UI", 14, fontWeightBold, dpi, quality),
		pageTitle:   makeStackFontQuality(fontStackUI, fontPageTitle, dpi, "pageTitle", quality),
		panelTitle:  makeStackFontQuality(fontStackUI, fontPanelTitle, dpi, "panelTitle", quality),
		body:        makeStackFontQuality(fontStackUI, fontBody, dpi, "body", quality),
		bodyStrong:  makeStackFontQuality(fontStackUI, fontBodyStrong, dpi, "bodyStrong", quality),
		table:       makeStackFontTenthsQuality(fontStackUI, 125, fontWeightRegular, dpi, "table", quality),
		tableHead:   makeStackFontQuality(fontStackUI, fontTableHead, dpi, "tableHead", quality),
		tableMono:   makeStackFontTenthsQuality(fontStackMono, 125, fontWeightRegular, dpi, "tableMono", quality),
		status:      makeStackFontQuality(fontStackUI, fontStatus, dpi, "status", quality),
		code:        makeStackFontQuality(fontStackMono, fontCode, dpi, "code", quality),
		codeBold:    makeStackFontQuality(fontStackMono, fontSpec{12, 20, fontWeightBold}, dpi, "codeBold", quality),
		metric:      makeStackFontQuality(fontStackUI, fontMetric, dpi, "metric", quality),
		brand:       makeStackFontQuality(fontStackBrand, fontMetric, dpi, "brand", quality),
		badge:       makeStackFontQuality(fontStackUI, uiFontSpec(FontBadge), dpi, "badge", quality),
		emptyTitle:  makeStackFontQuality(fontStackUI, uiFontSpec(FontEmptyTitle), dpi, "emptyTitle", quality),
		nav:         makeStackFontQuality(fontStackUI, uiFontSpec(FontNav), dpi, "nav", quality),
		navActive:   makeStackFontQuality(fontStackUI, uiFontSpec(FontNavActive), dpi, "navActive", quality),
		keycap:      makeStackFontQuality(fontStackMono, uiFontSpec(FontKeycap), dpi, "keycap", quality),
		countNum:    makeStackFontQuality(fontStackMono, fontSpec{10, 14, fontWeightRegular}, dpi, "countNum", quality),
		menu:        makeStackFontQuality(fontStackUI, uiFontSpec(FontBody), dpi, "menu", quality),
		menuStrong:  makeStackFontQuality(fontStackUI, uiFontSpec(FontBodyBold), dpi, "menuStrong", quality),
		menuHeader:  makeStackFontQuality(fontStackUI, uiFontSpec(FontPanelTitle), dpi, "menuHeader", quality),
		menuSection: makeStackFontQuality(fontStackUI, uiFontSpec(FontGroup), dpi, "menuSection", quality),
	}
	p.topBarLabelWidths = measureTopBarLabels(p.nav, p.navActive)
	registerMonoFallback(p.code, p.body)
	registerMonoFallback(p.tableMono, p.table)
	registerMonoFallback(p.codeBold, p.bodyStrong)
	registerMonoFallback(p.keycap, p.menuSection)
	registerMonoFallback(p.countNum, p.badge)
	return p
}

// col 返回当前主题的颜色令牌。
func (p nativePainter) col() colorToken { return p.theme.color }

func (p nativePainter) font(role uiFontRole) uintptr {
	return [...]uintptr{
		FontEmptyTitle: p.emptyTitle, FontModalTitle: p.pageTitle,
		FontNav: p.nav, FontNavActive: p.navActive, FontPanelTitle: p.panelTitle,
		FontBody: p.body, FontBodyBold: p.bodyStrong, FontSub: p.status,
		FontGroup: p.menuSection, FontBadge: p.badge, FontKeycap: p.keycap, FontMono: p.code,
	}[role]
}

// rebuildFonts 在 DPI 变化时按新 DPI 重建全部字体（保留主题与字体质量），供 WM_DPICHANGED 使用。
func (p *nativePainter) rebuildFonts(dpi int32) {
	quality := p.fontQuality
	if quality == 0 {
		quality = defaultFontQuality
	}
	p.release()
	*p = newNativePainterWithQuality(dpi, p.theme, quality)
}

// rebuildFontQuality rebuilds all fonts at the current DPI/theme with a new
// lfQuality so the settings "字体渲染" choice takes effect immediately.
func (p *nativePainter) rebuildFontQuality(dpi int32, quality byte) {
	quality = normalizeFontQuality(quality)
	if p.fontQuality == quality && p.text != 0 {
		return
	}
	p.release()
	*p = newNativePainterWithQuality(dpi, p.theme, quality)
}

// releaseThemeResources 释放与具体主题绑定的画笔与缓存位图，保留字体句柄。
// 主题切换时调用，防止 iconPens 在反复切换后累积 GDI 句柄。
func (p *nativePainter) releaseThemeResources() {
	p.releaseIconBitmaps()
	for _, pen := range p.iconPens {
		procDeleteObject.Call(pen)
	}
	clear(p.iconPens)
}

func (p nativePainter) release() {
	p.releaseIconBitmaps()
	for _, mono := range []uintptr{p.code, p.tableMono, p.codeBold, p.keycap, p.countNum} {
		unregisterMonoFallback(mono)
	}
	for _, pen := range p.iconPens {
		procDeleteObject.Call(pen)
	}
	for _, font := range p.fontHandles() {
		if font != 0 {
			procDeleteObject.Call(font)
		}
	}
}

func (p nativePainter) fontHandles() []uintptr {
	return []uintptr{
		p.text, p.title, p.small, p.strong,
		p.pageTitle, p.panelTitle, p.body, p.bodyStrong,
		p.table, p.tableHead, p.tableMono, p.status, p.code, p.codeBold, p.metric, p.brand,
		p.badge, p.countNum,
		p.emptyTitle, p.nav, p.navActive, p.keycap,
		p.menu, p.menuStrong, p.menuHeader, p.menuSection,
	}
}
