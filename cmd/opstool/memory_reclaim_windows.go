package main

import (
	"runtime"
	"runtime/debug"
	"time"
	"unsafe"

	"opstool/internal/adapters/tracer"
	"opstool/internal/core"
)

const (
	reclaimTrigger  = 8 << 20
	reclaimIdle     = 8 << 20
	reclaimDelay    = 2 * time.Second
	reclaimCooldown = 10 * time.Second
)

// All scheduling state belongs to the UI thread. The timer and worker only post callbacks.
type memoryReclaimer struct {
	enabled                    bool
	timer                      *time.Timer
	generation                 uint64
	dropped                    uint64
	lastDrop, next, lastOutput time.Time
	checkLast, running         bool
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
	r := &d.reclaim
	r.stop()
	gen := r.generation
	r.timer = time.AfterFunc(max(reclaimDelay, time.Until(r.next)), func() {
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
	if d.reclaimBusy() || time.Now().Before(r.next) {
		d.scheduleReclaim()
		return
	}
	releaseShadowCache()
	d.app.tracer.viewCache = nil
	d.app.audit.rowsCache = nil
	for _, s := range d.app.sessions {
		if s != nil && s.result != nil {
			s.result.orderCache = resultOrderCache{}
			s.result.colWidthCache = resultWidthCache{}
		}
	}
	large := r.dropped >= reclaimTrigger || r.checkLast
	r.dropped, r.checkLast, r.running = 0, false, true
	go func() {
		didGC := reclaimHeap(large, runtime.ReadMemStats, runtime.GC, debug.FreeOSMemory)
		d.postToUI(func() {
			r.running = false
			if didGC {
				r.next = time.Now().Add(reclaimCooldown)
				d.invalidate()
			}
			if !d.closed && (r.checkLast || r.dropped >= reclaimTrigger) {
				d.scheduleReclaim()
			}
		})
	}()
}

// FreeOSMemory runs its own GC. For large drops / last-tab checks, run a
// preliminary GC first so freshly released objects become HeapIdle, then
// release idle physical pages via debug.FreeOSMemory when enough accumulated.
// Never trim the Windows working set directly.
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
	if res == nil || res.raw == nil {
		return 0
	}
	return uint64(len(res.raw.Rows)) * (uint64(unsafe.Sizeof(core.Row{})) + uint64(len(res.columns))*uint64(unsafe.Sizeof(core.Cell{})))
}

// dropAPIResponse releases response buffers and reports dropped bytes. Passing
// last=true lets closing the final tab trigger an idle heap check even when the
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
