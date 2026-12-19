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
	d.settingsDlg.scroll = d.px(240)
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

func TestSSHSettingsScrollBounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	surface := testOffscreenSurface(t, 2000)
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			s := &d.settingsDlg
			s.page = 3
			s.working = defaultSettings()
			for _, width := range []int32{1000, 740} {
				paint := func(scroll int32) {
					s.scroll = scroll
					d.settingsModalPaint(surface.dc, d.px(width), d.px(667))
				}
				paint(0)
				var lastBottom int32
				for _, hit := range s.hits {
					switch hit.kind {
					case "seg", "toggle", "path":
					default:
						continue
					}
					if hit.rect.Right > s.content.Right-d.px(16) || hit.rect.Left < s.content.Left {
						t.Fatalf("%d dpi: %s overlaps gutter: %+v", dpi, hit.id, hit.rect)
					}
					if hit.id == "seg:cursor:block" {
						lastBottom = hit.rect.Bottom
					}
					if hit.id == "seg:blurcursor:block" && (lastBottom == 0 || hit.rect.Top-lastBottom < d.px(34)) {
						t.Fatal("cursor groups crowded")
					}
				}
				paint(1 << 20)
				found := false
				for _, hit := range s.hits {
					if hit.id != "path:sshlog:copy" {
						continue
					}
					found = true
					if hit.rect.Top < s.content.Top || hit.rect.Bottom > s.content.Bottom-d.px(68) {
						t.Fatalf("missing room for fingerprint notice: %+v %+v", hit.rect, s.content)
					}
					if d.settingsModalHitAt(hit.rect.Left+1, hit.rect.Top+1).id != hit.id {
						t.Fatal("last row unreachable")
					}
				}
				if !found {
					t.Fatal("missing log controls")
				}
			}
			d.painter.release()
		}
	}
}

func TestSSHSettingsDropdown(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d, _, w, h := settingsDropdownHarness(t, dpi, dpi == 192, []string{"Consolas"})
		s := &d.settingsDlg
		s.page = 3
		paint := func() { _, release := settingsDropdownPaintFrame(t, d, w, h); release() }
		open := func(id string) {
			paint()
			for _, hit := range s.hits {
				if hit.kind != "choice" || hit.id != id {
					continue
				}
				d.settingsModalClick(hit.rect.Left+1, hit.rect.Top+1)
				paint()
				dd := s.dropdown
				if !dd.open || dd.kind != id || dd.rect.Top < s.content.Top || dd.rect.Bottom > s.card.Bottom-d.px(60) || dd.rect.Right > s.content.Right-d.px(16) {
					t.Fatalf("invalid menu %s: %+v", id, dd)
				}
				return
			}
			t.Fatal("missing dropdown", id)
		}
		open("termtheme")
		d.settingsDropdownKey(0x28)
		d.settingsDropdownKey(vkReturn)
		if s.dropdown.open || d.app.settings.SSHTermTheme != "one-dark" {
			t.Fatal("theme selection")
		}
		open("termfont")
		dd := s.dropdown
		if dd.maxScroll > 0 {
			d.settingsDropdownWheel(-120)
			paint()
			if s.dropdown.scroll == 0 {
				t.Fatal("scroll jumped to selection")
			}
			d.settingsDropdownWheel(120)
			paint()
		}
		d.settingsDropdownMouseDown(dd.rect.Left+d.px(16), dd.rect.Top+dd.padY+dd.rowH+1)
		if d.app.settings.SSHTermFont != dd.options[1].value || d.app.settings.EditorFont != "Consolas" {
			t.Fatal("font selection")
		}
		open("termfont")
		d.settingsDropdownKey(vkEscape)
		if s.dropdown.open || d.app.settings.SSHTermFont != dd.options[1].value {
			t.Fatal("cancel")
		}
		open("termfont")
		d.settingsDropdownApply(0)
		if d.app.settings.SSHTermFont != "" {
			t.Fatal("follow editor")
		}
	}
}
