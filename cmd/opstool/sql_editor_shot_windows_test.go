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
			d.app = newWorkbenchState()
			d.app.theme = newTheme(tc.dark)
			d.dpi = tc.dpi
			d.painter = newNativePainter(tc.dpi, d.app.theme)
			defer d.painter.release()
			d.paintHover = &d.windowHover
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

			x, y := l.editor.Left+d.px(12), l.editor.Top+d.px(6)
			textW, textH := l.editor.Right-d.px(12)-x, l.editor.Bottom-d.px(8)-y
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
			bitBlt.Call(frame.dc, uintptr(x), uintptr(y), uintptr(textW), uintptr(textH), child.dc, 0, 0, 0x00CC0020)
			flushIconGDI.Call()
			region := wapi.RECT{Left: l.editor.Left, Top: l.toolbar.Top, Right: l.editor.Right, Bottom: l.editor.Bottom}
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

