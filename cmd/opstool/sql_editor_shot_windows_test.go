package main

// GLM_EDITOR_SHOT=dir renders the GDI workbench and the live Scintilla child
// to memory. The capture never reads pixels from the interactive desktop.

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

const editorShotSQL = `-- 查询示例（仅用于视觉验证）
WITH recent AS (
  SELECT order_id, customer_id, amount, created_at
  FROM sales.orders
  WHERE created_at >= now() - interval '7 days'
)
SELECT c.名称, COUNT(*) AS 订单数, SUM(r.amount) AS 金额
FROM recent r
JOIN sales.customers c ON c.id = r.customer_id
WHERE r.amount > 0
GROUP BY c.名称
ORDER BY 金额 DESC
LIMIT 50;`

func TestSQLEditorShot(t *testing.T) {
	out := os.Getenv("GLM_EDITOR_SHOT")
	if out == "" {
		t.Skip("set GLM_EDITOR_SHOT to save editor renderings")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		dark  bool
		width int32
		dpi   int32
	}{
		{"light-1440", false, 1440, 96},
		{"dark-1440", true, 1440, 96},
		{"light-760", false, 760, 96},
		{"light-1440-150pct", false, 1440, 144},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, _, pane := completionTestWindow(t)
			d.explorerV4 = true
			d.app.theme = newTheme(tc.dark)
			d.dpi = tc.dpi
			d.painter = newNativePainter(tc.dpi, d.app.theme)
			defer p17ReleaseWindowGDI(d, d.painter)
			d.paintHover = &d.windowHover
			pane.SetTechnology(0) // GDI for WM_PRINTCLIENT capture below.
			pane.ApplyTheme(tc.dark, tc.dpi)

			pane.SetText(editorShotSQL)
			selected := strings.Index(editorShotSQL, "COUNT")
			pane.SetSelection(selected, selected+len("COUNT"))

			d.find.open, d.find.query = true, "amount"
			d.sqlFindRefresh()
			width, height := d.px(tc.width), d.px(760)
			l := d.computeLayout(box(0, 0, width, height))
			d.layout = l
			edge := max(width, height)
			frame, pixels, ok := newIconBitmap(0, edge)
			if !ok {
				t.Fatal("create workbench bitmap")
			}
			defer frame.release()
			d.paintFrame(frame.dc, l.client, false)

			inner := d.editorPaneInner(l)
			x, y := inner.Left, inner.Top
			textW, textH := inner.Right-x, inner.Bottom-y
			pane.Resize(x, y, textW, textH)
			pane.SetFirstVisibleLine(0)
			editorEdge := max(textW, textH)
			child, ink, ok := newIconBitmap(0, editorEdge)
			if !ok {
				t.Fatal("create SQL editor bitmap")
			}
			defer child.release()
			const wmPrintClient = 0x0318
			wapi.SendMessageW(pane.Hwnd(), wmPrintClient, child.dc, 0)
			flushIconGDI.Call()
			if ink[5*editorEdge+int32(pane.MarginWidth())+30]&0xffffff == 0 {
				t.Fatal("Scintilla did not render its editor background")
			}
			changed := false
			for yy := int32(6); yy < min(textH, 110) && !changed; yy++ {
				for xx := int32(pane.MarginWidth() + 8); xx < min(textW, 300); xx++ {
					if ink[yy*editorEdge+xx]&0xffffff != ink[yy*editorEdge+textW-25]&0xffffff {
						changed = true
						break
					}
				}
			}
			if !changed {
				t.Fatal("no SQL glyphs in the editor capture")
			}
			procBitBlt.Call(frame.dc, uintptr(x), uintptr(y), uintptr(textW), uintptr(textH), child.dc, 0, 0, 0x00CC0020)
			flushIconGDI.Call()
			region := l.client
			img := image.NewRGBA(image.Rect(0, 0, int(region.Right-region.Left), int(region.Bottom-region.Top)))
			for row := 0; row < img.Bounds().Dy(); row++ {
				for col := 0; col < img.Bounds().Dx(); col++ {
					v := pixels[(int(region.Top)+row)*int(edge)+int(region.Left)+col]
					img.SetRGBA(col, row, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff})
				}
			}
			f, err := os.Create(filepath.Join(out, tc.name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, img)
			closeErr := f.Close()
			if err != nil || closeErr != nil {
				t.Fatalf("save rendering: encode=%v close=%v", err, closeErr)
			}
		})
	}
}

