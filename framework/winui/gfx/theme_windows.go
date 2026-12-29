package gfx

const maskWhite Color = 0xFFFFFF

// Layers contains the contrasting inset surfaces used on tool panels.
// Their text and border contrast differs from the main canvas in dark mode.
type Layers struct {
	Backdrop, Subtle, Inset, Elevated       Color
	Border, BorderStrong, Text, Muted, Hint Color
	Info, Positive, Negative                Color
}

// Theme is a complete window-local value. Semantic roles are shared by
// canvas, input controls, tool panels and cards.
type Theme struct {
	WorkspaceSurface, PageCanvas, Canvas, Gutter, SidebarSurface               Color
	Panel, Raised, Bar, Search, TabStripBg, SegmentActive                      Color
	Border, BorderStrong, SoftBorder, PaneDivider, PaneDividerHover            Color
	CardSurface, CardBorder, CardHoverBorder, CardTopHighlight, CardBottomEdge Color
	Text, Muted, Subtle, DisabledText, DisabledBg                              Color
	Accent, AccentHover, AccentPressed, AccentSoft, AccentText, AccentOnFill   Color
	Primary, PrimaryText, Selected, Hover, Pressed, Stripe, NeutralBadge       Color
	Success, Warning, Danger, SuccessBg, WarningBg, DangerBg                   Color
	Layers                                                                     Layers
}

type Accent uint8

const (
	Indigo Accent = iota
	Blue
	Green
)

type accentColors struct{ normal, hover, pressed, soft, text Color }

func accents(dark bool, accent Accent) accentColors {
	if dark {
		switch accent {
		case Blue:
			return accentColors{0x60A5FA, 0x93C5FD, 0x3B82F6, 0x172554, 0xBFDBFE}
		case Green:
			return accentColors{0x4ADE80, 0x86EFAC, 0x22C55E, 0x052E16, 0xBBF7D0}
		default:
			return accentColors{0x7C78F8, 0x8B87FF, 0x635FE8, 0x222643, 0xC7D2FE}
		}
	}
	switch accent {
	case Blue:
		return accentColors{0x2563EB, 0x1D4ED8, 0x1E40AF, 0xEFF6FF, 0x1D4ED8}
	case Green:
		return accentColors{0x16A34A, 0x15803D, 0x166534, 0xECFDF5, 0x15803D}
	default:
		return accentColors{0x4F46E5, 0x4338CA, 0x3730A3, 0xEDEEFF, 0x4338CA}
	}
}

func DefaultTheme(dark bool) Theme { return NewTheme(dark, Indigo) }

// NewTheme derives all interactive states from the selected accent.
func NewTheme(dark bool, accent Accent) Theme {
	t := surfaces(dark)
	s := accents(dark, accent)
	t.Accent, t.AccentHover, t.AccentPressed = s.normal, s.hover, s.pressed
	t.AccentSoft, t.AccentText, t.AccentOnFill = s.soft, s.text, 0xFFFFFF
	t.PaneDividerHover, t.Selected = s.normal, s.soft
	t.Primary, t.PrimaryText = s.normal, t.AccentOnFill
	if dark {
		t.Primary = Mix(s.normal, 0, 0.12)
	}
	t.CardHoverBorder = Mix(s.normal, t.CardSurface, 0.45)
	return t
}

// IsDark reports whether the theme's page canvas is darker than mid-grey.
// Hosts use it to synchronize native backdrop tint attributes with Theme.
func (t Theme) IsDark() bool {
	c := t.PageCanvas
	r, g, b := uint32(c>>16)&255, uint32(c>>8)&255, uint32(c)&255
	return 299*r+587*g+114*b < 128*1000
}

