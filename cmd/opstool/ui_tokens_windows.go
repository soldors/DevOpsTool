package main

// ui_tokens_windows.go · 设计令牌单一真源（docs/UI_DESIGN_SPEC.md 第三层）。
//
// 字体、尺寸、圆角与双主题调色板只在此定义，业务代码一律消费语义令牌，
// 不得再手传 (size, weight) 或散落 RGB 字面量。

// 允许的 UI 字重：Microsoft YaHei UI 只有 Regular 与 Bold 两档真实字形，
// 500 / 600 会被系统合成为加粗并产生锯齿，属于一票否决项。
const (
	fontWeightRegular int32 = 400
	fontWeightBold    int32 = 700
)

// uiFontRole 是语义化字体角色。新功能按角色取字体，无需手传字号与字重。
type uiFontRole int

const (
	FontEmptyTitle uiFontRole = iota
	FontModalTitle
	FontNav
	FontNavActive
	FontPanelTitle
	FontBody
	FontBodyBold
	FontSub
	FontGroup
	FontBadge
	FontKeycap
	FontMono
	uiFontRoleCount
)

// uiFontSpec 返回语义角色对应的字号 / 行高 / 字重（96 DPI 逻辑像素）。
func uiFontSpec(role uiFontRole) fontSpec {
	switch role {
	case FontEmptyTitle:
		return fontSpec{16, 22, fontWeightBold}
	case FontModalTitle:
		return fontSpec{15, 20, fontWeightBold}
	case FontNav:
		return fontSpec{13, 18, fontWeightRegular}
	case FontNavActive:
		return fontSpec{13, 18, fontWeightBold}
	case FontPanelTitle:
		return fontSpec{13, 20, fontWeightBold}
	case FontBody:
		return fontSpec{13, 20, fontWeightRegular}
	case FontBodyBold:
		return fontSpec{13, 20, fontWeightBold}
	case FontSub:
		return fontSpec{12, 18, fontWeightRegular}
	case FontGroup:
		return fontSpec{11, 16, fontWeightRegular}
	case FontBadge:
		return fontSpec{10, 14, fontWeightBold}
	case FontKeycap:
		return fontSpec{11, 16, fontWeightRegular}
	case FontMono:
		return fontSpec{13, 20, fontWeightRegular}
	}
	return fontSpec{13, 20, fontWeightRegular}
}

// uiFontIsMono 报告该角色是否使用等宽字体栈。
func uiFontIsMono(role uiFontRole) bool { return role == FontMono }

// uiFontRoleNames 是门禁与诊断使用的角色名表。
func uiFontRoleNames() []string {
	return []string{
		"FontEmptyTitle", "FontModalTitle", "FontNav", "FontNavActive", "FontPanelTitle",
		"FontBody", "FontBodyBold", "FontSub", "FontGroup", "FontBadge", "FontKeycap", "FontMono",
	}
}

// 尺寸与圆角令牌（96 DPI 逻辑像素，HairlineWidth 为物理像素）。
const (
	WorkspaceTabHeight       = 31
	WorkspaceTabAccentHeight = 2
	WorkspaceTabAccentInset  = 8
	PaneContentPad           = 12
	SidebarRowPad            = 8
	PaneHoverWidth           = 3 // physical pixels
	SidebarDefaultWidth      = 268
	SidebarCompactWidth      = 208
	OuterFramePad            = 0
	HairlineWidth            = 1
	RadiusControl            = 6
	RadiusMenu               = 8
	RadiusModal              = 10
	MenuItemHeight           = 30
	BadgeSize                = 24
	IconGridSize             = 16
	IconStrokeWidth          = 1.5
	// SSHRemoteMonitorStripHeight 是 SSH 终端内远程监控条的逻辑高度。
	SSHRemoteMonitorStripHeight = 26
)

// 设置页垂直布局（96 DPI 逻辑像素）。
const (
	settingsHeadingH  = 56
	settingsLabelStep = 18 + 6
	settingsItemGap   = 16
	settingsControlH  = 30
	settingsSwitchH   = 34
	settingsGutter    = 18
)