func TestSQLEditorThemeRendersNativeBackground(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	pane.SetTechnology(0) // GDI for WM_PRINTCLIENT capture below.
	const sql = "SELECT 42;\n-- theme test\n"
	pane.SetText(sql)
	pane.SetSelection(7, 9)

	assertPaint := func(label string, want uint32) {
		t.Helper()
		pane.Resize(0, 0, 480, 200)
		surface, pixels, ok := newIconBitmap(0, 480)
		if !ok {
			t.Fatal("create native editor capture")
		}
		defer surface.release()
		wapi.SendMessageW(pane.Hwnd(), 0x0318 /* WM_PRINTCLIENT */, surface.dc, 0)
		flushIconGDI.Call()
		for _, y := range []int{35, 120} {
			got := pixels[y*480+260] & 0xffffff
			if got != want {
				style := wapi.SendMessageW(pane.Hwnd(), 2482 /* SCI_STYLEGETBACK */, 32 /* STYLE_DEFAULT */, 0)
				t.Errorf("%s native background y=%d: got %06x want %06x, default back COLORREF=%06x", label, y, got, want, style)
			}
		}
	}
	assertPaint("light", 0xffffff)
	d.ApplyThemeAtomic(ThemeDark)
	assertPaint("switched to dark", darkTheme.WorkspaceSurface)
	if start, end := pane.Selection(); pane.GetText() != sql || start != 7 || end != 9 {
		t.Fatal("theme change altered the document or selection")
	}
	d.newQueryTab()
	tab := d.app.currentSession()
	if tab == nil || tab.id == s.id || d.panes[tab.id] == nil {
		t.Fatal("new query tab is missing its editor")
	}
	pane = d.panes[tab.id]
	pane.SetTechnology(0) // GDI for WM_PRINTCLIENT capture below.
	pane.SetText("")
	assertPaint("empty pane created in dark mode", darkTheme.WorkspaceSurface)
	d.ApplyThemeAtomic(ThemeLight)
	assertPaint("switched back to light", 0xffffff)
}

func TestSQLEditorSelectionAndExecutionColors(t *testing.T) {
	d, _, pane := completionTestWindow(t)
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	pane.SetTechnology(0) // GDI for WM_PRINTCLIENT capture below.
	pane.Resize(0, 0, 400, 110)
	surface, pixels, ok := newIconBitmap(0, 400)
	if !ok {
		t.Fatal("create native selection capture")
	}
	defer surface.release()
	const (
		setFocus           = 2380
		pointXFromPosition = 2164
		textHeight         = 2279
		indicatorValueAt   = 2507
	)
	const sql = "SELECT      42"
	readBack := func(x, y int) uint32 {
		wapi.SendMessageW(pane.Hwnd(), 0x0318 /* WM_PRINTCLIENT */, surface.dc, 0)
		flushIconGDI.Call()
		return pixels[y*400+x] & 0xffffff
	}
	for _, tt := range []struct {
		name             string
		theme            ThemeMode
		active, inactive uint32
	}{
		{"light", ThemeLight, 0xc9c7f9, 0xe2e2fd},
		{"dark", ThemeDark, 0x37396d, 0x282c50},
	} {
		d.ApplyThemeAtomic(tt.theme)
		pane.SetText(sql)
		pane.SetSelection(0, len(sql))
		x := wapi.SendMessageW(pane.Hwnd(), pointXFromPosition, 0, 9)
		y := wapi.SendMessageW(pane.Hwnd(), textHeight, 0, 0) / 2
		wapi.SendMessageW(pane.Hwnd(), setFocus, 1, 0)
		if got := readBack(x, y); got != tt.active {
			t.Errorf("%s focused selection paint = %06x, want %06x", tt.name, got, tt.active)
		}
		wapi.SendMessageW(pane.Hwnd(), setFocus, 0, 0)
		if got := readBack(x, y); got != tt.inactive {
			t.Errorf("%s unfocused selection paint = %06x, want %06x", tt.name, got, tt.inactive)
		}
		pane.SetFindRanges([][]int{{12, 14}})
		pane.SetExecutionRange(0, 12)
		if wapi.SendMessageW(pane.Hwnd(), indicatorValueAt, 9, 1) == 0 ||
			wapi.SendMessageW(pane.Hwnd(), indicatorValueAt, 9, 12) != 0 ||
			wapi.SendMessageW(pane.Hwnd(), 2511 /* SCI_INDICGETUNDER */, 9, 0) == 0 {
			t.Errorf("%s execution range did not use its own under-text indicator", tt.name)
		}
		executing := readBack(x, y)
		if executing == tt.inactive {
			t.Errorf("%s execution indicator did not paint over the selection background", tt.name)
		}
		for _, shift := range []uint{0, 8, 16} {
			delta := int(executing>>shift&0xff) - int(tt.inactive>>shift&0xff)
			if delta < -24 || delta > 24 {
				t.Errorf("%s execution background changed too far: %06x -> %06x", tt.name, tt.inactive, executing)
				break
			}
		}
		pane.ClearExecutionRange()
		if wapi.SendMessageW(pane.Hwnd(), indicatorValueAt, 9, 1) != 0 ||
			wapi.SendMessageW(pane.Hwnd(), indicatorValueAt, 8, 12) == 0 {
			t.Errorf("%s clearing execution lost the separate find highlight", tt.name)
		}
		pane.ClearFindRanges()
	}
}
