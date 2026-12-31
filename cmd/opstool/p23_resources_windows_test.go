package main

import (
	"runtime"
	"testing"
)

// Only the optional instrumentation overlay calls this hook. Register first
// so the exit sample runs after the fixture's own Cleanup handlers.
var p23Boundaries *p17Diag

func p23Trace(t *testing.T) {
	d := p23Boundaries
	if d == nil {
		return
	}
	name := t.Name()
	d.record("enter:"+name, 0)
	t.Cleanup(func() { d.record("leave:"+name, 0) })
}

// Repeat the actual fixtures. A test that only creates and releases a new
// painter would miss a defer capturing the painter from before the DPI change.
func TestP23FixtureResources(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	oldDPI := gDPI
	defer func() { gDPI = oldDPI }()
	cycle := func() {
		TestD51FontAndIconAnchors(t)
		TestD24FontFallbackNonZero(t)
		TestWMDPIChangedUsesMessageDPI(t)
		TestLocalOracleRunLifecycle(t)
		TestN08G227WaitFailCancelDistinction(t)
		d := uiGateWindow(96, false)
		d.app.settings = defaultSettings()
		d.settingsDlg.working = d.app.settings
		d.modalSQLPreviewFont()
		if d.settingsPreviewCodeFont() == 0 || d.settingsDlg.previewFont == 0 {
			p17ReleaseWindowGDI(d)
			t.Fatal("missing settings preview font")
		}
		p17ReleaseWindowGDI(d)
		if d.settingsDlg.previewFont != 0 || d.modal.previewFont != 0 {
			t.Fatal("preview font retained")
		}
	}
	for range 4 {
		cycle()
	}
	b := p17TakeSample("warm", 0)
	peak := b.GDI
	for range 30 {
		cycle()
		peak = max(peak, gdiHandleCount())
	}
	a := p17TakeSample("end", 30)
	t.Logf("pid=%d GDI %d->%d peak=%d USER %d->%d private=%d->%d heap=%d->%d goroutines=%d->%d", a.PID, b.GDI, a.GDI, peak, b.USER, a.USER, b.PrivateBytes, a.PrivateBytes, b.HeapAlloc, a.HeapAlloc, b.Goroutines, a.Goroutines)
	if a.GDI > b.GDI || a.USER > b.USER {
		t.Fatal("fixture growth")
	}
}
