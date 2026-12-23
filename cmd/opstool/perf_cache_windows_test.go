package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
)

func BenchmarkVisibleRowOrderCached(b *testing.B) {
	r := &resultSnapshot{columns: make([]column, 15), rows: make([]cellRow, 3600)}
	for i := range r.columns {
		r.columns[i] = column{key: fmt.Sprint(i), typ: colText}
	}
	for i := range r.rows {
		row := cellRow{}
		for _, c := range r.columns {
			row[c.key] = "VALUE"
		}
		row["0"] = fmt.Sprintf("%04d", i*37%3600)
		if i%3 != 0 {
			row["14"] = "MATCH"
		}
		r.rows[i] = row
	}
	v := viewState{filter: "MATCH", sortKey: "0", sortAsc: true}
	if len(visibleRowOrder(r, v)) != 2400 {
		b.Fatal("grid fixture")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		visibleRowOrder(r, v)
	}
}

func BenchmarkTracerVisibleEventsCached(b *testing.B) {
	d := &nativeWindow{app: &appState{}}
	s := &d.app.tracer
	ring := tracer.NewRing(2000)
	s.sessions = []*tracerSession{{ring: ring, status: tracerRecording}}
	s.filter.Keyword = "SELECT"
	s.sortCol = 1
	s.sortDir = -1
	for i := 0; i < 2000; i++ {
		sql := "SELECT 1"
		if i%4 == 0 {
			sql = "UPDATE t"
		}
		ring.Append(tracer.TraceEvent{SQL: sql, DurationMS: float64(i * 37 % 2000)})
	}
	if len(d.tracerVisibleEvents()) != 1500 {
		b.Fatal("trace fixture")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.tracerVisibleEvents()
	}
}

func BenchmarkAuditRowsCached(b *testing.B) {
	d := &nativeWindow{app: &appState{}}
	for i := 0; i < 1000; i++ {
		h := historyEntry{title: "Run", elapsed: time.Duration(i*37%1000) * time.Millisecond}
		if i%4 != 0 {
			h.detail = "SELECT 1"
		}
		d.app.history = append(d.app.history, h)
	}
	d.app.audit.search = "SELECT"
	d.app.audit.sortBy = "duration"
	if len(d.auditRows()) != 750 {
		b.Fatal("audit fixture")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.auditRows()
	}
}

func TestVisibleRowOrderCacheInvalidatesOnFilterSortAndRevision(t *testing.T) {
	r := &resultSnapshot{columns: []column{{key: "id", typ: colText}, {key: "tag", typ: colText}}, rows: []cellRow{{"id": "c", "tag": "hit"}, {"id": "a", "tag": "hit"}, {"id": "b"}}}
	v := viewState{filter: " HIT ", sortKey: "id", sortAsc: true}
	check := func(want ...int) []int {
		t.Helper()
		got := visibleRowOrder(r, v)
		if !slices.Equal(got, want) || !slices.Equal(got, buildVisibleRowOrder(r, v, lowerTrim(v.filter))) || len(got) != cap(got) {
			t.Fatalf("got %v want %v", got, want)
		}
		return got
	}
	first := check(1, 0)
	if &first[0] != &check(1, 0)[0] {
		t.Fatal("miss")
	}
	other := append(first, 8)
	other[0] = 8
	v.filter = "hit"
	check(1, 0)
	v.filter = ""
	check(1, 2, 0)
	v.sortAsc = false
	check(0, 2, 1)
	v.sortKey = "tag"
	check(0, 1, 2)
	r.rows[0]["tag"] = ""
	check(1, 0, 2)
	old := check(1, 0, 2)
	r.revision++
	if &old[0] == &check(1, 0, 2)[0] {
		t.Fatal("revision missed")
	}
	r.rows = []cellRow{{}, {}, {"tag": "yes"}}
	check(2, 0, 1)
	r = &resultSnapshot{columns: r.columns, rows: []cellRow{{"tag": "yes"}, {}, {}}}
	check(0, 1, 2)
}

func TestResultColumnWidthsCacheReusesBaseAcrossResize(t *testing.T) {
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		t.Fatal("DC")
	}
	defer procDeleteDC.Call(dc)
	d := &nativeWindow{dpi: 96, app: &appState{}}
	r := &resultSnapshot{columns: []column{{key: "a", typ: colText}, {key: "b", typ: colNumber}, {key: "c", typ: colText}}, rows: []cellRow{{"a": "abc", "b": "23"}}}
	base, total := d.resultColumnWidths(dc, r, 0)
	want := slices.Clone(base)
	for _, n := range []int32{17, 101, 101} {
		got, width := d.resultColumnWidths(dc, r, total+n)
		if &base[0] != &r.colWidthCache.baseWidths[0] || width != total+n || !slices.Equal(base, want) || !slices.Equal(got, []int32{base[0] + n/2, base[1], base[2] + n - n/2}) {
			t.Fatalf("resize %d %v %v", n, base, got)
		}
	}
	d.dpi = 192
	next, w := d.resultColumnWidths(dc, r, 0)
	if &base[0] == &next[0] || w <= total {
		t.Fatal("dpi missed")
	}
	d.painter.table++
	again, _ := d.resultColumnWidths(dc, r, 0)
	if &again[0] == &next[0] {
		t.Fatal("font missed")
	}
}

