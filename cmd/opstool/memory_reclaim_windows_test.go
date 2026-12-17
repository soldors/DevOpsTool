package main

import (
	"runtime"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
)

func TestReclaimPolicy(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		large                        bool
		alloc, idle, released, after uint64
		want                         string
	}{
		{"small", false, 80, 31, 0, 0, ""},
		{"already released", false, 80, 64, 48, 0, ""},
		{"last tab check", false, 1, 48, 16, 0, "release"},
		{"low live heap", true, 3, 8, 0, 0, ""},
		{"collection sufficient", true, 60, 4, 0, 20, "gc"},
		{"after collection", true, 60, 4, 0, 40, "gcrelease"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls string
			did := reclaimHeap(tc.large, func(m *runtime.MemStats) {
				m.HeapAlloc = tc.alloc << 20
				m.HeapIdle = tc.idle << 20
				m.HeapReleased = tc.released << 20
			}, func() { calls += "gc"; tc.idle = tc.after }, func() { calls += "release" })
			if calls != tc.want || did != (calls != "") {
				t.Fatalf("calls=%q did=%v", calls, did)
			}
		})
	}
}

func TestReclaimScheduler(t *testing.T) {
	d := &nativeWindow{app: newWorkbenchState()}
	r := &d.reclaim
	r.enabled = true
	defer r.stop()
	now := time.Now()
	if r.note(now, 10<<20, false) || r.note(now.Add(3*time.Second), 10<<20, false) {
		t.Fatal("stale small drops combined")
	}
	r.lastDrop = now
	d.memoryDropped(6<<20, false)
	if r.timer == nil {
		t.Fatal("missing batch")
	}
	gen := r.generation
	d.memoryDropped(1, false)
	d.tryReclaim(gen)
	if r.running || gen == r.generation {
		t.Fatal("stale callback")
	}
	check := func() {
		t.Helper()
		if !d.reclaimBusy() {
			t.Fatal("busy work ignored")
		}
	}
	d.app.api.pending = true
	check()
	d.app.api.pending = false
	d.app.api.batch.active = true
	check()
	d.app.api.batch.active = false
	d.exportUI.phase = exportRunning
	check()
	d.exportUI.phase = exportIdle
	d.app.ssh.sessions = []*sshSession{{sftpTrans: &sftpTransfer{pending: true}}}
	check()
	d.app.ssh.sessions = nil
	d.app.tracer.sessions = []*tracerSession{{status: tracerRecording}}
	check()
	d.app.tracer.sessions = nil
	d.app.sessions = []*session{{running: true}}
	check()
	r.timer.Stop()
	d.tryReclaim(r.generation)
	if r.running || r.timer == nil || r.dropped < reclaimTrigger {
		t.Fatal("busy work lost request")
	}
	d.app.sessions = nil
	if d.reclaimBusy() {
		t.Fatal("idle blocked")
	}
	r.next = now.Add(time.Minute)
	r.timer.Stop()
	d.tryReclaim(r.generation)
	if r.running || r.timer == nil {
		t.Fatal("cooldown ignored")
	}
	r.stop()
	d.closed = true
	d.memoryDropped(reclaimTrigger, true)
	d.tryReclaim(r.generation)
	if r.timer != nil || r.running {
		t.Fatal("shutdown restarted reclaim")
	}
}

func TestReclaimSignals(t *testing.T) {
	d := &nativeWindow{app: newWorkbenchState()}
	r := &d.reclaim
	r.enabled = true
	defer r.stop()
	d.app.sessions = []*session{{id: 1, result: liveSnapshot(&core.ResultSnapshot{Columns: make([]core.Column, 60), Rows: make([]core.Row, 4000)})}}
	d.removeQuerySession(0)
	if !r.checkLast || r.timer == nil || r.dropped == 0 {
		t.Fatal("last SQL tab")
	}
	before := r.dropped
	d.app.api.response = &apiResponse{body: "data"}
	d.dropAPIResponse(&d.app.api, true)
	if r.dropped != before+4 {
		t.Fatal("API")
	}
	before = r.dropped
	d.app.ssh.sessions = []*sshSession{{id: 1, scrollback: []termHistoryLine{{text: "abc"}}}}
	d.closeSSHSession(0)
	if r.dropped != before+3 {
		t.Fatal("SSH")
	}
	before = r.dropped
	ring := tracer.NewRing(1)
	ring.Append(tracer.TraceEvent{SQL: "select 1"})
	d.app.tracer.sessions = []*tracerSession{{ring: ring}}
	d.tracerCloseTab(0)
	if r.dropped <= before+8 {
		t.Fatal("tracer")
	}
}

