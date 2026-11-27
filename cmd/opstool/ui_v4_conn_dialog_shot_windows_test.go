package main

// v4 连接弹窗离屏截图：直接调用生产绘制路径 paintConnDialog 到内存 DIB。
// 不依赖交互桌面（屏幕锁定环境亦可产出证据）。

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

func TestV4ConnDialogShot(t *testing.T) {
	out := os.Getenv("GLM_CONN_DIALOG_SHOT")
	if out == "" {
		t.Skip("GLM_CONN_DIALOG_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cases := []struct {
		name   string
		dark   bool
		open   bool
		driver string
		dpi    int32
	}{
		{"light", false, false, "PostgreSQL", 96},
		{"light-dropdown", false, true, "PostgreSQL", 96},
		{"dark", true, false, "PostgreSQL", 96},
		{"dark-sqlserver", true, false, "SQL Server", 96},
		{"light-dropdown-150pct", false, true, "PostgreSQL", 144},
	}
	for _, tc := range cases {
		d, cd := v4DialogWindow(t)
		d.app.theme = newTheme(tc.dark)
		d.painter.release()
		d.dpi = tc.dpi
		d.painter = newNativePainter(tc.dpi, d.app.theme)
		cd.driver = tc.driver
		cd.port = connDefaultPort(tc.driver)
		cd.host = "127.0.0.1"
		if tc.driver == "SQL Server" {
			cd.host = `np:\\.\pipe\sql\query`
		}
		cd.name = "只读连接"
		cd.tlsMode = "prefer"
		cd.driverOpen = tc.open
		d.popupFocus = 0
		if tc.open {
			cd.driverHover = 1
			for i, field := range connFields(cd) {
				if field.key == "driver" {
					d.popupFocus = i
					break
				}
			}
		}
		cd.caretVisible = true
		cd.caret = 0
		edge := d.px(520)
		surface, pixels, ok := newIconBitmap(0, edge)
		if !ok {
			t.Skip("no memory DIB")
		}
		height := int(d.px(connDialogHeight(cd)))
		rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}
		d.popupHits.reset()
		d.paintConnDialog(surface.dc, rect)
		flushIconGDI.Call()
		img := image.NewRGBA(image.Rect(0, 0, int(edge), height))
		for y := 0; y < height; y++ {
			for x := 0; x < int(edge); x++ {
				v := pixels[y*int(edge)+x]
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

