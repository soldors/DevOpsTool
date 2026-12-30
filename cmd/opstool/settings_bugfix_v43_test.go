package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestSettingsWindowStyleHasNoTopmost(t *testing.T) {
	ex := settingsWindowExStyle()
	if uintptr(ex)&0x00000008 != 0 {
		t.Fatal("settings window must not use WS_EX_TOPMOST")
	}
	if uintptr(ex)&0x00080000 == 0 {
		t.Fatal("settings backdrop still needs WS_EX_LAYERED")
	}
}

func TestSettingsShadowBuffersAreNotHardCut(t *testing.T) {
	alpha, w, h, pad := settingsShadowBitmap(320, 220, 10, 96, false)
	if len(alpha) != int(w*h) {
		t.Fatalf("shadow bitmap size=%d", len(alpha))
	}
	for x := int32(0); x < w; x++ {
		if alpha[x] != 0 || alpha[(h-1)*w+x] != 0 {
			t.Fatalf("hard-cut top/bottom edge at x=%d", x)
		}
	}
	for y := int32(0); y < h; y++ {
		if alpha[y*w] != 0 || alpha[y*w+w-1] != 0 {
			t.Fatalf("hard-cut left/right edge at y=%d", y)
		}
	}
	var top, bottom int
	for x := int32(0); x < w; x++ {
		for y := int32(0); y < pad; y++ {
			top = max(top, int(alpha[y*w+x]))
		}
		for y := pad + 220; y < h; y++ {
			bottom = max(bottom, int(alpha[y*w+x]))
		}
	}
	if bottom <= top {
		t.Fatalf("shadow is not downward: top=%d bottom=%d", top, bottom)
	}
}

func TestSettingsShadowCacheReuse(t *testing.T) {
	settingsShadowMu.Lock()
	settingsShadowLastPixels = nil
	settingsShadowPreviousPixels = nil
	settingsShadowBuilds = 0
	settingsShadowMu.Unlock()
	card := wapi.RECT{Left: 40, Top: 40, Right: 460, Bottom: 360}
	_ = settingsShadowOverlay(card, 520, 420, 10, 96, false)
	_ = settingsShadowOverlay(card, 520, 420, 10, 96, false)
	settingsShadowMu.Lock()
	got := settingsShadowBuilds
	settingsShadowMu.Unlock()
	if got != 1 {
		t.Fatalf("shadow cache rebuilt %d times", got)
	}
}

func TestResolveWorkbenchDir(t *testing.T) {
	base := t.TempDir()
	if work := ResolveWorkbenchDir(base); work != base {
		t.Fatalf("work=%q want %q", work, base)
	}
}

func TestSettingsDirtyDiffAllFields(t *testing.T) {
	snapshot := defaultSettings()
	cases := []struct {
		name string
		edit func(*AppSettings)
	}{
		{"Version", func(s *AppSettings) { s.Version++ }},
		{"AllowMultipleInstances", func(s *AppSettings) { s.AllowMultipleInstances = true }},
		{"Theme", func(s *AppSettings) { s.Theme = "dark" }},
		{"Accent", func(s *AppSettings) { s.Accent = AccentGreen }},
		{"UIScale", func(s *AppSettings) { s.UIScale = 150 }},
		{"FontRendering", func(s *AppSettings) { s.FontRendering = FontRenderingSharp }},
		{"EditorFont", func(s *AppSettings) { s.EditorFont = "Consolas" }},
		{"EditorFontSize", func(s *AppSettings) { s.EditorFontSize = 16 }},
		{"TabWidth", func(s *AppSettings) { s.TabWidth = 4 }},
		{"ShowLineNumbers", func(s *AppSettings) { s.ShowLineNumbers = false }},
		{"AutoComplete", func(s *AppSettings) { s.AutoComplete = false }},
		{"WordWrap", func(s *AppSettings) { s.WordWrap = true }},
		{"EditorDirectWrite", func(s *AppSettings) { s.EditorDirectWrite = true }},
		{"TimeoutSec", func(s *AppSettings) { s.TimeoutSec = 120 }},
		{"MaxRows", func(s *AppSettings) { s.MaxRows = 1000 }},
		{"ReadOnlyPolicy", func(s *AppSettings) { s.ReadOnlyPolicy = ReadOnlyForceLocked }},
		{"CloseConfirm", func(s *AppSettings) { s.CloseConfirm = false }},
		{"DownloadDir", func(s *AppSettings) { s.DownloadDir = filepath.Join(os.TempDir(), "sftp-reset") }},
		{"ExplorerPage", func(s *AppSettings) { s.ExplorerPage = 100 }},
		{"SSHAutoReconnect", func(s *AppSettings) { s.SSHAutoReconnect = !s.SSHAutoReconnect }},
	}
	if SettingsDirtyDiff(snapshot, snapshot) {
		t.Fatal("fresh snapshot must be clean")
	}
	for _, tc := range cases {
		draft := snapshot
		tc.edit(&draft)
		if !SettingsDirtyDiff(draft, snapshot) {
			t.Fatalf("%s was not detected", tc.name)
		}
	}
}

