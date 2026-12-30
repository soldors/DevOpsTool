package main

import (
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
	coreexec "opstool/internal/core/exec"
)

func TestReclaimPolicy(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		large                        bool
		alloc, idle, released, after uint64
		want                         string
	}{
		{"small", false, 80, 3, 0, 0, ""},
		{"idle boundary", false, 80, 8, 4, 0, "release"},
		{"already released", false, 80, 64, 48, 0, "release"},
		{"last tab check", true, 1, 48, 16, 48, "gcrelease"},
		{"low live heap", true, 3, 3, 0, 0, ""},
		{"collection insufficient", true, 60, 4, 0, 3, "gc"},
		{"collection sufficient", true, 4, 0, 0, 4, "gcrelease"},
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
	if r.note(now, 2<<20, false) || r.note(now.Add(3*time.Second), 2<<20, false) {
		t.Fatal("stale small drops combined")
	}
	r.lastDrop = now
	d.memoryDropped(2<<20, false)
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
	if !r.checkLast || r.timer == nil || r.dropped < reclaimTrigger {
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

func TestReclaimTracerClosePathsSchedule(t *testing.T) {
	d := &nativeWindow{app: newWorkbenchState()}
	r := &d.reclaim
	r.enabled = true
	defer r.stop()
	reset := func() {
		r.stop()
		r.timer = nil
		r.dropped, r.checkLast, r.running = 0, false, false
	}
	// Closing the last, zero-event live recording tab still triggers a check.
	sess := &tracerSession{id: 1, status: tracerRecording, ring: tracer.NewRing(1), replay: []tracer.TraceEvent{{SQL: "select 1"}}}
	d.app.tracer.sessions = []*tracerSession{sess}
	d.app.tracer.active = 0
	d.tracerCloseTab(0)
	if r.timer == nil || !r.checkLast {
		t.Fatalf("closing last live tab did not schedule reclaim: timer=%v checkLast=%v", r.timer != nil, r.checkLast)
	}
	if sess.ring.Len() != 0 || sess.replay != nil {
		t.Fatalf("closed tab retained ring/replay references")
	}

	// Closing all other empty tabs (including zero-event stopped tabs) schedules reclaim.
	reset()
	keep := &tracerSession{id: 2, status: tracerStopped, ring: tracer.NewRing(1)}
	other := &tracerSession{id: 3, status: tracerStopped, ring: tracer.NewRing(1)}
	d.app.tracer.sessions = []*tracerSession{keep, other}
	d.app.tracer.active = 0
	d.tracerCloseOthers(0)
	if r.timer == nil || !r.checkLast || other.ring.Len() != 0 {
		t.Fatalf("close others did not schedule reclaim or clear session: timer=%v checkLast=%v", r.timer != nil, r.checkLast)
	}

	// Closing all tabs, even with zero events and no live engine, schedules reclaim.
	reset()
	a := &tracerSession{id: 4, status: tracerStopped, ring: tracer.NewRing(1)}
	b := &tracerSession{id: 5, status: tracerIdle, ring: tracer.NewRing(1), replay: []tracer.TraceEvent{{SQL: "select 2"}}}
	d.app.tracer.sessions = []*tracerSession{a, b}
	d.app.tracer.active = 1
	d.tracerCloseAll()
	if r.timer == nil || !r.checkLast || len(d.app.tracer.sessions) != 0 {
		t.Fatalf("close all did not schedule reclaim: timer=%v checkLast=%v", r.timer != nil, r.checkLast)
	}
	if a.ring.Len() != 0 || b.ring.Len() != 0 || b.replay != nil {
		t.Fatalf("close all retained ring/replay references")
	}
}

func TestReclaimAnyTabCloseSchedules(t *testing.T) {
	for _, kind := range []string{"SQL", "API", "SSH", "trace"} {
		t.Run(kind, func(t *testing.T) {
			d := &nativeWindow{app: newWorkbenchState()}
			r := &d.reclaim
			r.enabled = true
			defer r.stop()
			switch kind {
			case "SQL":
				closed := &session{id: 2, result: &resultSnapshot{}, diagnostic: &coreexec.Diagnostic{}, planText: "plan"}
				d.app.sessions = []*session{{id: 1}, closed}
				d.app.active = 0
				d.removeQuerySession(1)
				if len(d.app.sessions) != 1 || closed.result != nil || closed.diagnostic != nil || closed.planText != "" {
					t.Fatal("SQL data retained")
				}
			case "API":
				a := &d.app.api
				a.openTabs = []apiRequestTab{{history: &apiRequestSpec{id: "first"}}, {history: &apiRequestSpec{id: "second"}}}
				d.activateCurrentAPITab(0)
				a.response = &apiResponse{body: "body"}
				old := a.openTabs
				d.apiCloseTabAt(0)
				if len(a.openTabs) != 1 || old[1].history != nil || a.response != nil || a.activeHistory != a.openTabs[0].history {
					t.Fatal("API response retained or wrong draft active")
				}
			case "SSH":
				closed := &sshSession{id: 2, scrollback: []termHistoryLine{{text: "line"}}, mainGrid: &termGrid{}}
				d.app.ssh.sessions = []*sshSession{{id: 1}, closed}
				d.closeSSHSession(1)
				if len(d.app.ssh.sessions) != 1 || closed.scrollback != nil || closed.mainGrid != nil {
					t.Fatal("SSH data retained")
				}
			case "trace":
				closed := &tracerSession{id: 2, status: tracerStopped, ring: tracer.NewRing(1), replay: []tracer.TraceEvent{{SQL: "select 1"}}}
				closed.ring.Append(tracer.TraceEvent{SQL: "select 2"})
				d.app.tracer.sessions = []*tracerSession{{id: 1, ring: tracer.NewRing(1)}, closed}
				d.tracerCloseTab(1)
				if len(d.app.tracer.sessions) != 1 || closed.ring.Len() != 0 || closed.replay != nil {
					t.Fatal("trace data retained")
				}
			}
			if r.timer == nil || !r.checkLast || r.running || r.dropped >= reclaimTrigger {
				t.Fatalf("no small-tab debounce: %+v", r)
			}
		})
	}
}

func awaitReclaimUI(t *testing.T, d *nativeWindow) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for d.reclaim.running && time.Now().Before(deadline) {
		d.drainPending()
		time.Sleep(time.Millisecond)
	}
	if d.reclaim.running {
		t.Fatal("reclaim did not complete")
	}
}

func TestReclaimManualTriggerRespectsBusyAndRunsIdle(t *testing.T) {
	d := &nativeWindow{app: newWorkbenchState()}
	r := &d.reclaim
	r.enabled = true
	defer r.stop()
	defer d.clearToast()
	var trims atomic.Int32
	old := trimWorkingSet
	trimWorkingSet = func() { trims.Add(1) }
	defer func() { trimWorkingSet = old }()
	d.app.api.pending = true
	d.reclaimMemoryNow()
	if r.running || r.timer == nil || !r.checkLast || trims.Load() != 0 || !strings.Contains(d.app.toast, "在途任务") {
		t.Fatal("busy manual request not deferred")
	}
	d.app.api.pending = false
	r.timer.Stop()
	d.tryReclaim(r.generation)
	awaitReclaimUI(t, d)
	if trims.Load() != 0 {
		t.Fatal("automatic check trimmed working set")
	}
	resetProcessMemorySample()
	statusWorkingSet.sample(time.Now().Add(time.Hour), currentPrivateMemory)
	defer resetProcessMemorySample()
	d.dispatch(act("status-reclaim-memory", "", 0))
	if !r.running {
		t.Fatal("manual request did not start")
	}
	d.reclaimMemoryNow()
	if !strings.Contains(d.app.toast, "正在整理") {
		t.Fatal("duplicate request not suppressed")
	}
	awaitReclaimUI(t, d)
	statusWorkingSet.mu.Lock()
	invalidated := statusWorkingSet.next.IsZero()
	statusWorkingSet.mu.Unlock()
	if !invalidated || trims.Load() != 1 || r.next.IsZero() || !strings.Contains(d.app.toast, "已整理") {
		t.Fatalf("invalidated=%t trim=%d toast=%s", invalidated, trims.Load(), d.app.toast)
	}
}

func TestMinimizeReclaimCancelsOnRestore(t *testing.T) {
	d := &nativeWindow{app: newWorkbenchState()}
	r := &d.reclaim
	r.enabled = true
	defer r.stop()
	defer d.cancelMinimizeReclaim()
	d.memoryDropped(1, true)
	pending := r.timer
	d.home.minimized = true
	d.scheduleMinimizeReclaim()
	if r.minimizeTimer == nil {
		t.Fatal("minimize did not schedule")
	}
	gen := r.minimizeGeneration
	d.home.minimized = false
	d.cancelMinimizeReclaim()
	if r.minimizeTimer != nil || r.timer != pending {
		t.Fatal("restore affected tab timer")
	}
	d.home.minimized = true
	d.scheduleMinimizeReclaim()
	d.tryMinimizeReclaim(gen) // stale callback from first minimize
	if r.running || r.minimizeTimer == nil {
		t.Fatal("stale minimize callback ran")
	}
	d.tryMinimizeReclaim(r.minimizeGeneration)
	if !r.running {
		t.Fatal("idle minimized window not reclaimed")
	}
	awaitReclaimUI(t, d)
}

func TestReclaimStatusBarHit(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		d := uiGateWindow(dpi, dpi == 192)
		defer p17ReleaseWindowGDI(d, d.painter)
		d.app.module = moduleHome
		surface := testOffscreenSurface(t, 1000)
		bar := box(0, 0, 1000, d.px(28))
		d.paintStatusBar(surface.dc, layout{statusBar: bar})
		found := false
		for _, h := range d.hits.regions {
			if h.action.kind == "status-reclaim-memory" {
				found = h.focus && h.label == "点击整理空闲内存" && inside(bar, h.rect.Left, h.rect.Top) && inside(bar, h.rect.Right-1, h.rect.Bottom-1)
			}
		}
		if !found {
			t.Fatalf("no memory action at %d dpi", dpi)
		}
	}
}
