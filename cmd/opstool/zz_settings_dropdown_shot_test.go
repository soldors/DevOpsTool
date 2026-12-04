package main

// zz_settings_dropdown_shot_test.go · 设置字体下拉截图（显式开关：SETTINGS_DROPDOWN_SHOT=<目录>）。

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSettingsDropdownShot(t *testing.T) {
	out := os.Getenv("SETTINGS_DROPDOWN_SHOT")
	if out == "" {
		t.Skip("SETTINGS_DROPDOWN_SHOT 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		dark     bool
		dpi      int32
		expanded bool
	}{
		{"light-collapsed", false, 96, false},
		{"light-expanded", false, 96, true},
		{"dark-collapsed", true, 96, false},
		{"dark-expanded", true, 96, true},
		{"light-144-expanded", false, 144, true},
		{"narrow-expanded", false, 96, true},
	} {
		d, pal, w, h := settingsDropdownHarness(t, tc.dpi, tc.dark, editorFontCandidates("Cascadia Mono"))
		_ = pal
		if tc.name == "narrow-expanded" {
			w, h = d.px(640), d.px(560)
			d.settingsDlg.width, d.settingsDlg.height = w, h
		}
		if tc.expanded {
			if _, release := settingsDropdownPaintFrame(t, d, w, h); true {
				release()
			}
			tr := d.settingsDlg.fontTriggerRect
			d.settingsModalClick((tr.Left+tr.Right)/2, (tr.Top+tr.Bottom)/2)
		}
		pixels, release := settingsDropdownPaintFrame(t, d, w, h)
		img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
		bg := color.RGBA{R: 0xEC, G: 0xEF, B: 0xF4, A: 0xFF}
		if tc.dark {
			bg = color.RGBA{R: 0x0E, G: 0x12, B: 0x18, A: 0xFF}
		}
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
		release()
		f, err := os.Create(filepath.Join(out, tc.name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
		t.Logf("wrote %s (%dx%d)", tc.name, w, h)
	}
}
