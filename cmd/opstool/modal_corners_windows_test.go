package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestFormModalCorners(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			t.Run(itoa(int(dpi))+map[bool]string{true: "dark", false: "light"}[dark], func(t *testing.T) {
				d := uiGateWindow(dpi, dark)
				defer p17ReleaseWindowGDI(d)
				d.hwnd = v22CreateParent(t)
				rgn, _, _ := createRectRgn.Call(0, 0, 0, 0)
				if rgn == 0 {
					t.Fatal("region allocation")
				}
				defer procDeleteObject.Call(rgn)
				getRegion := user32.NewProc("GetWindowRgn")
				d.instance = wapi.GetModuleHandleW("")
				defer d.closeModal()
				w, h := d.px(900), d.px(680)
				procSetWindowPos.Call(d.hwnd, 0, 0, 0, uintptr(w), uintptr(h), 0x14)
				buf, _, ok := newIconBitmap(0, w)
				if !ok {
					t.Fatal("parent bitmap")
				}
				defer buf.release()
				d.windowBuffer = buf
				d.painter.fillRect(buf.dc, box(0, 0, w, h), d.ideMainBg())
				check := func() {
					for _, open := range []func(){d.openConnectionDialog, d.openSSHHostForm} {
						open()
						m := &d.modal
						v, ok := popupBuffers.Load(m.hwnd)
						if !ok || !m.open {
							t.Fatal("missing first frame")
						}
						bg, found := popupBuffers.Load(m.backdrop)
						if !found {
							t.Fatal("missing corner buffer")
						}
						corners := bg.(*popupBuffer)
						if want := 2 * d.px(RadiusModal); corners.w != want || corners.h != want {
							t.Fatalf("corner bitmap %dx%d, want %dx%d", corners.w, corners.h, want, want)
						}
						if shape, _, _ := getRegion.Call(m.hwnd, rgn); shape != 0 {
							t.Fatalf("form %d still has a window clip region", m.kind)
						}
						b := v.(*popupBuffer)
						for frame := 0; frame < 2; frame++ {
							if frame == 1 {
								d.paintModal(b.mem)
							}
							flushIconGDI.Call()
							pixels := popupPixels(b)
							for _, i := range []int32{0, b.w - 1, b.w * (b.h - 1), b.w*b.h - 1} {
								c := pixels[i] & 0xffffff
								if c == 0 || c == d.ws().Surface || c == d.ideMainBg() {
									t.Fatalf("kind=%d frame=%d corner=%d color=%06x", m.kind, frame, i, c)
								}
							}
						}
						d.closeModal()
					}
				}
				check()
				if dpi == 96 && !dark {
					before, _ := stableModalHandleCounts(t)
					for i := 0; i < 10; i++ {
						check()
					}
					after := gdiHandleCount()
					t.Logf("GDI %d -> %d", before, after)
					if before <= 0 || after <= 0 || after > before {
						t.Fatal("GDI handle growth")
					}
				}
			})
		}
	}
}
