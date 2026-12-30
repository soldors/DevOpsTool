package main

// topbar_shot_windows_test.go · 顶栏裁图导出（默认跳过，设置 GLM_TOPBAR_SHOT=目录 时启用）。
//
// 用途：用生产绘制路径把顶栏渲染到内存 DIB，裁出与窗口同宽的顶栏条并保存 PNG，
// 供修前/修后同尺寸对照（浅色与深色、100/125/150/200% DPI、常规窗与窄窗）。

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

func TestTopBarShot(t *testing.T) {
	outDir := os.Getenv("GLM_TOPBAR_SHOT")
	if outDir == "" {
		t.Skip("GLM_TOPBAR_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int32{1440, 760} {
				d := &nativeWindow{dpi: dpi, app: newAppState()}
				d.app.theme = newTheme(dark)
				d.app.module = moduleSQL
				d.painter = newNativePainter(dpi, d.app.theme)
				defer p17ReleaseWindowGDI(d, d.painter)
				d.paintHover = &d.windowHover
				edge := d.px(width)
				surface, pixels, ok := newIconBitmap(0, edge)
				if !ok {
					surface.release()
					t.Skip("no memory DIB")
				}
				bar := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(720)}).topBar
				d.paintTopBar(surface.dc, layout{topBar: bar})
				flushIconGDI.Call()
				img := image.NewRGBA(image.Rect(0, 0, int(edge), int(bar.Bottom-bar.Top)))
				for y := 0; y < img.Bounds().Dy(); y++ {
					for x := 0; x < img.Bounds().Dx(); x++ {
						v := pixels[y*int(edge)+x]
						img.Set(x, y, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF})
					}
				}
				theme := "light"
				if dark {
					theme = "dark"
				}
				name := filepath.Join(outDir, theme+"-"+itoaDPI(dpi)+"-"+itoaDPI(width)+".png")
				f, err := os.Create(name)
				if err != nil {
					t.Fatalf("create %s: %v", name, err)
				}
				if err := png.Encode(f, img); err != nil {
					f.Close()
					t.Fatalf("encode: %v", err)
				}
				f.Close()
				surface.release()
				t.Logf("saved %s (%dx%d)", name, img.Bounds().Dx(), img.Bounds().Dy())
			}
		}
	}
}

func itoaDPI(v int32) string {
	if v == 0 {
		return "0"
	}
	digits := []byte{}
	for v > 0 {
		digits = append([]byte{byte('0' + v%10)}, digits...)
		v /= 10
	}
	return string(digits)
}
