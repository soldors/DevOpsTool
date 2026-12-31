package main

import (
	"os"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func TestSettingsAppearanceClickPersistsAcrossCloseAndReload(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.painter.theme = d.app.theme
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings}
	d.settingsModalSegment(settingsHit{id: "seg:theme:dark"})
	d.settingsModalSegment(settingsHit{id: "seg:accent:green"})
	d.settingsModalSegment(settingsHit{id: "seg:scale:150"})
	if !d.app.theme.dark || d.app.theme.accent != AccentGreen || d.dpi == 96 {
		t.Fatalf("settings have not taken effect: theme=%+v dpi=%d", d.app.theme, d.dpi)
	}
	d.settingsModalEscape()
	if d.settingsDlg.open {
		t.Fatal("Esc did not close the settings")
	}
	got := loadSettingsFile(settingsPath())
	if got != d.app.settings || got.Theme != "dark" || got.Accent != AccentGreen || got.UIScale != 150 {
		t.Fatalf("closing or reloading lost settings: %+v", got)
	}
}

func TestSettingsWriteFailureKeepsAppliedAndPersistedValues(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	initial := defaultSettings()
	d.app.settings = initial
	d.settingsDlg = settingsModalState{open: true, working: initial}
	if err := saveSettingsFile(settingsPath(), initial); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(settingsPath())
	if err != nil {
		t.Fatal(err)
	}
	persist := settingsPersist
	settingsPersist = func(string, AppSettings) error { return os.ErrPermission }
	t.Cleanup(func() { settingsPersist = persist })
	d.settingsModalToggle("linenumbers")
	after, err := os.ReadFile(settingsPath())
	if err != nil || string(after) != string(before) || d.app.settings != initial || d.settingsDlg.working != initial ||
		!d.settingsDlg.open || d.settingsDlg.toast != "保存设置失败" {
		t.Fatalf("failed write changed state: %v, %+v", err, d.settingsDlg)
	}
}

func TestAccentScalesAreCompleteAndConsumed(t *testing.T) {
	for _, mode := range []AccentMode{AccentIndigo, AccentBlue, AccentGreen} {
		for _, dark := range []bool{false, true} {
			th := newThemeAccent(dark, mode)
			c := th.color
			if c.Accent == 0 || c.AccentHover == 0 || c.AccentPressed == 0 || c.AccentSoft == 0 ||
				c.AccentText == 0 || c.AccentOnFill != 0xFFFFFF {
				t.Fatalf("mode=%s dark=%v incomplete scale: %+v", mode, dark, c)
			}
			if c.Selected != c.AccentSoft || th.accent != mode {
				t.Fatalf("mode=%s dark=%v aliases mismatch", mode, dark)
			}
			if !dark && c.Primary != c.Accent {
				t.Fatalf("mode=%s light primary alias mismatch", mode)
			}
			if dark && c.Primary == c.Accent {
				t.Fatalf("mode=%s dark primary must stay token-distinct", mode)
			}
			d, _ := v4TestSession()
			t.Cleanup(d.painter.release)
			d.app.settings.Accent = mode
			d.app.theme = th
			d.painter.theme = th
			if got := d.ws().Accent; got != c.Accent {
				t.Fatalf("workspace accent=%06X want %06X", got, c.Accent)
			}
			if got := d.v4Panel().Accent; got != c.Accent {
				t.Fatalf("explorer accent=%06X want %06X", got, c.Accent)
			}
		}
	}
}

func TestSettingsToggleSegmentAndNavMapping(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.app.settings = defaultSettings()
	d.settingsDlg = settingsModalState{open: true, working: d.app.settings}
	d.settingsModalToggle("linenumbers")
	if d.settingsDlg.working.ShowLineNumbers {
		t.Fatal("line numbers toggle did not change")
	}
	d.settingsModalSegment(settingsHit{id: "seg:timeout:60"})
	if d.settingsDlg.working.TimeoutSec != 60 {
		t.Fatalf("timeout=%d", d.settingsDlg.working.TimeoutSec)
	}
	d.settingsModalSegment(settingsHit{id: "seg:maxrows:1000"})
	if d.settingsDlg.working.MaxRows != 1000 {
		t.Fatalf("maxRows=%d", d.settingsDlg.working.MaxRows)
	}
	pages := map[string]int{"nav:appearance": 0, "nav:editor": 1, "nav:query": 2, "nav:ssh": 3, "nav:general": 4, "nav:oracle": 5}
	for id, want := range pages {
		if got := settingsPageFromID(id); got != want {
			t.Fatalf("%s => %d want %d", id, got, want)
		}
	}
	if got := settingsPageFromID("nav:unknown"); got != -1 {
		t.Fatalf("unknown nav => %d", got)
	}
}

