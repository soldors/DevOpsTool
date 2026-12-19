package main

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestSSHCursorStyles(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, sess := sshViewportTestWindow(t)
	d.settingsDlg.working = defaultSettings()
	surface := testOffscreenSurface(t, 1000)
	d.settingsDlg.page = 3
	d.settingsModalPaint(surface.dc, 1000, 900)
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, focused := range []bool{false, true} {
		group := "blurcursor"
		if focused {
			group = "cursor"
		}
		for _, style := range []string{"bar", "underline", "outline", "block"} {
			id := "seg:" + group + ":" + style
			found := false
			for _, h := range d.settingsDlg.hits {
				if h.id == id {
					hit := d.settingsModalHitAt((h.rect.Left+h.rect.Right)/2, (h.rect.Top+h.rect.Bottom)/2)
					if hit.id != id {
						t.Fatalf("hit %s, want %s", hit.id, id)
					}
					d.settingsModalSegment(hit)
					found = true
					break
				}
			}
			if !found {
				t.Fatal("missing control", id)
			}
			w := d.settingsDlg.working
			if !SettingsDirtyDiff(w, d.app.settings) {
				t.Fatal("unchanged", id)
			}
			if err := saveSettingsFile(path, w); err != nil {
				t.Fatal(err)
			}
			d.app.settings = loadSettingsFile(path)
			if focused {
				d.app.ssh.termFocus = sess.id
			} else {
				d.sshTermBlurViewport()
			}
			buf, pixels, ok := newIconBitmap(0, 32)
			if !ok {
				t.Fatal("DIB")
			}
			defer buf.release()
			rect := box(0, 0, 12, 24)
			pal := d.painter.col()
			d.painter.fillRect(buf.dc, rect, d.ws().Surface)
			d.paintTermCursor(buf.dc, rect, pal.Accent)
			flushIconGDI.Call()
			for y := int32(0); y < 24; y++ {
				for x := int32(0); x < 12; x++ {
					ink := style == "block" || style == "outline" && (x == 0 || x == 11 || y == 0 || y == 23) || style == "bar" && x < d.px(2) || style == "underline" && y >= 24-d.px(2)
					if (pixels[y*32+x]&0xffffff == pal.Accent) != ink {
						t.Fatalf("%s pixel %d,%d", id, x, y)
					}
				}
			}
		}
	}
	w := defaultSettings()
	w.SSHBlurCursorStyle = "outline"
	if defaultSettingsForPage(3, w).SSHBlurCursorStyle != "block" {
		t.Fatal("reset")
	}
	w.SSHBlurCursorStyle = ""
	w.SSHCursorStyle = "bar"
	if got := w.normalized(); got.SSHBlurCursorStyle != "block" || got.SSHCursorStyle != "bar" {
		t.Fatal("legacy settings")
	}
}
