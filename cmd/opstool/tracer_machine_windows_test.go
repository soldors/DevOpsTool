package main

import (
	"opstool/internal/adapters/tracer"
	"testing"
)

func TestOracleMachineFilters(t *testing.T) {
	m := oracleMachine{host: "PC-1", ips: []string{"192.0.2.12", "2001:db8::1"}}
	f := tracer.FilterSpec{AppName: "his6", ClientHost: "PC-1", ClientIP: "192.0.2.12"}
	s := tracerSession{machine: &m, ring: tracer.NewRing(20)}
	for _, tc := range []struct {
		host, ip     string
		local, match bool
	}{
		{"PC-1", "", true, true}, {"DOMAIN\\pc-1", "", true, true}, {"pc-1.example.org", "", true, true},
		{"PC-10", "", false, false}, {"", "", false, false}, {"PC-1", "192.0.2.99", false, false},
		{"192.0.2.12", "", true, true}, {"2001:db8::1", "", true, false},
	} {
		ev := tracer.TraceEvent{Engine: tracer.EngineOracle, ClientHost: tc.host, ClientIP: tc.ip, Module: "HIS6.exe"}
		got := m.viewMatches(f, ev)
		if m.matches(ev) != tc.local || got != tc.match {
			t.Errorf("%+v => %v %v", tc, m.matches(ev), got)
		}
		s.appendScopedTraceBatch([]tracer.TraceEvent{ev}, localOraclePolicy{})
	}
	if s.ring.Len() != 5 || s.ring.Snapshot()[0].ClientIP != "" {
		t.Fatal("unexpected scope or synthesized IP")
	}
	ev := tracer.TraceEvent{Engine: tracer.EngineOracle, Module: "HIS6.exe"}
	if !tracerViewMatches(tracer.FilterSpec{AppName: "His6"}, ev) || m.viewMatches(f, ev) {
		t.Fatal("module alone cannot prove local origin")
	}
	ev.Engine = tracer.EngineMSSQL
	if tracerViewMatches(tracer.FilterSpec{AppName: "His6"}, ev) {
		t.Fatal("changed SQL Server filter")
	}
}
func TestOracleMachineOpen(t *testing.T) {
	d := tracerTestWindow(t)
	st := &d.app.tracer
	src := d.tracerOpenTab("or1", tracer.FilterSpec{ClientHost: "wrong", ClientIP: "192.0.2.42", AppName: "test"}, false)
	src.ring.Append(tracer.TraceEvent{ID: "existing"})
	d.tracerDispatch(act("tracer-oracle-machine", "", 0))
	s := st.activeSession()
	if s == src || s.mode != tracer.ModeSessionV || s.machine == nil || src.ring.Len() != 1 || src.mode != tracer.ModeSQLV {
		t.Fatal("source tab overwritten")
	}
	if st.filter.ClientHost != "" || st.filter.ClientIP != "" || st.filter.AppName != "test" {
		t.Fatal(st.filter)
	}
	d.tracerDispatch(act("tracer-mode-set", string(tracer.ModeSQLV), 0))
	if s.mode != tracer.ModeSessionV {
		t.Fatal("local tab changed to aggregate mode")
	}
	st.active = 0
	d.tracerDispatch(act("tracer-oracle-machine", "", 0))
	if len(st.sessions) != 2 || st.activeSession() != s {
		t.Fatal("duplicate local tab")
	}
}

func TestOracleHostFilterModeIsolation(t *testing.T) {
	d := tracerTestWindow(t)
	st := &d.app.tracer
	s := d.tracerOpenTab("or1", tracer.FilterSpec{}, false)
	ev := tracer.TraceEvent{Engine: tracer.EngineOracle, ClientHost: "WORKGROUP\\WIN-V0JV7MEKRD3", OracleSample: "增量", ID: "old"}
	s.ring.Append(ev)
	d.tracerDispatch(act("tracer-mode-set", string(tracer.ModeSessionV), 0))
	if s.mode != tracer.ModeSessionV || len(d.tracerVisibleEvents()) != 0 {
		t.Fatal("aggregate events leaked into session view")
	}
	st.machine = oracleMachine{host: "win-v0jv7mekrd3"}
	st.filter.ClientHost = st.machine.host
	ev.OracleSample = "会话采样"
	ev.ID = "active"
	s.ring.Append(ev)
	ev.ClientHost = "WIN-V0JV7MEKRD30"
	s.ring.Append(ev)
	if events := d.tracerVisibleEvents(); len(events) != 1 || events[0].ID != "active" {
		t.Fatal(events)
	}
	d.tracerDispatch(act("tracer-mode-set", string(tracer.ModeSQLV), 0))
	if events := d.tracerVisibleEvents(); len(events) != 1 || events[0].ID != "old" {
		t.Fatal(events)
	}
}
