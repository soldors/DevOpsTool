//go:build windows

package uitest

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func p28R(left, top, right, bottom int32) VisualRect {
	return VisualRect{Left: left, Top: top, Right: right, Bottom: bottom}
}

func p28HasDefect(r VisualReport, kind, control, related string, bothWays bool) bool {
	for _, d := range r.Defects {
		if d.Kind != kind {
			continue
		}
		if d.ControlID == control && (related == "" || d.RelatedID == related) {
			return true
		}
		if bothWays && d.ControlID == related && d.RelatedID == control {
			return true
		}
	}
	return false
}

func p28DefectKinds(r VisualReport) string {
	var b strings.Builder
	for i, d := range r.Defects {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(d.Kind)
		if d.ControlID != "" {
			b.WriteString("[" + d.ControlID)
			if d.RelatedID != "" {
				b.WriteString("/" + d.RelatedID)
			}
			b.WriteString("]")
		}
	}
	return b.String()
}

func p28NoDefects(t *testing.T, scene VisualScene) VisualReport {
	t.Helper()
	r := InspectVisualScene(scene)
	if len(r.Defects) > 0 {
		t.Fatalf("%s: expected zero defects, got %s\n%s", scene.Name, p28DefectKinds(r), r.RequirePassMessage())
	}
	return r
}

// RequirePassMessage is test-only formatting used by the P28 fixtures; the
// production helper RequirePass emits the same content via t.Fatal.
func (r VisualReport) RequirePassMessage() string {
	var b strings.Builder
	for _, d := range r.Defects {
		b.WriteString("\n  [")
		b.WriteString(d.Kind)
		b.WriteString("] control=")
		b.WriteString(d.ControlID)
		b.WriteString(" related=")
		b.WriteString(d.RelatedID)
		b.WriteString(": ")
		b.WriteString(d.Message)
	}
	if r.ArtifactError != "" {
		b.WriteString("\n  artifact error: ")
		b.WriteString(r.ArtifactError)
	}
	return b.String()
}

func p28PositiveScene() VisualScene {
	return VisualScene{
		Name: "p28-positive-layout-policies", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
		Bounds: p28R(0, 0, 420, 300),
		Containers: []VisualContainer{
			{ID: "titlebar", Bounds: p28R(0, 0, 420, 38), Clip: true},
			{ID: "viewport", Bounds: p28R(12, 90, 408, 220), Clip: true},
			{ID: "footer", Bounds: p28R(12, 230, 408, 292)},
		},
		Nodes: []VisualNode{
			{ID: "titlebar", Parent: "root", Kind: "titlebar", Layout: p28R(0, 0, 420, 38), Visible: true, Required: true},
			{ID: "close", Parent: "titlebar", Kind: "button", Layout: p28R(384, 7, 412, 31), Visible: true},
			{ID: "search", Parent: "root", Kind: "edit", Layout: p28R(20, 48, 220, 80), Visible: true, Required: true},
			{ID: "search-icon", Parent: "root", Kind: "icon", Layout: p28R(24, 56, 40, 72), Visible: true},
			{ID: "card-shadow", Parent: "root", Kind: "shadow", Layout: p28R(18, 46, 222, 82), Visible: true},
			{ID: "match", Parent: "root", Kind: "label", Layout: p28R(228, 48, 400, 80), Visible: true, Required: true},
			{ID: "row-visible", Parent: "viewport", Kind: "row", Layout: p28R(20, 100, 400, 130), Visible: true},
			{ID: "row-partial", Parent: "viewport", Kind: "row", Layout: p28R(20, 208, 400, 238), Visible: true, AllowClip: true},
			{ID: "row-offscreen", Parent: "viewport", Kind: "row", Layout: p28R(20, 360, 400, 390), Visible: false, AllowClip: true},
			{ID: "apply", Parent: "footer", Kind: "button", Layout: p28R(304, 248, 400, 280), Visible: true, Required: true},
		},
		AllowOverlaps: []VisualOverlap{
			{A: "titlebar", B: "close", Policy: "caption-control", Reason: "custom caption button lives in titlebar"},
			{A: "search", B: "search-icon", Policy: "icon-overlay", Reason: "leading icon inside edit"},
			{A: "search", B: "card-shadow", Policy: "shadow", Reason: "explicit shadow decoration"},
			{A: "search-icon", B: "card-shadow", Policy: "shadow", Reason: "shadow under leading icon"},
		},
		MinGaps: []VisualMinGap{
			{A: "titlebar", B: "search", Min: 8},
			{A: "search", B: "match", Min: 8},
		},
		HitTargets: []VisualHitTarget{
			{ControlID: "search", Rect: p28R(20, 48, 220, 80)},
			{ControlID: "match", Rect: p28R(228, 48, 400, 80)},
			{ControlID: "row-visible", Rect: p28R(20, 100, 400, 130)},
			{ControlID: "row-partial", Rect: p28R(20, 208, 400, 220)},
			{ControlID: "apply", Rect: p28R(304, 248, 400, 280)},
		},
		HitProbes: []VisualHitProbe{
			{Name: "search-center", Point: VisualPoint{X: 100, Y: 60}, WantControl: "search"},
			{Name: "search-right-edge-miss", Point: VisualPoint{X: 220, Y: 60}, WantControl: ""},
			{Name: "match-left-edge", Point: VisualPoint{X: 228, Y: 60}, WantControl: "match"},
			{Name: "row-visible-top", Point: VisualPoint{X: 40, Y: 100}, WantControl: "row-visible"},
			{Name: "row-partial-clipped-bottom-miss", Point: VisualPoint{X: 40, Y: 220}, WantControl: ""},
			{Name: "apply-center", Point: VisualPoint{X: 350, Y: 260}, WantControl: "apply"},
			{Name: "apply-right-edge-miss", Point: VisualPoint{X: 400, Y: 260}, WantControl: ""},
			{Name: "outside-bounds-miss", Point: VisualPoint{X: 420, Y: 260}, WantControl: ""},
		},
	}
}

