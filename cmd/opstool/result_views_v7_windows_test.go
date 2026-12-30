package main

import "testing"

func TestV7ChartAndPlanHelpers(t *testing.T) {
	avg, p95 := chartStats([]int64{10, 20, 30, 40, 500})
	if avg != 120 || p95 != 500 {
		t.Fatalf("stats avg=%d p95=%d", avg, p95)
	}
	if from, _ := chartBarColors(50, false); from != rgb(0x4A, 0xDE, 0x80) {
		t.Fatalf("fast bar color=%06X", from)
	}
	if from, _ := chartBarColors(200, false); from != rgb(0xFB, 0xBF, 0x24) {
		t.Fatalf("warn bar color=%06X", from)
	}
	if from, _ := chartBarColors(900, false); from != rgb(0xF8, 0x71, 0x71) {
		t.Fatalf("slow bar color=%06X", from)
	}
	if sql := explainSQLFor(&asset{driver: "mssql"}, "select 1;"); sql[:3] != "SET" {
		t.Fatalf("mssql explain=%q", sql)
	}
	if sql := explainSQLFor(&asset{driver: "postgres"}, "select 1"); sql[:7] != "EXPLAIN" {
		t.Fatalf("pg explain=%q", sql)
	}
	if sql := explainSQLFor(&asset{driver: "oracle"}, "select 1"); sql[:7] != "EXPLAIN" {
		t.Fatalf("oracle explain=%q", sql)
	}
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	pal := d.ws()
	if color, bold := planLineColor("  ->  Nested Loop Join", pal); !bold || color != rgb(0x7C, 0x3A, 0xED) {
		t.Fatalf("operator color=%06X bold=%v", color, bold)
	}
	if color, bold := planLineColor("Planning Time: 0.5 ms", pal); bold || color != pal.Text3 {
		t.Fatalf("stat color=%06X", color)
	}
	recordQueryDuration(s, 42)
	if len(s.durations) != 1 || s.durations[0] != 42 {
		t.Fatalf("duration not recorded: %+v", s.durations)
	}
}