func TestSettingsReadOnlyProtectionSwitch(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	s.assetID = "ro"
	d.app.assets = []asset{{id: "ro", name: "ro", driver: "PostgreSQL", readOnly: true}}
	initial := defaultSettings()
	d.app.settings = initial
	openQuerySettings := func() {
		d.settingsDlg = settingsModalState{open: true, page: 2, working: initial}
	}
	openQuerySettings()

	surface, _, ok := newIconBitmap(0, 900)
	if !ok {
		t.Fatal("could not create settings surface")
	}
	defer surface.release()
	d.settingsModalPaint(surface.dc, 900, 700)
	var off settingsHit
	for _, hit := range d.settingsDlg.hits {
		if hit.id == "seg:readonly:off" {
			off = hit
			break
		}
	}
	if off.id == "" {
		t.Fatal("关闭保护 button is missing")
	}
	d.settingsModalClick((off.rect.Left+off.rect.Right)/2, (off.rect.Top+off.rect.Bottom)/2)
	if d.settingsDlg.working.ReadOnlyPolicy != ReadOnlyProtectionOff ||
		d.readOnlyPolicyForSession(s) != PolicyWritable {
		t.Fatal("selection should change the effective policy immediately")
	}
	d.closeSettings()
	if loadSettingsFile(settingsPath()).ReadOnlyPolicy != ReadOnlyProtectionOff {
		t.Fatal("disabled protection was not saved")
	}
	d.settingsDlg = settingsModalState{open: true, page: 2, working: d.app.settings}

	if !d.allowWriteSQL(s, "DELETE FROM t", "postgres") ||
		d.batchStatementBlocked(s, 1, "DELETE FROM t", "postgres") ||
		d.executionTargetReadOnly(s, true) {
		t.Fatal("disabled protection should allow writes on an existing connection")
	}
	if !d.app.assets[0].readOnly {
		t.Fatal("app setting must preserve the stored connection default")
	}

	d.settingsModalSegment(settingsHit{id: "seg:readonly:readonly"})
	if !d.batchStatementBlocked(s, 1, "DELETE FROM t", "postgres") {
		t.Fatal("re-enabling protection must restore the connection's read-only default")
	}
	d.settingsModalSegment(settingsHit{id: "seg:readonly:locked"})
	if d.readOnlyPolicyForSession(s) != PolicyLockedReadOnly {
		t.Fatal("force-locked setting must still lock existing connections")
	}
}

func TestSettingsReadOnlySwitchRequiresConfigPath(t *testing.T) {
	t.Setenv("AppData", "")
	d, tab := v4TestSession()
	t.Cleanup(d.painter.release)
	initial := defaultSettings()
	d.app.settings = initial
	d.settingsDlg = settingsModalState{open: true, page: 2, working: initial}
	d.settingsModalSegment(settingsHit{id: "seg:readonly:off"})
	if d.settingsDlg.toast != "保存设置失败" || d.readOnlyPolicyForSession(tab) != PolicyDefaultReadOnly {
		t.Fatal("unavailable settings path should leave protection enabled and report the save failure")
	}
}

