package gfx

// HighContrastPalette contains explicit semantic high-contrast colors.
// Callers obtain it from system high-contrast colors or an injected test palette.
type HighContrastPalette struct {
	Canvas        Color // page/canvas background (system Window)
	Text          Color // primary text on Canvas (system WindowText)
	Panel         Color // control/card surface (system ButtonFace)
	Highlight     Color // selection and strong accent fill (system Highlight)
	HighlightText Color // text on Highlight (system HighlightText)
	ButtonText    Color // control label text on Panel (system ButtonText)
	GrayText      Color // disabled text (system GrayText)
	Accent        Color // focus outline / strong border accent (defaults to Highlight if zero)
	Danger        Color // error indicator (defaults to Text if zero)
}

// HighContrastTheme maps a palette over a copy of base without mutating base or
// changing DefaultTheme/NewTheme. Semantic surface, border, selection and text
// roles are mapped explicitly so focus, selection and error cues stay distinct.
func HighContrastTheme(base Theme, p HighContrastPalette) Theme {
	t := base
	ink := p.Text
	if p.Canvas == p.Text {
		// Guard pathological equal canvas/text palette with a readable monochrome fallback.
		if relativeLuminance(p.Canvas) >= 0.5 {
			ink = 0
		} else {
			ink = maskWhite
		}
	}
	panel := p.Panel
	if panel == 0 {
		panel = p.Canvas
	}
	hl := p.Highlight
	hlText := p.HighlightText
	if hlText == 0 {
		hlText = ink
	}
	accent := p.Accent
	if accent == 0 {
		accent = hl
	}
	danger := p.Danger
	if danger == 0 {
		danger = ink
	}
	gray := p.GrayText
	if gray == 0 {
		gray = ink
	}
	btnInk := p.ButtonText
	if btnInk == 0 {
		btnInk = ink
	}

	t.WorkspaceSurface = p.Canvas
	t.PageCanvas = p.Canvas
	t.Canvas = p.Canvas
	t.Gutter = p.Canvas
	t.SidebarSurface = panel
	t.Panel = panel
	t.Raised = panel
	t.Bar = panel
	t.Search = p.Canvas
	t.TabStripBg = panel
	t.SegmentActive = hl
	t.CardSurface = panel
	t.Text = ink
	t.Muted = ink
	t.Subtle = ink
	t.DisabledText = gray
	t.DisabledBg = p.Canvas
	t.Border = ink
	t.BorderStrong = ink
	t.SoftBorder = ink
	t.PaneDivider = ink
	t.PaneDividerHover = accent
	t.CardBorder = ink
	t.CardHoverBorder = accent
	t.CardTopHighlight = panel
	t.CardBottomEdge = ink
	t.Accent = accent
	t.AccentHover = hl
	t.AccentPressed = hl
	t.AccentSoft = hl
	t.AccentText = hlText
	t.AccentOnFill = hlText
	t.Primary = hl
	t.PrimaryText = hlText
	t.Selected = hl
	t.Hover = hl
	t.Pressed = hl
	t.Stripe = p.Canvas
	t.NeutralBadge = panel
	t.Success = ink
	t.SuccessBg = p.Canvas
	t.Warning = ink
	t.WarningBg = p.Canvas
	t.Danger = danger
	t.DangerBg = p.Canvas
	t.Layers = Layers{
		Backdrop: p.Canvas, Subtle: panel, Inset: panel, Elevated: panel,
		Border: ink, BorderStrong: ink, Text: btnInk, Muted: ink, Hint: gray,
		Info: accent, Positive: ink, Negative: danger,
	}
	return t
}

// HighContrastPaletteFromSystemRGB converts raw 0xRRGGBB system color values into
// a HighContrastPalette. Zero values are valid black system colors, so all fields
// are mapped directly. Accent defaults to Highlight inside HighContrastTheme.
func HighContrastPaletteFromSystemRGB(window, text, highlight, highlightText, btnFace, btnText, gray uint32) HighContrastPalette {
	return HighContrastPalette{
		Canvas:        Color(window & 16777215),
		Text:          Color(text & 16777215),
		Highlight:     Color(highlight & 16777215),
		HighlightText: Color(highlightText & 16777215),
		Panel:         Color(btnFace & 16777215),
		ButtonText:    Color(btnText & 16777215),
		GrayText:      Color(gray & 16777215),
	}
}
