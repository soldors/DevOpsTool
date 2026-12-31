package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
)

func TestLocalOracleRunLifecycle(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d)
	d.app.module = moduleTrace
	d.app.tracer = newTracerState()
	d.openLocalOracle()
	st := &d.app.tracer
	s := st.activeSession()
	target := core.Target{Driver: core.DriverOracle, Database: "demo"}
	at := time.Now()
	complete := func(id string) {
		d.onLiveEvent(core.Event{Kind: core.EventRun, ID: id, SessionID: "10", Target: &target, StartedAt: at, At: at.Add(1234 * time.Microsecond), State: string(core.RunSucceeded)})
	}
	st.beginLocalSQL("skip", core.Target{Driver: "postgres"}, "select 0")
	complete("skip")
	st.beginLocalSQL("old", target, "select 0")
	d.tracerPause(s)
	st.beginLocalSQL("paused", target, "select 0")
	d.tracerResume(s)
	complete("old")
	complete("paused")
	st.beginLocalSQL("ok", target, "select '中文' from dual")
	complete("ok")
	complete("ok")
	if s.eventCount() != 1 {
		t.Fatalf("count %d", s.eventCount())
	}
	ev := s.ring.Snapshot()[0]
	if ev.ClientPID != os.Getpid() || ev.SPID != 0 || ev.DurationMS != 1.234 || ev.Error || ev.Database != "demo" || !strings.Contains(ev.SQL, "中文") {
		t.Fatalf("%+v", ev)
	}
	if !tracerViewMatches(tracer.FilterSpec{SQLID: strconv.Itoa(os.Getpid())}, ev) {
		t.Fatal("PID filter")
	}
	st.beginLocalSQL("err", target, "alter user test identified by private123")
	st.finishLocalSQL(core.Event{ID: "err", Target: &target}, runEvent{status: statusFailed, message: "ORA-01017 private123"})
	events := s.ring.Snapshot()
	if !events[1].Error || events[1].Raw["message"] != "ORA-01017" {
		t.Fatal(events[1])
	}
	var out bytes.Buffer
	if err := tracer.WriteCSV(&out, events); err != nil || !strings.Contains(out.String(), "客户端 PID") || strings.Contains(out.String(), "private123") {
		t.Fatal(err, out.String())
	}
	path, err := tracer.SaveSnapshot(t.TempDir(), tracer.SnapshotMeta{Engine: s.engine, Mode: s.mode, Name: s.connName}, events)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := tracer.LoadSnapshot(path)
	if err != nil || snap.Meta.Mode != s.mode || snap.Events[0].ClientPID != ev.ClientPID || strings.Contains(snap.Events[1].SQL, "private123") {
		t.Fatal(err, snap)
	}
	st.beginLocalSQL("late", target, "select 0")
	d.tracerStop(s)
	d.tracerStart(s)
	complete("late")
	if s.eventCount() != 2 {
		t.Fatal("late event leaked")
	}
	for _, op := range []string{"COMMIT", "ROLLBACK"} {
		st.beginLocalSQL(op, target, op+";")
		complete(op)
		rows := s.ring.Snapshot()
		if string(rows[len(rows)-1].Kind) != op {
			t.Fatal(op)
		}
	}
	d.tracerCloseTab(st.active)
	if st.activeSession() != nil {
		t.Fatal("session remained open")
	}
}
