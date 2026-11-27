package main

// v4 对象浏览器离屏截图：浅/深主题、100%/150% DPI、深展开 + 选中。

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV4ExplorerShot(t *testing.T) {
	out := os.Getenv("GLM_EXPLORER_V4_SHOT")
	if out == "" {
		t.Skip("GLM_EXPLORER_V4_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cases := []struct {
		name string
		dark bool
		dpi  int32
		tab  int
	}{
		{"light-objects", false, 96, v4TabObjects},
		{"dark-objects", true, 96, v4TabObjects},
		{"light-favorites", false, 96, v4TabFavorites},
		{"light-history", false, 96, v4TabHistory},
		{"light-objects-150dpi", false, 144, v4TabObjects},
	}
	for _, tc := range cases {
		d, s := v4TestSession()
		d.dpi = tc.dpi
		d.app.theme = newTheme(tc.dark)
		d.painter = newNativePainter(tc.dpi, d.app.theme)
		s.explorer.tab = tc.tab
		s.explorer.selected = s.explorer.nodes[explorerRootID("pg1")].children[0]
		for _, id := range []string{"pg1"} {
			_ = id
		}
		// 收藏/历史内容
		leafID := s.explorer.nodes[explorerRootID("pg1")].children[0] + "/schema:public/group:table/t1"
		s.explorer.fav[leafID] = true
		d.pushExplorerHistory(s, "orders", "SELECT id, name FROM public.orders WHERE created_at > now() - interval '7 days'")
		d.pushExplorerHistory(s, "customers", "SELECT * FROM public.customers")
		edge := d.px(268)
		height := int(d.px(760))
		side := edge
		if int32(height) > side {
			side = int32(height)
		}
		surface, pixels, ok := newIconBitmap(0, side)
		if !ok {
			t.Skip("no memory DIB")
		}
		rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}
		d.layout = d.computeLayout(rect)
		d.hits.reset()
		d.paintExplorerV4(surface.dc, rect, s)
		flushIconGDI.Call()
		img := image.NewRGBA(image.Rect(0, 0, int(edge), height))
		for y := 0; y < height; y++ {
			for x := 0; x < int(edge); x++ {
				v := pixels[y*int(side)+x]
				img.Set(x, y, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF})
			}
		}
		name := filepath.Join(out, tc.name+".png")
		f, err := os.Create(name)
		if err != nil {
			surface.release()
			t.Fatalf("create: %v", err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			surface.release()
			t.Fatalf("encode: %v", err)
		}
		f.Close()
		surface.release()
		t.Logf("saved %s (%dx%d)", name, img.Bounds().Dx(), img.Bounds().Dy())
	}
}