func TestEditorDirectWriteSettingDefaultToggleAndRoundTrip(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	if defaultSettings().EditorDirectWrite {
		t.Fatal("default EditorDirectWrite must be false (lightweight GDI)")
	}
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings, page: 1}
	surface := testOffscreenSurface(t, 2000)
	d.settingsModalPaint(surface.dc, d.px(940), d.px(667))
	found := false
	for _, hit := range d.settingsDlg.hits {
		if hit.id == "toggle:directwrite" {
			found = true
			if hit.rect.Right > d.settingsDlg.content.Right-d.px(16) {
				t.Fatalf("directwrite toggle intersects scrollbar gutter: %+v", hit.rect)
			}
		}
	}
	if !found {
		t.Fatal("editor page did not register the directwrite toggle")
	}
	d.settingsModalToggle("directwrite")
	if !d.settingsDlg.working.EditorDirectWrite || !d.app.settings.EditorDirectWrite {
		t.Fatal("directwrite toggle did not apply to working/app settings")
	}
	if got := loadSettingsFile(settingsPath()); !got.EditorDirectWrite {
		t.Fatal("directwrite=true did not persist across reload")
	}
	d.settingsModalToggle("directwrite")
	if d.settingsDlg.working.EditorDirectWrite || d.app.settings.EditorDirectWrite ||
		loadSettingsFile(settingsPath()).EditorDirectWrite {
		t.Fatal("directwrite toggle did not round-trip back to false")
	}
}

func TestSFTPDownloadSelectAndReset(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	old := settingsPickFolder
	defer func() { settingsPickFolder = old }()
	picked := filepath.Join(t.TempDir(), "downloads")
	settingsPickFolder = func(owner uintptr, initial string) (string, bool) {
		_ = owner
		return picked, true
	}
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings}
	d.settingsModalPath("download", "path:download:select")
	if d.settingsDlg.working.DownloadDir != picked {
		t.Fatalf("select dir=%q", d.settingsDlg.working.DownloadDir)
	}
	if d.app.settings.DownloadDir != picked || loadSettingsFile(settingsPath()).DownloadDir != picked {
		t.Fatal("selected download directory did not save immediately")
	}
	d.settingsModalPath("download", "path:download:reset")
	if d.settingsDlg.working.DownloadDir != defaultSettings().DownloadDir {
		t.Fatalf("reset dir=%q", d.settingsDlg.working.DownloadDir)
	}
}

func TestResolveEditorPreviewFontSwitches(t *testing.T) {
	for _, font := range []string{"Cascadia Mono", "Consolas", "Courier New"} {
		s := defaultSettings()
		s.EditorFont = font
		face, _ := ResolveEditorPreviewFont(s)
		if face == "" {
			t.Fatalf("%s resolved empty", font)
		}
	}
	s := defaultSettings()
	s.EditorFont = "Definitely-Missing-OpsTool-Font"
	face, fallback := ResolveEditorPreviewFont(s)
	if face == "" || face == s.EditorFont || fallback != s.EditorFont {
		t.Fatalf("missing font face=%q fallback=%q", face, fallback)
	}
}

