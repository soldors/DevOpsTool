package main

// 工作区 v5 截图：整窗 paintFrame → 内存 DIB（浅/深）。

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func TestV5WorkspaceShot(t *testing.T) {
	out := os.Getenv("GLM_WORKSPACE_SHOT")
	if out == "" {
		t.Skip("GLM_WORKSPACE_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.LockOSThread()
	_ = os.MkdirAll(out, 0o755)
	for _, tc := range []struct {
		dark bool
		dpi  int32
		tab  int
	}{{false, 96, 0}, {true, 96, 0}, {false, 144, 0}, {false, 96, 1}, {true, 96, 1}} {
		dark := tc.dark
		d, _ := v33win(t)
		d.app.theme = newTheme(dark)
		d.dpi = tc.dpi
		d.painter = newNativePainter(tc.dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		const w, h = 1100, 700
		edge := d.px(w)
		surface, pixels, ok := newIconBitmap(0, edge)
		if !ok {
			t.Skip("no memory DIB")
		}
		rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(w), Bottom: d.px(h)}
		d.layout = d.computeLayout(rect)
		if tc.tab == 1 {
			// 执行消息视图：构造一条成功与一条失败的诊断，渲染卡片列表。
			sess := d.app.currentSession()
			sess.view.resultTab = 1
			sess.status = statusFailed
			sess.result = &resultSnapshot{status: statusFailed, eivedRows: 0, elapsed: 38 * time.Millisecond,
				message: "permission denied for relation orders", source: "orders-prod"}
		}
		d.paintFrame(surface.dc, d.layout.client, false)
		flushIconGDI.Call()
		img := image.NewRGBA(image.Rect(0, 0, int(d.px(w)), int(d.px(h))))
		for y := 0; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				v := pixels[y*int(edge)+x]
				img.Set(x, y, color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF})
			}
		}
		name := "light.png"
		if dark {
			name = "dark.png"
		}
		if tc.dpi != 96 {
			name = "light-150dpi.png"
		}
		if tc.tab == 1 {
			name = "light-messages.png"
			if dark {
				name = "dark-messages.png"
			}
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
