package main

import "github.com/soldors/winui/gfx"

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

func blendColor(a, b uint32, t float64) uint32 { return uint32(gfx.Mix(gfx.Color(a), gfx.Color(b), t)) }

// Keep the legacy uint32 rendering boundary. WinUI owns all theme values.
func appColors(t gfx.Theme) colorToken {
	return colorToken{WorkspaceSurface: uint32(t.WorkspaceSurface),
		EditorGutter:     uint32(t.Gutter),
		PaneDivider:      uint32(t.PaneDivider),
		PaneDividerHover: uint32(t.PaneDividerHover),
		SegmentActive:    uint32(t.SegmentActive),
		SidebarSurface:   uint32(t.SidebarSurface),
		Search:           uint32(t.Search),
		Canvas:           uint32(t.Canvas),
		Rail:             uint32(t.Bar),
		Panel:            uint32(t.Panel),
		Raised:           uint32(t.Raised),
		Border:           uint32(t.Border),
		Text:             uint32(t.Text),
		Muted:            uint32(t.Muted),
		Text3:            uint32(t.Subtle),
		BorderStrong:     uint32(t.BorderStrong),
		Accent:           uint32(t.Accent),
		AccentHover:      uint32(t.AccentHover),
		AccentPressed:    uint32(t.AccentPressed),
		AccentSoft:       uint32(t.AccentSoft),
		AccentText:       uint32(t.AccentText),
		AccentOnFill:     uint32(t.AccentOnFill),
		Primary:          uint32(t.Primary),
		PrimaryText:      uint32(t.PrimaryText),
		Selected:         uint32(t.Selected),
		Success:          uint32(t.Success),
		SuccessBg:        uint32(t.SuccessBg),
		Warning:          uint32(t.Warning),
		WarningBg:        uint32(t.WarningBg),
		Danger:           uint32(t.Danger),
		DangerBg:         uint32(t.DangerBg),
		Hover:            uint32(t.Hover),
		Pressed:          uint32(t.Pressed),
		DisabledText:     uint32(t.DisabledText),
		DisabledBg:       uint32(t.DisabledBg),
		SoftBorder:       uint32(t.SoftBorder),
		PageCanvas:       uint32(t.PageCanvas),
		CardSurface:      uint32(t.CardSurface),
		CardBorder:       uint32(t.CardBorder),
		CardHoverBorder:  uint32(t.CardHoverBorder),
		CardTopHighlight: uint32(t.CardTopHighlight),
		CardBottomEdge:   uint32(t.CardBottomEdge),
		TabStripBg:       uint32(t.TabStripBg),
		GridStripe:       uint32(t.Stripe),
		NullBadgeBg:      uint32(t.NeutralBadge)}
}

var lightTheme = appColors(gfx.DefaultTheme(false))
var darkTheme = appColors(gfx.DefaultTheme(true))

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
	fontStackUI = gfx.UIStack()
	// 品牌/纯英文栈：优先 Segoe UI。
	fontStackBrand = []string{"Segoe UI", "Microsoft YaHei UI"}
	fontStackMono  = gfx.MonoStack()
)

// themeState 保存当前生效的主题，绘制代码从 d.theme 取色。
type themeState struct {
	dark   bool
	accent AccentMode
	color  colorToken
}

func newTheme(dark bool) themeState { return newThemeAccent(dark, AccentIndigo) }

func newThemeAccent(dark bool, accent AccentMode) themeState {
	t := appColors(gfx.NewTheme(dark, uiAccent(accent)))
	if accent != AccentBlue && accent != AccentGreen {
		accent = AccentIndigo
	}
	return themeState{dark: dark, accent: accent, color: t}
}