func TestSettingsSSHPageRegistersReconnectAndPathButtons(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings, page: 3, width: 900, height: 700}
	buf := popupBackBuffer(0, 900, 700)
	if buf == nil {
		t.Skip("no memory DIB")
	}
	defer releasePopupBuffer(0)
	d.settingsModalPaint(buf.mem, 900, 700)
	want := map[string]bool{"toggle:sshreconnect": false, "path:download:select": false, "path:download:reset": false}
	for _, h := range d.settingsDlg.hits {
		if _, ok := want[h.id]; ok {
			want[h.id] = true
		}
	}
	for id, ok := range want {
		if !ok {
			t.Fatalf("missing hit %s", id)
		}
	}
}

func TestSettingsEditorPreviewFontInvalidatesCache(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	t.Cleanup(func() {
		if d.settingsDlg.previewFont != 0 {
			procDeleteObject.Call(d.settingsDlg.previewFont)
		}
	})
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings}
	d.settingsPreviewCodeFont()
	first := d.settingsDlg.previewFontKey
	d.settingsDlg.working.EditorFont = "Courier New"
	d.settingsPreviewCodeFont()
	second := d.settingsDlg.previewFontKey
	if first == second || first == "" || second == "" {
		t.Fatalf("preview font cache did not invalidate: %q / %q", first, second)
	}
}

func TestSSHAutoReconnectMigratesFromV1(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"theme":"light"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadSettingsFile(path); !got.SSHAutoReconnect {
		t.Fatal("v1 settings must migrate SSHAutoReconnect=true")
	}
	if err := os.WriteFile(path, []byte(`{"version":2,"theme":"light","sshAutoReconnect":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadSettingsFile(path); got.SSHAutoReconnect {
		t.Fatal("v2 explicit false must be preserved")
	}
}

func TestSettingsSSHReconnectTogglePersists(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings}
	d.settingsModalToggle("sshreconnect")
	if d.settingsDlg.working.SSHAutoReconnect {
		t.Fatal("SSH reconnect toggle did not switch")
	}
	if got := loadSettingsFile(settingsPath()); got.SSHAutoReconnect {
		t.Fatal("SSH reconnect toggle was not persisted")
	}
}

func TestShadowTwoSizesAndClipping(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, card := range []wapi.RECT{box(150, 160, 130, 90), box(-3, 2, 110, 80)} {
			const w, h = 480, 390
			pixels := make([]uint32, w*h)
			for i := range pixels {
				pixels[i] = 123
			}
			DrawSoftShadow(pixels, w, h, card, 10, 96, dark)
			alpha, sw, sh, pad := settingsShadowBitmap(card.Right-card.Left, card.Bottom-card.Top, 10, 96, dark)
			colors := shadowPalette(dark)
			for i, got := range pixels {
				x, y := int32(i%w), int32(i/w)
				sx, sy := x-card.Left+pad, y-card.Top+pad
				want := colors[0]
				if insideRoundRect(card, x, y, 10) {
					want = 123
				} else if sx >= 0 && sx < sw && sy >= 0 && sy < sh {
					want = colors[alpha[sy*sw+sx]]
				}
				if got != want {
					t.Fatalf("shadow at %d,%d got %x want %x", x, y, got, want)
				}
			}
		}
	}
}

func TestReleaseShadowCacheClearsRetainedBuffers(t *testing.T) {
	card := box(90, 90, 200, 120)
	for _, dark := range []bool{true, false} {
		settingsShadowOverlay(card, 380, 300, 10, 96, dark)
	}
	releaseShadowCache()
	settingsShadowMu.Lock()
	defer settingsShadowMu.Unlock()
	if settingsShadowLastPixels != nil || settingsShadowPreviousPixels != nil || settingsShadowLastKey != (settingsShadowKey{}) || settingsShadowPreviousKey != (settingsShadowKey{}) {
		t.Fatal("shadow cache retained after release")
	}
}
