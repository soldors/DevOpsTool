package main

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"
	"unsafe"

	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
)

const (
	reclaimTrigger  = 4 << 20
	reclaimIdle     = 4 << 20
	reclaimDelay    = 2 * time.Second
	reclaimCooldown = 5 * time.Second
)

// All scheduling state belongs to the UI thread. The timer and worker only post callbacks.
type memoryReclaimer struct {
	enabled                    bool
	timer                      *time.Timer
	generation                 uint64
	dropped                    uint64
	lastDrop, next, lastOutput time.Time
	checkLast, running         bool
	minimizeTimer              *time.Timer
	minimizeGeneration         uint64
}

func (r *memoryReclaimer) stop() {
	r.generation++
	if r.timer != nil {
		r.timer.Stop()
		r.timer = nil
	}
}

func (r *memoryReclaimer) note(now time.Time, size uint64, last bool) bool {
	if now.Sub(r.lastDrop) > reclaimDelay && r.dropped < reclaimTrigger {
		r.dropped = 0
	}
	r.lastDrop = now
	r.dropped += size
	r.checkLast = r.checkLast || last
	return !r.running && (r.checkLast || r.dropped >= reclaimTrigger)
}

func (d *nativeWindow) memoryDropped(size uint64, last bool) {
	if d.closed || !d.reclaim.enabled || (size == 0 && !last) {
		return
	}
	if d.reclaim.note(time.Now(), size, last) {
		d.scheduleReclaim()
	}
}

func (d *nativeWindow) scheduleReclaim() {
	d.scheduleReclaimAfter(reclaimDelay)
}

func (d *nativeWindow) scheduleReclaimAfter(delay time.Duration) {
	r := &d.reclaim
	r.stop()
	gen := r.generation
	r.timer = time.AfterFunc(delay, func() {
		d.postToUI(func() { d.tryReclaim(gen) })
	})
}

func (d *nativeWindow) reclaimBusy() bool {
	if d.exportUI.busy() || d.app.api.pending || d.app.api.batch.active || time.Since(d.reclaim.lastOutput) < reclaimDelay {
		return true
	}
	for _, s := range d.app.sessions {
		if s != nil && (s.running || s.runID != "" || s.streamExport != nil && s.streamExport.active || s.gridEdit != nil && s.gridEdit.committing) {
			return true
		}
	}
	for _, s := range d.app.ssh.sessions {
		if s != nil && (s.status == sshConnecting || s.sftpTrans != nil && s.sftpTrans.pending) {
			return true
		}
	}
	for _, s := range d.app.tracer.sessions {
		if s != nil && s.status == tracerRecording {
			return true
		}
	}
	return false
}

func (d *nativeWindow) tryReclaim(gen uint64) {
	r := &d.reclaim
	if d.closed || r.generation != gen || r.running {
		return
	}
	r.timer = nil
	busy := d.reclaimBusy()
	if wait := time.Until(r.next); busy || wait > 0 {
		// Refresh at the debounce boundary even when GC has to wait.
		resetProcessMemorySample()
		d.invalidate()
		if busy {
			wait = max(reclaimDelay, wait)
		}
		d.scheduleReclaimAfter(wait)
		return
	}
	d.startMemoryReclaim(reclaimAutomatic)
}

func (d *nativeWindow) clearReclaimCaches() {
	releaseShadowCache()
	d.app.tracer.viewCache = nil
	d.app.audit.rowsCache = nil
	for _, s := range d.app.sessions {
		if s != nil && s.result != nil {
			for _, set := range s.result.allSets() {
				if set != nil {
					set.orderCache = resultOrderCache{}
					set.colWidthCache = resultWidthCache{}
				}
			}
		}
	}
}

type reclaimMode uint8

const (
	reclaimAutomatic reclaimMode = iota
	reclaimMinimized
	reclaimManual
)

// Only an explicit click opts into paging out the Windows working set.
// Background checks, including minimize, only release unused Go heap pages.
var setProcessWorkingSetSize = syscall.NewLazyDLL("kernel32.dll").NewProc("SetProcessWorkingSetSize")
var trimWorkingSet = func() {
	if setProcessWorkingSetSize.Find() == nil {
		setProcessWorkingSetSize.Call(^uintptr(0), ^uintptr(0), ^uintptr(0))
	}
}

func (d *nativeWindow) reclaimMemoryNow() {
	if d.closed {
		return
	}
	if d.reclaim.running {
		d.setToast("正在整理内存…")
		return
	}
	if d.reclaimBusy() {
		d.memoryDropped(reclaimTrigger, true)
		d.setToast("当前有在途任务，完成后自动整理内存")
		return
	}
	d.startMemoryReclaim(reclaimManual)
}

// Minimize and tab-close timers are independent: restoring must not cancel
// the pending tab check, even if the minimize callback is already queued.
func (d *nativeWindow) cancelMinimizeReclaim() {
	r := &d.reclaim
	r.minimizeGeneration++
	if r.minimizeTimer != nil {
		r.minimizeTimer.Stop()
		r.minimizeTimer = nil
	}
}

func (d *nativeWindow) scheduleMinimizeReclaim() {
	r := &d.reclaim
	if d.closed || !r.enabled || r.minimizeTimer != nil {
		return
	}
	gen := r.minimizeGeneration
	r.minimizeTimer = time.AfterFunc(reclaimDelay, func() {
		d.postToUI(func() { d.tryMinimizeReclaim(gen) })
	})
}