func TestP28VisualLayoutPositiveAndControlledBadCases(t *testing.T) {
	// Positive control: edge-touching rects are adjacent (not overlap), legal
	// clipping, explicit overlay/shadow/icon policies, half-open hits, and
	// required controls all produce zero defects.
	t.Run("correct controls have zero false positives", func(t *testing.T) {
		scene := p28PositiveScene()
		r := p28NoDefects(t, scene)
		if len(r.Nodes) != len(scene.Nodes) || len(r.Hits) != len(scene.HitProbes) {
			t.Fatalf("results incomplete: nodes=%d/%d hits=%d/%d", len(r.Nodes), len(scene.Nodes), len(r.Hits), len(scene.HitProbes))
		}
		for _, n := range r.Nodes {
			switch n.ID {
			case "row-partial":
				if n.ClipState != "legal-clip" || n.Clipped != p28R(20, 208, 400, 220) {
					t.Fatalf("row-partial legal clip mismatch: %+v", n)
				}
			case "row-offscreen":
				if n.ClipState != "legal-hidden" || n.Clipped.Valid() {
					t.Fatalf("row-offscreen legal hidden mismatch: %+v", n)
				}
			case "search", "apply", "titlebar":
				if n.ClipState != "visible" || n.Clipped != n.Layout {
					t.Fatalf("%s should be fully visible: %+v", n.ID, n)
				}
			}
		}
		// Half-open adjacency: [100,200) and [200,300) do not overlap and gap=0.
		a, b := p28R(100, 100, 200, 140), p28R(200, 100, 300, 140)
		if a.Intersects(b) {
			t.Fatal("half-open edge-touch was treated as overlap")
		}
		if gap, axis := visualGap(a, b); gap != 0 || axis != "touching" {
			t.Fatalf("edge-touch gap=%d axis=%s, want 0/touching", gap, axis)
		}
	})

	t.Run("legacy 180 DIP detail covers schema column", func(t *testing.T) {
		// Controlled old layout at 500 DIP: the detail starts at right-180
		// without reserving the schema column, so it penetrates schema by 56 DIP.
		scene := VisualScene{
			Name: "p28-bad-legacy-180dip-detail", Units: VisualDIP, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 500, 260),
			Nodes: []VisualNode{
				{ID: "schema-column", Parent: "root", Kind: "label", Layout: p28R(244, 100, 330, 130), Visible: true, Required: true},
				{ID: "detail-column", Parent: "root", Kind: "label", Layout: p28R(274, 100, 454, 130), Visible: true},
			},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectOverlap, "schema-column", "detail-column", true) {
			t.Fatalf("expected schema/detail overlap, got %s", p28DefectKinds(r))
		}
		var found *VisualDefect
		for i := range r.Defects {
			if r.Defects[i].Kind == VisualDefectOverlap {
				found = &r.Defects[i]
				break
			}
		}
		if found == nil || found.RelatedID != "detail-column" || !strings.Contains(found.Message, "56") {
			t.Fatalf("overlap report must identify detail-column and 56 DIP penetration: %+v", found)
		}
	})

	t.Run("TLS warning single-line rect truncates wrapped text", func(t *testing.T) {
		const warning = "安全提示：跳过校验将失去证书身份与链验证，仅建议在内网自签名场景临时开启。"
		fs := gfx.NewFontSet(96, gfx.QualityStandard)
		defer fs.Close()
		font := fs.Font(gfx.FontSub)
		textRect := p28R(34, 192, 466, 214)
		wrappedH := font.WrappedHeight(0, warning, textRect.Width())
		if wrappedH <= textRect.Height() {
			t.Fatalf("fixture did not wrap beyond one line: height=%d rect=%d", wrappedH, textRect.Height())
		}
		scene := VisualScene{
			Name: "p28-bad-warning-single-line", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 500, 300),
			Nodes: []VisualNode{
				{ID: "tls-warning", Parent: "root", Kind: "label", Layout: textRect, Visible: true, Required: true},
			},
			Texts: []VisualTextProbe{
				{
					ID: "tls-warning-text", ControlID: "tls-warning", Text: warning, Rect: textRect, Wrapped: true,
					Measured: VisualTextMetrics{Width: textRect.Width(), Height: wrappedH, Lines: 2, Source: "gfx.FontSet.Font(FontSub).WrappedHeight (GDI)"},
				},
			},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectTextTruncated, "tls-warning", "tls-warning-text", false) {
			t.Fatalf("expected warning text_truncated, got %s", p28DefectKinds(r))
		}
		for _, d := range r.Defects {
			if d.Kind == VisualDefectTextTruncated {
				if d.Expected == "" || d.Actual == "" || !strings.Contains(d.Actual, "clipped") {
					t.Fatalf("text defect lacks measured/rect evidence: %+v", d)
				}
			}
		}
	})

	t.Run("low contrast checkbox with solid pixels", func(t *testing.T) {
		theme := gfx.DefaultTheme(false)
		bg := uint32(theme.WarningBg)
		fg := visualMixRGB(bg, 0x000000, 0.10)
		if VisualContrastRatio(fg, bg) >= 3 {
			t.Fatalf("fixture foreground/background unexpectedly >= 3:1")
		}
		img := image.NewRGBA(image.Rect(0, 0, 120, 80))
		for y := 0; y < 80; y++ {
			for x := 0; x < 120; x++ {
				img.SetRGBA(x, y, color.RGBA{R: uint8(bg >> 16), G: uint8(bg >> 8), B: uint8(bg), A: 255})
			}
		}
		// A solid 18x18 checkmark-like block (full coverage, not AA edges).
		for y := 28; y < 46; y++ {
			for x := 42; x < 60; x++ {
				img.SetRGBA(x, y, color.RGBA{R: uint8(fg >> 16), G: uint8(fg >> 8), B: uint8(fg), A: 255})
			}
		}
		scene := VisualScene{
			Name: "p28-bad-low-contrast-check", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 120, 80), Pixels: img,
			Nodes: []VisualNode{
				{ID: "tls-check", Parent: "root", Kind: "checkbox", Layout: p28R(32, 20, 70, 56), Visible: true, Required: true},
			},
			Contrasts: []VisualContrastProbe{
				{ID: "tls-check-ink", ControlID: "tls-check", Kind: "graphic", Rect: p28R(40, 26, 62, 48), Foreground: fg, Background: bg},
			},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectContrast, "tls-check", "tls-check-ink", false) {
			t.Fatalf("expected low-contrast defect, got %s", p28DefectKinds(r))
		}
		if len(r.Contrasts) != 1 || r.Contrasts[0].Ratio >= 3 || r.Contrasts[0].SolidPixels < 4 || r.Contrasts[0].BackgroundPixels < 4 {
			t.Fatalf("contrast report must show solid pixels and actual ratio: %+v", r.Contrasts)
		}
		// Anti-aliased-only edges must not satisfy the solid-ink requirement:
		// every pixel differs from the expected foreground/background, yet has
		// some intermediate contrast. The probe must still fail.
		edge := image.NewRGBA(image.Rect(0, 0, 120, 80))
		for y := 0; y < 80; y++ {
			for x := 0; x < 120; x++ {
				edge.SetRGBA(x, y, color.RGBA{R: uint8(bg >> 16), G: uint8(bg >> 8), B: uint8(bg), A: 255})
			}
		}
		aa := visualMixRGB(bg, fg, 0.55)
		for y := 28; y < 46; y++ {
			for x := 42; x < 60; x++ {
				edge.SetRGBA(x, y, color.RGBA{R: uint8(aa >> 16), G: uint8(aa >> 8), B: uint8(aa), A: 255})
			}
		}
		scene.Name = "p28-bad-aa-edges-only"
		scene.Pixels = edge
		r = InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectContrast, "tls-check", "", false) {
			t.Fatalf("AA edges substituted for solid ink: %s", p28DefectKinds(r))
		}
	})

	t.Run("button collides with titlebar", func(t *testing.T) {
		scene := VisualScene{
			Name: "p28-bad-button-titlebar-collision", Units: VisualDIP, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 420, 300),
			Nodes: []VisualNode{
				{ID: "titlebar", Parent: "root", Kind: "titlebar", Layout: p28R(0, 0, 420, 38), Visible: true, Required: true},
				{ID: "apply-button", Parent: "root", Kind: "button", Layout: p28R(320, 30, 400, 62), Visible: true, Required: true},
			},
			HitTargets: []VisualHitTarget{{ControlID: "apply-button", Rect: p28R(320, 30, 400, 62)}},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectOverlap, "titlebar", "apply-button", true) {
			t.Fatalf("expected titlebar/button overlap, got %s", p28DefectKinds(r))
		}
		// Explicit overlap policy is the only way this is legal.
		scene.AllowOverlaps = []VisualOverlap{{A: "titlebar", B: "apply-button", Policy: "overlay", Reason: "controlled test only"}}
		p28NoDefects(t, scene)
	})

	t.Run("wrong hit target and misaligned point", func(t *testing.T) {
		scene := VisualScene{
			Name: "p28-bad-wrong-hit", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 420, 300),
			Nodes: []VisualNode{
				{ID: "cancel", Parent: "root", Kind: "button", Layout: p28R(210, 200, 290, 232), Visible: true, Required: true},
				{ID: "save", Parent: "root", Kind: "button", Layout: p28R(300, 200, 380, 232), Visible: true, Required: true},
			},
			HitTargets: []VisualHitTarget{
				{ControlID: "cancel", Rect: p28R(210, 200, 290, 232)},
				// Old/misaligned hit rect sits over cancel, not save.
				{ControlID: "save", Rect: p28R(205, 200, 285, 232)},
			},
			HitProbes: []VisualHitProbe{
				{Name: "save-center", Point: VisualPoint{X: 340, Y: 216}, WantControl: "save"},
				{Name: "cancel-center", Point: VisualPoint{X: 240, Y: 216}, WantControl: "cancel"},
			},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectHit, "save", "cancel", true) {
			t.Fatalf("expected wrong hit at cancel center, got %s", p28DefectKinds(r))
		}
		// Both the misaligned target containment and the probe must be reported
		// for the save control, including its point.
		saveHits := 0
		for _, d := range r.Defects {
			if d.Kind == VisualDefectHit && d.ControlID == "save" {
				saveHits++
				if d.Message == "" {
					t.Fatalf("hit defect has no diagnostic message: %+v", d)
				}
			}
		}
		if saveHits < 2 {
			t.Fatalf("expected misaligned target + probe defects for save, got %d (%s)", saveHits, p28DefectKinds(r))
		}
	})

	t.Run("out of bounds and unexpected clip", func(t *testing.T) {
		scene := VisualScene{
			Name: "p28-bad-out-of-bounds", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 420, 300),
			Nodes: []VisualNode{
				{ID: "tooltip-overflow", Parent: "root", Kind: "tooltip", Layout: p28R(380, 260, 460, 300), Visible: true, Required: true},
			},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectOutOfBounds, "tooltip-overflow", "", false) {
			t.Fatalf("expected out_of_bounds, got %s", p28DefectKinds(r))
		}
		for _, d := range r.Defects {
			if d.Kind == VisualDefectOutOfBounds {
				if d.Rect == nil || d.Rect.Right != 460 || d.Clipped == nil || d.Clipped.Right != 420 {
					t.Fatalf("out-of-bounds report lacks logical/clipped rects: %+v", d)
				}
			}
		}
	})

	t.Run("required hidden or clipped control is reported", func(t *testing.T) {
		scene := VisualScene{
			Name: "p28-bad-required-hidden", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds:     p28R(0, 0, 300, 200),
			Containers: []VisualContainer{{ID: "viewport", Bounds: p28R(10, 10, 180, 80), Clip: true}},
			Nodes: []VisualNode{
				{ID: "hidden-required", Parent: "root", Kind: "button", Layout: p28R(30, 30, 90, 60), Visible: false, Required: true},
				{ID: "clipped-required", Parent: "viewport", Kind: "button", Layout: p28R(80, 30, 160, 60), Clip: p28R(10, 10, 120, 80), Visible: true, Required: true},
			},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectMissing, "hidden-required", "", false) ||
			!p28HasDefect(r, VisualDefectUnexpectedClip, "clipped-required", "viewport", false) {
			t.Fatalf("required visibility/clip defects missing: %s", p28DefectKinds(r))
		}
	})

	t.Run("overlay tooltip and ellipsis policies are explicit", func(t *testing.T) {
		scene := VisualScene{
			Name: "p28-overlay-policy", Units: VisualDIP, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 320, 180),
			Nodes: []VisualNode{
				{ID: "field", Parent: "root", Kind: "edit", Layout: p28R(40, 60, 280, 92), Visible: true, Required: true},
				{ID: "tooltip", Parent: "root", Kind: "tooltip", Layout: p28R(120, 50, 260, 86), Visible: true},
			},
			Texts: []VisualTextProbe{{
				ID: "tooltip-text", ControlID: "tooltip", Text: "很长的提示文字…", Rect: p28R(120, 50, 260, 86),
				Policy: VisualTextEllipsis, Ellipsis: "…",
				Measured: VisualTextMetrics{Width: 200, Height: 16, Lines: 1, Source: "controlled font metric fixture"},
			}},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectOverlap, "field", "tooltip", true) {
			t.Fatalf("unlisted tooltip overlap not detected: %s", p28DefectKinds(r))
		}
		if p28HasDefect(r, VisualDefectTextTruncated, "tooltip", "tooltip-text", false) {
			t.Fatalf("explicit ellipsis policy was treated as truncation: %s", p28DefectKinds(r))
		}
		scene.AllowOverlaps = []VisualOverlap{{A: "field", B: "tooltip", Policy: "tooltip", Reason: "anchored hint above its owner"}}
		r = p28NoDefects(t, scene)
		foundAllowed := false
		for _, tr := range r.Texts {
			if tr.ID == "tooltip-text" && tr.State == "allowed-ellipsis" && tr.Passed {
				foundAllowed = true
			}
		}
		if !foundAllowed {
			t.Fatalf("ellipsis text result not marked allowed-ellipsis: %+v", r.Texts)
		}
		scene.Texts[0].Ellipsis = ""
		if r := InspectVisualScene(scene); !p28HasDefect(r, VisualDefectInvalid, "tooltip", "tooltip-text", false) {
			t.Fatalf("ellipsis policy without marker was accepted: %s", p28DefectKinds(r))
		}
	})
}

