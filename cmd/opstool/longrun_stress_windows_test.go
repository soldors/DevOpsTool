//go:build windows

package main

// Opt-in long-running resource-reclamation stress harness.
//
//	OPSTOOL_LONGRUN_STRESS=1
//	OPSTOOL_LONGRUN_SECONDS=5      (per phase; default 5)
//	OPSTOOL_LONGRUN_WARMUP_MS=2000  (default 2000)
//	OPSTOOL_LONGRUN_REPORT=<path>  optional JSON report
//	OPSTOOL_LONGRUN_CPUPROFILE=<path>  optional pprof CPU profile
//	OPSTOOL_LONGRUN_MEMPROFILE=<path>  optional pprof heap profile at end

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/tracer"
)

type longRunPhaseReport struct {
	Name          string  `json:"name"`
	Ops           int64   `json:"ops"`
	Seconds       float64 `json:"seconds"`
	ThroughputSec float64 `json:"throughputPerSec"`
	AllocBytes    uint64  `json:"allocBytes"`
	BytesPerOp    float64 `json:"bytesPerOp"`
	HeapBefore    uint64  `json:"heapBefore"`
	HeapAfter     uint64  `json:"heapAfter"`
	GDIStart      int     `json:"gdiStart"`
	GDIEnd        int     `json:"gdiEnd"`
	GDIPeak       int     `json:"gdiPeak"`
	USERStart     int     `json:"userStart"`
	USEREnd       int     `json:"userEnd"`
	USERPeak      int     `json:"userPeak"`
	WSBefore      uint64  `json:"workingSetBefore"`
	WSAfter       uint64  `json:"workingSetAfter"`
	GoroutineEnd  int     `json:"goroutinesEnd"`
}

type longRunReport struct {
	Timestamp       string               `json:"timestamp"`
	SecondsPerPhase float64              `json:"secondsPerPhase"`
	WarmupMS        int                  `json:"warmupMs"`
	Baseline        longRunPhaseReport   `json:"baseline"`
	Phases          []longRunPhaseReport `json:"phases"`
	RingCapacity    int                  `json:"ringCapacity"`
	RingMaxBytes    uint64               `json:"ringMaxBytes"`
	RingLen         int                  `json:"ringLen"`
	RingTotal       int64                `json:"ringTotal"`
	RingSQLBytes    uint64               `json:"ringSqlBytes"`
	RingEvicted     int64                `json:"ringEvictedByBytes"`
	Verdict         string               `json:"verdict"`
	Checks          map[string]string    `json:"checks"`
}

type longRunSnapshot struct {
	gdi, user, goroutines int
	heapAlloc, totalAlloc uint64
	workingSet            uint64
}

func longRunSnapshotNow() longRunSnapshot {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	ws, _ := currentWorkingSet()
	return longRunSnapshot{gdi: gdiHandleCount(), user: userHandleCount(), goroutines: runtime.NumGoroutine(),
		heapAlloc: ms.HeapAlloc, totalAlloc: ms.TotalAlloc, workingSet: ws}
}