func (d *nativeWindow) tryMinimizeReclaim(gen uint64) {
	r := &d.reclaim
	if gen != r.minimizeGeneration {
		return
	}
	d.cancelMinimizeReclaim()
	if d.closed || !d.home.minimized || r.running || d.reclaimBusy() {
		return
	}
	d.startMemoryReclaim(reclaimMinimized)
}

func (d *nativeWindow) startMemoryReclaim(mode reclaimMode) {
	r := &d.reclaim
	var before uint64
	var beforeOK bool
	if mode == reclaimManual {
		before, beforeOK = currentPrivateMemoryMB()
	}
	r.stop()
	if mode == reclaimManual {
		d.cancelMinimizeReclaim()
	}
	large := r.dropped >= reclaimTrigger || r.checkLast
	r.dropped, r.checkLast, r.running = 0, false, true
	d.clearReclaimCaches()
	go func() {
		didGC := true
		if mode == reclaimAutomatic {
			didGC = reclaimHeap(large, runtime.ReadMemStats, runtime.GC, debug.FreeOSMemory)
		} else {
			runtime.GC()
			debug.FreeOSMemory()
			if mode == reclaimManual {
				trimWorkingSet()
			}
		}
		d.postToUI(func() {
			r.running = false
			if didGC {
				r.next = time.Now().Add(reclaimCooldown)
			}
			resetProcessMemorySample()
			if mode == reclaimManual {
				after, ok := currentPrivateMemoryMB()
				switch {
				case !ok:
					d.setToast("内存已整理")
				case beforeOK && after < before:
					d.setToast(fmt.Sprintf("已整理内存：%d MB → %d MB", before, after))
				default:
					d.setToast(fmt.Sprintf("内存已整理，当前 %d MB", after))
				}
			} else {
				d.invalidate()
			}
			if !d.closed && (r.checkLast || r.dropped >= reclaimTrigger) {
				d.scheduleReclaim()
			}
		})
	}()
}

// For tab checks collect first, then return sufficiently large idle spans.
// Never trim the Windows working set on this path.
func reclaimHeap(large bool, read func(*runtime.MemStats), gc, release func()) bool {
	var m runtime.MemStats
	read(&m)
	idle := func() bool { return m.HeapIdle >= m.HeapReleased+reclaimIdle }
	if !large {
		if idle() {
			release()
			return true
		}
		return false
	}
	if m.HeapAlloc < reclaimTrigger && !idle() {
		return false
	}
	gc()
	read(&m)
	if idle() {
		release()
	}
	return true
}

// Cheap estimates only signal a collection opportunity. Never walk every SQL cell.
func sqlDropSize(res *resultSnapshot) uint64 {
	if res == nil {
		return 0
	}
	var total uint64
	for _, set := range res.allSets() {
		if set == nil || set.raw == nil {
			continue
		}
		cellSize := uint64(unsafe.Sizeof(core.Cell{}))
		if cellSize < 24 {
			// 386 interface+string headers are 16 B but each Cell still owns
			// interface/backing data; keep a conservative 24 B floor so the
			// reclaim signal does not fall below the same logical budget.
			cellSize = 24
		}
		total += uint64(len(set.raw.Rows)) * (uint64(unsafe.Sizeof(core.Row{})) + uint64(len(set.columns))*cellSize)
	}
	return total
}

// dropAPIResponse releases response buffers and reports dropped bytes. Passing
// last=true requests an idle check on tab closure even when the
// response body itself is small.
func (d *nativeWindow) dropAPIResponse(a *apiState, resetSession bool, last ...bool) {
	n := uint64(len(a.respRawBody)) + uint64(cap(a.respFindMatches))*uint64(unsafe.Sizeof([]int{})) + uint64(len(a.respFindMatches))*2*uint64(unsafe.Sizeof(int(0)))
	if a.response != nil {
		n += uint64(cap(a.response.tree))*uint64(unsafe.Sizeof(apiJSONNode{})) + uint64(len(a.response.body)) + uint64(cap(a.response.lineIndex.starts))*uint64(unsafe.Sizeof(int(0)))
	}
	if resetSession {
		apiClearResponseSession(a)
	} else {
		a.releaseResponseBody()
	}
	isLast := len(last) > 0 && last[0]
	d.memoryDropped(n, isLast)
}
func sshDropSize(s *sshSession, grids bool) uint64 {
	var n uint64
	for _, line := range s.scrollback {
		n += uint64(len(line.text)) + uint64(len(line.cells))*uint64(unsafe.Sizeof(termCell{}))
	}
	if grids {
		for _, g := range []*termGrid{s.mainGrid, s.altGrid} {
			if g != nil {
				n += uint64(g.rows) * uint64(g.cols) * uint64(unsafe.Sizeof(termCell{}))
			}
		}
	}
	return n
}
func traceDropSize(s *tracerSession) uint64 {
	n := s.ring.SQLBytes() + uint64(s.ring.Len()+len(s.replay))*uint64(unsafe.Sizeof(tracer.TraceEvent{}))
	for _, ev := range s.replay {
		n += uint64(len(ev.SQL))
	}
	return n
}