func visualMixRGB(a, b uint32, amount float64) uint32 {
	// amount is the weight of b; use integer rounding for exact tested pixels.
	mix := func(x, y uint32) uint32 {
		return uint32(float64(x)*(1-amount) + float64(y)*amount + 0.5)
	}
	return mix((a>>16)&0xff, (b>>16)&0xff)<<16 |
		mix((a>>8)&0xff, (b>>8)&0xff)<<8 |
		mix(a&0xff, b&0xff)
}

func p28Frame(t *testing.T, dpi int32, dark bool, w, h int32) (*host.Frame, *gfx.Surface) {
	t.Helper()
	f, buf, cleanup := p28FrameLease(t, dpi, dark, w, h)
	t.Cleanup(cleanup)
	return f, buf
}

func p28FrameLease(t *testing.T, dpi int32, dark bool, w, h int32) (*host.Frame, *gfx.Surface, func()) {
	t.Helper()
	runtime.LockOSThread()
	buf := gfx.NewDIB(0, w, h)
	if buf == nil {
		runtime.UnlockOSThread()
		t.Fatalf("create P28 DIB %dx%d", w, h)
	}
	fonts := gfx.NewFontSet(dpi, gfx.QualityStandard)
	raster := &gfx.Raster{}
	var once bool
	cleanup := func() {
		if once {
			return
		}
		once = true
		raster.Close()
		fonts.Close()
		buf.Close()
		gfx.Flush()
		runtime.UnlockOSThread()
	}
	return &host.Frame{
		DC: buf.DC(), Bounds: gfx.Rect{Right: w, Bottom: h}, DPI: dpi,
		Theme: gfx.DefaultTheme(dark), Fonts: fonts, Raster: raster,
	}, buf, cleanup
}

func p28Image(buf *gfx.Surface) *image.RGBA {
	gfx.Flush()
	w, h := int(buf.Width()), int(buf.Height())
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i, p := range buf.Pixels() {
		img.Pix[i*4] = byte(p >> 16)
		img.Pix[i*4+1] = byte(p >> 8)
		img.Pix[i*4+2] = byte(p)
		img.Pix[i*4+3] = 255
	}
	return img
}

func p28Fill(f *host.Frame, r gfx.Rect, c gfx.Color) {
	f.Fill(r, c)
}