// nativePainter 持有 GDI 字体、画刷与画笔句柄，以及当前主题。
type nativePainter struct {
	fonts                                                       *gfx.FontSet
	plotRaster                                                  *gfx.Raster
	text, title, small, strong                                  uintptr
	pageTitle, panelTitle, body, bodyStrong                     uintptr
	table, tableHead, tableMono, status, code, codeBold, metric uintptr
	brand, badge, countNum                                      uintptr
	emptyTitle, nav, navActive, keycap                          uintptr
	menu, menuStrong, menuHeader, menuSection                   uintptr
	brush, pen                                                  uintptr
	iconPens                                                    map[iconPenKey]uintptr
	iconBitmaps                                                 *gfx.IconCache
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
	fonts := gfx.NewFontSet(dpi, quality)
	// 同一绘图器内多个角色可借用同一个 HFONT。诊断仍按应用角色记录。
	stackFont := func(stack []string, spec gfx.FontSpec, role string) uintptr {
		h := fonts.Face(gfx.PickFamily(stack), spec)
		recordFont(role, stack[0], gfx.ActualFace(h))
		return h
	}
	roleFont := func(stack []string, spec fontSpec, role string) uintptr {
		return stackFont(stack, gfx.FontSpec{SizeTenths: spec.size * 10, Weight: spec.weight, LineHeight: spec.line}, role)
	}
	p := nativePainter{
		fonts:      fonts,
		plotRaster: new(gfx.Raster),
		brush:      brush, pen: pen, theme: theme, fontQuality: quality,
		iconPens: make(map[iconPenKey]uintptr), iconBitmaps: &gfx.IconCache{OnAllocationFailure: recoverIconMemory},
		text:        fonts.Face("Segoe UI", gfx.FontSpec{SizeTenths: 140, Weight: fontWeightRegular}),
		title:       fonts.Face("Segoe UI", gfx.FontSpec{SizeTenths: 170, Weight: fontWeightBold}),
		small:       fonts.Face("Segoe UI", gfx.FontSpec{SizeTenths: 130, Weight: fontWeightRegular}),
		strong:      fonts.Face("Segoe UI", gfx.FontSpec{SizeTenths: 140, Weight: fontWeightBold}),
		pageTitle:   roleFont(fontStackUI, fontPageTitle, "pageTitle"),
		panelTitle:  roleFont(fontStackUI, fontPanelTitle, "panelTitle"),
		body:        roleFont(fontStackUI, fontBody, "body"),
		bodyStrong:  roleFont(fontStackUI, fontBodyStrong, "bodyStrong"),
		table:       stackFont(fontStackUI, gfx.RoleSpec(gfx.FontTable), "table"),
		tableHead:   roleFont(fontStackUI, fontTableHead, "tableHead"),
		tableMono:   stackFont(fontStackMono, gfx.RoleSpec(gfx.FontTableMono), "tableMono"),
		status:      roleFont(fontStackUI, fontStatus, "status"),
		code:        roleFont(fontStackMono, fontCode, "code"),
		codeBold:    roleFont(fontStackMono, fontSpec{12, 20, fontWeightBold}, "codeBold"),
		metric:      roleFont(fontStackUI, fontMetric, "metric"),
		brand:       roleFont(fontStackBrand, fontMetric, "brand"),
		badge:       roleFont(fontStackUI, uiFontSpec(FontBadge), "badge"),
		emptyTitle:  roleFont(fontStackUI, uiFontSpec(FontEmptyTitle), "emptyTitle"),
		nav:         roleFont(fontStackUI, uiFontSpec(FontNav), "nav"),
		navActive:   roleFont(fontStackUI, uiFontSpec(FontNavActive), "navActive"),
		keycap:      roleFont(fontStackMono, uiFontSpec(FontKeycap), "keycap"),
		countNum:    roleFont(fontStackMono, fontSpec{10, 14, fontWeightRegular}, "countNum"),
		menu:        roleFont(fontStackUI, uiFontSpec(FontBody), "menu"),
		menuStrong:  roleFont(fontStackUI, uiFontSpec(FontBodyBold), "menuStrong"),
		menuHeader:  roleFont(fontStackUI, uiFontSpec(FontPanelTitle), "menuHeader"),
		menuSection: roleFont(fontStackUI, uiFontSpec(FontGroup), "menuSection"),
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
	p.plotRaster.Close()
	p.releaseIconBitmaps()
	for _, mono := range []uintptr{p.code, p.tableMono, p.codeBold, p.keycap, p.countNum} {
		unregisterMonoFallback(mono)
	}
	for _, pen := range p.iconPens {
		procDeleteObject.Call(pen)
	}
	// release has a value receiver: an explicit deferred release and the
	// window finalizer can both run. Clear the shared map so the second pass
	// cannot delete a pen whose GDI slot has already been reused.
	clear(p.iconPens)
	p.fonts.Close()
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
