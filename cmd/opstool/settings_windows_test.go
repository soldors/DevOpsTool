package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	coreexec "opstool/internal/core/exec"
)

func TestSettingsRoundTripAndDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	prefs, err := loadAppPreferences(path)
	if err != nil || prefs != defaultAppPreferences() {
		t.Fatalf("missing file: prefs=%+v err=%v", prefs, err)
	}
	if err := os.WriteFile(path, []byte(`{"theme":"dark","scale":12345,"editorAutoIndent":false,"queryRows":100,"queryTimeout":120,"explorerPage":-1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := loadAppPreferences(path)
	if err != nil || p.Theme != "dark" || p.Scale != 100 || p.EditorAutoIndent || p.QueryRows != 100 || p.QueryTimeout != 120 || p.ExplorerPage != -1 {
		t.Fatalf("invalid defaults or choices: prefs=%+v err=%v", p, err)
	}
	p.EditorWrap = true
	p.ConfirmOnExit = true
	p.SSHDownloadDir = dir
	if err := saveAppPreferences(path, p); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadAppPreferences(path)
	if err != nil || loaded != p {
		t.Fatalf("cold read: %+v, err=%v", loaded, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("settings temp-file residue: %v, err=%v", entries, err)
	}
}

func TestSettingsSaveFailureDoesNotApply(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { d.painter.release() })
	d.prefsPath = filepath.Join(t.TempDir(), "missing-dir", "settings.json")
	p := defaultAppPreferences()
	p.Theme = "dark"
	p.QueryTimeout = 300
	old := d.preferences()
	if err := d.applyPreferences(p); err == nil {
		t.Fatal("expected settings write failure")
	}
	if d.preferences() != old || d.app.theme.dark || d.queryTimeout().Seconds() != 30 {
		t.Fatal("failed save changed live preferences")
	}
}

func TestSettingsNativeWindowFollowsOwnerMonitor(t *testing.T) {
	parent := v22CreateParent(t)
	var monitors []uintptr
	callback := syscall.NewCallback(func(monitor, _, _, _ uintptr) uintptr {
		monitors = append(monitors, monitor)
		return 1
	})
	if ok, _, err := user32.NewProc("EnumDisplayMonitors").Call(0, 0, callback, 0); ok == 0 {
		t.Fatalf("enumerate monitors: %v", err)
	}
	if len(monitors) < 2 {
		t.Skip("requires two displays to verify the owner monitor")
	}
	d, _ := v4TestSession()
	d.hwnd, d.instance = parent, wapi.GetModuleHandleW("")
	t.Cleanup(func() { d.painter.release() })
	t.Cleanup(d.closeSettings)
	for _, monitor := range monitors {
		var info wapi.MONITORINFO
		if !wapi.GetMonitorInfo(monitor, &info) {
			t.Fatal("read monitor work area")
		}
		work := info.RcWork
		width := min(600, work.Right-work.Left)
		height := min(400, work.Bottom-work.Top)
		left := work.Left + (work.Right-work.Left-width)/2
		top := work.Top + (work.Bottom-work.Top-height)/2
		wapi.MoveWindow(parent, left, top, width, height, false)
		if got := wapi.MonitorFromWindow(parent, wapi.MONITOR_DEFAULTTONULL); got != monitor {
			t.Fatalf("fixture could not move the owner to work area %+v", work)
		}
		d.dispatch(act("settings", "", 0))
		var settings wapi.RECT
		if d.settings.hwnd == 0 || !wapi.GetWindowRect(d.settings.hwnd, &settings) {
			t.Fatal("read settings window bounds")
		}
		settingsMonitor := wapi.MonitorFromWindow(d.settings.hwnd, wapi.MONITOR_DEFAULTTONULL)
		t.Logf("owner work area=%+v settings=%+v", work, settings)
		if settingsMonitor != monitor || settings.Left < work.Left || settings.Top < work.Top ||
			settings.Right > work.Right || settings.Bottom > work.Bottom {
			t.Errorf("settings window escaped the owner work area: settings=%+v owner-work=%+v", settings, work)
		}
		d.closeSettings()
	}
}

func TestSettingsNativeWindowSaveCancelAndEditor(t *testing.T) {
	d := d24EditorWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { d.painter.release() })
	t.Cleanup(d.closeSettings)
	d.restorePreferences(t.TempDir(), "")
	s := d.app.currentSession()
	if err := d.ensurePane(s); err != nil {
		t.Fatal(err)
	}
	pane := d.panes[s.id]
	pane.SetText("SELECT 42;")
	pane.SetSelection(0, 6)

	d.dispatch(act("settings", "", 0))
	first := d.settings.hwnd
	if first == 0 || len(d.settings.buttons) < 7 {
		t.Fatal("gear did not open the settings window")
	}
	enabled := user32.NewProc("IsWindowEnabled")
	if res, _, _ := enabled.Call(d.hwnd); res != 0 {
		t.Fatal("settings did not block workbench input")
	}
	click := func(i int) {
		t.Helper()
		s := &d.settings
		if i >= len(s.buttons) {
			t.Fatalf("unknown settings control %d", i)
		}
		r := s.buttons[i].rect
		wapi.SendMessageW(s.hwnd, wapi.WM_LBUTTONUP, 0, packPoint16(wapi.POINT{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}))
		if d.settings.hwnd != 0 {
			wapi.UpdateWindow(d.settings.hwnd)
		}
	}
	click(2) // 编辑器
	if d.settings.section != 1 {
		t.Fatal("editor section navigation failed")
	}
	d.settings.draft.EditorWrap = true
	wapi.SendMessageW(first, wmKeyDown, vkEscape, 0)
	if d.settings.hwnd != 0 || d.preferences().EditorWrap {
		t.Fatal("cancel applied the draft")
	}
	if res, _, _ := enabled.Call(d.hwnd); res == 0 {
		t.Fatal("cancel did not restore workbench input")
	}

	d.openSettings()
	d.settings.draft.Theme = "dark"
	d.settings.draft.Accent = "teal"
	d.settings.draft.EditorSize = 17
	d.settings.draft.EditorWrap = true
	d.settings.draft.EditorAutoIndent = false
	d.settings.draft.QueryRows = 500
	d.settings.draft.QueryTimeout = 120
	d.settings.draft.ExplorerPage = 200
	d.settings.draft.Density = "compact"
	d.settings.draft.Scale = 110
	click(len(d.settings.buttons) - 1)
	if d.settings.hwnd != 0 || !d.app.theme.dark || d.app.theme.color != themeWithAccent(true, "teal").color {
		t.Fatal("theme was not applied by Save")
	}
	if d.queryTimeout().Seconds() != 120 || d.explorerPageLimit != 200 || d.dpi != 106 || d.preferenceRowHeight(tableRowHeight) != 33 {
		t.Fatal("query and layout preferences did not take effect")
	}
	const sciGetWrapMode = 2269
	if wrap := wapi.SendMessageW(pane.Hwnd(), sciGetWrapMode, 0, 0); wrap != 1 {
		t.Fatalf("native editor wrap=%d", wrap)
	}
	if anchor, caret := pane.SelectionEndpoints(); anchor != 0 || caret != 6 || pane.GetText() != "SELECT 42;" {
		t.Fatal("applying preferences changed the document or selection")
	}
	timeoutVisible := false
	for _, item := range d.toolPopupItems("timeout") {
		if item.value == "120" && item.checked {
			timeoutVisible = true
		}
	}
	if !timeoutVisible {
		t.Fatal("custom timeout was not reflected in the SQL toolbar")
	}
	read, err := loadAppPreferences(d.prefsPath)
	if err != nil || read != d.preferences() || read.QueryRows != 500 {
		t.Fatalf("saved prefs: %+v err=%v", read, err)
	}
}

type settingsQueryProbe struct {
	d24RecordingQueryAdapter
	observed chan struct {
		rowLimit int
		timeout  time.Duration
	}
}

func (p settingsQueryProbe) RunQuery(ctx context.Context, _ core.Target, _ core.Secrets, _ string, limit int) (*core.ResultSnapshot, error) {
	deadline, _ := ctx.Deadline()
	p.observed <- struct {
		rowLimit int
		timeout  time.Duration
	}{limit, time.Until(deadline)}
	return &core.ResultSnapshot{}, nil
}

func TestSettingsQueryReadsSavedLimits(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { d.painter.release() })
	dir := t.TempDir()
	p := defaultAppPreferences()
	p.QueryRows, p.QueryTimeout = 100, 120
	if err := saveAppPreferences(filepath.Join(dir, "settings.json"), p); err != nil {
		t.Fatal(err)
	}
	d.restorePreferences(dir, "")
	store, err := assets.Open(filepath.Join(dir, "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	asset := assets.Record{ID: "query-settings", Name: "query settings", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, CredentialRef: "fixture"}
	if err := store.Save(asset); err != nil {
		t.Fatal(err)
	}
	probe := settingsQueryProbe{observed: make(chan struct {
		rowLimit int
		timeout  time.Duration
	}, 1)}
	queries := coreexec.NewService(core.NewDispatcher(), probe)
	t.Cleanup(queries.Close)
	queries.RegisterRunner(core.DriverPostgres, probe)
	d.live = &liveWorkbench{ctx: context.Background(), assets: store, queries: queries}
	s.assetID, s.text = string(asset.ID), "SELECT 42"
	d.runCurrent()
	select {
	case got := <-probe.observed:
		if got.rowLimit != 100 || got.timeout < 110*time.Second || got.timeout > 120*time.Second {
			t.Fatalf("query did not use the saved settings: %+v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("query was not submitted: %s", d.app.toast)
	}
}

func TestSettingsTerminalUsesSelectedFontAndTones(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { d.painter.release() })
	t.Cleanup(d.releaseSSHPreferenceFont)
	p := defaultAppPreferences()
	p.SSHFont, p.SSHSize = "Courier New", 17
	if err := d.applyPreferences(p); err != nil {
		t.Fatal(err)
	}
	expected := pickAvailable([]string{"Courier New", "Consolas"})
	if got := actualFaceName(d.sshTerminalFont()); !strings.EqualFold(got, expected) {
		t.Fatalf("SSH terminal used %q, wanted %q", got, expected)
	}
	line := sshLine{value: "ERROR: example"}
	if sshTerminalLineColor(lightTheme, line, true) != lightTheme.Danger ||
		sshTerminalLineColor(lightTheme, line, false) != lightTheme.Text {
		t.Fatal("SSH output highlighting did not follow the preference")
	}
}

func TestSettingsExitConfirmation(t *testing.T) {
	d := d24EditorWindow(t)
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(func() { d.painter.release() })
	t.Cleanup(d.closeConfirm)
	d.instance, d.ready = wapi.GetModuleHandleW(""), true
	d.prefs = defaultAppPreferences()
	d.prefs.ConfirmOnExit = true
	old := nativeUI
	nativeUI = d
	defer func() { nativeUI = old }()
	nativeWindowProc(d.hwnd, wmClose, 0, 0)
	if !d.confirm.open || d.confirm.kind != 2 || !wapi.IsWindow(d.hwnd) {
		t.Fatal("clean-workbench exit did not wait for confirmation")
	}
}

func TestSettingsWindowPreview(t *testing.T) {
	out := os.Getenv("OPSTOOL_SETTINGS_SHOT")
	if out == "" {
		t.Skip("set OPSTOOL_SETTINGS_SHOT to capture an offscreen preview")
	}
	d, _ := v4TestSession()
	t.Cleanup(func() { d.painter.release() })
	const width, height = 780, 578
	prefs := defaultAppPreferences()
	d.settings = settingsWindow{width: width, height: height, draft: prefs, focus: -1, hover: -1}
	surface, pixels, ok := newIconBitmap(0, width)
	if !ok {
		t.Fatal("create settings preview bitmap")
	}
	defer surface.release()
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	d.paintSettings(surface.dc)
	flushIconGDI.Call()
	saveDIBImage(t, filepath.Join(out, "settings-appearance.png"), pixels, width, width, height)
	d.settings.section = 3
	d.app.theme = themeWithAccent(true, "teal")
	d.painter.theme = d.app.theme
	d.paintSettings(surface.dc)
	flushIconGDI.Call()
	saveDIBImage(t, filepath.Join(out, "settings-ssh.png"), pixels, width, width, height)
}
