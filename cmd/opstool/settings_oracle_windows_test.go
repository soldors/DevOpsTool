package main

import (
	"opstool/internal/adapters/tracer"
	"path/filepath"
	"testing"
)

func TestSettingsOraclePolicy(t *testing.T) {
	cfg := defaultSettings()
	cfg.LocalOracle = localOraclePolicy{Mode: "include", Programs: "C:\\Apps\\A.exe；a.EXE\nB.exe,*.exe"}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := saveSettingsFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	got := loadSettingsFile(path)
	p := got.LocalOracle
	if p.Programs != "A.exe\nB.exe" || !p.allows("a.EXE") || p.allows("AB.exe") || p.allows("") {
		t.Fatal(p)
	}
	if !SettingsDirtyDiff(got, defaultSettings()) || defaultSettingsForPage(5, got).LocalOracle != defaultSettings().LocalOracle {
		t.Fatal("settings reset")
	}
	s := &tracerSession{machine: &oracleMachine{host: "pc"}, ring: tracer.NewRing(8)}
	events := []tracer.TraceEvent{{ClientHost: "pc", AppName: "A.EXE"}, {ClientHost: "pc", AppName: "other.exe"}, {ClientHost: "remote", AppName: "a.exe"}}
	s.appendScopedTraceBatch(events, p)
	if s.ring.Len() != 1 {
		t.Fatal("include before storage")
	}
	p.Mode = "exclude"
	if p.allows("a.exe") || !p.allows("other.exe") {
		t.Fatal("exclude")
	}
	s.appendScopedTraceBatch(events, p)
	if s.ring.Len() != 2 {
		t.Fatal("exclude before storage")
	}
	p.Disabled = true
	s.appendScopedTraceBatch(events, p)
	if s.ring.Len() != 2 {
		t.Fatal("disabled")
	}
}
func TestSettingsOracleLiveStop(t *testing.T) {
	d := tracerTestWindow(t)
	st := &d.app.tracer
	d.openLocalOracle()
	self := st.activeSession()
	normal := d.tracerOpenTab("or1", tracer.FilterSpec{}, false)
	normal.status = tracerRecording
	scoped := d.tracerOpenTab("or1", tracer.FilterSpec{}, false)
	scoped.machine = &oracleMachine{host: "pc"}
	scoped.client = ociClient{name: "app.exe", pid: 42}
	scoped.status = tracerPaused
	st.engineFilter = "local"
	st.oci.rows = []ociClient{scoped.client}
	d.app.settings.LocalOracle = localOraclePolicy{Mode: "include", Programs: "app.exe"}
	d.applyLocalOraclePolicy(d.app.settings.LocalOracle)
	if self.status != tracerStopped || scoped.status != tracerPaused {
		t.Fatal("include scope")
	}
	d.app.settings.LocalOracle.Disabled = true
	d.applyLocalOraclePolicy(d.app.settings.LocalOracle)
	d.tracerStart(self)
	d.tracerStart(scoped)
	d.openLocalOracle()
	if len(st.sessions) != 3 || normal.status != tracerRecording || scoped.status != tracerStopped || self.status != tracerStopped || st.engineFilter != "" {
		t.Fatal("stop and restart guards")
	}
	d.hits.reset()
	d.paintTracerSidebar(0, box(0, 0, 268, 680))
	if h := tracerHits(d); h["tracer-oci"] != 0 || h["tracer-client"] != 0 || h["tracer-engine-filter"] != 3 {
		t.Fatal(h)
	}
}