func TestP28VisualFontPixelsTextCheckboxesAndRegions(t *testing.T) {
	t.Run("short label fits with real font and full-coverage pixels", func(t *testing.T) {
		f, buf := p28Frame(t, 96, false, 480, 150)
		theme := f.Theme
		p28Fill(f, f.Bounds, theme.CardSurface)
		text := "正常短标签 API"
		r := p28R(20, 20, 320, 48)
		font := f.Fonts.Font(gfx.FontBody)
		w, h := font.MeasureText(f.DC, text)
		if w <= 0 || h <= 0 || w > r.Width() || h > r.Height() {
			t.Fatalf("fixture font metrics w=%d h=%d rect=%v", w, h, r)
		}
		f.Text(gfx.Rect{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Bottom}, gfx.FontBody, theme.Text, text, gfx.AlignLeft)
		img := p28Image(buf)
		scene := VisualScene{
			Name: "p28-font-short-label", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 480, 150), Pixels: img,
			Nodes: []VisualNode{
				{ID: "short-label", Parent: "root", Kind: "label", Layout: r, Visible: true, Required: true},
			},
			Texts: []VisualTextProbe{
				{
					ID: "short-label-text", ControlID: "short-label", Text: text, Rect: r,
					Measured: VisualTextMetrics{Width: w, Height: h, Lines: 1, Source: "gfx.FontSet.Font(FontBody).MeasureText (GDI)"},
				},
			},
			Contrasts: []VisualContrastProbe{
				{ID: "short-label-ink", ControlID: "short-label", Kind: "text", Rect: r, Foreground: uint32(theme.Text), Background: uint32(theme.CardSurface)},
			},
		}
		rep := p28NoDefects(t, scene)
		if len(rep.Contrasts) != 1 || rep.Contrasts[0].SolidPixels < 4 || rep.Contrasts[0].Ratio < 4.5 {
			t.Fatalf("short label contrast/pixel evidence incomplete: %+v", rep.Contrasts)
		}
		// A one-line rect narrower than the measured width is rejected even
		// when the real font pixels exist elsewhere.
		scene.Name = "p28-font-short-label-truncated"
		scene.Texts[0].Rect = p28R(20, 20, 20+w-2, 48)
		if r := InspectVisualScene(scene); !p28HasDefect(r, VisualDefectTextTruncated, "short-label", "short-label-text", false) {
			t.Fatalf("narrow short label not detected: %s", p28DefectKinds(r))
		}
	})

	t.Run("wrapped TLS warning fits and single-line variant truncates", func(t *testing.T) {
		f, buf := p28Frame(t, 96, false, 480, 200)
		theme := f.Theme
		const warning = "安全提示：跳过校验将失去证书身份与链验证，仅建议在内网自签名场景临时开启。"
		p28Fill(f, f.Bounds, theme.WarningBg)
		textRect := p28R(30, 22, 430, 170)
		font := f.Fonts.Font(gfx.FontSub)
		wrappedH := font.WrappedHeight(f.DC, warning, textRect.Width())
		lineH := font.WrappedHeight(f.DC, "安全提示", textRect.Width())
		if wrappedH <= lineH || wrappedH > textRect.Height() {
			t.Fatalf("warning fixture wrappedH=%d lineH=%d rect=%v", wrappedH, lineH, textRect)
		}
		f.TextWrapped(gfx.Rect{Left: textRect.Left, Top: textRect.Top, Right: textRect.Right, Bottom: textRect.Bottom}, gfx.FontSub, theme.Warning, warning)
		img := p28Image(buf)
		scene := VisualScene{
			Name: "p28-font-wrapped-warning", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 480, 200), Pixels: img,
			Nodes: []VisualNode{
				{ID: "tls-warning", Parent: "root", Kind: "label", Layout: p28R(20, 10, 460, 190), Visible: true, Required: true},
			},
			Texts: []VisualTextProbe{
				{
					ID: "tls-warning-text", ControlID: "tls-warning", Text: warning, Rect: textRect, Wrapped: true,
					Measured: VisualTextMetrics{Width: textRect.Width(), Height: wrappedH, Lines: 2, Source: "gfx.FontSet.Font(FontSub).WrappedHeight (GDI)"},
				},
			},
			Contrasts: []VisualContrastProbe{
				{ID: "tls-warning-ink", ControlID: "tls-warning", Kind: "text", Rect: textRect, Foreground: uint32(theme.Warning), Background: uint32(theme.WarningBg)},
			},
		}
		rep := p28NoDefects(t, scene)
		if len(rep.Contrasts) != 1 || rep.Contrasts[0].SolidPixels < 4 || rep.Contrasts[0].Ratio < 4.5 {
			t.Fatalf("warning contrast/pixel evidence incomplete: %+v", rep.Contrasts)
		}
		// Controlled single-line rect: same real wrapped font height, one line
		// rect height; the defect names the warning control and text probe.
		scene.Name = "p28-font-warning-single-line"
		scene.Nodes[0].Layout = p28R(20, 10, 460, 16+lineH)
		scene.Texts[0].Rect = p28R(30, 22, 430, 22+lineH)
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectTextTruncated, "tls-warning", "tls-warning-text", false) {
			t.Fatalf("single-line TLS warning not detected: %s", p28DefectKinds(r))
		}
	})

	t.Run("two real checkmark styles use graphic 3:1 threshold", func(t *testing.T) {
		f, buf := p28Frame(t, 144, true, 420, 180)
		theme := f.Theme
		p28Fill(f, f.Bounds, theme.CardSurface)
		// Style 1: TLS warning background + warning fill.
		tlsBox := p28R(24, 24, 74, 74)
		f.Fill(gfx.Rect{Left: tlsBox.Left, Top: tlsBox.Top, Right: tlsBox.Right, Bottom: tlsBox.Bottom}, theme.WarningBg)
		inner := p28R(32, 32, 66, 66)
		f.Fill(gfx.Rect{Left: inner.Left, Top: inner.Top, Right: inner.Right, Bottom: inner.Bottom}, theme.Warning)
		f.Text(gfx.Rect{Left: inner.Left, Top: inner.Top, Right: inner.Right, Bottom: inner.Bottom}, gfx.FontSub, theme.CardSurface, "✓", gfx.AlignCenter)
		// Style 2: accent soft background + accent fill.
		redirectBox := p28R(150, 24, 200, 74)
		f.Fill(gfx.Rect{Left: redirectBox.Left, Top: redirectBox.Top, Right: redirectBox.Right, Bottom: redirectBox.Bottom}, theme.AccentSoft)
		inner2 := p28R(160, 34, 190, 64)
		f.Fill(gfx.Rect{Left: inner2.Left, Top: inner2.Top, Right: inner2.Right, Bottom: inner2.Bottom}, theme.Accent)
		f.Text(gfx.Rect{Left: inner2.Left, Top: inner2.Top, Right: inner2.Right, Bottom: inner2.Bottom}, gfx.FontSub, theme.CardSurface, "✓", gfx.AlignCenter)
		img := p28Image(buf)
		scene := VisualScene{
			Name: "p28-font-two-checkmark-styles", Units: VisualPixels, DPI: 144, Theme: "dark", Accent: "indigo",
			Bounds: p28R(0, 0, 420, 180), Pixels: img,
			Nodes: []VisualNode{
				{ID: "tls-check", Parent: "root", Kind: "checkbox", Layout: tlsBox, Visible: true, Required: true},
				{ID: "redirect-check", Parent: "root", Kind: "checkbox", Layout: redirectBox, Visible: true, Required: true},
			},
			Contrasts: []VisualContrastProbe{
				{ID: "tls-checkmark", ControlID: "tls-check", Kind: "graphic", Rect: inner, Foreground: uint32(theme.CardSurface), Background: uint32(theme.Warning)},
				{ID: "redirect-checkmark", ControlID: "redirect-check", Kind: "graphic", Rect: inner2, Foreground: uint32(theme.CardSurface), Background: uint32(theme.Accent)},
			},
		}
		rep := p28NoDefects(t, scene)
		for _, c := range rep.Contrasts {
			if c.SolidPixels < c.RequiredSolidPixels || c.BackgroundPixels < 4 || c.Ratio < 3 {
				t.Fatalf("checkmark %s lacks solid evidence or ratio: %+v", c.ID, c)
			}
			t.Logf("P28 checkmark fixture %s: ratio=%.2f solid=%d (required %d, best coverage %.2f) background=%d", c.ID, c.Ratio, c.SolidPixels, c.RequiredSolidPixels, c.BestCoverage, c.BackgroundPixels)
		}
		// A lower threshold request is an invalid scene contract, not a way to
		// relax the existing theme floor.
		scene.Name = "p28-font-relaxed-threshold"
		scene.Contrasts[0].MinRatio = 2.5
		if r := InspectVisualScene(scene); !p28HasDefect(r, VisualDefectInvalid, "tls-check", "tls-checkmark", false) {
			t.Fatalf("below-floor threshold accepted: %s", p28DefectKinds(r))
		}
	})

	t.Run("schema/detail real font fixtures and agreed-region comparison", func(t *testing.T) {
		render := func(detail, outside string) *image.RGBA {
			f, buf := p28Frame(t, 96, false, 520, 110)
			theme := f.Theme
			p28Fill(f, f.Bounds, theme.CardSurface)
			schemaRect := p28R(20, 26, 230, 54)
			detailRect := p28R(270, 26, 500, 54)
			f.Text(gfx.Rect{Left: schemaRect.Left, Top: schemaRect.Top, Right: schemaRect.Right, Bottom: schemaRect.Bottom}, gfx.FontSub, theme.Muted, "public_schema", gfx.AlignLeft)
			f.Text(gfx.Rect{Left: detailRect.Left, Top: detailRect.Top, Right: detailRect.Right, Bottom: detailRect.Bottom}, gfx.FontSub, theme.Muted, detail, gfx.AlignRight)
			if outside != "" {
				f.Text(gfx.Rect{Left: 20, Top: 80, Right: 300, Bottom: 104}, gfx.FontSub, theme.Text, outside, gfx.AlignLeft)
			}
			return p28Image(buf)
		}
		base := render("1.2k 行", "")
		variant := render("1.2k 行 · 36 列 · 宽表详情", "")
		schemaRect, detailRect := p28R(20, 26, 230, 54), p28R(270, 26, 500, 54)
		fonts := gfx.NewFontSet(96, gfx.QualityStandard)
		schemaW, schemaH := fonts.Font(gfx.FontSub).MeasureText(0, "public_schema")
		detailText := "1.2k 行 · 36 列 · 宽表详情"
		detailW, detailH := fonts.Font(gfx.FontSub).MeasureText(0, detailText)
		fonts.Close()
		if schemaW <= 0 || schemaH <= 0 || detailW <= 0 || detailH <= 0 || detailW > detailRect.Width() {
			t.Fatalf("invalid real font metrics schema=%dx%d detail=%dx%d rect=%v", schemaW, schemaH, detailW, detailH, detailRect)
		}
		nodes := []VisualNode{
			{ID: "schema-column", Parent: "root", Kind: "label", Layout: schemaRect, Visible: true, Required: true},
			{ID: "detail-column", Parent: "root", Kind: "label", Layout: detailRect, Visible: true},
		}
		scene := VisualScene{
			Name: "p28-font-schema-detail-region", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 520, 110), Pixels: variant, Baseline: base,
			Nodes: nodes,
			Texts: []VisualTextProbe{
				{ID: "schema-text", ControlID: "schema-column", Text: "public_schema", Rect: schemaRect, Measured: VisualTextMetrics{Width: schemaW, Height: schemaH, Lines: 1, Source: "gfx.FontSet.Font(FontSub).MeasureText (GDI)"}},
				{ID: "detail-text", ControlID: "detail-column", Text: detailText, Rect: detailRect, Measured: VisualTextMetrics{Width: detailW, Height: detailH, Lines: 1, Source: "gfx.FontSet.Font(FontSub).MeasureText (GDI)"}},
			},
			CompareRegions: []VisualCompareRegion{
				{ID: "schema", ControlID: "schema-column", Rect: schemaRect},
				{ID: "detail", ControlID: "detail-column", Rect: detailRect},
			},
		}
		r := InspectVisualScene(scene)
		if !p28HasDefect(r, VisualDefectPixelDiff, "detail-column", "detail", false) {
			t.Fatalf("detail change not detected in agreed region: %s", p28DefectKinds(r))
		}
		if p28HasDefect(r, VisualDefectPixelDiff, "schema-column", "schema", false) {
			t.Fatalf("schema region changed unexpectedly: %s", p28DefectKinds(r))
		}
		for _, c := range r.Comparisons {
			if c.ID == "schema" && (!c.Passed || c.DifferentPixels != 0) {
				t.Fatalf("schema compare result wrong: %+v", c)
			}
			if c.ID == "detail" && (c.Passed || c.DifferentPixels == 0) {
				t.Fatalf("detail compare result wrong: %+v", c)
			}
		}
		// Changes outside the agreed regions must be ignored by region-only
		// same-environment comparison (never a whole-image byte compare).
		scene.Pixels = render("1.2k 行 · 36 列 · 宽表详情", "outside-region variation")
		scene.Baseline = render("1.2k 行", "baseline outside")
		scene.CompareRegions = []VisualCompareRegion{{ID: "schema-only", ControlID: "schema-column", Rect: schemaRect}}
		r = p28NoDefects(t, scene)
		if len(r.Comparisons) != 1 || r.Comparisons[0].DifferentPixels != 0 {
			t.Fatalf("region-only comparison included pixels outside agreed region: %+v", r.Comparisons)
		}
		// Whole-image baseline with no declared region is rejected.
		scene.CompareRegions = nil
		if r := InspectVisualScene(scene); !p28HasDefect(r, VisualDefectInvalid, "scene", "", false) {
			t.Fatalf("whole-image comparison was not rejected: %s", p28DefectKinds(r))
		}
	})

	t.Run("bottom button and scrolled-out button fixture", func(t *testing.T) {
		f, buf := p28Frame(t, 96, false, 480, 320)
		theme := f.Theme
		p28Fill(f, f.Bounds, theme.CardSurface)
		viewport := p28R(20, 50, 460, 240)
		f.Fill(gfx.Rect{Left: viewport.Left, Top: viewport.Top, Right: viewport.Right, Bottom: viewport.Bottom}, theme.Panel)
		buttonRect := p28R(350, 266, 460, 298)
		f.Fill(gfx.Rect{Left: buttonRect.Left, Top: buttonRect.Top, Right: buttonRect.Right, Bottom: buttonRect.Bottom}, theme.Primary)
		label := "应用"
		lw, lh := f.Fonts.Font(gfx.FontBodyBold).MeasureText(f.DC, label)
		// Draw centered text using the real font; capture its ink rect.
		labelRect := p28R(buttonRect.Left+(buttonRect.Width()-lw)/2, buttonRect.Top+(buttonRect.Height()-lh)/2, buttonRect.Left+(buttonRect.Width()-lw)/2+lw, buttonRect.Top+(buttonRect.Height()-lh)/2+lh)
		f.Text(gfx.Rect{Left: labelRect.Left, Top: labelRect.Top, Right: labelRect.Right, Bottom: labelRect.Bottom}, gfx.FontBodyBold, theme.PrimaryText, label, gfx.AlignCenter)
		// Visible scroll row (top edge) and a button row that scrolls beyond the
		// viewport: the offscreen one is legal hidden, not missing/out-of-bounds.
		f.Fill(gfx.Rect{Left: 24, Top: 100, Right: 456, Bottom: 146}, theme.Search)
		img := p28Image(buf)
		scene := VisualScene{
			Name: "p28-bottom-and-scrolled-buttons", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 480, 320), Pixels: img,
			Containers: []VisualContainer{
				{ID: "titlebar", Bounds: p28R(0, 0, 480, 38), Clip: true},
				{ID: "viewport", Bounds: viewport, Clip: true},
			},
			Nodes: []VisualNode{
				{ID: "dialog-title", Parent: "titlebar", Kind: "title", Layout: p28R(16, 8, 300, 32), Visible: true, Required: true},
				{ID: "cert-browse", Parent: "viewport", Kind: "button", Layout: p28R(360, 100, 456, 130), Visible: true, Required: true},
				{ID: "key-browse-scrolled-out", Parent: "viewport", Kind: "button", Layout: p28R(360, 250, 456, 280), Visible: false, AllowClip: true},
				{ID: "apply-bottom", Parent: "root", Kind: "button", Layout: buttonRect, Visible: true, Required: true},
			},
			Texts: []VisualTextProbe{
				{ID: "apply-label", ControlID: "apply-bottom", Text: label, Rect: labelRect, Measured: VisualTextMetrics{Width: lw, Height: lh, Lines: 1, Source: "gfx.FontSet.Font(FontBodyBold).MeasureText (GDI)"}},
			},
			Contrasts: []VisualContrastProbe{
				{ID: "apply-label-ink", ControlID: "apply-bottom", Kind: "text", Rect: labelRect, Foreground: uint32(theme.PrimaryText), Background: uint32(theme.Primary)},
			},
			HitTargets: []VisualHitTarget{
				{ControlID: "cert-browse", Rect: p28R(360, 100, 456, 130)},
				{ControlID: "apply-bottom", Rect: buttonRect},
			},
			HitProbes: []VisualHitProbe{
				{Name: "cert-row", Point: VisualPoint{X: 400, Y: 115}, WantControl: "cert-browse"},
				{Name: "apply-bottom", Point: VisualPoint{X: 400, Y: 280}, WantControl: "apply-bottom"},
			},
		}
		rep := p28NoDefects(t, scene)
		for _, n := range rep.Nodes {
			if n.ID == "key-browse-scrolled-out" && (n.ClipState != "legal-hidden" || n.Clipped.Valid()) {
				t.Fatalf("scrolled-out button not classified legal-hidden: %+v", n)
			}
		}
	})
}