func TestTracerVisibleEventsCacheInvalidatesOnAppendFilterAndSort(t *testing.T) {
	d := &nativeWindow{app: &appState{}}
	s := &d.app.tracer
	sess := &tracerSession{ring: tracer.NewRing(3), status: tracerRecording}
	s.sessions = []*tracerSession{sess}
	a := tracer.TraceEvent{ID: "a", Database: "One", SQL: "SELECT 1", DurationMS: 42}
	b := tracer.TraceEvent{ID: "b", Database: "Two", SQL: "update t", DurationMS: 1000}
	c := tracer.TraceEvent{ID: "c", Database: "One", SQL: "select 2", DurationMS: 1}
	sess.ring.Append(a, b)
	check := func(want ...string) []tracer.TraceEvent {
		t.Helper()
		got := d.tracerVisibleEvents()
		if len(got) != len(want) || cap(got) != len(got) {
			t.Fatalf("length %d cap %d want %v", len(got), cap(got), want)
		}
		for i, id := range want {
			ev, ok := d.tracerEventByIndex(i)
			if !ok || ev.ID != id || got[i].ID != id {
				t.Fatalf("%d %s expected %s", i, ev.ID, id)
			}
		}
		if _, ok := d.tracerEventByIndex(len(want)); ok {
			t.Fatal("index overflow")
		}
		return got
	}
	first := check("a", "b")
	if &first[0] != &check("a", "b")[0] {
		t.Fatal("miss")
	}
	top := d.tracerTopSQL()
	if len(top) == 0 || &top[0] != &d.tracerTopSQL()[0] {
		t.Fatal("top cache")
	}
	sess.ring.Append(c)
	check("a", "b", "c")
	s.sortCol = 1
	check("c", "a", "b")
	s.sortDir = -1
	check("b", "a", "c")
	s.filter.Keyword = " SELECT "
	check("a", "c")
	total, slow, _, _ := d.tracerStats()
	if total != 3 || slow != 1 {
		t.Fatalf("stats %d %d", total, slow)
	}
	s.filter.Databases = []string{"two"}
	check()
	s.filter.Databases[0] = "one"
	check("a", "c")
	s.filter.ExcludeDBs = []string{"two"}
	check("a", "c")
	s.filter.ExcludeDBs[0] = "One"
	check()
	s.filter = tracer.FilterSpec{}
	sess.status = tracerReplay
	sess.replay = []tracer.TraceEvent{c}
	check("c")
	sess.replay[0] = b
	check("b")
	sess.replay = []tracer.TraceEvent{a}
	check("a")
	sess.status = tracerRecording
	check("b", "a", "c")
	sess.ring.Append(c)
	check("b", "c", "c")
	sess.ring.Clear()
	check()
	now := time.Now()
	a.At, a.Engine, a.ClientHost = now, tracer.EngineOracle, "WORKGROUP\\desk"
	sess.ring.Append(a)
	s.machine = oracleMachine{host: "desk", ips: []string{"192.0.2.1"}}
	s.filter.ClientIP = "192.0.2.1"
	check("a")
	s.machine.ips[0] = "192.0.2.2"
	check()
	s.filter = tracer.FilterSpec{}
	sess.apiWindow = apiTimeWindow{start: now.Add(time.Minute), end: now.Add(time.Hour)}
	check()
	sess.apiWindow = apiTimeWindow{}
	check("a")
	s.sessions = append(s.sessions, &tracerSession{status: tracerReplay, replay: []tracer.TraceEvent{b}})
	s.active = 1
	check("b")
	s.active = -1
	check()
	if s.viewCache != nil {
		t.Fatal("inactive cache retained")
	}
}

func TestAuditRowsCacheInvalidatesOnPrependAndFilterChange(t *testing.T) {
	d := &nativeWindow{app: &appState{}}
	a := &d.app.audit
	h := historyEntry{id: "a", title: "ÉDIT", target: "目标", assetID: "Db", detail: "Hello 世界", elapsed: time.Second}
	d.app.history = []historyEntry{h, {id: "b", elapsed: 2 * time.Second}}
	check := func(want ...string) []historyEntry {
		t.Helper()
		got := d.auditRows()
		if len(got) != cap(got) || len(got) != len(want) {
			t.Fatalf("rows %d want %v", len(got), want)
		}
		for i, id := range want {
			if got[i].id != id {
				t.Fatalf("row %d got %s want %s", i, got[i].id, id)
			}
		}
		return got
	}
	a.sortBy = "duration"
	first := check("b", "a")
	if &first[0] != &check("b", "a")[0] {
		t.Fatal("miss")
	}
	d.app.history = append([]historyEntry{{id: "c", elapsed: 3 * time.Second}}, d.app.history...)
	check("c", "b", "a")
	a.ascending = true
	check("a", "b", "c")
	a.search = "HELLO"
	check("a")
	d.app.history[0].detail = "hello"
	check("a", "c")
	d.app.history[2].detail = ""
	check("a", "c")
	a.targetFilter = "标 DB"
	check("a")
	fields := []string{h.title, h.target, h.sqlPreview, h.detail, h.refID, h.corrID, h.module, auditActionLabel(h.title), h.status.label()}
	joined := strings.ToLower(strings.Join(fields, " "))
	for _, q := range []string{"", "édit", "目标  hello", "t 目", "界    é", "absent", "  ", joined} {
		f := auditCriteria{query: q}
		if f.matches(h) != strings.Contains(joined, q) {
			t.Fatalf("join mismatch %q", q)
		}
		if n := testing.AllocsPerRun(20, func() { _ = f.matches(h) }); n != 0 {
			t.Fatalf("search %f allocs", n)
		}
	}
	now := time.Date(2026, 1, 2, 23, 59, 59, 0, time.UTC)
	d.app.history = []historyEntry{{id: "today", startedAt: now}}
	a.targetFilter = ""
	a.search = ""
	a.period = "today"
	if len(d.auditRowsAt(now)) != 1 || len(d.auditRowsAt(now.Add(time.Second))) != 0 {
		t.Fatal("midnight")
	}
	d.app.history = nil
	check()
	if a.rowsCache != nil {
		t.Fatal("history retained")
	}
}
