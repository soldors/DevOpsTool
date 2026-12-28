package main

import "github.com/soldors/winui/gfx"

// ui_tokens_windows.go · 设计令牌单一真源（docs/UI_DESIGN_SPEC.md 第三层）。
//
// 字体、尺寸、圆角与双主题调色板只在此定义，业务代码一律消费语义令牌，
// 不得再手传 (size, weight) 或散落 RGB 字面量。

// 语义字号和字重以框架为准，应用保留原角色名。
type uiFontRole = gfx.FontRole

const (
	fontWeightRegular = gfx.Regular
	fontWeightBold    = gfx.Bold
	FontEmptyTitle    = gfx.FontEmptyTitle
	FontModalTitle    = gfx.FontModalTitle
	FontNav           = gfx.FontNav
	FontNavActive     = gfx.FontNavActive
	FontPanelTitle    = gfx.FontPanelTitle
	FontBody          = gfx.FontBody
	FontBodyBold      = gfx.FontBodyBold
	FontSub           = gfx.FontSub
	FontGroup         = gfx.FontGroup
	FontBadge         = gfx.FontBadge
	FontKeycap        = gfx.FontKeycap
	FontMono          = gfx.FontMono
	uiFontRoleCount   = FontMono + 1
)

func uiFontSpec(role uiFontRole) fontSpec {
	spec := gfx.RoleSpec(role)
	return fontSpec{spec.SizeTenths / 10, spec.LineHeight, spec.Weight}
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
	IconGridSize             = gfx.IconGridSize
	IconStrokeWidth          = gfx.IconStrokeWidth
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
