package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

type processRow struct {
	name, lower, pidText string
	pid, threads         uint32
	workingSet           uint64
	known                bool
}

var readMemory = kernel.NewProc("K32GetProcessMemoryInfo")

func workingSet(pid uint32) (uint64, bool) {
	const queryLimited = 0x1000
	h, err := syscall.OpenProcess(queryLimited, false, pid)
	if err != nil {
		return 0, false
	}
	defer syscall.CloseHandle(h)
	var m struct {
		size, faults   uint32
		peak, resident uintptr
		_              [6]uintptr
	}
	m.size = uint32(unsafe.Sizeof(m))
	ok, _, _ := readMemory.Call(uintptr(h), uintptr(unsafe.Pointer(&m)), uintptr(m.size))
	return uint64(m.resident), ok != 0
}

func readProcesses(stop, done <-chan struct{}) ([]processRow, error) {
	h, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer syscall.CloseHandle(h)
	var entry syscall.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	rows := make([]processRow, 0, 128)
	memoryOK := readMemory.Find() == nil
	for err = syscall.Process32First(h, &entry); err == nil; err = syscall.Process32Next(h, &entry) {
		select {
		case <-stop:
			return nil, nil
		case <-done:
			return nil, nil
		default:
		}
		name := syscall.UTF16ToString(entry.ExeFile[:])
		row := processRow{name: name, lower: strings.ToLower(name), pid: entry.ProcessID, pidText: strconv.FormatUint(uint64(entry.ProcessID), 10), threads: entry.Threads}
		if memoryOK && row.pid != 0 {
			row.workingSet, row.known = workingSet(row.pid)
		}
		rows = append(rows, row)
	}
	if err != syscall.ERROR_NO_MORE_FILES {
		return nil, err
	}
	return rows, nil
}

type processTable struct {
	bar                     widget.ScrollBar
	query                   host.Edit
	rows, filtered          []processRow
	stop                    chan struct{}
	lastQuery               string
	sorted                  host.CommandID
	descending              bool
	offset, capacity, wheel int
	dirty, failed           bool
	when                    time.Time
	body                    gfx.Rect
}

func (t *processTable) cancel() {
	if t.stop != nil {
		close(t.stop)
		t.stop = nil
	}
}

// Enumeration belongs to the visible process page, independent of the
// chart ticker. Never query memory on the UI thread or in Draw.
func (d *dashboard) refreshProcesses(w *host.Window) {
	t := &d.list
	t.cancel()
	if !d.processes || d.stop == nil && !t.when.IsZero() {
		return
	}
	stop := make(chan struct{})
	t.stop = stop
	paused, rate := d.stop == nil, d.rate()
	d.workers.Add(1)
	go func() {
		defer d.workers.Done()
		ticker := time.NewTicker(rate)
		defer ticker.Stop()
		for {
			rows, err := readProcesses(stop, w.Done())
			when := time.Now()
			w.Post(func() {
				if t.stop != stop {
					return
				}
				t.failed = err != nil
				if err == nil {
					t.rows, t.when, t.dirty = rows, when, true
				}
				w.Invalidate()
			})
			if paused {
				return
			}
			select {
			case <-w.Done():
				return
			case <-stop:
				return
			case <-ticker.C:
			}
		}
	}()
}

func (t *processTable) prepare() {
	if !t.dirty && t.lastQuery == t.query.Value {
		return
	}
	if t.query.Value != t.lastQuery {
		t.offset, t.wheel = 0, 0
		t.lastQuery = t.query.Value
	}
	if t.sorted == 0 {
		t.sorted, t.descending = byMemory, true
	}
	q := strings.ToLower(strings.TrimSpace(t.lastQuery))
	clear(t.filtered)
	t.filtered = t.filtered[:0]
	for _, row := range t.rows {
		if q == "" || strings.Contains(row.lower, q) || strings.Contains(row.pidText, q) {
			t.filtered = append(t.filtered, row)
		}
	}
	slices.SortFunc(t.filtered, func(a, b processRow) int {
		var n int
		switch t.sorted {
		case byName:
			n = cmp.Compare(a.lower, b.lower)
		case byPID:
			n = cmp.Compare(a.pid, b.pid)
		case byThreads:
			n = cmp.Compare(a.threads, b.threads)
		case byMemory:
			if a.known != b.known {
				if a.known {
					return -1
				}
				return 1
			}
			n = cmp.Compare(a.workingSet, b.workingSet)
		}
		if n == 0 {
			return cmp.Compare(a.pid, b.pid)
		}
		if t.descending {
			return -n
		}
		return n
	})
	t.dirty = false
}

func (t *processTable) scroll(delta int) {
	if len(t.filtered) <= t.capacity || t.capacity == 0 {
		t.offset = 0
		return
	}
	// Keep a partial last page anchored instead of repeating rows from
	// the preceding page. Wheel motion within full pages still moves by row.
	if t.offset >= len(t.filtered) {
		t.offset = (len(t.filtered) - 1) / t.capacity * t.capacity
	}
	if delta > 0 && t.offset+t.capacity < len(t.filtered) {
		t.offset = min(t.offset+delta, len(t.filtered)-t.capacity)
	} else if delta < 0 {
		t.offset = max(0, t.offset+delta)
	}
}

func (d *dashboard) Drag(_ host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if cmd != scrollList || !d.processes {
		return false
	}
	d.list.offset = d.list.bar.Drag(p.Y, start)
	return true
}

func (d *dashboard) Wheel(p gfx.Point, delta int) {
	t := &d.list
	b := t.body
	if !d.processes || p.X < b.Left || p.Y < b.Top || p.X >= b.Right || p.Y >= b.Bottom {
		return
	}
	t.wheel += delta
	t.scroll(-3 * (t.wheel / 120))
	t.wheel %= 120
}

func (t *processTable) activate(cmd host.CommandID) {
	switch cmd {
	case clearSearch:
		t.query.Value = ""
		t.query.RequestFocus()
	case previous:
		t.scroll(-t.capacity)
	case nextPage:
		if t.offset+t.capacity < len(t.filtered) {
			t.offset += t.capacity
		}
	case byName, byPID, byThreads, byMemory:
		if cmd == t.sorted {
			t.descending = !t.descending
		} else {
			t.sorted, t.descending = cmd, cmd == byMemory || cmd == byThreads
		}
		t.dirty, t.offset, t.wheel = true, 0, 0
	}
}
