package main

import (
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestMemoryBoundedSessions(t *testing.T) {
	for _, i := range []int{0, 1, 2} {
		d := uiGateWindow(96, false)
		defer p17ReleaseWindowGDI(d, d.painter)
		a, b := &d.app.ssh, &d.app.tracer
		a.sessions = []*sshSession{{id: 1}, {id: 2}, {id: 3}}
		b.sessions = []*tracerSession{{id: 1}, {id: 2}, {id: 3}}
		a.active, b.active = 1, 1
		ssh, tr := a.sessions, b.sessions
		d.closeSSHSession(i)
		d.tracerCloseTab(i)
		if len(a.sessions) != 2 || len(b.sessions) != 2 || ssh[2] != nil || tr[2] != nil {
			t.Fatal("retained tail", i)
		}
		want := []int{2, 3, 2}[i]
		if a.sessions[a.active].id != want || b.sessions[b.active].id != want {
			t.Fatal("active session", i)
		}
		for j := 1; j >= 0; j-- {
			d.closeSSHSession(j)
			d.tracerCloseTab(j)
			if ssh[j] != nil || tr[j] != nil {
				t.Fatal("retained session")
			}
		}
		if a.active != -1 || b.active != -1 {
			t.Fatal("empty session state")
		}
	}
}

func TestMemoryBoundedAPI(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	fill := func() {
		a.response = &apiResponse{body: "[" + strings.Repeat("123,", 10000) + "0]"}
		a.respFindQuery = "123"
		a.sent = true
		if !d.formatAPIResponseJSON() {
			t.Fatal("format")
		}
		d.apiFindRefresh()
		if len(a.respFindMatches) != 10000 {
			t.Fatal("search")
		}
		a.respFindReveal = true
		a.respScrollLimit = 100
	}
	verify := func() {
		if a.response != nil || a.respFindDoc != "" || a.respFindMatches != nil || a.respFindCurrent != -1 || a.respFindReveal || a.respRawBody != "" || a.respMode != "" || a.respScrollLimit != 0 || a.respFindQuery != "123" {
			t.Fatal("response not released or query lost")
		}
	}
	a.openTabs = []apiRequestTab{{}}
	a.activeTabIndex = 0
	fill()
	d.apiCloseTab(0)
	verify()
	fill()
	a.activeReq = 0
	d.selectEmptyAPICollection(0)
	verify()
	fill()
	a.url = "https://example.invalid"
	a.lastResponse.Code = 201
	d.mock = newMockService()
	d.mock.emitToUI = func(func()) {}
	d.sendAPI()
	verify()
	if !a.pending || a.lastResponse.Code != 201 {
		t.Fatal("resend lost comparison")
	}
	d.onAPIEvent(apiEvent{kind: apiEvtDone, resp: &apiResponse{}}, a.activeSendID+1)
	verify()
	d.mock.mu.Lock()
	cancel := d.mock.apiCancels[a.activeSendID]
	d.mock.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func TestMemoryBoundedLists(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	a := d.app
	a.audit.moduleFilter = "全部"
	a.history = make([]historyEntry, 10000)
	a.inventory.kind, a.inventory.env = "all", "all"
	a.assets = make([]asset, 10000)
	for i := range a.history {
		a.history[i].rows = i
		a.history[i].module = "SQL"
	}
	a.history[2].title = "Needle"
	a.assets[3].name = "Needle"
	n := testing.AllocsPerRun(10, func() {
		if len(d.auditRows()) != 10000 || len(d.assetRowsFiltered()) != 10000 {
			t.Fatal("source length")
		}
	})
	t.Logf("10k audit + assets, unfiltered allocations per run %.1f", n)
	if n != 0 {
		t.Fatal(n)
	}
	b := testOffscreenSurface(t, 1280)
	paint := func() { d.paintAudit(b.dc, box(0, 0, 1000, 660)) }
	paint()
	a.audit.page = 1
	paint()
	v := a.audit.paintedRows
	if len(v) == 0 || v[0].rows != a.audit.lastCap || cap(v) > 2*len(v) {
		t.Fatal("page", len(v), cap(v))
	}
	v[0].title = "changed"
	if a.history[a.audit.lastCap].title == "changed" {
		t.Fatal("aliases history")
	}
	a.audit.search = "needle"
	a.inventory.search = "needle"
	paint()
	if len(a.audit.paintedRows) != 1 || a.audit.page != 0 || a.audit.paintedRows[0].rows != 2 || len(d.assetRowsFiltered()) != 1 {
		t.Fatal("filter")
	}
}

func TestMemoryBoundedWorkingSet(t *testing.T) {
	var c workingSetSample
	now := time.Now()
	calls := 0
	read := func() (uint64, bool) { calls++; return 42 << 20, calls == 2 }
	if _, ok := c.sample(now, read); ok {
		t.Fatal("first failure")
	}
	for _, ms := range []int{1000, 1500, 2000} {
		if mb, ok := c.sample(now.Add(time.Duration(ms)*time.Millisecond), read); !ok || mb != 42 {
			t.Fatal(ms, mb)
		}
	}
	if calls != 3 {
		t.Fatal(calls)
	}
	if n, ok := currentWorkingSet(); !ok || n == 0 {
		t.Fatal("process counters")
	} else {
		t.Log("working set bytes", n)
	}
}

func TestCurrentPrivateMemoryAndSampleInvalidate(t *testing.T) {
	wantSize := uintptr(56)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantSize = 96
	}
	if got := unsafe.Sizeof(processMemoryCountersEx2{}); got != wantSize {
		t.Fatalf("PROCESS_MEMORY_COUNTERS_EX2 size=%d want %d", got, wantSize)
	}
	n, ok := currentPrivateMemory()
	if !ok || n == 0 {
		t.Fatal("no private memory counters")
	}
	ws, wsOK := currentWorkingSet()
	if !wsOK || ws == 0 {
		t.Fatal("no working set counters")
	}
	t.Logf("private working set: %d bytes", n)
	t.Logf("working set: %d bytes", ws)
	if n > ws+16<<20 {
		t.Fatalf("private working set=%d far above working set=%d; still on commit-size metric?", n, ws)
	}
	var c workingSetSample
	now := time.Now()
	reads := 0
	read := func() (uint64, bool) { reads++; return uint64(reads) << 20, true }
	for i := 0; i < 2; i++ {
		if mb, ok := c.sample(now, read); !ok || mb != 1 {
			t.Fatal("sample cache missed")
		}
	}
	c.invalidate()
	if mb, ok := c.sample(now, read); !ok || mb != 2 || reads != 2 {
		t.Fatal("sample not refreshed immediately")
	}
}

func TestCurrentPrivateMemoryFallbackUsesWorkingSet(t *testing.T) {
	if readProcessCounters.Find() != nil {
		t.Skip("K32GetProcessMemoryInfo unavailable")
	}
	oldEX2, oldWS := readPrivateWorkingSetEX2, readWorkingSetForPrivateMemory
	defer func() { readPrivateWorkingSetEX2, readWorkingSetForPrivateMemory = oldEX2, oldWS }()

	const wsValue = uint64(333 << 20)
	wsCalls := 0
	readWorkingSetForPrivateMemory = func() (uint64, bool) { wsCalls++; return wsValue, true }
	for _, tc := range []struct {
		name     string
		ex2OK    bool
		ex2Value uint64
		want     uint64
		wantWS   int
	}{
		{"EX2 unsupported", false, 0, wsValue, 1},
		{"EX2 zero private working set", true, 0, wsValue, 1},
		{"EX2 valid", true, 222 << 20, 222 << 20, 0},
	} {
		wsCalls = 0
		readPrivateWorkingSetEX2 = func() (uint64, bool) { return tc.ex2Value, tc.ex2OK }
		got, ok := currentPrivateMemory()
		if !ok || got != tc.want || wsCalls != tc.wantWS {
			t.Fatalf("%s: got=(%d,%v) wsCalls=%d want=(%d,true,%d)", tc.name, got, ok, wsCalls, tc.want, tc.wantWS)
		}
	}
}