func TestSettingsToggleHitAndPagePaint(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	s := defaultSettings()
	d.app.settings = s
	d.settingsDlg = settingsModalState{open: true, working: s, page: 1, width: 900, height: 700}
	buf := popupBackBuffer(0, 900, 700)
	if buf == nil {
		t.Skip("no memory DIB")
	}
	defer releasePopupBuffer(0)
	defer func() {
		if d.settingsDlg.previewFont != 0 {
			procDeleteObject.Call(d.settingsDlg.previewFont)
		}
	}()
	d.settingsModalPaint(buf.mem, 900, 700)
	var toggle settingsHit
	for _, h := range d.settingsDlg.hits {
		if h.id == "toggle:linenumbers" {
			toggle = h
		}
	}
	if toggle.id == "" {
		t.Fatal("line numbers toggle not registered")
	}
	d.settingsModalClick((toggle.rect.Left+toggle.rect.Right)/2, (toggle.rect.Top+toggle.rect.Bottom)/2)
	if d.settingsDlg.working.ShowLineNumbers {
		t.Fatal("toggle hit did not change state")
	}
	d.settingsDlg.page = 4
	d.settingsModalPaint(buf.mem, 900, 700)
	navs := 0
	for _, h := range d.settingsDlg.hits {
		if h.kind == "nav" {
			navs++
		}
	}
	if navs != 6 {
		t.Fatalf("nav hits=%d", navs)
	}
}

