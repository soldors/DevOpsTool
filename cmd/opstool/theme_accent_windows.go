package main

// theme_accent_windows.go · 三套强调色与派生色阶。
// 所有界面只消费 colorToken 的 Accent* 字段，禁止再写死蓝紫值。

type accentScale struct {
	accent, hover, pressed, soft, text uint32
}

func accentScaleFor(dark bool, accent AccentMode) accentScale {
	if dark {
		switch accent {
		case AccentBlue:
			return accentScale{rgb(0x60, 0xA5, 0xFA), rgb(0x93, 0xC5, 0xFD), rgb(0x3B, 0x82, 0xF6), rgb(0x17, 0x25, 0x54), rgb(0xBF, 0xDB, 0xFE)}
		case AccentGreen:
			return accentScale{rgb(0x4A, 0xDE, 0x80), rgb(0x86, 0xEF, 0xAC), rgb(0x22, 0xC5, 0x5E), rgb(0x05, 0x2E, 0x16), rgb(0xBB, 0xF7, 0xD0)}
		default:
			return accentScale{rgb(0x7C, 0x78, 0xF8), rgb(0x8B, 0x87, 0xFF), rgb(0x63, 0x5F, 0xE8), rgb(0x22, 0x26, 0x43), rgb(0xC7, 0xD2, 0xFE)}
		}
	}
	switch accent {
	case AccentBlue:
		return accentScale{rgb(0x25, 0x63, 0xEB), rgb(0x1D, 0x4E, 0xD8), rgb(0x1E, 0x40, 0xAF), rgb(0xEF, 0xF6, 0xFF), rgb(0x1D, 0x4E, 0xD8)}
	case AccentGreen:
		return accentScale{rgb(0x16, 0xA3, 0x4A), rgb(0x15, 0x80, 0x3D), rgb(0x16, 0x65, 0x34), rgb(0xEC, 0xFD, 0xF5), rgb(0x15, 0x80, 0x3D)}
	default:
		return accentScale{rgb(0x4F, 0x46, 0xE5), rgb(0x43, 0x38, 0xCA), rgb(0x37, 0x30, 0xA3), rgb(0xED, 0xEE, 0xFF), rgb(0x43, 0x38, 0xCA)}
	}
}

func applyAccentScale(t colorToken, dark bool, accent AccentMode) colorToken {
	s := accentScaleFor(dark, accent)
	t.PaneDividerHover = s.accent
	t.Accent, t.AccentHover, t.AccentPressed = s.accent, s.hover, s.pressed
	t.AccentSoft, t.AccentText, t.AccentOnFill = s.soft, s.text, rgb(0xFF, 0xFF, 0xFF)
	t.Primary, t.PrimaryText, t.Selected = s.accent, t.AccentOnFill, s.soft
	if dark {
		t.Primary = blendColor(s.accent, rgb(0, 0, 0), 0.12)
	}
	// Hover borders on cards follow the active accent accent-scale.
	t.CardHoverBorder = blendColor(s.accent, t.CardSurface, 0.45)
	return t
}

func (d *nativeWindow) accentScale() accentScale {
	t := d.activeTheme()
	return accentScale{t.Accent, t.AccentHover, t.AccentPressed, t.AccentSoft, t.AccentText}
}