func surfaces(dark bool) Theme {
	if dark {
		return Theme{
			WorkspaceSurface: 0x161B23,
			Gutter:           0x1B2230,
			PaneDivider:      0x39465B,
			SegmentActive:    0x334155,
			SidebarSurface:   0x0D1117,
			Search:           0x202733,
			Canvas:           0x10141F,
			Bar:              0x151A27,
			Panel:            0x181E2D,
			Raised:           0x1D2536,
			Border:           0x2A3449,
			Text:             0xE6ECF8,
			Muted:            0xA1AFC7,
			Subtle:           0x8A97AC,
			BorderStrong:     0x2F3A4E,
			Success:          0x67D7AD,
			SuccessBg:        0x16362F,
			Warning:          0xEFC184,
			WarningBg:        0x3A2E23,
			Danger:           0xFF9DA1,
			DangerBg:         0x482932,
			Hover:            0x222B3D,
			Pressed:          0x2A354A,
			DisabledText:     0x5A667C,
			DisabledBg:       0x1B212F,
			SoftBorder:       0x222B3B,
			PageCanvas:       0x151B23,
			CardSurface:      0x1C2330,
			CardBorder:       0x283345,
			CardTopHighlight: 0x2C3546,
			CardBottomEdge:   0x11161F,
			TabStripBg:       0x10151E,
			Stripe:           0x1A202B,
			NeutralBadge:     0x232B3A,
			Layers: Layers{
				Backdrop:     0x0E1218,
				Subtle:       0x1B212A,
				Inset:        0x202733,
				Elevated:     0x262E3B,
				Border:       0x252D3A,
				BorderStrong: 0x333D4D,
				Text:         0xE4E9F1,
				Muted:        0x9BA7B8,
				Hint:         0x6B7688,
				Info:         0x4DD0E1,
				Negative:     0xF85149,
				Positive:     0x3FB950,
			},
		}
	}
	return Theme{
		WorkspaceSurface: 0xFFFFFF,
		Gutter:           0xFAFBFD,
		PaneDivider:      0xCBD2DE,
		SegmentActive:    0xFFFFFF,
		SidebarSurface:   0xF0F2F6,
		Search:           0xFFFFFF,
		Canvas:           0xFFFFFF,
		Bar:              0xF6F7FB,
		Panel:            0xFFFFFF,
		Raised:           0xF0F2F8,
		Border:           0xD8DEE9,
		Text:             0x0F172A,
		Muted:            0x334155,
		Subtle:           0x475569,
		BorderStrong:     0xCBD5E1,
		Success:          0x167356,
		SuccessBg:        0xE0F5ED,
		Warning:          0x8A4D18,
		WarningBg:        0xF9EDDB,
		Danger:           0xA92E42,
		DangerBg:         0xFCE9EC,
		Hover:            0xECEFF6,
		Pressed:          0xDFE4F0,
		DisabledText:     0x9CA3AF,
		DisabledBg:       0xEEF1F6,
		SoftBorder:       0xE5EAF1,
		PageCanvas:       0xF6F7FB,
		CardSurface:      0xFFFFFF,
		CardBorder:       0xE2E8F0,
		CardTopHighlight: 0xFFFFFF,
		CardBottomEdge:   0xDBE2EC,
		TabStripBg:       0xF2F4F8,
		Stripe:           0xFAFBFD,
		NeutralBadge:     0xF1F5F9,
		Layers: Layers{
			Backdrop:     0xECEFF4,
			Subtle:       0xF8F9FB,
			Inset:        0xF1F3F7,
			Elevated:     0xE9EDF3,
			Border:       0xD8DEE9,
			BorderStrong: 0xCBD5E1,
			Text:         0x0F172A,
			Muted:        0x334155,
			Hint:         0x475569,
			Info:         0x0E7490,
			Negative:     0xDC2626,
			Positive:     0x16A34A,
		},
	}
}

func RGB(r, g, b byte) Color { return Color(r)<<16 | Color(g)<<8 | Color(b) }

// Mix interpolates RGB channels using the same truncation as the GDI painter.
func Mix(a, b Color, t float64) Color {
	ar, ag, ab := float64(a>>16&255), float64(a>>8&255), float64(a&255)
	br, bg, bb := float64(b>>16&255), float64(b>>8&255), float64(b&255)
	return RGB(byte(ar+(br-ar)*t), byte(ag+(bg-ag)*t), byte(ab+(bb-ab)*t))
}