func TestP28VisualFailureArtifactsUniqueAndWriteErrors(t *testing.T) {
	bad := VisualScene{
		Name: "p28-artifact-out-of-bounds", Units: VisualDIP, DPI: 120, Theme: "dark", Accent: "green",
		Bounds: p28R(0, 0, 320, 220),
		Nodes: []VisualNode{
			{ID: "overflow-panel", Parent: "root", Kind: "panel", Layout: p28R(260, 180, 380, 230), Visible: true, Required: true},
		},
	}
	t.Run("geometry-only failure writes JSON and annotation, never fake reference", func(t *testing.T) {
		root := t.TempDir()
		r := CheckVisualScene(bad, root)
		if len(r.Defects) == 0 || r.ArtifactError != "" {
			t.Fatalf("failure artifacts missing: defects=%s error=%q", p28DefectKinds(r), r.ArtifactError)
		}
		if r.Artifacts.JSON == "" || r.Artifacts.Annotation == "" {
			t.Fatalf("JSON/annotation not written: %+v", r.Artifacts)
		}
		if r.Artifacts.Actual != "" || r.Artifacts.Reference != "" || r.Artifacts.Diff != "" {
			t.Fatalf("geometry-only failure fabricated screenshot/reference/diff: %+v", r.Artifacts)
		}
		for _, path := range []string{r.Artifacts.JSON, r.Artifacts.Annotation} {
			if fi, err := os.Stat(path); err != nil || fi.IsDir() {
				t.Fatalf("artifact %s missing: %v", path, err)
			}
		}
		// Annotation is a real decodable PNG.
		f, err := os.Open(r.Artifacts.Annotation)
		if err != nil {
			t.Fatal(err)
		}
		img, decErr := png.Decode(f)
		_ = f.Close()
		if decErr != nil || img.Bounds().Dx() != 320 || img.Bounds().Dy() != 220 {
			t.Fatalf("annotation PNG invalid: %v bounds=%v", decErr, img.Bounds())
		}
		var doc struct {
			Scene struct {
				Name   string     `json:"name"`
				Arch   string     `json:"arch"`
				DPI    int32      `json:"dpi"`
				Theme  string     `json:"theme"`
				Units  string     `json:"units"`
				Bounds VisualRect `json:"bounds"`
			} `json:"scene"`
			Defects []VisualDefect `json:"defects"`
		}
		data, err := os.ReadFile(r.Artifacts.JSON)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		if doc.Scene.Name != bad.Name || doc.Scene.Arch != runtime.GOARCH || doc.Scene.DPI != 120 ||
			doc.Scene.Theme != "dark" || doc.Scene.Units != "dip" || doc.Scene.Bounds != bad.Bounds {
			t.Fatalf("JSON scene fields wrong: %+v", doc.Scene)
		}
		if len(doc.Defects) == 0 || doc.Defects[0].Kind != VisualDefectOutOfBounds ||
			doc.Defects[0].ControlID != "overflow-panel" || doc.Defects[0].Expected == "" || doc.Defects[0].Actual == "" {
			t.Fatalf("JSON defect diagnostic incomplete: %+v", doc.Defects)
		}
		// A second failure in the same root must get unique filenames.
		r2 := CheckVisualScene(bad, root)
		if r2.Artifacts.JSON == "" || r2.Artifacts.JSON == r.Artifacts.JSON ||
			r2.Artifacts.Annotation == r.Artifacts.Annotation {
			t.Fatalf("artifact filenames were not unique: %+v vs %+v", r.Artifacts, r2.Artifacts)
		}
	})

	t.Run("pixel failure writes actual/reference/diff/annotation/JSON", func(t *testing.T) {
		actual := image.NewRGBA(image.Rect(0, 0, 180, 100))
		baseline := image.NewRGBA(image.Rect(0, 0, 180, 100))
		for y := 0; y < 100; y++ {
			for x := 0; x < 180; x++ {
				baseline.SetRGBA(x, y, color.RGBA{R: 30, G: 40, B: 50, A: 255})
				actual.SetRGBA(x, y, color.RGBA{R: 30, G: 40, B: 50, A: 255})
			}
		}
		// Only the agreed detail region changes.
		for y := 30; y < 60; y++ {
			for x := 90; x < 160; x++ {
				actual.SetRGBA(x, y, color.RGBA{R: 220, G: 30, B: 40, A: 255})
			}
		}
		scene := VisualScene{
			Name: "p28-pixel-artifacts", Units: VisualPixels, DPI: 144, Theme: "light", Accent: "blue",
			Bounds: p28R(0, 0, 180, 100), Pixels: actual, Baseline: baseline,
			Nodes: []VisualNode{
				{ID: "schema", Parent: "root", Kind: "label", Layout: p28R(10, 20, 70, 60), Visible: true},
				{ID: "detail", Parent: "root", Kind: "label", Layout: p28R(90, 20, 170, 70), Visible: true},
			},
			CompareRegions: []VisualCompareRegion{
				{ID: "schema", ControlID: "schema", Rect: p28R(10, 20, 70, 60)},
				{ID: "detail", ControlID: "detail", Rect: p28R(90, 20, 170, 70)},
			},
		}
		root := t.TempDir()
		r := CheckVisualScene(scene, root)
		if !p28HasDefect(r, VisualDefectPixelDiff, "detail", "detail", false) || r.ArtifactError != "" {
			t.Fatalf("expected detail pixel_diff only, got %s (%q)", p28DefectKinds(r), r.ArtifactError)
		}
		for name, path := range map[string]string{
			"actual": r.Artifacts.Actual, "reference": r.Artifacts.Reference,
			"diff": r.Artifacts.Diff, "annotation": r.Artifacts.Annotation, "json": r.Artifacts.JSON,
		} {
			if path == "" {
				t.Fatalf("%s artifact path empty: %+v", name, r.Artifacts)
			}
			if fi, err := os.Stat(path); err != nil || fi.IsDir() {
				t.Fatalf("%s artifact missing: %s (%v)", name, path, err)
			}
		}
		if filepath.Ext(r.Artifacts.Actual) != ".png" || filepath.Ext(r.Artifacts.Diff) != ".png" {
			t.Fatalf("artifact extensions wrong: %+v", r.Artifacts)
		}
		f, err := os.Open(r.Artifacts.Diff)
		if err != nil {
			t.Fatal(err)
		}
		diffImg, err := png.Decode(f)
		_ = f.Close()
		if err != nil || diffImg.Bounds().Dx() != 180 || diffImg.Bounds().Dy() != 100 {
			t.Fatalf("diff PNG invalid: %v", err)
		}
		// The unchanged schema region must not be full magenta diff pixels.
		fullMagenta := color.RGBA{R: 255, G: 45, B: 210, A: 255}
		if diffImg.At(30, 40) == fullMagenta {
			t.Fatal("diff image marked an equal pixel as changed")
		}
		if diffImg.At(120, 40) != fullMagenta {
			t.Fatalf("diff image did not mark changed pixel: got %#v", diffImg.At(120, 40))
		}
	})

	t.Run("passing scenes save nothing; environment root is honored", func(t *testing.T) {
		root := t.TempDir()
		var matchRoot string
		// VisualReportRoot honors the documented environment root when set.
		envRoot := t.TempDir()
		t.Setenv("WINUI_VISUAL_REPORT_DIR", envRoot)
		if got := VisualReportRoot(t); got != envRoot {
			t.Fatalf("VisualReportRoot=%q want env root %q", got, envRoot)
		}
		t.Setenv("WINUI_VISUAL_REPORT_DIR", "")
		if got := VisualReportRoot(t); got == "" || got == envRoot {
			t.Fatalf("VisualReportRoot default should be test temp dir, got %q", got)
		}
		t.Setenv("WINUI_VISUAL_REPORT_DIR", envRoot)
		r := CheckVisualScene(p28PositiveScene(), root)
		if len(r.Defects) != 0 || r.Artifacts.JSON != "" || r.Artifacts.Annotation != "" {
			t.Fatalf("passing scene wrote artifacts or failed: %s %+v", p28DefectKinds(r), r.Artifacts)
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("passing scene left %d artifact(s): %v", len(entries), entries)
		}
		// Failure with the environment root set but an empty explicit root
		// falls back to WINUI_VISUAL_REPORT_DIR.
		r = CheckVisualScene(bad, "")
		if r.Artifacts.JSON == "" || !strings.HasPrefix(filepath.Clean(r.Artifacts.JSON), filepath.Clean(envRoot)) {
			t.Fatalf("env root not used for artifact: %+v", r.Artifacts)
		}
		matchRoot = filepath.Dir(r.Artifacts.JSON)
		if matchRoot != filepath.Clean(envRoot) {
			t.Fatalf("artifact root=%q want %q", matchRoot, envRoot)
		}
	})

	t.Run("artifact write failure is reported", func(t *testing.T) {
		rootFile := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(rootFile, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		r := CheckVisualScene(bad, rootFile)
		if len(r.Defects) == 0 {
			t.Fatal("fixture must still report visual defects")
		}
		if r.ArtifactError == "" || !strings.Contains(r.ArtifactError, "not-a-directory") {
			t.Fatalf("write failure was not reported: %q", r.ArtifactError)
		}
		if r.Artifacts.JSON != "" || r.Artifacts.Annotation != "" {
			t.Fatalf("write failure left artifact paths: %+v", r.Artifacts)
		}
	})
}

func TestP28VisualThirtyRoundHandleStability(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	baseline, _, err := StableHandleBaseline(func() (int, int) { return handles(t) })
	if err != nil {
		t.Fatal(err)
	}
	round := func() {
		t.Helper()
		f, buf, cleanup := p28FrameLease(t, 120, false, 420, 180)
		defer cleanup()
		theme := f.Theme
		p28Fill(f, f.Bounds, theme.CardSurface)
		label := "30 轮句柄检查"
		r := p28R(20, 20, 320, 52)
		w, h := f.Fonts.Font(gfx.FontBody).MeasureText(f.DC, label)
		f.Text(gfx.Rect{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Bottom}, gfx.FontBody, theme.Text, label, gfx.AlignLeft)
		img := p28Image(buf)
		scene := VisualScene{
			Name: "p28-handle-round", Units: VisualPixels, DPI: 120, Theme: "light", Accent: "indigo",
			Bounds: p28R(0, 0, 420, 180), Pixels: img,
			Nodes:     []VisualNode{{ID: "label", Parent: "root", Kind: "label", Layout: r, Visible: true, Required: true}},
			Texts:     []VisualTextProbe{{ID: "label-text", ControlID: "label", Text: label, Rect: r, Measured: VisualTextMetrics{Width: w, Height: h, Lines: 1, Source: "gfx.FontSet.Font(FontBody).MeasureText (GDI)"}}},
			Contrasts: []VisualContrastProbe{{ID: "label-ink", ControlID: "label", Kind: "text", Rect: r, Foreground: uint32(theme.Text), Background: uint32(theme.CardSurface)}},
		}
		rep := InspectVisualScene(scene)
		if len(rep.Defects) != 0 {
			t.Fatalf("handle fixture visual failure: %s", p28DefectKinds(rep))
		}
	}
	// Warm up frames/fonts once, then measure exactly 30 rounds without
	// forcing GC or waiting for statistics to drop.
	for i := 0; i < 3; i++ {
		round()
	}
	g0, u0 := handles(t)
	for i := 0; i < 30; i++ {
		round()
	}
	g1, u1 := handles(t)
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t.Logf("P28 30-round offscreen frames: baseline GDI=%d USER=%d; after GDI=%d USER=%d delta=%d/%d; heap_alloc=%d; fixture DIB=420x180 (4 bytes/px per round, released each round)",
		g0, u0, g1, u1, g1-g0, u1-u0, ms.HeapAlloc)
	if g1 > g0 || u1 > u0 {
		t.Fatalf("P28 30-round handles grew: GDI %d->%d, USER %d->%d", g0, g1, u0, u1)
	}
	if baseline <= 0 {
		t.Fatal("invalid handle baseline")
	}
}

func TestP28VisualControlledEvidenceSamples(t *testing.T) {
	root := VisualReportRoot(t)
	checkSample := func(scene VisualScene, kind, control string) VisualReport {
		t.Helper()
		rep := CheckVisualScene(scene, root)
		if !p28HasDefect(rep, kind, control, "", true) {
			t.Fatalf("%s: expected %s for %s, got %s", scene.Name, kind, control, p28DefectKinds(rep))
		}
		if rep.ArtifactError != "" || rep.Artifacts.JSON == "" || rep.Artifacts.Annotation == "" {
			t.Fatalf("%s: evidence incomplete: %q %+v", scene.Name, rep.ArtifactError, rep.Artifacts)
		}
		t.Logf("P28 controlled evidence %s: kind=%s control=%s json=%s annotation=%s actual=%s reference=%s diff=%s",
			scene.Name, kind, control, rep.Artifacts.JSON, rep.Artifacts.Annotation,
			rep.Artifacts.Actual, rep.Artifacts.Reference, rep.Artifacts.Diff)
		return rep
	}

	// 1) Legacy 180 DIP detail column covering the schema column.
	detailOverlap := VisualScene{
		Name: "p28-sample-180dip-detail-overlap", Units: VisualDIP, DPI: 96, Theme: "light", Accent: "indigo",
		Bounds: p28R(0, 0, 500, 260),
		Nodes: []VisualNode{
			{ID: "schema-column", Parent: "root", Kind: "label", Layout: p28R(244, 100, 330, 130), Visible: true, Required: true},
			{ID: "detail-column", Parent: "root", Kind: "label", Layout: p28R(274, 100, 454, 130), Visible: true},
		},
	}
	rep := checkSample(detailOverlap, VisualDefectOverlap, "schema-column")
	if rep.Artifacts.Actual != "" || rep.Artifacts.Reference != "" || rep.Artifacts.Diff != "" {
		t.Fatalf("geometry-only sample fabricated image artifacts: %+v", rep.Artifacts)
	}

	// 2) Real GDI wrapped warning squeezed into a single line.
	fs := gfx.NewFontSet(96, gfx.QualityStandard)
	const warning = "安全提示：跳过校验将失去证书身份与链验证，仅建议在内网自签名场景临时开启。"
	warnRect := p28R(34, 192, 466, 212)
	wrappedH := fs.Font(gfx.FontSub).WrappedHeight(0, warning, warnRect.Width())
	fs.Close()
	warningScene := VisualScene{
		Name: "p28-sample-warning-single-line", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
		Bounds: p28R(0, 0, 500, 300),
		Nodes:  []VisualNode{{ID: "tls-warning", Parent: "root", Kind: "label", Layout: warnRect, Visible: true, Required: true}},
		Texts: []VisualTextProbe{{
			ID: "tls-warning-text", ControlID: "tls-warning", Text: warning, Rect: warnRect, Wrapped: true,
			Measured: VisualTextMetrics{Width: warnRect.Width(), Height: wrappedH, Lines: 2, Source: "gfx.FontSet.Font(FontSub).WrappedHeight (GDI)"},
		}},
	}
	checkSample(warningScene, VisualDefectTextTruncated, "tls-warning")

	// 3) Low-contrast checkmark with actual rendered pixels.
	lowBg, lowFg := uint32(0xEFC184), visualMixRGB(0xEFC184, 0x000000, 0.10)
	lowImg := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 120; x++ {
			lowImg.SetRGBA(x, y, color.RGBA{R: uint8(lowBg >> 16), G: uint8(lowBg >> 8), B: uint8(lowBg), A: 255})
		}
	}
	for y := 28; y < 46; y++ {
		for x := 42; x < 60; x++ {
			lowImg.SetRGBA(x, y, color.RGBA{R: uint8(lowFg >> 16), G: uint8(lowFg >> 8), B: uint8(lowFg), A: 255})
		}
	}
	lowScene := VisualScene{
		Name: "p28-sample-low-contrast-check", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "indigo",
		Bounds: p28R(0, 0, 120, 80), Pixels: lowImg,
		Nodes: []VisualNode{{ID: "tls-check", Parent: "root", Kind: "checkbox", Layout: p28R(32, 20, 70, 56), Visible: true, Required: true}},
		Contrasts: []VisualContrastProbe{{
			ID: "tls-check-ink", ControlID: "tls-check", Kind: "graphic", Rect: p28R(40, 26, 62, 48),
			Foreground: lowFg, Background: lowBg,
		}},
	}
	rep = checkSample(lowScene, VisualDefectContrast, "tls-check")
	if rep.Artifacts.Actual == "" {
		t.Fatalf("pixel low-contrast sample missing actual.png: %+v", rep.Artifacts)
	}

	// 4) Button touching/covering the titlebar.
	titlebarScene := VisualScene{
		Name: "p28-sample-button-titlebar-collision", Units: VisualDIP, DPI: 96, Theme: "dark", Accent: "blue",
		Bounds: p28R(0, 0, 420, 300),
		Nodes: []VisualNode{
			{ID: "titlebar", Parent: "root", Kind: "titlebar", Layout: p28R(0, 0, 420, 38), Visible: true, Required: true},
			{ID: "apply-button", Parent: "root", Kind: "button", Layout: p28R(320, 30, 400, 62), Visible: true, Required: true},
		},
	}
	checkSample(titlebarScene, VisualDefectOverlap, "titlebar")

	// 5) Wrong hit target at a real point.
	hitScene := VisualScene{
		Name: "p28-sample-wrong-hit", Units: VisualPixels, DPI: 96, Theme: "light", Accent: "green",
		Bounds: p28R(0, 0, 420, 300),
		Nodes: []VisualNode{
			{ID: "cancel", Parent: "root", Kind: "button", Layout: p28R(210, 200, 290, 232), Visible: true, Required: true},
			{ID: "save", Parent: "root", Kind: "button", Layout: p28R(300, 200, 380, 232), Visible: true, Required: true},
		},
		HitTargets: []VisualHitTarget{
			{ControlID: "cancel", Rect: p28R(210, 200, 290, 232)},
			{ControlID: "save", Rect: p28R(205, 200, 285, 232)},
		},
		HitProbes: []VisualHitProbe{{Name: "cancel-center", Point: VisualPoint{X: 240, Y: 216}, WantControl: "cancel"}},
	}
	rep = checkSample(hitScene, VisualDefectHit, "cancel")
	if rep.Artifacts.Actual != "" {
		t.Fatalf("hit-only geometry sample should not write actual.png: %+v", rep.Artifacts)
	}

	// 6) Out-of-bounds control.
	oobScene := VisualScene{
		Name: "p28-sample-out-of-bounds", Units: VisualPixels, DPI: 120, Theme: "dark", Accent: "indigo",
		Bounds: p28R(0, 0, 420, 300),
		Nodes:  []VisualNode{{ID: "tooltip-overflow", Parent: "root", Kind: "tooltip", Layout: p28R(380, 260, 460, 300), Visible: true, Required: true}},
	}
	checkSample(oobScene, VisualDefectOutOfBounds, "tooltip-overflow")

	// 7) Agreed-region pixel diff with a same-environment baseline.
	actual := image.NewRGBA(image.Rect(0, 0, 180, 100))
	baseline := image.NewRGBA(image.Rect(0, 0, 180, 100))
	for y := 0; y < 100; y++ {
		for x := 0; x < 180; x++ {
			baseline.SetRGBA(x, y, color.RGBA{R: 30, G: 40, B: 50, A: 255})
			actual.SetRGBA(x, y, color.RGBA{R: 30, G: 40, B: 50, A: 255})
		}
	}
	for y := 30; y < 60; y++ {
		for x := 90; x < 160; x++ {
			actual.SetRGBA(x, y, color.RGBA{R: 220, G: 30, B: 40, A: 255})
		}
	}
	diffScene := VisualScene{
		Name: "p28-sample-region-pixel-diff", Units: VisualPixels, DPI: 144, Theme: "light", Accent: "blue",
		Bounds: p28R(0, 0, 180, 100), Pixels: actual, Baseline: baseline,
		Nodes: []VisualNode{
			{ID: "schema", Parent: "root", Kind: "label", Layout: p28R(10, 20, 70, 60), Visible: true},
			{ID: "detail", Parent: "root", Kind: "label", Layout: p28R(90, 20, 170, 70), Visible: true},
		},
		CompareRegions: []VisualCompareRegion{
			{ID: "schema", ControlID: "schema", Rect: p28R(10, 20, 70, 60)},
			{ID: "detail", ControlID: "detail", Rect: p28R(90, 20, 170, 70)},
		},
	}
	rep = checkSample(diffScene, VisualDefectPixelDiff, "detail")
	for name, path := range map[string]string{
		"actual": rep.Artifacts.Actual, "reference": rep.Artifacts.Reference, "diff": rep.Artifacts.Diff,
	} {
		if path == "" {
			t.Fatalf("pixel diff sample missing %s artifact: %+v", name, rep.Artifacts)
		}
	}
}
