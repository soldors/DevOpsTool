package main

import (
	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestMemoryCore(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	b := testOffscreenSurface(t, 1280)
	measure := func(name string, limit uint64, fn func()) {
		var a, z runtime.MemStats
		runtime.ReadMemStats(&a)
		fn()
		runtime.ReadMemStats(&z)
		size := z.TotalAlloc - a.TotalAlloc
		t.Logf("%s %d bytes", name, size)
		if size > limit {
			t.Errorf("%s allocated %d > %d", name, size, limit)
		}
	}
	raw := &core.ResultSnapshot{Columns: make([]core.Column, 60), Rows: make([]core.Row, 4000)}
	for i := range raw.Rows {
		raw.Rows[i] = make(core.Row, 60)
		raw.Rows[i][0] = core.Cell{Value: ""}
	}
	raw.Rows[2][1] = core.Cell{Value: "found", Text: "found"}
	var r *resultSnapshot
	measure("SQL UI", 256<<10, func() { r = liveSnapshot(raw) })
	if r.rows != nil || r.rowCount() != 4000 || r.isNull(0, "0") || !r.isNull(0, "1") || r.displayText(0, "1") != "NULL" {
		t.Fatal("raw cells")
	}
	v := buildExportSnapshot(r, viewState{filter: "found"})
	if len(v.Order) != 1 || v.Order[0] != 2 || v.Rows != nil {
		t.Fatal("filtered export")
	}
	s := &sshSession{}
	sshTermGridInit(s)
	for i := 0; i < 5000; i++ {
		sshTermAppendHistory(s, strconv.Itoa(i))
	}
	measure("SSH 1000", 1<<20, func() {
		for i := 0; i < 1000; i++ {
			sshTermAppendHistory(s, "tail")
		}
	})
	sshTermSyncLines(s)
	if s.lines[0].value != "1000" || s.lines[4999].value != "tail" {
		t.Fatal("history order")
	}
	ts := &tracerSession{ring: tracer.NewRing(10000)}
	ts.ring.Append(make([]tracer.TraceEvent, 10000)...)
	d.app.tracer.sessions = []*tracerSession{ts}
	d.app.tracer.active = 0
	frame := func() { d.hits.reset(); d.paintTracerSplit(b.dc, box(0, 0, 1100, 760)) }
	frame()
	measure("trace repeat", 512<<10, frame)
	a := &d.app.api
	a.sent = true
	a.respWrap = false
	body := "[" + strings.Repeat("{\"a\":1},", 120000) + "9007199254740993]"
	pretty, ok := apiJSONPretty(body)
	if !ok || !strings.Contains(pretty, "9007199254740993") {
		t.Fatal("precision")
	}
	a.response = &apiResponse{body: pretty}
	paint := func() { d.hits.reset(); d.paintAPIResponse(b.dc, box(0, 0, 900, 600)) }
	paint()
	measure("API repeat", 512<<10, paint)
	idx := &a.response.lineIndex
	if len(idx.starts) < 360000 {
		t.Fatal("missing lines")
	}
	a.response.body = "中文\n\nx\n"
	paint()
	rows := idx.window(0, 4)
	if len(rows) != 4 || rows[2].text != "x" || rows[2].start != 8 || rows[3].text != "" {
		t.Fatal(rows)
	}
}
