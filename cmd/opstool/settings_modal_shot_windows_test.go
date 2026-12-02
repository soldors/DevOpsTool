package main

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

func TestSettingsModalRealWindow(t *testing.T) {
	if os.Getenv("GLM_SETTINGS_WINDOW") == "" {
		t.Skip("GLM_SETTINGS_WINDOW 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := v4TestSession()
	oldPainter := d.painter
	d.painter = newNativePainter(d.dpi, d.app.theme)
	oldPainter.release()
	t.Cleanup(d.painter.release)
	d.instance = wapi.GetModuleHandleW("")
	parent := wapi.CreateWindowEx(0, "STATIC", "", 0x00CF0000, 0, 0, 1000, 700, 0, 0, d.instance, 0)
	if parent == 0 {
		t.Fatal("create parent")
	}
	d.hwnd, d.baseDPI, d.dpi = parent, 96, 96
	d.app.settings = defaultSettings()
	d.dispatch(act("settings", "", 0))
	if !d.settingsDlg.open || d.settingsDlg.hwnd == 0 {
		t.Fatal("settings modal not created")
	}
	if d.settingsDlg.width <= 0 || d.settingsDlg.height <= 0 {
		t.Fatalf("bad modal size: %+v", d.settingsDlg)
	}
	d.settingsModalPreview()
	d.settingsModalApply(false)
	if !d.settingsDlg.open {
		t.Fatal("apply closed settings")
	}
	d.closeSettings(true)
	if d.settingsDlg.open {
		t.Fatal("cancel did not close settings")
	}
	destroyWindowW.Call(parent)
}

func TestSettingsModalShot(t *testing.T) {
	out := os.Getenv("GLM_SETTINGS_SHOT")
	if out == "" {
		t.Skip("GLM_SETTINGS_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		dark  bool
		dpi   int32
		page  int
		dirty bool
		toast string
	}{
		{"light-appearance", false, 96, 0, false, ""},
		{"dark-editor", true, 96, 1, false, ""},
		{"light-query", false, 96, 2, false, ""},
		{"light-ssh", false, 96, 3, false, ""},
		{"light-general", false, 144, 4, false, ""},
		{"light-192", false, 192, 0, false, ""},
		{"light-dirty", false, 96, 1, true, "设置已应用"},
	} {
		d, _ := v4TestSession()
		d.dpi, d.baseDPI = tc.dpi, tc.dpi
		d.app.theme = newThemeAccent(tc.dark, AccentGreen)
		oldPainter := d.painter
		d.painter = newNativePainter(tc.dpi, d.app.theme)
		oldPainter.release()
		s := defaultSettings()
		s.Theme, s.Accent = "light", AccentGreen
		if tc.dark {
			s.Theme, s.Accent = "dark", AccentBlue
		}
		w, h := d.px(900), d.px(700)
		draft := s
		if tc.dirty {
			draft.EditorFont = "Consolas"
		}
		d.settingsDlg = settingsModalState{open: true, working: draft, initial: s, page: tc.page, width: w, height: h}
		if tc.toast != "" {
			d.settingsDlg.toast, d.settingsDlg.toastAt = tc.toast, time.Now()
		}
		buf := popupBackBuffer(0, w, h)
		if buf == nil {
			t.Skip("no memory DIB")
		}
		d.settingsModalPaint(buf.mem, w, h)
		applySettingsAlpha(buf, d.settingsDlg.card, tc.dark, w, h)
		img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
		bg := color.RGBA{R: 0xEC, G: 0xEF, B: 0xF4, A: 0xFF}
		if tc.dark {
			bg = color.RGBA{R: 0x0E, G: 0x12, B: 0x18, A: 0xFF}
		}
		pixels := popupPixels(buf)
		for y := 0; y < int(h); y++ {
			for x := 0; x < int(w); x++ {
				v := pixels[y*int(w)+x]
				a := int(v >> 24)
				r := int(v>>16&0xFF) + int(bg.R)*(255-a)/255
				g := int(v>>8&0xFF) + int(bg.G)*(255-a)/255
				b := int(v&0xFF) + int(bg.B)*(255-a)/255
				img.Set(x, y, color.RGBA{R: uint8(min(255, r)), G: uint8(min(255, g)), B: uint8(min(255, b)), A: 0xFF})
			}
		}
		releasePopupBuffer(0)
		f, err := os.Create(filepath.Join(out, tc.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			d.painter.release()
			t.Fatal(err)
		}
		f.Close()
		d.painter.release()
	}
}
