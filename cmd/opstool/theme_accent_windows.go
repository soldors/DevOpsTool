package main

import "github.com/soldors/winui/gfx"

// User preferences stay in the application. WinUI derives all accent states.
func uiAccent(accent AccentMode) gfx.Accent {
	switch accent {
	case AccentBlue:
		return gfx.Blue
	case AccentGreen:
		return gfx.Green
	default:
		return gfx.Indigo
	}
}

func accentPreview(dark bool, accent AccentMode) uint32 {
	return uint32(gfx.NewTheme(dark, uiAccent(accent)).Accent)
}