func TestEmptyNewQueryButtonUsesActiveAccent(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.app.theme = newThemeAccent(false, AccentGreen)
	d.painter.theme = d.app.theme
	d.app.sessions, d.app.active = nil, -1
	w, h := int32(620), int32(520)
	surface, pixels, ok := newIconBitmap(0, max(w, h))
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintSQLEmpty(surface.dc, wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	var button action
	var buttonRect wapi.RECT
	for _, r := range d.hits.regions {
		if r.action.kind == "empty-new-query" {
			button, buttonRect = r.action, r.rect
		}
	}
	if button.kind == "" {
		t.Fatal("empty new-query hit missing")
	}
	cx, cy := buttonRect.Left+6, buttonRect.Top+6
	v := pixels[cy*max(w, h)+cx]
	r, g, b := int(v>>16&0xFF), int(v>>8&0xFF), int(v&0xFF)
	if !(g > r+20 && g > b+10) {
		t.Fatalf("empty button not green: %06X", v&0xFFFFFF)
	}
}

func TestToastLightUsesLightSurfaceAndShortDuration(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.app.theme = newTheme(false)
	d.painter.theme = d.app.theme
	d.app.toast, d.app.toastAt = "设置已应用", time.Now()
	if d.app.toastVisible(time.Now().Add(2 * time.Second)) {
		t.Fatal("toast duration is not 1.8~2.0s")
	}
	w, h := int32(800), int32(600)
	surface, pixels, ok := newIconBitmap(0, max(w, h))
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	d.layout = layout{client: wapi.RECT{Right: w, Bottom: h}, statusBar: wapi.RECT{Top: h - 28, Bottom: h}}
	d.paintToast(surface.dc, d.layout)
	tw, _ := textSize(surface.dc, d.painter.table, d.app.toast)
	bw := tw + d.px(14)*2 + d.px(20) + d.px(8)
	if bw > w-d.px(40) {
		bw = w - d.px(40)
	}
	left := (w - bw) / 2
	top := (h - 28) - d.px(36) - d.px(22)
	v := pixels[(top+d.px(6))*max(w, h)+left+d.px(6)]
	if v&0xFFFFFF != 0xFFFFFF {
		t.Fatalf("light toast surface=%06X want FFFFFF", v&0xFFFFFF)
	}
}

func TestNewConnectionReadOnlyPolicy(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	for _, tc := range []struct {
		policy ReadOnlyPolicy
		ro     bool
		locked bool
	}{
		{ReadOnlyDefaultWritable, false, false},
		{ReadOnlyDefaultReadOnly, true, false},
		{ReadOnlyForceLocked, true, true},
	} {
		d.app.settings.ReadOnlyPolicy = tc.policy
		c := newConnDialog()
		d.applyNewConnectionPolicy(c)
		if c.readOnly != tc.ro || c.readOnlyLocked != tc.locked {
			t.Fatalf("policy=%s ro=%v locked=%v", tc.policy, c.readOnly, c.readOnlyLocked)
		}
	}
}

func TestSettingsFileRoundTrip(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	s := defaultSettings()
	s.Theme, s.Accent, s.TimeoutSec, s.MaxRows, s.TabWidth = "dark", AccentGreen, 120, 10000, 4
	s.ShowLineNumbers, s.AutoComplete, s.WordWrap = false, false, true
	if err := saveSettingsFile(settingsPath(), s); err != nil {
		t.Fatal(err)
	}
	got := loadSettingsFile(settingsPath())
	if got != s {
		t.Fatalf("roundtrip mismatch:\n got=%+v\nwant=%+v", got, s)
	}
}

func TestSettingsBackdropAndCardAlpha(t *testing.T) {
	w, h := int32(200), int32(200)
	buf := popupBackBuffer(0, w, h)
	if buf == nil {
		t.Skip("no memory DIB")
	}
	defer releasePopupBuffer(0)
	card := wapi.RECT{Left: 40, Top: 40, Right: 160, Bottom: 160}
	applySettingsAlpha(buf, card, false, w, h)
	px := popupPixels(buf)
	if a := px[0] >> 24; a != 56 {
		t.Fatalf("light backdrop alpha=%d", a)
	}
	if a := px[100*w+100] >> 24; a != 255 {
		t.Fatalf("card alpha=%d", a)
	}
	applySettingsAlpha(buf, card, true, w, h)
	if a := px[0] >> 24; a != 128 {
		t.Fatalf("dark backdrop alpha=%d", a)
	}
}

func TestSettingsResetPageTwoStep(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	s := defaultSettings()
	s.Theme = "dark"
	s.Accent = AccentGreen
	d.app.settings = s
	d.painter.theme = d.app.theme
	d.settingsDlg = settingsModalState{open: true, working: s, page: 0}
	d.settingsModalResetPage()
	if !d.settingsDlg.resetArmed {
		t.Fatal("first reset click was not armed")
	}
	d.settingsModalResetPage()
	if d.settingsDlg.working.Theme != "light" || d.settingsDlg.working.Accent != AccentIndigo {
		t.Fatalf("page reset did not restore defaults: %+v", d.settingsDlg.working)
	}
}

func TestSettingsFormattingAndFontFallback(t *testing.T) {
	if got := formatTimeoutSeconds(30); got != "30s" {
		t.Fatalf("timeout label=%q", got)
	}
	if got := formatMaxRows(0); got != "不限" {
		t.Fatalf("max rows 0=%q", got)
	}
	if got := formatMaxRows(1000); got != "1,000 行" {
		t.Fatalf("max rows 1000=%q", got)
	}
	s := defaultSettings()
	s.EditorFont = "DefinitelyNotInstalled-OpsTool-Font"
	if got := fontFallbackLabel(s); got == "" || got == s.EditorFont {
		t.Fatalf("fallback=%q", got)
	}
}

func TestSettingsPageSpacingAndScroll(t *testing.T) {
	surface := testOffscreenSurface(t, 2000)
	for _, dpi := range []int32{96, 120, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			s := &d.settingsDlg
			s.open = true
			s.working = defaultSettings()
			for page := 0; page < 6; page++ {
				s.page = page
				s.scroll = 0
				paint := func() { d.settingsModalPaint(surface.dc, d.px(940), d.px(667)) }
				paint()
				var prev settingsHit
				for _, hit := range s.hits {
					switch hit.kind {
					case "seg", "choice", "font", "toggle", "path":
					default:
						continue
					}
					if hit.rect.Right > s.content.Right-d.px(16) {
						t.Fatalf("page %d: %s in scrollbar gutter", page, hit.id)
					}
					if prev.id != "" && hit.rect.Top != prev.rect.Top && hit.rect.Top-prev.rect.Bottom < d.px(16) {
						t.Fatalf("page %d dpi %d: crowded %s and %s", page, dpi, prev.id, hit.id)
					}
					prev = hit
				}
				if prev.id == "" {
					t.Fatalf("no settings on page %d", page)
				}
				s.scroll = 1 << 20
				paint()
				if s.scroll != int32(s.scrollbar.MaxPos) {
					t.Fatalf("page %d: scroll mismatch", page)
				}
				found := false
				for _, hit := range s.hits {
					if hit.id == prev.id {
						found = hit.rect.Top >= s.content.Top && hit.rect.Bottom <= s.content.Bottom && d.settingsModalHitAt(hit.rect.Left+1, hit.rect.Top+1).id == hit.id
					}
				}
				if !found {
					t.Fatalf("page %d: inaccessible %s", page, prev.id)
				}
			}
			p17ReleaseWindowGDI(d)
		}
	}
}