func longRunEnvInt(key string, fallback int) int {
	if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

// longRunWatchPeak samples GDI/USER handles during one phase.
func longRunWatchPeak(fn func()) (peakGDI, peakUSER int) {
	stop := make(chan struct{})
	result := make(chan [2]int, 1)
	go func() {
		pg, pu := gdiHandleCount(), userHandleCount()
		for {
			select {
			case <-stop:
				result <- [2]int{pg, pu}
				return
			default:
			}
			if g := gdiHandleCount(); g > pg {
				pg = g
			}
			if u := userHandleCount(); u > pu {
				pu = u
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	fn()
	close(stop)
	p := <-result
	return p[0], p[1]
}

func longRunEventPhase(ring *tracer.Ring, dur time.Duration) int64 {
	// Reuse immutable event payloads so TotalAlloc measures the appender, not
	// the benchmark's own per-iteration string formatting.
	payload := strings.Repeat("SELECT order_id, customer_name FROM orders WHERE status='pending' /* longrun */ ", 32)
	pool := make([]tracer.TraceEvent, 128)
	for i := range pool {
		pool[i] = tracer.TraceEvent{ID: "lr-" + strconv.Itoa(i), Engine: tracer.EngineMSSQL, Kind: tracer.KindSQL,
			SQL: payload, DurationMS: float64(i), SPID: int64(i%32 + 1), Database: "Orders"}
	}
	const workers = 4
	counts := make([]int64, workers)
	deadline := time.Now().Add(dur)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			var n int64
			for i := 0; ; i++ {
				if i&63 == 0 && time.Now().After(deadline) {
					break
				}
				ring.Append(pool[(i+w*31)%len(pool)])
				n++
			}
			counts[w] = n
		}(w)
	}
	wg.Wait()
	var total int64
	for _, n := range counts {
		total += n
	}
	return total
}

func longRunSwitchPhase(d *nativeWindow, buf paintBuffer, dur time.Duration) int64 {
	client := box(0, 0, d.px(1280), d.px(800))
	deadline := time.Now().Add(dur)
	var ops int64
	for i := 0; time.Now().Before(deadline); i++ {
		m := moduleOrder[i%len(moduleOrder)]
		d.switchModule(m)
		d.paintFrame(buf.dc, client, false)
		ops++
		if m == moduleSQL && len(d.app.sessions) > 1 {
			d.app.active = (d.app.active + 1) % len(d.app.sessions)
			d.paintFrame(buf.dc, client, false)
			ops++ // tab switch throughput is counted as a second switch op
		}
	}
	return ops
}

func longRunModalEditorPhase(t *testing.T, d *nativeWindow, buf paintBuffer, dur time.Duration) int64 {
	t.Helper()
	type modalCycle struct {
		name string
		run  func()
	}
	modals := []modalCycle{
		{"connect", func() {
			d.openConnectionDialog()
			if d.modal.open {
				d.closeModal()
			}
		}},
		{"ssh-host", func() {
			d.openSSHHostForm()
			if d.modal.open {
				d.closeModal()
			}
		}},
		{"api-network", func() {
			d.app.api = newAPIState()
			d.openAPINetworkModal()
			if d.modal.open {
				d.closeModal()
			}
		}},
		{"api-env-bulk", func() {
			d.app.api = newAPIState()
			if d.openAPIEnvBulkEditor() {
				d.closeModal()
			}
		}},
	}
	deadline := time.Now().Add(dur)
	var ops int64
	for i := 0; time.Now().Before(deadline); i++ {
		switch i % 5 {
		case 4:
			// Editor tab churn: create a clean SQL tab and close it again.
			d.app.module = moduleSQL
			before := len(d.app.sessions)
			d.newSession()
			if len(d.app.sessions) > before {
				d.closeSession(len(d.app.sessions) - 1)
			}
		default:
			modals[i%len(modals)].run()
		}
		pumpMessages()
		ops++
	}
	return ops
}

// TestLongRunResourceStress is opt-in only (OPSTOOL_LONGRUN_STRESS=1). It
// records throughput, TotalAlloc, heap after GC, ring trimming and GDI/USER
// watermark for four workloads and writes an optional JSON report.
func TestLongRunResourceStress(t *testing.T) {
	if os.Getenv("OPSTOOL_LONGRUN_STRESS") != "1" {
		t.Skip("set OPSTOOL_LONGRUN_STRESS=1 to run the opt-in long-running resource stress")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	seconds := longRunEnvInt("OPSTOOL_LONGRUN_SECONDS", 5)
	warmMS := longRunEnvInt("OPSTOOL_LONGRUN_WARMUP_MS", 2000)
	ringCap := longRunEnvInt("OPSTOOL_LONGRUN_RING_CAP", 10000)
	ringBytes := uint64(longRunEnvInt("OPSTOOL_LONGRUN_RING_BYTES", 4<<20))
	if ringCap < 16 {
		ringCap = 16
	}
	if ringBytes < 64<<10 {
		ringBytes = 64 << 10
	}

	cpuPath := strings.TrimSpace(os.Getenv("OPSTOOL_LONGRUN_CPUPROFILE"))
	if cpuPath != "" {
		if err := os.MkdirAll(filepath.Dir(cpuPath), 0o755); err != nil {
			t.Fatalf("prepare cpuprofile dir: %v", err)
		}
		f, err := os.Create(cpuPath)
		if err != nil {
			t.Fatalf("create cpuprofile: %v", err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			t.Fatalf("start cpuprofile: %v", err)
		}
		// Stop before closing the file: StopCPUProfile flushes the profile.
		defer func() {
			pprof.StopCPUProfile()
			_ = f.Close()
		}()
	}

	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.sessions = mockSessions()
	d.app.active = 0
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	wapi.SetWindowPos(d.hwnd, 0, 0, 0, d.px(1280), d.px(800), 0x0002|0x0004)
	buf, _, ok := newIconBitmap(0, d.px(1280))
	if !ok {
		t.Fatalf("allocate longrun surface %d", d.px(1280))
	}
	defer buf.release()

	// Warm up caches once before the baseline snapshot. Do not include these
	// counts in the measured phase reports.
	warm := time.Duration(warmMS) * time.Millisecond
	warmRing := tracer.NewRingWithLimits(ringCap, ringBytes)
	_ = longRunEventPhase(warmRing, warm)
	warmRing = nil
	d.app.module = moduleSQL
	_ = longRunSwitchPhase(d, buf, warm)
	_ = longRunModalEditorPhase(t, d, buf, warm)
	pumpMessages()
	runtime.GC()
	debug.FreeOSMemory()
	base := longRunSnapshotNow()

	// --- Phase 1: high-frequency ring event feed ---------------------------
	ring := tracer.NewRingWithLimits(ringCap, ringBytes)
	before1 := longRunSnapshotNow()
	start1 := time.Now()
	var ops1 int64
	pg1, pu1 := longRunWatchPeak(func() { ops1 = longRunEventPhase(ring, time.Duration(seconds)*time.Second) })
	sec1 := time.Since(start1).Seconds()
	after1 := longRunSnapshotNow()
	ringLen, ringTotal, ringSQL, ringEvicted := ring.Len(), ring.Total(), ring.SQLBytes(), ring.EvictedByBytes()
	checks := map[string]string{}
	ringBounded := ringLen > 0 && ringLen <= ringCap && ringSQL <= ringBytes && ringTotal > int64(ringLen)
	checks["ring_bounded"] = fmt.Sprintf("%t len=%d cap=%d sql=%d max=%d total=%d", ringBounded, ringLen, ringCap, ringSQL, ringBytes, ringTotal)
	if ringLen <= 0 || ringLen > ringCap {
		t.Errorf("ring exceeded capacity: len=%d cap=%d", ringLen, ringCap)
	}
	if ringTotal <= int64(ringLen) {
		t.Errorf("ring never trimmed: total=%d len=%d", ringTotal, ringLen)
	}
	if ringSQL > ringBytes {
		t.Errorf("ring SQL bytes %d over max %d", ringSQL, ringBytes)
	}
	if ringEvicted <= 0 {
		t.Errorf("expected ring trimming to be exercised: total=%d evictedByBytes=%d", ringTotal, ringEvicted)
	}
	checks["ring_trim"] = fmt.Sprintf("total=%d evictedByBytes=%d sqlBytes=%d", ringTotal, ringEvicted, ringSQL)
	t.Logf("LONGRUN ring: cap=%d len=%d total=%d sqlBytes=%d evictedByBytes=%d", ringCap, ringLen, ringTotal, ringSQL, ringEvicted)

	phases := make([]longRunPhaseReport, 0, 4)
	addPhase := func(name string, ops int64, sec float64, before, after longRunSnapshot, pg, pu int) {
		pr := longRunPhaseReport{Name: name, Ops: ops, Seconds: sec, ThroughputSec: float64(ops) / sec,
			AllocBytes: after.totalAlloc - before.totalAlloc, BytesPerOp: float64(after.totalAlloc-before.totalAlloc) / float64(ops),
			HeapBefore: before.heapAlloc, HeapAfter: after.heapAlloc,
			GDIStart: before.gdi, GDIEnd: after.gdi, GDIPeak: pg,
			USERStart: before.user, USEREnd: after.user, USERPeak: pu,
			WSBefore: before.workingSet, WSAfter: after.workingSet, GoroutineEnd: after.goroutines}
		phases = append(phases, pr)
		t.Logf("LONGRUN %-12s ops=%d sec=%.3f throughput=%.0f/s alloc=%d B (%.1f B/op) heap=%d->%d gdi=%d->%d(peak %d) user=%d->%d(peak %d) ws=%d->%d gor=%d",
			name, ops, sec, pr.ThroughputSec, pr.AllocBytes, pr.BytesPerOp, pr.HeapBefore, pr.HeapAfter,
			pr.GDIStart, pr.GDIEnd, pr.GDIPeak, pr.USERStart, pr.USEREnd, pr.USERPeak, pr.WSBefore, pr.WSAfter, pr.GoroutineEnd)
	}
	addPhase("event-ring", ops1, sec1, before1, after1, pg1, pu1)

	// --- Phase 2: modules + SQL tab switching ------------------------------
	before2 := longRunSnapshotNow()
	start2 := time.Now()
	var ops2 int64
	pg2, pu2 := longRunWatchPeak(func() { ops2 = longRunSwitchPhase(d, buf, time.Duration(seconds)*time.Second) })
	sec2 := time.Since(start2).Seconds()
	after2 := longRunSnapshotNow()
	addPhase("switch-tabs", ops2, sec2, before2, after2, pg2, pu2)

	// --- Phase 3: modal open/close + editor tab churn ----------------------
	before3 := longRunSnapshotNow()
	start3 := time.Now()
	var ops3 int64
	pg3, pu3 := longRunWatchPeak(func() { ops3 = longRunModalEditorPhase(t, d, buf, time.Duration(seconds)*time.Second) })
	sec3 := time.Since(start3).Seconds()
	after3 := longRunSnapshotNow()
	addPhase("modal-editor", ops3, sec3, before3, after3, pg3, pu3)

	// Let final messages drain before post-GC process counts.
	pumpMessages()
	runtime.GC()
	debug.FreeOSMemory()
	final := longRunSnapshotNow()
	t.Logf("LONGRUN baseline gdi=%d user=%d heap=%d ws=%d gor=%d; final gdi=%d user=%d heap=%d ws=%d gor=%d",
		base.gdi, base.user, base.heapAlloc, base.workingSet, base.goroutines,
		final.gdi, final.user, final.heapAlloc, final.workingSet, final.goroutines)

	// Thresholds are documented in docs/LONGRUN_RESOURCE_STRESS.md. Hard
	// failures are deliberately larger than the measurement noise band.
	if final.gdi > base.gdi+2 {
		t.Errorf("GDI handle waterline rose after warmup: %d -> %d", base.gdi, final.gdi)
	}
	if final.user > base.user+8 {
		t.Errorf("USER handle waterline rose after warmup: %d -> %d", base.user, final.user)
	}
	if final.heapAlloc > base.heapAlloc+(16<<20) && final.heapAlloc > base.heapAlloc*125/100 {
		t.Errorf("heap after GC grew: %d -> %d", base.heapAlloc, final.heapAlloc)
	}
	if final.goroutines > base.goroutines+4 {
		t.Errorf("goroutines did not return to baseline: %d -> %d", base.goroutines, final.goroutines)
	}

	checks["gdi_converged"] = fmt.Sprintf("%t %d->%d", final.gdi <= base.gdi+2, base.gdi, final.gdi)
	checks["user_converged"] = fmt.Sprintf("%t %d->%d", final.user <= base.user+8, base.user, final.user)
	checks["heap_after_gc"] = fmt.Sprintf("%t %d->%d", final.heapAlloc <= base.heapAlloc+(16<<20) || final.heapAlloc <= base.heapAlloc*125/100, base.heapAlloc, final.heapAlloc)
	checks["goroutines"] = fmt.Sprintf("%t %d->%d", final.goroutines <= base.goroutines+4, base.goroutines, final.goroutines)

	verdict := "PASS"
	for k, v := range checks {
		if strings.HasPrefix(v, "false") {
			verdict = "FAIL"
			t.Logf("LONGRUN CHECK FAIL %s: %s", k, v)
		}
	}
	rep := longRunReport{Timestamp: time.Now().Format(time.RFC3339), SecondsPerPhase: float64(seconds), WarmupMS: warmMS,
		Baseline: longRunPhaseReport{Name: "baseline-after-warmup", HeapBefore: base.heapAlloc, HeapAfter: base.heapAlloc,
			GDIStart: base.gdi, GDIEnd: base.gdi, USERStart: base.user, USEREnd: base.user,
			WSBefore: base.workingSet, WSAfter: base.workingSet, GoroutineEnd: base.goroutines},
		Phases: phases, RingCapacity: ringCap, RingMaxBytes: ringBytes, RingLen: ringLen, RingTotal: ringTotal,
		RingSQLBytes: ringSQL, RingEvicted: ringEvicted, Verdict: verdict, Checks: checks}
	// Deterministic check ordering for humans and diffable JSON.
	keys := make([]string, 0, len(checks))
	for k := range checks {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("LONGRUN CHECK %s: %s", k, checks[k])
	}
	if path := strings.TrimSpace(os.Getenv("OPSTOOL_LONGRUN_REPORT")); path != "" {
		data, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			t.Fatalf("marshal longrun report: %v", err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("prepare report dir: %v", err)
		}
		if err := os.WriteFile(path, append(data, '\n'), 0o600); err != nil {
			t.Fatalf("write longrun report: %v", err)
		}
		t.Logf("LONGRUN report written: %s", path)
	}
	if mp := strings.TrimSpace(os.Getenv("OPSTOOL_LONGRUN_MEMPROFILE")); mp != "" {
		f, err := os.Create(mp)
		if err != nil {
			t.Fatalf("create memprofile: %v", err)
		}
		runtime.GC()
		if err := pprof.WriteHeapProfile(f); err != nil {
			_ = f.Close()
			t.Fatalf("write memprofile: %v", err)
		}
		_ = f.Close()
		t.Logf("LONGRUN memprofile written: %s", mp)
	}
	if verdict != "PASS" {
		t.Fatalf("long-run resource verdict=%s; see checks above", verdict)
	}
}
