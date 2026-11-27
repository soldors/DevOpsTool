package main

// v4 主窗口外边框离屏截图：生产 paintFrame 路径渲染整窗到内存 DIB。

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

func TestV4WindowBorderShot(t *testing.T) {
	out := os.Getenv("GLM_BORDER_SHOT")
	if out == "" {
		t.Skip("GLM_BORDER_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cases := []struct {
		name   string
		dark   bool
		active bool
		dpi    int32
	}{
		{"light-active", false, true, 96},
		{"light-inactive", false, false, 96},
		{"dark-active", true, true, 96},
		{"dark-inactive", true, false, 96},
		{"light-active-150pct", false, true, 144},
	}
	for _, tc := range cases {
		d := borderTestWindow(t, tc.dpi, tc.dark)
		d.active = tc.active
		const w, h = 1100, 700
		edge := d.px(w)
		surface, pixels, ok := newIconBitmap(0, edge)
		if !ok {
			t.Skip("no memory DIB")
		}
		rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(w), Bottom: d.px(h)}
		d.layout = d.computeLayout(rect)
		d.paintFrame(surface.dc, d.layout.client, false)
		flushIconGDI.Call()
		img := image.NewRGBA(image.Rect(0, 0, int(d.px(w)), int(d.px(h))))
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				v := pixels[y*int(edge)+x]
				img.Set(x, y, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF})
			}
		}
		f, err := os.Create(filepath.Join(out, tc.name+".png"))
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
		t.Logf("saved %s (%dx%d)", tc.name, img.Bounds().Dx(), img.Bounds().Dy())
	}
}

