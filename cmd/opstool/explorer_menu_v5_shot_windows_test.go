package main

// 右键菜单浮层截图：浅/深两套，验证圆角、图标、分组线与 hover。

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

func TestV5ExplorerMenuShot(t *testing.T) {
	out := os.Getenv("GLM_MENU_SHOT")
	if out == "" {
		t.Skip("GLM_MENU_SHOT 未设置")
	}
	_ = os.MkdirAll(out, 0o755)
	for _, dark := range []bool{false, true} {
		d, s := v4TestSession()
		defer p17ReleaseWindowGDI(d, d.painter)
		d.app.theme = newTheme(dark)
		d.painter = newNativePainter(96, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		table := &explorerNode{id: "t1", asset: "pg1", label: "biz_visit_info",
			entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "dbo", Name: "biz_visit_info"}}
		s.explorer.nodes["t1"] = table
		const w, h = 520, 520
		surface, pixels, ok := newIconBitmap(0, w)
		if !ok {
			t.Skip("no memory DIB")
		}
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
		d.hits.reset()
		d.painter.fillRect(surface.dc, wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h}, d.ws().Bg)
		d.openExplorerMenu(s, table, 30, 120)
		d.paintMenuAt(surface.dc, box(d.px(20), d.px(40), d.px(220), d.px(320)))
		if idx := 4; idx < len(d.explorerMenu.itemRects) {
			r := d.explorerMenu.itemRects[idx]
			d.explorerMenuMouseMove(r.Left+10, r.Top+10)
			d.paintMenuAt(surface.dc, box(d.px(20), d.px(40), d.px(220), d.px(320)))
		}
		flushIconGDI.Call()
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				v := pixels[y*w+x]
				img.Set(x, y, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF})
			}
		}
		name := "menu-light.png"
		if dark {
			name = "menu-dark.png"
		}
		f, err := os.Create(filepath.Join(out, name))
		if err != nil {
			surface.release()
			t.Fatalf("create: %v", err)
		}
		png.Encode(f, img)
		f.Close()
		surface.release()
	}
}
