package main

import (
	"opstool/internal/adapters/tracer"
	"strings"
	"testing"
)

func TestOracleMetadataFilterTemplates(t *testing.T) {
	templates := builtinTracerTemplates()
	proc, lock := templates[2].Filter, templates[3].Filter
	ev := tracer.TraceEvent{Engine: tracer.EngineOracle, Kind: tracer.KindSQL, SQL: "select 1 from dual", ClientPID: 3348}
	if tracerViewMatches(proc, ev) || tracerViewMatches(lock, ev) {
		t.Fatal("unfiltered templates")
	}
	if !tracerViewMatches(tracer.FilterSpec{SQLID: "3348"}, ev) || tracerViewMatches(tracer.FilterSpec{SQLID: "3349"}, ev) {
		t.Fatal("wrong PID")
	}
	ev.SQL = " /* test */ begin demo.run(:id); end;"
	if !tracerViewMatches(proc, ev) || tracer.OracleCommand(ev) != "PL/SQL" {
		t.Fatal(ev)
	}
	ev.SQL = "select 1 from dual"
	ev.Raw = map[string]string{"ENTRY": "123", "ENTRY_NAME": "DEMO.RUN", "LINE": "5", "PLAN": "42", "PREV_PLAN": "41", "IO_US": "1250"}
	if !tracerViewMatches(proc, ev) || !tracerViewMatches(tracer.FilterSpec{Keyword: "demo.run"}, ev) {
		t.Fatal("procedure association lost")
	}
	lines := strings.Join(oracleContextLines(ev), " ")
	if !strings.Contains(lines, "DEMO.RUN") || !strings.Contains(lines, "已变化") {
		t.Fatal(lines)
	}
	ev.Kind = tracer.KindLock
	if !tracerViewMatches(lock, ev) {
		t.Fatal("missing lock")
	}
}
