package gfx

// Theme belongs to a window. Callers may override any role independently.
type Theme struct {
	WorkspaceSurface, Panel, CardSurface, Border Color
	Text, Muted, Accent, Selected                Color
	Success, Warning, Danger                     Color
}

func DefaultTheme(dark bool) Theme {
	if dark {
		return Theme{
			WorkspaceSurface: 0x161B23,
			Panel:            0x181E2D,
			CardSurface:      0x1C2330,
			Border:           0x2A3449,
			Text:             0xE6ECF8,
			Muted:            0xA1AFC7,
			Accent:           0x7C78F8,
			Selected:         0x222643,
			Success:          0x67D7AD,
			Warning:          0xEFC184,
			Danger:           0xFF9DA1,
		}
	}
	return Theme{
		WorkspaceSurface: 0xFFFFFF,
		Panel:            0xFFFFFF,
		CardSurface:      0xFFFFFF,
		Border:           0xD8DEE9,
		Text:             0x0F172A,
		Muted:            0x334155,
		Accent:           0x4F46E5,
		Selected:         0xEDEEFF,
		Success:          0x167356,
		Warning:          0x8A4D18,
		Danger:           0xA92E42,
	}
}

func RGB(r, g, b byte) Color { return Color(r)<<16 | Color(g)<<8 | Color(b) }

// Mix interpolates RGB channels using the same truncation as the GDI painter.
func Mix(a, b Color, t float64) Color {
	ar, ag, ab := float64(a>>16&255), float64(a>>8&255), float64(a&255)
	br, bg, bb := float64(b>>16&255), float64(b>>8&255), float64(b&255)
	return RGB(byte(ar+(br-ar)*t), byte(ag+(bg-ag)*t), byte(ab+(bb-ab)*t))
}
