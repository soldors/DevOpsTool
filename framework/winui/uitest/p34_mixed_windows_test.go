package uitest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/widget"
	"golang.org/x/sys/windows"
)

const (
	p34CmdTable host.CommandID = 101
	p34CmdText  host.CommandID = 102
	p34CmdDiff  host.CommandID = 103

	p34EnvMinutes   = "WINUI_P34_MIXED_MINUTES"
	p34MillionTotal = 1_000_000
	p34SmallTotal   = 200
	p34GWChild      = 5
)

var (
	p34Kernel32    = windows.NewLazySystemDLL("kernel32.dll")
	p34MemInfoProc = p34Kernel32.NewProc("K32GetProcessMemoryInfo")
	p34User32      = windows.NewLazySystemDLL("user32.dll")
	p34GuiResProc  = p34User32.NewProc("GetGuiResources")
	p34FindWinProc = p34User32.NewProc("FindWindowExW")
	p34GetWinProc  = p34User32.NewProc("GetWindow")
)

type p34MemCounters struct {
	size, faults             uint32
	peakWorkingSet           uintptr
	workingSet               uintptr
	quotaPeakPagedPoolUsage  uintptr
	quotaPagedPoolUsage      uintptr
	quotaPeakNonPagedPoolUse uintptr
	quotaNonPagedPoolUsage   uintptr
	pagefileUsage            uintptr
	peakPagefileUsage        uintptr
	privateUsage             uintptr
}

func p34ProcessMemory() (priv, working uint64, err error) {
	var c p34MemCounters
	c.size = uint32(unsafe.Sizeof(c))
	ok, _, callErr := p34MemInfoProc.Call(^uintptr(0), uintptr(unsafe.Pointer(&c)), uintptr(c.size))
	if ok == 0 || c.privateUsage == 0 {
		return 0, 0, fmt.Errorf("K32GetProcessMemoryInfo failed ok=%d err=%v", ok, callErr)
	}
	return uint64(c.privateUsage), uint64(c.workingSet), nil
}

func p34Handles() (int, int, error) {
	g, _, _ := p34GuiResProc.Call(uintptr(windows.CurrentProcess()), 0)
	u, _, _ := p34GuiResProc.Call(uintptr(windows.CurrentProcess()), 1)
	if g == 0 || u == 0 {
		return 0, 0, fmt.Errorf("GetGuiResources failed g=%d u=%d", g, u)
	}
	return int(g), int(u), nil
}

func p34CountEdits(parent uintptr) int {
	if parent == 0 {
		return 0
	}
	cls, _ := windows.UTF16PtrFromString("EDIT")
	n, after := 0, uintptr(0)
	for n < 256 {
		h, _, _ := p34FindWinProc.Call(parent, after, uintptr(unsafe.Pointer(cls)), 0)
		if h == 0 {
			break
		}
		n++
		after = h
	}
	return n
}

func p34FirstChild(parent uintptr) uintptr {
	h, _, _ := p34GetWinProc.Call(parent, p34GWChild)
	return h
}

// p34Timers tracks every time.AfterFunc timer so shutdown stops all of them.
type p34Timers struct {
	mu      sync.Mutex
	timers  map[*time.Timer]struct{}
	closed  bool
	created int64
}

func newP34Timers() *p34Timers {
	return &p34Timers{timers: make(map[*time.Timer]struct{})}
}

func (ts *p34Timers) after(d time.Duration, fn func()) bool {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.closed {
		return false
	}
	var t *time.Timer
	t = time.AfterFunc(d, func() {
		ts.mu.Lock()
		delete(ts.timers, t)
		c := ts.closed
		ts.mu.Unlock()
		if !c {
			fn()
		}
	})
	ts.timers[t] = struct{}{}
	ts.created++
	return true
}

func (ts *p34Timers) stopAll() int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.closed = true
	n := len(ts.timers)
	for t := range ts.timers {
		t.Stop()
	}
	ts.timers = make(map[*time.Timer]struct{})
	return n
}

func (ts *p34Timers) live() int {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return len(ts.timers)
}

// p34MillionRows generates fixed values on demand without per-row storage.
type p34MillionRows struct {
	pool        []string
	cellCalls   int64
	rowCalls    int64
	minCell     int
	maxCell     int
	version     uint64
	applyCalls  int
	appliedEdit int
}

func newP34MillionRows() *p34MillionRows {
	m := &p34MillionRows{pool: make([]string, 256)}
	for i := range m.pool {
		m.pool[i] = fmt.Sprintf("合成行-%d-固定值\t\"v%d\"", i, i*7%101)
	}
	m.resetCounts()
	return m
}

func (m *p34MillionRows) resetCounts() {
	m.cellCalls, m.rowCalls = 0, 0
	m.minCell, m.maxCell = 0, -1
}

func (m *p34MillionRows) counts() (int64, int64) { return m.cellCalls, m.rowCalls }

func (m *p34MillionRows) RowKey(i int) uint64 {
	m.rowCalls++
	if i < 0 || i >= p34MillionTotal {
		return 0
	}
	return uint64(i + 1)
}

func (m *p34MillionRows) CellText(i int, col uint64) string {
	m.cellCalls++
	if m.maxCell < m.minCell {
		m.minCell, m.maxCell = i, i
	} else {
		m.minCell, m.maxCell = min(m.minCell, i), max(m.maxCell, i)
	}
	return m.pool[(i*31+int(col)*7)%len(m.pool)]
}

func (m *p34MillionRows) TableVersion() uint64 { return m.version }

func (m *p34MillionRows) ApplyTableBatch(v uint64, edits []widget.TableBatchEdit) error {
	if v != m.version {
		return errors.New("p34 synthetic version mismatch")
	}
	m.applyCalls++
	m.appliedEdit += len(edits)
	m.version++
	return nil
}

type p34SmallTable struct {
	keys                []uint64
	pool                []string
	cellCalls, rowCalls int64
}

func newP34SmallTable() *p34SmallTable {
	s := &p34SmallTable{keys: make([]uint64, p34SmallTotal), pool: make([]string, 64)}
	for i := range s.keys {
		s.keys[i] = uint64(500001 + i)
		s.pool[i%64] = fmt.Sprintf("小行-%d", i)
	}
	return s
}

func (s *p34SmallTable) RowKey(i int) uint64 {
	s.rowCalls++
	if i < 0 || i >= len(s.keys) {
		return 0
	}
	return s.keys[i]
}

func (s *p34SmallTable) CellText(i int, col uint64) string {
	s.cellCalls++
	return s.pool[(i+int(col))%len(s.pool)]
}

func (s *p34SmallTable) counts() (int64, int64) { return s.cellCalls, s.rowCalls }

type p34CountingLog struct {
	reads int64 // first word: 8-byte aligned on 386 for sync/atomic
	src   *widget.BoundedLogSource
}

func (l *p34CountingLog) Len() int { return l.src.Len() }
func (l *p34CountingLog) At(i int) widget.LogEntry {
	atomic.AddInt64(&l.reads, 1)
	return l.src.At(i)
}
func (l *p34CountingLog) Generation() uint64  { return l.src.Generation() }
func (l *p34CountingLog) LineID(i int) uint64 { return l.src.LineID(i) }
func (l *p34CountingLog) IndexOfLineID(id uint64) (int, bool) {
	return l.src.IndexOfLineID(id)
}

func p34BuildSparseLog(total, maxLines int, qA string, everyA int, qB string, everyB int) (*widget.BoundedLogSource, int) {
	b := widget.NewBoundedLogSource(widget.BoundedLogConfig{MaxLines: maxLines, MaxBytes: 32 << 20, MaxLineBytes: 8192})
	var sb strings.Builder
	wantB := 0
	lowerB := strings.ToLower(qB)
	for i := 0; i < total; i++ {
		text := fmt.Sprintf("synthetic row %06d plain deterministic text", i)
		if everyA > 0 && i%everyA == 17 {
			text += " " + qA
		}
		if everyB > 0 && qB != "" && i%everyB == 31 {
			text += " " + strings.ToLower(qB)
		}
		if qB != "" {
			wantB += strings.Count(strings.ToLower(text), lowerB)
		}
		sb.WriteString(text)
		sb.WriteString("\r\n")
	}
	raw := []byte(sb.String())
	for pos := 0; pos < len(raw); {
		n := min(len(raw)-pos, 4097+pos%97)
		b.AppendChunk(raw[pos : pos+n])
		pos += n
	}
	return b, wantB
}

type p34View struct {
	tag         string
	staticOnly  bool
	mountEdit   bool
	edit        host.Edit
	frames      int
	dark        bool
	lastDrawErr error

	table       widget.Table
	cols        []widget.Column
	million     *p34MillionRows
	small       *p34SmallTable
	useMillion  bool
	forceTotal  int
	onlyTable   bool
	cumCellOps  int64
	cumRowOps   int64
	lastCellCnt int64
	lastRowCnt  int64
	lastMinCell int
	lastMaxCell int

	tv        widget.TextView
	bigLog    *p34CountingLog
	smallLog  *p34CountingLog
	useBigLog bool
	dv        widget.DiffView
}

func newP34View(tag string, cols []widget.Column) *p34View {
	v := &p34View{
		tag: tag, mountEdit: true,
		edit: host.Edit{Value: "p34-synthetic-edit", Placeholder: "合成输入"},
		cols: cols,
	}
	v.million = newP34MillionRows()
	v.small = newP34SmallTable()
	v.useMillion = true
	return v
}

func (v *p34View) tableSrc() widget.TableRows {
	if v.forceTotal > 0 {
		return v.million
	}
	if v.useMillion {
		return v.million
	}
	return v.small
}

func (v *p34View) tableTotal() int {
	if v.forceTotal > 0 {
		return v.forceTotal
	}
	if v.useMillion {
		return p34MillionTotal
	}
	return len(v.small.keys)
}

func (v *p34View) Draw(f *host.Frame) {
	v.frames++
	b, px, c := f.Bounds, f.Px, f.Theme
	if b.Right <= b.Left || b.Bottom <= b.Top {
		return
	}
	f.Fill(b, c.PageCanvas)
	if v.staticOnly {
		f.Fill(gfx.Rect{Left: b.Left + px(10), Top: b.Top + px(10), Right: b.Right - px(10), Bottom: b.Bottom - px(10)}, c.CardSurface)
		f.Text(gfx.Rect{Left: b.Left + px(20), Top: b.Top + px(30), Right: b.Right - px(20), Bottom: b.Top + px(60)},
			gfx.FontBodyBold, c.Text, "P34-STATIC-RECLAIM", gfx.AlignLeft)
		f.Raster.Line(f.DC, gfx.Point{X: b.Left + px(20), Y: b.Top + px(70)}, gfx.Point{X: b.Right - px(20), Y: b.Top + px(70)}, c.Accent, 2)
		f.Raster.Circle(f.DC, gfx.Point{X: b.Left + px(40), Y: b.Top + px(110)}, px(10), c.Success, 0)
		return
	}
	editBox := gfx.Rect{Left: b.Left + px(12), Top: b.Top + px(6), Right: b.Right - px(12), Bottom: b.Top + px(36)}
	if v.mountEdit {
		if _, err := f.Edit(f.ID(1), &v.edit, editBox, b); err != nil {
			v.lastDrawErr = err
		}
	}
	rTable := gfx.Rect{Left: b.Left + px(12), Top: b.Top + px(44), Right: b.Right - px(12), Bottom: b.Top + px(205)}
	src := v.tableSrc()
	if v.useMillion || v.forceTotal > 0 {
		v.million.resetCounts()
	} else {
		v.small.cellCalls, v.small.rowCalls = 0, 0
	}
	v.table.Draw(f, f.ID(10), p34CmdTable, rTable, v.cols, v.tableTotal(), src)
	v.lastCellCnt, v.lastRowCnt = src.(interface{ counts() (int64, int64) }).counts()
	if m, ok := src.(*p34MillionRows); ok {
		v.lastMinCell, v.lastMaxCell = m.minCell, m.maxCell
	} else {
		v.lastMinCell, v.lastMaxCell = -1, -1
	}
	v.cumCellOps += v.lastCellCnt
	v.cumRowOps += v.lastRowCnt
	if v.onlyTable {
		return
	}
	rText := gfx.Rect{Left: b.Left + px(12), Top: b.Top + px(212), Right: b.Right - px(12), Bottom: b.Top + px(322)}
	tvSrc := v.bigLog
	if !v.useBigLog || tvSrc == nil {
		tvSrc = v.smallLog
	}
	if tvSrc != nil {
		v.tv.Draw(f, f.ID(20), p34CmdText, rText, tvSrc)
	}
	rDiff := gfx.Rect{Left: b.Left + px(12), Top: b.Top + px(328), Right: b.Right - px(12), Bottom: b.Bottom - px(10)}
	v.dv.Draw(f, f.ID(40), p34CmdDiff, rDiff)
}

func (v *p34View) Activate(*host.Window, host.WidgetID, host.CommandID) {}

type p34ModalView struct {
	edit   host.Edit
	frames int
}

func (v *p34ModalView) Draw(f *host.Frame) {
	v.frames++
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.CardSurface)
	f.Text(gfx.Rect{Left: b.Left + px(16), Top: b.Top + px(10), Right: b.Right - px(16), Bottom: b.Top + px(38)},
		gfx.FontBodyBold, c.Text, "P34 模态输入验证", gfx.AlignLeft)
	box := gfx.Rect{Left: b.Left + px(16), Top: b.Top + px(48), Right: b.Right - px(16), Bottom: b.Top + px(80)}
	_, _ = f.Edit(f.ID(1), &v.edit, box, b)
}

func (*p34ModalView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

type p34TempView struct {
	edit   host.Edit
	tv     widget.TextView
	src    widget.LogSource
	frames int
}

func (v *p34TempView) Draw(f *host.Frame) {
	v.frames++
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.CardSurface)
	box := gfx.Rect{Left: b.Left + px(12), Top: b.Top + px(10), Right: b.Right - px(12), Bottom: b.Top + px(42)}
	_, _ = f.Edit(f.ID(1), &v.edit, box, b)
	if v.src != nil {
		v.tv.Draw(f, f.ID(2), 0, gfx.Rect{Left: b.Left + px(12), Top: b.Top + px(52), Right: b.Right - px(12), Bottom: b.Bottom - px(12)}, v.src)
	}
}

func (*p34TempView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

// --- Records shared with validator and PowerShell script ---

type p34CounterSet struct {
	GDI          int    `json:"gdi"`
	User         int    `json:"user"`
	HeapAlloc    uint64 `json:"heap_alloc"`
	PrivateBytes uint64 `json:"private_bytes"`
	WorkingSet   uint64 `json:"working_set"`
	Goroutines   int    `json:"goroutines"`
	DIBEst       int64  `json:"dib_est"`
}

type p34Sample struct {
	Kind         string `json:"kind"`
	Arch         string `json:"arch"`
	RelMS        int64  `json:"rel_ms"`
	Stage        string `json:"stage"`
	Round        int    `json:"round"`
	Minute       int    `json:"minute"`
	GDI          int    `json:"gdi"`
	User         int    `json:"user"`
	HeapAlloc    uint64 `json:"heap_alloc"`
	PrivateBytes uint64 `json:"private_bytes"`
	WorkingSet   uint64 `json:"working_set"`
	Goroutines   int    `json:"goroutines"`
	DIBEst       int64  `json:"dib_est"`
	EditChildren int    `json:"edit_children"`
	CellTextOps  int64  `json:"cell_text_ops"`
	TextReads    int64  `json:"text_reads"`
	DiffJumps    int    `json:"diff_jumps"`
	Reclaims     int    `json:"reclaims"`
	Config       string `json:"config"`
}

type p34NetSet struct {
	GDI          int64 `json:"gdi"`
	User         int64 `json:"user"`
	HeapAlloc    int64 `json:"heap_alloc"`
	PrivateBytes int64 `json:"private_bytes"`
	Goroutines   int64 `json:"goroutines"`
	DIBEst       int64 `json:"dib_est"`
}

type p34SegmentStat struct {
	Count      int     `json:"count"`
	PrivateAvg float64 `json:"private_avg"`
	HeapAvg    float64 `json:"heap_avg"`
}

type p34Segments struct {
	Early p34SegmentStat `json:"early"`
	Mid   p34SegmentStat `json:"mid"`
	Late  p34SegmentStat `json:"late"`
}

type p34Summary struct {
	Arch             string        `json:"arch"`
	RequestedMinutes float64       `json:"requested_minutes"`
	EffectiveNS      int64         `json:"effective_ns"`
	EffectiveSeconds float64       `json:"effective_seconds"`
	TargetNS         int64         `json:"target_ns"`
	WarmupRounds     int           `json:"warmup_rounds"`
	CompletedRounds  int           `json:"completed_rounds"`
	MinRounds        int           `json:"min_rounds"`
	ProgressSteps    int64         `json:"progress_steps"`
	MinuteRecords    int           `json:"minute_records"`
	Samples          int           `json:"samples"`
	Complete         bool          `json:"complete"`
	Base             p34CounterSet `json:"baseline"`
	Peak             p34CounterSet `json:"peak"`
	Final            p34CounterSet `json:"final"`
	PostRun          p34CounterSet `json:"post_run"`
	Net              p34NetSet     `json:"net"`
	MaxSampleGapMS   int64         `json:"max_sample_gap_ms"`
	Modals           int           `json:"modals"`
	Reclaims         int           `json:"reclaims"`
	CloseCancels     int           `json:"close_cancels"`
	BatchRejects     int           `json:"batch_rejects"`
	SearchCancels    int           `json:"search_cancels"`
	TextCompletions  int           `json:"text_completions"`
	TableChecks      int           `json:"table_checks"`
	DiffJumps        int           `json:"diff_jumps"`
	TimersCreated    int64         `json:"timers_created"`
	Segments         p34Segments   `json:"segments"`
	MemoryStatus     string        `json:"memory_status"`
	MemoryNote       string        `json:"memory_note"`
}

func p34CounterSetOf(s p34Sample) p34CounterSet {
	return p34CounterSet{GDI: s.GDI, User: s.User, HeapAlloc: s.HeapAlloc, PrivateBytes: s.PrivateBytes,
		WorkingSet: s.WorkingSet, Goroutines: s.Goroutines, DIBEst: s.DIBEst}
}

func p34CounterIdentity(a, b p34CounterSet) bool {
	return a.GDI == b.GDI && a.User == b.User && a.HeapAlloc == b.HeapAlloc &&
		a.PrivateBytes == b.PrivateBytes && a.WorkingSet == b.WorkingSet &&
		a.Goroutines == b.Goroutines && a.DIBEst == b.DIBEst
}

func p34MakeSegments(samples []p34Sample) p34Segments {
	var rows []p34Sample
	for _, s := range samples {
		if s.Kind == "sample" && s.Stage == "periodic" {
			rows = append(rows, s)
		}
	}
	avg := func(part []p34Sample) p34SegmentStat {
		if len(part) == 0 {
			return p34SegmentStat{}
		}
		var priv, heap uint64
		for _, s := range part {
			priv += s.PrivateBytes
			heap += s.HeapAlloc
		}
		n := float64(len(part))
		return p34SegmentStat{Count: len(part), PrivateAvg: float64(priv) / n, HeapAvg: float64(heap) / n}
	}
	n := len(rows)
	if n == 0 {
		return p34Segments{}
	}
	if n < 3 {
		return p34Segments{Early: avg(rows[:1]), Mid: avg(rows[n/2 : min(n, n/2+1)]), Late: avg(rows[n-1:])}
	}
	i1 := max(1, n/3)
	i2 := max(i1+1, 2*n/3)
	return p34Segments{Early: avg(rows[:i1]), Mid: avg(rows[i1:i2]), Late: avg(rows[i2:])}
}

func p34MaxSampleGap(samples []p34Sample) int64 {
	var prev int64
	var maxGap int64
	seen := false
	for _, s := range samples {
		if s.Kind != "sample" {
			continue
		}
		if seen {
			gap := s.RelMS - prev
			if gap > maxGap {
				maxGap = gap
			}
		}
		prev, seen = s.RelMS, true
	}
	return maxGap
}

// p34ValidateRun enforces report invariants mirrored by stress-mixed.ps1.
func p34ValidateRun(samples []p34Sample, sum p34Summary, goarch string) error {
	if goarch == "" || sum.Arch != goarch {
		return fmt.Errorf("arch mismatch summary=%q actual=%q", sum.Arch, goarch)
	}
	if !sum.Complete {
		return errors.New("summary complete flag is false")
	}
	targetFromMin := int64(sum.RequestedMinutes * float64(time.Minute))
	if sum.TargetNS <= 0 || sum.EffectiveNS < sum.TargetNS-1000 || sum.EffectiveNS < targetFromMin-1000 {
		return fmt.Errorf("effective duration too short: effective_ns=%d target_ns=%d target_from_min=%d", sum.EffectiveNS, sum.TargetNS, targetFromMin)
	}
	if math.Abs(sum.EffectiveSeconds-float64(sum.EffectiveNS)/1e9) > 1e-3 {
		return fmt.Errorf("effective_seconds %v inconsistent with effective_ns %d", sum.EffectiveSeconds, sum.EffectiveNS)
	}
	if sum.MinRounds < 1 || sum.CompletedRounds < sum.MinRounds {
		return fmt.Errorf("rounds below minimum: completed=%d min=%d", sum.CompletedRounds, sum.MinRounds)
	}
	if sum.RequestedMinutes >= 30 && (sum.CompletedRounds < 30 || sum.MinRounds < 30) {
		return fmt.Errorf("long run completed rounds too few: %d (min %d)", sum.CompletedRounds, sum.MinRounds)
	}
	if sum.Samples != len(samples) || len(samples) < 6 {
		return fmt.Errorf("sample count mismatch: summary=%d rows=%d (need >=6)", sum.Samples, len(samples))
	}

	var baseRow, finalRow, postRow *p34Sample
	var periodicRows, minuteRows, reclaimRows []p34Sample
	stages := map[string]bool{}
	for i := range samples {
		s := &samples[i]
		if s.Arch != goarch {
			return fmt.Errorf("row %d arch %q != %q", i, s.Arch, goarch)
		}
		if s.GDI <= 0 || s.User <= 0 || s.HeapAlloc == 0 || s.Goroutines <= 0 {
			return fmt.Errorf("row %d zero/invalid counters", i)
		}
		if s.PrivateBytes == 0 {
			return fmt.Errorf("row %d private_bytes is 0 (read failure cannot pose as success)", i)
		}
		if s.DIBEst < 0 || s.RelMS < 0 {
			return fmt.Errorf("row %d negative dib_est/rel_ms", i)
		}
		if i > 0 && s.RelMS < samples[i-1].RelMS {
			return fmt.Errorf("non-monotonic rel_ms at row %d: %d < %d", i, s.RelMS, samples[i-1].RelMS)
		}
		stages[s.Stage] = true
		switch s.Kind {
		case "sample":
			switch s.Stage {
			case "baseline":
				if baseRow != nil {
					return errors.New("duplicate baseline sample")
				}
				baseRow = s
			case "final":
				if finalRow != nil {
					return errors.New("duplicate final sample")
				}
				finalRow = s
			case "periodic":
				periodicRows = append(periodicRows, *s)
			}
		case "minute":
			minuteRows = append(minuteRows, *s)
		case "reclaim":
			reclaimRows = append(reclaimRows, *s)
		default:
			return fmt.Errorf("row %d unknown kind %q", i, s.Kind)
		}
	}
	for _, st := range []string{"baseline", "periodic", "final", "reclaim_before", "reclaim_hidden", "reclaim_restored", "post_run"} {
		if !stages[st] {
			return fmt.Errorf("missing required stage %q", st)
		}
	}
	if baseRow == nil || finalRow == nil {
		return errors.New("missing baseline/final sample rows")
	}
	for i := range samples {
		if samples[i].Stage == "post_run" {
			if postRow != nil {
				return errors.New("duplicate post_run row")
			}
			postRow = &samples[i]
		}
	}
	if postRow == nil {
		return errors.New("missing post_run convergence row")
	}
	if !p34CounterIdentity(p34CounterSetOf(*baseRow), sum.Base) ||
		!p34CounterIdentity(p34CounterSetOf(*finalRow), sum.Final) ||
		!p34CounterIdentity(p34CounterSetOf(*postRow), sum.PostRun) {
		return errors.New("summary baseline/final/post_run counters do not match sample rows")
	}
	if samples[0].Stage != "baseline" || samples[len(samples)-1].Stage != "post_run" ||
		finalRow.Round != sum.CompletedRounds || postRow.Round != sum.CompletedRounds ||
		finalRow.RelMS-baseRow.RelMS < sum.EffectiveNS/int64(time.Millisecond) {
		return errors.New("sample timeline or final rounds disagree with summary")
	}
	if baseRow.Config == "" || baseRow.Config != finalRow.Config || baseRow.EditChildren != finalRow.EditChildren || baseRow.EditChildren <= 0 {
		return fmt.Errorf("baseline/final state mismatch: cfg %q vs %q children %d vs %d",
			baseRow.Config, finalRow.Config, baseRow.EditChildren, finalRow.EditChildren)
	}
	for _, p := range periodicRows {
		if p.Config != baseRow.Config || p.EditChildren != baseRow.EditChildren {
			return fmt.Errorf("periodic sample not at steady state config: %q != %q", p.Config, baseRow.Config)
		}
	}
	if finalRow.GDI > baseRow.GDI || finalRow.User > baseRow.User {
		return fmt.Errorf("post-warmup handle growth: GDI %d->%d USER %d->%d", baseRow.GDI, finalRow.GDI, baseRow.User, finalRow.User)
	}
	if sum.Net.GDI != int64(finalRow.GDI-baseRow.GDI) || sum.Net.User != int64(finalRow.User-baseRow.User) {
		return errors.New("summary net handle deltas mismatch final-baseline")
	}
	if len(periodicRows) < 1 || (sum.RequestedMinutes >= 30 && len(periodicRows) < 60) {
		return fmt.Errorf("insufficient steady periodic samples: %d", len(periodicRows))
	}
	maxGap := p34MaxSampleGap(samples)
	if maxGap > 30_000 || maxGap != sum.MaxSampleGapMS {
		return fmt.Errorf("max sample gap %d ms (summary %d) exceeds 30s or summary mismatch", maxGap, sum.MaxSampleGapMS)
	}
	if sum.MinuteRecords != len(minuteRows) {
		return fmt.Errorf("minute record count mismatch: summary=%d rows=%d", sum.MinuteRecords, len(minuteRows))
	}
	needMinutes := int(math.Floor(sum.RequestedMinutes))
	if len(minuteRows) < needMinutes {
		return fmt.Errorf("minute progress records %d < requested minutes %d", len(minuteRows), needMinutes)
	}
	for i := 1; i < len(minuteRows); i++ {
		if minuteRows[i].Round <= minuteRows[i-1].Round {
			return fmt.Errorf("minute record %d had no completed round progress (%d <= %d)", i, minuteRows[i].Round, minuteRows[i-1].Round)
		}
	}
	reclaimCfg := map[string]string{}
	recBefore, recHidden, recRestored := 0, 0, 0
	for _, r := range reclaimRows {
		if prev, ok := reclaimCfg[r.Stage]; ok && prev != r.Config {
			return fmt.Errorf("reclaim stage %s config changed: %q vs %q", r.Stage, prev, r.Config)
		}
		reclaimCfg[r.Stage] = r.Config
		switch r.Stage {
		case "reclaim_before":
			recBefore++
		case "reclaim_hidden":
			recHidden++
		case "reclaim_restored":
			recRestored++
		}
	}
	// At most one in-flight cycle may be interrupted by clean shutdown after the end checkpoint.
	if recRestored != sum.Reclaims || recBefore < recRestored || recBefore > recRestored+1 ||
		recHidden < recRestored || recHidden > recBefore {
		return fmt.Errorf("reclaim stage counts inconsistent: before=%d hidden=%d restored=%d summaryReclaims=%d",
			recBefore, recHidden, recRestored, sum.Reclaims)
	}
	if sum.Modals < 1 || sum.Reclaims < 1 || sum.CloseCancels < 1 || sum.BatchRejects < 1 || sum.SearchCancels < 1 ||
		sum.TextCompletions < 1 || sum.TableChecks < 1 || sum.DiffJumps < 1 {
		return errors.New("incomplete scenario coverage")
	}
	if sum.RequestedMinutes >= 30 && (sum.Modals < 30 || sum.Reclaims < 10 || sum.TextCompletions < 10) {
		return errors.New("long run scenario coverage too small")
	}
	if sum.MemoryStatus != "stable" && sum.MemoryStatus != "needs_review" {
		return fmt.Errorf("invalid memory_status %q", sum.MemoryStatus)
	}
	if sum.MemoryNote == "" {
		return errors.New("memory_note must describe segment comparison")
	}
	if sum.PostRun.Goroutines > sum.Base.Goroutines+4 {
		return fmt.Errorf("post-run goroutine count did not converge: base=%d post=%d", sum.Base.Goroutines, sum.PostRun.Goroutines)
	}
	return nil
}

func p34EmitJSONLine(prefix string, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		fmt.Fprintf(os.Stdout, "%s_ERROR %v\n", prefix, err)
		return
	}
	fmt.Fprintf(os.Stdout, "%s %s\n", prefix, data)
}

func wantAValue(b *widget.BoundedLogSource, q string) int {
	n := 0
	for i := 0; i < b.Len(); i++ {
		if strings.Contains(b.At(i).Text, q) {
			n++
		}
	}
	return n
}

// --- Million-row Table viewport, O(1) select-all and batch limit guard ---

func TestP34MillionTableViewportAndBatchGuard(t *testing.T) {
	cols := []widget.Column{{Key: 1, Label: "A", Width: 90}, {Key: 2, Label: "B", Width: 120}, {Key: 3, Label: "C", Width: 80}}
	million := newP34MillionRows()
	var tb widget.Table
	var cs widget.CellSelection
	tb.CellSelection = &cs
	tb.Editor = &widget.CellEditor{Editable: func(uint64, uint64) bool { return true }, Apply: func(widget.CellTarget, string) error { return nil }}
	batch := &widget.TableBatchEditor{}

	if !tb.SelectAllCells(million, p34MillionTotal, cols) || !cs.Active() {
		t.Fatal("SelectAllCells on million rows failed")
	}
	rows, colsN := cs.Size(cols)
	if rows != p34MillionTotal || colsN != len(cols) {
		t.Fatalf("CellSelection.Size = (%d,%d) want (%d,%d)", rows, colsN, p34MillionTotal, len(cols))
	}
	if million.cellCalls != 0 {
		t.Fatalf("SelectAllCells materialized %d CellText calls", million.cellCalls)
	}
	cs.Clear()
	if cs.Active() {
		t.Fatal("CellSelection.Clear left selection active")
	}
	if !tb.SelectAllCells(million, 0, cols) || cs.Active() {
		t.Fatal("empty total should clear selection and return true")
	}
	if !tb.SelectAllCells(million, p34MillionTotal, cols) {
		t.Fatal("re-select all failed")
	}
	allocs := testing.AllocsPerRun(20, func() {
		_, err := batch.Fill(&tb, million, p34MillionTotal, cols, "x")
		if !errors.Is(err, widget.ErrBatchLimit) {
			t.Errorf("Fill err=%v want ErrBatchLimit", err)
		}
	})
	if million.applyCalls != 0 || million.appliedEdit != 0 {
		t.Fatalf("rejected limit batch committed writes: applyCalls=%d edits=%d", million.applyCalls, million.appliedEdit)
	}
	if million.cellCalls > 8 {
		t.Fatalf("rejected limit batch materialized cell text calls=%d", million.cellCalls)
	}
	t.Logf("million select-all O(1) Size=(%d,%d) rejected Fill allocs/op=%.1f CellText calls total=%d apply_calls=%d", rows, colsN, allocs, million.cellCalls, million.applyCalls)

	if _, err := widget.ParseTableTSV(strings.Repeat("a\tb\tc\r\n", 50_000), widget.TableTextLimits{MaxRows: 100, MaxCells: 1000}); !errors.Is(err, widget.ErrTableTSVLimit) {
		t.Fatalf("ParseTableTSV over limit err=%v want ErrTableTSVLimit", err)
	}
	if _, err := widget.ParseTableTSV("a\tb\tc\r\n", widget.TableTextLimits{}); err != nil {
		t.Fatalf("small TSV parse failed: %v", err)
	}

	var v *p34View
	err := host.Run(func(a *host.App) error {
		v = newP34View("viewport-unit", cols)
		v.onlyTable = true
		w, e := a.Open(host.Options{Title: "P34 viewport unit", Width: 520, Height: 300, Theme: gfx.DefaultTheme(false)}, v)
		if e != nil {
			return e
		}
		defer w.Close()
		h := win32.Active()
		if h == 0 {
			return errors.New("viewport HWND missing")
		}
		v.useMillion = true
		for _, mode := range []int{p34SmallTotal, p34MillionTotal, p34MillionTotal} {
			v.forceTotal = mode
			v.table.Offset = 123
			w.Invalidate()
			win32.Update(h)
			vis := v.table.Visible
			end := min(mode, v.table.Offset+vis)
			if vis <= 0 {
				return errors.New("visible rows <= 0")
			}
			if v.lastCellCnt != int64(vis*len(cols)) || v.lastMinCell < v.table.Offset || v.lastMaxCell >= end {
				return fmt.Errorf("viewport draw total=%d offset=%d vis=%d cells=%d range=[%d,%d) want vis*cols=%d within [%d,%d)",
					mode, v.table.Offset, vis, v.lastCellCnt, v.lastMinCell, v.lastMaxCell, vis*len(cols), v.table.Offset, end)
			}
			t.Logf("P34 viewport total=%d offset=%d visible=%d cell_text_calls=%d row_key_calls=%d", mode, v.table.Offset, vis, v.lastCellCnt, v.lastRowCnt)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestP34ReclaimGDIAndRestoreSerial verifies the exact P17 hidden GDI-drop and
// P14 restore pixel contract on a single isolated cycle without concurrent GDI
// churn from other scenario windows. It complements the concurrent cycles in
// TestP34MixedResources.
func TestP34ReclaimGDIAndRestoreSerial(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	timers := newP34Timers()
	defer timers.stopAll()
	err := host.Run(func(a *host.App) error {
		v := &p34View{tag: "serial-reclaim", staticOnly: true, mountEdit: false}
		w, err := a.Open(host.Options{Title: "P34 serial reclaim", Width: 380, Height: 250, Theme: gfx.DefaultTheme(false)}, v)
		if err != nil {
			return err
		}
		hwnd := win32.Active()
		if hwnd == 0 {
			w.Close()
			return errors.New("serial reclaim HWND missing")
		}
		w.Invalidate()
		win32.Update(hwnd)
		shot := w.Snapshot()
		if shot == nil || len(shot.Pix) == 0 {
			w.Close()
			return errors.New("serial reclaim initial snapshot missing")
		}
		before := append([]byte(nil), shot.Pix...)
		gBefore, _, err := p34Handles()
		if err != nil {
			w.Close()
			return err
		}
		start := time.Now()
		w.Hide()
		timers.after(2300*time.Millisecond, func() {
			w.Post(func() {
				defer w.Close()
				if elapsed := time.Since(start); elapsed < 2*time.Second {
					t.Errorf("serial reclaim fired before 2s deadline: %v", elapsed)
				}
				gHidden, _, herr := p34Handles()
				if herr != nil || gHidden >= gBefore {
					t.Errorf("serial hidden reclaim did not drop GDI: before=%d hidden=%d err=%v", gBefore, gHidden, herr)
				}
				hs := w.Snapshot()
				if hs == nil || !bytes.Equal(hs.Pix, before) {
					t.Errorf("serial hidden snapshot differs from pre-hide")
				}
				gAfterSnap, _, _ := p34Handles()
				if gAfterSnap > gHidden {
					t.Errorf("serial hidden Snapshot retained GDI: hidden=%d afterSnap=%d", gHidden, gAfterSnap)
				}
				w.Show()
				win32.Update(hwnd)
				gRestored, _, _ := p34Handles()
				rs := w.Snapshot()
				if !win32.IsWindowVisible(hwnd) || rs == nil || !bytes.Equal(rs.Pix, before) {
					t.Errorf("serial restored frame mismatch or not visible")
				}
				if gRestored > gBefore {
					t.Errorf("serial restore grew GDI: before=%d restored=%d", gBefore, gRestored)
				}
				t.Logf("P34 serial reclaim arch=%s gdi_before=%d gdi_hidden=%d gdi_after_hidden_snap=%d gdi_restored=%d hidden_equal=%v restored_equal=%v",
					runtime.GOARCH, gBefore, gHidden, gAfterSnap, gRestored, hs != nil && bytes.Equal(hs.Pix, before), rs != nil && bytes.Equal(rs.Pix, before))
			})
		})
		return nil
	})
	timers.stopAll()
	if err != nil {
		t.Fatal(err)
	}
}

// --- Large text shards, sparse matches, cancel/replace, close stale callbacks ---

func TestP34TextViewStaleCallbackAndCancelIsolation(t *testing.T) {
	const totalLines = 40_000
	big, wantBetaCI := p34BuildSparseLog(totalLines, 60_000, "ALPHA_NEEDLE", 733, "beta_needle", 1301)
	if big.Len() != totalLines {
		t.Fatalf("bounded log len=%d want %d (shards/CRLF split)", big.Len(), totalLines)
	}
	wrap := &p34CountingLog{src: big}
	qA := "ALPHA_NEEDLE"
	tv := &widget.TextView{}
	tv.SetSearch(nil, wrap, qA, true, widget.SearchOptions{MaxMatches: 8192, BatchLines: 128})
	for i := 0; i < 4; i++ {
		tv.StepSearchBatch(wrap)
	}
	tv.CancelSearch()
	frozen := tv.SearchStats().CachedMatches
	for i := 0; i < 8; i++ {
		tv.StepSearchBatch(wrap)
	}
	if tv.SearchStats().CachedMatches != frozen {
		t.Fatalf("cancelled search grew matches from %d to %d", frozen, tv.SearchStats().CachedMatches)
	}
	tv.SetSearch(nil, wrap, "BETA_NEEDLE", false, widget.SearchOptions{MaxMatches: 8192, BatchLines: 128})
	for tv.StepSearchBatch(wrap) {
	}
	if got := tv.SearchStats().CachedMatches; got != wantBetaCI || wantBetaCI == 0 {
		t.Fatalf("replaced search matches=%d want %d", got, wantBetaCI)
	}

	smallCap := &widget.TextView{}
	smallCap.SetSearch(nil, wrap, qA, true, widget.SearchOptions{MaxMatches: 5, BatchLines: 97})
	for smallCap.StepSearchBatch(wrap) {
	}
	seen := map[string]bool{}
	for i := 0; i < 9; i++ {
		smallCap.NextMatch(nil, wrap)
		for smallCap.StepSearchBatch(wrap) {
		}
		m, ok := smallCap.CurrentMatch()
		if !ok {
			t.Fatalf("NextMatch %d found no current match: %+v", i, smallCap.SearchStats())
		}
		txt := wrap.At(m.Index).Text
		if m.StartByte < 0 || m.EndByte > len(txt) || txt[m.StartByte:m.EndByte] != qA {
			t.Fatalf("bad sparse match span %+v", m)
		}
		if smallCap.SearchStats().CachedMatches > 5 {
			t.Fatalf("cache cap exceeded: %d > 5", smallCap.SearchStats().CachedMatches)
		}
		seen[strconv.Itoa(m.Index)+":"+strconv.Itoa(m.StartByte)] = true
	}
	if len(seen) < 4 {
		t.Fatalf("sparse navigation visited too few distinct matches: %d", len(seen))
	}

	bounded := widget.NewBoundedLogSource(widget.BoundedLogConfig{MaxLines: 1000, MaxBytes: 4 << 20})
	rev0 := bounded.Revision()
	for i := 0; i < 1200; i++ {
		bounded.AppendLine(fmt.Sprintf("line %d", i))
	}
	if bounded.Len() != 1000 || bounded.Revision() <= rev0 || bounded.At(0).Text != "line 200" {
		t.Fatalf("bounded head eviction violated: len=%d rev=%d rev0=%d first=%q", bounded.Len(), bounded.Revision(), rev0, bounded.At(0).Text)
	}
	bounded.Reset()
	if bounded.Len() != 0 {
		t.Fatalf("BoundedLogSource.Reset did not clear lines: %d", bounded.Len())
	}

	runtime.LockOSThread()
	timers := newP34Timers()
	defer timers.stopAll()
	var runErr error
	err := host.Run(func(a *host.App) error {
		keepView := &p34TempView{edit: host.Edit{Value: "keep"}, src: wrap}
		keep, err := a.Open(host.Options{Title: "P34 keep window", Width: 380, Height: 240, Theme: gfx.DefaultTheme(false)}, keepView)
		if err != nil {
			return err
		}
		tgt, err := a.Open(host.Options{Title: "P34 close target", Width: 380, Height: 240, Theme: gfx.DefaultTheme(true)}, &p34TempView{
			edit: host.Edit{Value: "tgt"}, src: wrap,
		})
		if err != nil {
			keep.Close()
			return err
		}
		tvOld := &widget.TextView{}
		// "plain" matches every row so the background worker is guaranteed mid-scan when the window closes.
		tvOld.SetSearch(tgt, big, "plain", true, widget.SearchOptions{MaxMatches: 100_000, BatchLines: 1024})
		tgt.Close()

		finished := false
		finish := func(e error) {
			if finished {
				return
			}
			finished = true
			runErr = e
			keep.Close()
		}
		post := func(fn func()) {
			if finished {
				return
			}
			if !keep.Post(func() {
				if !finished {
					fn()
				}
			}) {
				finish(errors.New("post to keep window failed"))
			}
		}
		_ = post
		tvNew := &widget.TextView{}
		polls, newPolls := 0, 0
		wantMatches := wantAValue(big, qA)
		var checkNew func()
		var checkOld func()
		checkOld = func() {
			if finished {
				return
			}
			if tvOld.SearchStats().ActiveWorkers == 0 {
				frozenOld := tvOld.SearchStats().CachedMatches
				tvNew.SetSearch(keep, big, qA, true, widget.SearchOptions{MaxMatches: 8192, BatchLines: 256})
				timers.after(80*time.Millisecond, func() {
					post(func() {
						if finished {
							return
						}
						if tvOld.SearchStats().CachedMatches != frozenOld {
							finish(fmt.Errorf("closed view search cache mutated after worker exit: %d -> %d", frozenOld, tvOld.SearchStats().CachedMatches))
							return
						}
						checkNew()
					})
				})
				return
			}
			polls++
			if polls > 200 {
				finish(errors.New("old view workers did not exit after target close"))
				return
			}
			timers.after(25*time.Millisecond, func() { post(checkOld) })
		}
		checkNew = func() {
			if finished {
				return
			}
			if !tvNew.SearchStats().Searching && tvNew.SearchStats().ActiveWorkers == 0 {
				if got := tvNew.SearchStats().CachedMatches; got != wantMatches {
					finish(fmt.Errorf("new view search matches=%d want %d", got, wantMatches))
					return
				}
				t.Logf("P34 close-cancel isolation: old frozen matches=%d new matches=%d", tvOld.SearchStats().CachedMatches, wantMatches)
				finish(nil)
				return
			}
			newPolls++
			if newPolls > 200 {
				finish(errors.New("new view window-bound search timeout"))
				return
			}
			timers.after(20*time.Millisecond, func() { post(checkNew) })
		}
		timers.after(0, func() { post(checkOld) })
		return nil
	})
	timers.stopAll()
	if err != nil {
		t.Fatalf("host.Run failed: %v", err)
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
}

// --- Mixed workload state machine (UI-thread timer driven, no UI Sleep) ---

type p34MixedState struct {
	lastProgField int64 // first words: 8-byte aligned on 386 for sync/atomic
	progressField int64

	t      *testing.T
	timers *p34Timers
	cols   []widget.Column

	app      *host.App
	mainW    *host.Window
	auxW     *host.Window
	rw       *host.Window
	hwndMain uintptr
	hwndAux  uintptr
	hwndR    uintptr
	mainView *p34View
	auxView  *p34View
	rView    *p34View

	bigLog           *widget.BoundedLogSource
	bigWrap          *p34CountingLog
	smallLog         *widget.BoundedLogSource
	smallWrap        *p34CountingLog
	queryA           string
	queryB           string
	expectedQBCapped int
	bigDiff          []widget.DiffLine
	smallDiff        []widget.DiffLine
	smallHunks       int

	bTable     widget.Table
	bCS        widget.CellSelection
	bEdit      widget.CellEditor
	bBatch     widget.TableBatchEditor
	scratchLog *widget.BoundedLogSource

	mu      sync.Mutex
	stopped bool
	failMsg string

	stepPosted bool
	action     int
	sub        int
	turn       int

	warmupTarget     int
	warmupRounds     int
	measuring        bool
	completeOK       bool
	targetNS         int64
	requestedMinutes float64
	minRounds        int
	sampleEvery      time.Duration

	t0              time.Time
	measureStart    time.Time
	effectiveNS     int64
	lastSampleAt    time.Time
	lastMinuteRound int
	minuteRecords   int

	rounds          int
	modals          int
	reclaims        int
	closeCancels    int
	batchRejects    int
	searchCancels   int
	textCompletions int
	tableChecks     int
	diffJumps       int

	pollDeadline time.Time
	pollCount    int

	pendingTmp        *host.Window
	pendingTmpView    *p34TempView
	pendingModal      *host.Window
	closedTVFrozen    int
	closedTVFrozenSet bool
	frozenMatches     int

	openWins map[*host.Window]struct{}

	rPix           []byte
	rGBefore       int
	rHideAt        time.Time
	rWantPause     bool
	rPaused        bool
	onRPaused      func()
	warmupReclaims int
	seq            int

	samples  []p34Sample
	peak     p34CounterSet
	baseSet  p34CounterSet
	finalSet p34CounterSet
}

func (s *p34MixedState) touch() {
	atomic.StoreInt64(&s.lastProgField, time.Now().UnixNano())
	atomic.AddInt64(&s.progressField, 1)
}

func (s *p34MixedState) trackOpen(w *host.Window) {
	if s.openWins == nil {
		s.openWins = make(map[*host.Window]struct{})
	}
	s.openWins[w] = struct{}{}
}

func (s *p34MixedState) untrackOpen(w *host.Window) {
	delete(s.openWins, w)
}

func (s *p34MixedState) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}

func (s *p34MixedState) fail(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	s.mu.Lock()
	if s.failMsg == "" {
		s.failMsg = msg
	}
	s.mu.Unlock()
	w := s.mainW
	if w == nil {
		return
	}
	w.Post(func() { s.shutdown() })
}

func (s *p34MixedState) shutdown() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	s.mu.Unlock()
	s.timers.stopAll()
	if s.mainView != nil {
		s.mainView.tv.CancelSearch()
		s.auxView.tv.CancelSearch()
	}
	s.rPix = nil
	for w := range s.openWins {
		w.Close()
	}
	if s.mainW != nil {
		s.mainW.Close()
	}
	if s.auxW != nil {
		s.auxW.Close()
	}
	if s.rw != nil {
		s.rw.Close()
	}
}

func (s *p34MixedState) postUI(w *host.Window, fn func()) {
	if s.isStopped() {
		return
	}
	if !w.Post(func() {
		if !s.isStopped() {
			fn()
		}
	}) {
		s.fail("Post to window failed")
	}
}

func (s *p34MixedState) scheduleStep() {
	if s.isStopped() || s.stepPosted {
		return
	}
	s.stepPosted = true
	if !s.mainW.Post(func() {
		s.stepPosted = false
		s.stepOnce()
	}) {
		s.stepPosted = false
		s.fail("scheduleStep Post failed")
	}
}

func (s *p34MixedState) nextAction() {
	s.action++
	s.sub = 0
	s.turn = 0
	s.scheduleStep()
}

func (s *p34MixedState) stayStep() {
	s.turn++
	s.scheduleStep()
}

// waitUntil polls asynchronously via timer + Post (never sleeps on UI thread).
func (s *p34MixedState) waitUntil(cond func() (bool, error)) {
	s.pollCount = 1
	s.pollDeadline = time.Now().Add(8 * time.Second)
	var tick func()
	tick = func() {
		if s.isStopped() {
			return
		}
		s.touch()
		done, err := cond()
		if err != nil {
			s.fail("wait cond failed: %v", err)
			return
		}
		if done {
			s.nextAction()
			return
		}
		if time.Now().After(s.pollDeadline) {
			s.fail("async wait timeout at action=%d after %d polls", s.action, s.pollCount)
			return
		}
		s.timers.after(15*time.Millisecond, func() {
			s.postUI(s.mainW, tick)
		})
	}
	s.timers.after(10*time.Millisecond, func() {
		s.postUI(s.mainW, tick)
	})
}

func p34DIBEst(hwnds ...uintptr) int64 {
	var sum int64
	for _, h := range hwnds {
		if h == 0 || !win32.IsWindowVisible(h) {
			continue
		}
		c := win32.Client(h)
		w, hh := int64(c.Right-c.Left), int64(c.Bottom-c.Top)
		if w > 0 && hh > 0 {
			sum += w * hh * 4
		}
	}
	return sum
}

func (s *p34MixedState) readCounters(dib int64) (p34CounterSet, bool) {
	g, u, err := p34Handles()
	priv, ws, merr := p34ProcessMemory()
	if err != nil || merr != nil {
		s.fail("resource counter read failed: %v / %v", err, merr)
		return p34CounterSet{}, false
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return p34CounterSet{GDI: g, User: u, HeapAlloc: ms.HeapAlloc, PrivateBytes: priv, WorkingSet: ws,
		Goroutines: runtime.NumGoroutine(), DIBEst: dib}, true
}

func (s *p34MixedState) emitSampleLocked(kind, stage, cfg string, round int, minute int, editChildren int, c p34CounterSet) p34Sample {
	relMS := time.Since(s.t0).Milliseconds()
	smp := p34Sample{
		Kind: kind, Arch: runtime.GOARCH, RelMS: relMS, Stage: stage, Round: round, Minute: minute,
		GDI: c.GDI, User: c.User, HeapAlloc: c.HeapAlloc, PrivateBytes: c.PrivateBytes,
		WorkingSet: c.WorkingSet, Goroutines: c.Goroutines, DIBEst: c.DIBEst,
		EditChildren: editChildren, CellTextOps: s.mainView.cumCellOps + s.auxView.cumCellOps,
		TextReads: atomic.LoadInt64(&s.bigWrap.reads), DiffJumps: s.diffJumps, Reclaims: s.reclaims, Config: cfg,
	}
	p34EmitJSONLine("P34SAMPLE", smp)
	return smp
}

func (s *p34MixedState) emitSample(kind, stage, cfg string, editChildren int) p34Sample {
	c, ok := s.readCounters(p34DIBEst(s.hwndMain, s.hwndAux))
	if !ok {
		return p34Sample{}
	}
	return s.emitSampleLocked(kind, stage, cfg, s.rounds, s.relMinute(), editChildren, c)
}

func (s *p34MixedState) steadyConfig() string {
	return fmt.Sprintf("dpiMain=%d,darkMain=%v,dpiAux=%d,darkAux=%v,editMain=%d,editAux=%d,visMain=%v,visAux=%v,useM=%v,useB=%v,off=%d,sel=%d,tvOff=%d,dvLen=%d,dvOff=%d,focusMain=%v",
		s.mainW.DPI(), s.mainView.dark, s.auxW.DPI(), s.auxView.dark,
		p34CountEdits(s.hwndMain), p34CountEdits(s.hwndAux),
		win32.IsWindowVisible(s.hwndMain), win32.IsWindowVisible(s.hwndAux),
		s.mainView.useMillion, s.mainView.useBigLog,
		s.mainView.table.Offset, s.mainView.table.Selected,
		s.mainView.tv.Offset, len(s.mainView.dv.Lines), s.mainView.dv.Offset,
		win32.Focus() == s.hwndMain)
}

func (s *p34MixedState) applyTheme(w *host.Window, v *p34View, dark bool) {
	if v.dark != dark {
		w.SetTheme(gfx.DefaultTheme(dark))
		v.dark = dark
	}
}

func (s *p34MixedState) setDPI(w *host.Window, hwnd uintptr, dpi int32) error {
	if w.DPI() != dpi {
		win32.Send(hwnd, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0)
	}
	if w.DPI() != dpi {
		return fmt.Errorf("DPI set failed: got %d want %d", w.DPI(), dpi)
	}
	return nil
}

func (s *p34MixedState) alignSteady() error {
	if err := s.setDPI(s.mainW, s.hwndMain, 96); err != nil {
		return err
	}
	if err := s.setDPI(s.auxW, s.hwndAux, 120); err != nil {
		return err
	}
	s.applyTheme(s.mainW, s.mainView, false)
	s.applyTheme(s.auxW, s.auxView, true)
	for _, pair := range []struct {
		w  *host.Window
		v  *p34View
		h  uintptr
		sk uint64
	}{{s.mainW, s.mainView, s.hwndMain, s.mainView.small.keys[3]}, {s.auxW, s.auxView, s.hwndAux, s.auxView.small.keys[5]}} {
		pair.v.mountEdit = true
		pair.v.useMillion = false
		pair.v.useBigLog = false
		pair.v.table.Offset = 0
		pair.v.table.Selected = pair.sk
		pair.v.tv.ClearSearch()
		pair.v.tv.SetSource(pair.w, pair.v.smallLog)
		pair.v.dv.Reset(s.smallDiff)
		pair.v.dv.Offset = 0
		pair.w.Invalidate()
		win32.Update(pair.h)
	}
	win32.SetFocus(s.hwndMain)
	win32.Update(s.hwndMain)
	if s.mainView.lastDrawErr != nil || s.auxView.lastDrawErr != nil {
		return fmt.Errorf("draw errors main=%v aux=%v", s.mainView.lastDrawErr, s.auxView.lastDrawErr)
	}
	if p34CountEdits(s.hwndMain) != 1 || p34CountEdits(s.hwndAux) != 1 {
		return fmt.Errorf("steady native EDIT child mismatch: main=%d aux=%d", p34CountEdits(s.hwndMain), p34CountEdits(s.hwndAux))
	}
	return nil
}

// --- Reclaim worker: continuous back-to-back real 2s hide/reclaim/restore cycles ---

// rCycleBoundary pauses reclaim at a deterministic visible/restored boundary when
// a steady-state sample was requested, otherwise chains the next cycle immediately.
func (s *p34MixedState) rCycleBoundary() {
	if s.isStopped() {
		return
	}
	s.touch()
	if s.rWantPause {
		s.rPaused = true
		s.rw.Show()
		win32.SetFocus(s.hwndMain)
		win32.Send(s.hwndR, 0x6, 0, 0) // WM_ACTIVATE WA_INACTIVE: consistent 1px outer border
		s.rw.Invalidate()
		win32.Update(s.hwndR)
		cb := s.onRPaused
		s.onRPaused = nil
		if cb != nil {
			cb()
		}
		if s.isStopped() {
			return
		}
		s.rPaused = false
		s.rWantPause = false
	}
	s.postUI(s.rw, s.startReclaimCycle)
}

func (s *p34MixedState) requestSteadySample(stage string) {
	if err := s.alignSteady(); err != nil {
		s.fail("pre-sample align steady failed: %v", err)
		return
	}
	s.rWantPause = true
	s.onRPaused = func() {
		if err := s.alignSteady(); err != nil {
			s.fail("pause align steady failed: %v", err)
			return
		}
		s.touch()
		cfg := s.steadyConfig()
		switch stage {
		case "baseline":
			c, ok := s.readCounters(p34DIBEst(s.hwndMain, s.hwndAux))
			if !ok {
				return
			}
			s.baseSet = c
			b := s.emitSampleLocked("sample", "baseline", cfg, 0, 0, p34CountEdits(s.hwndMain), c)
			s.samples = append(s.samples, b)
			s.measuring = true
			s.measureStart = time.Now()
			s.rounds = 0
			s.lastSampleAt = time.Now()
			s.lastMinuteRound = 0
			s.minuteRecords = 0
			s.timers.after(time.Minute, func() { s.postUI(s.mainW, s.minuteDueTick) })
			s.action, s.sub, s.turn = 0, 0, 0
			s.scheduleStep()
		case "periodic":
			p := s.emitSample("sample", "periodic", cfg, p34CountEdits(s.hwndMain))
			if p.GDI == 0 {
				return
			}
			s.samples = append(s.samples, p)
			s.lastSampleAt = time.Now()
			s.action, s.sub, s.turn = 0, 0, 0
			s.scheduleStep()
		case "final":
			f := s.emitSample("sample", "final", cfg, p34CountEdits(s.hwndMain))
			if f.GDI == 0 {
				return
			}
			s.samples = append(s.samples, f)
			s.finalSet = fCounter(f)
			s.completeOK = true
			s.shutdown()
		}
	}
}

func (s *p34MixedState) startReclaimCycle() {
	if s.isStopped() || s.rView == nil {
		return
	}
	if s.rPaused || s.rWantPause {
		s.rCycleBoundary()
		return
	}
	s.touch()
	s.rw.Show()
	// Keep inactive activation state consistent so the 1px outer border is
	// identical in pre-hide, hidden and restored snapshots across multi-window runs.
	win32.SetFocus(s.hwndMain)
	win32.Send(s.hwndR, 0x6, 0, 0) // WM_ACTIVATE WA_INACTIVE
	s.rw.Invalidate()
	win32.Update(s.hwndR)
	if !win32.IsWindowVisible(s.hwndR) {
		s.fail("reclaim worker window not visible before hide")
		return
	}
	c, ok := s.readCounters(p34DIBEst(s.hwndMain, s.hwndAux))
	if !ok {
		return
	}
	snap := s.rw.Snapshot()
	if snap == nil || len(snap.Pix) == 0 {
		s.fail("reclaim pre-hide snapshot missing")
		return
	}
	s.rPix = append(s.rPix[:0], snap.Pix...)
	snap = nil
	s.rGBefore = c.GDI
	if s.measuring {
		beforeRow := s.emitSampleLocked("reclaim", "reclaim_before", "reclaim-visible-static-dpi96-light-v1", s.rounds, s.relMinute(), 0, c)
		s.samples = append(s.samples, beforeRow)
	}
	s.rHideAt = time.Now()
	s.rw.Hide()
	if win32.IsWindowVisible(s.hwndR) {
		s.fail("reclaim worker window still visible right after Hide")
		return
	}
	s.timers.after(2300*time.Millisecond, func() {
		s.postUI(s.rw, s.reclaimCheck)
	})
}

func (s *p34MixedState) relMinute() int {
	if s.measuring && !s.measureStart.IsZero() {
		return int(time.Since(s.measureStart).Milliseconds() / 60000)
	}
	return 0
}

func p34PixelDiffInfo(a, b []byte, w int) string {
	n := min(len(a), len(b))
	count := 0
	minX, minY, maxX, maxY := w, 1<<30, -1, -1
	first := ""
	for i := 0; i+3 < n; i += 4 {
		if a[i] != b[i] || a[i+1] != b[i+1] || a[i+2] != b[i+2] {
			px := (i / 4) % w
			py := (i / 4) / w
			if count == 0 {
				first = fmt.Sprintf("first=(%d,%d) a=%02x%02x%02x b=%02x%02x%02x", px, py, a[i], a[i+1], a[i+2], b[i], b[i+1], b[i+2])
			}
			count++
			if px < minX {
				minX = px
			}
			if px > maxX {
				maxX = px
			}
			if py < minY {
				minY = py
			}
			if py > maxY {
				maxY = py
			}
		}
	}
	return fmt.Sprintf("lenA=%d lenB=%d diffPx=%d bbox=[%d,%d..%d,%d] %s", len(a), len(b), count, minX, minY, maxX, maxY, first)
}

func (s *p34MixedState) reclaimCheck() {
	if s.isStopped() {
		return
	}
	s.touch()
	if elapsed := time.Since(s.rHideAt); elapsed < 2*time.Second {
		s.fail("reclaim fired before 2s deadline: %v", elapsed)
		return
	}
	if win32.IsWindowVisible(s.hwndR) {
		s.fail("reclaim worker became visible while hidden")
		return
	}
	// Sample GDI/Private Bytes before Snapshot so reclaim drop is observed cleanly.
	hiddenCounters, ok := s.readCounters(p34DIBEst(s.hwndMain, s.hwndAux))
	if !ok {
		return
	}
	// Process-wide GDI delta across concurrent rounds is recorded in samples;
	// per-reclaim non-retention is asserted race-free within one UI callback below.
	if s.measuring {
		hRow := s.emitSampleLocked("reclaim", "reclaim_hidden", "reclaim-hidden-static-dpi96-light-v1", s.rounds, s.relMinute(), 0, hiddenCounters)
		s.samples = append(s.samples, hRow)
	}

	hiddenSnap := s.rw.Snapshot()
	if hiddenSnap == nil {
		s.fail("P34 hidden snapshot nil after reclaim")
		return
	}
	if !bytes.Equal(hiddenSnap.Pix, s.rPix) {
		s.fail("P34 hidden snapshot differs from pre-hide frame after reclaim: bounds=%v %s", hiddenSnap.Bounds(), p34PixelDiffInfo(hiddenSnap.Pix, s.rPix, hiddenSnap.Bounds().Dx()))
		return
	}
	hiddenSnap = nil
	gAfterSnap, _, herr := p34Handles()
	if herr != nil {
		s.fail("handles after hidden snapshot: %v", herr)
		return
	}
	if gAfterSnap > hiddenCounters.GDI {
		s.fail("P34 hidden Snapshot retained GDI handles: hidden=%d afterSnapshot=%d", hiddenCounters.GDI, gAfterSnap)
		return
	}

	s.rw.Show()
	win32.SetFocus(s.hwndMain)
	win32.Send(s.hwndR, 0x6, 0, 0) // WM_ACTIVATE WA_INACTIVE
	s.rw.Invalidate()
	win32.Update(s.hwndR)
	if !win32.IsWindowVisible(s.hwndR) {
		s.fail("reclaim worker not visible after Show")
		return
	}
	// P17 order: handle counts after rebuild before Snapshot.
	restoredCounters, ok := s.readCounters(p34DIBEst(s.hwndMain, s.hwndAux))
	if !ok {
		return
	}
	restoredSnap := s.rw.Snapshot()
	restoredEqual := restoredSnap != nil && bytes.Equal(restoredSnap.Pix, s.rPix)
	diffInfo := ""
	if !restoredEqual && restoredSnap != nil {
		diffInfo = fmt.Sprintf("bounds=%v %s", restoredSnap.Bounds(), p34PixelDiffInfo(restoredSnap.Pix, s.rPix, restoredSnap.Bounds().Dx()))
	}
	restoredSnap = nil
	s.rPix = nil
	if !restoredEqual {
		s.fail("P34 restored first frame differs from pre-hide frame: %s", diffInfo)
		return
	}
	if s.measuring {
		s.reclaims++
		rRow := s.emitSampleLocked("reclaim", "reclaim_restored", "reclaim-visible-static-dpi96-light-v1", s.rounds, s.relMinute(), 0, restoredCounters)
		s.samples = append(s.samples, rRow)
	} else {
		s.warmupReclaims++
	}
	s.rCycleBoundary()
}

func (s *p34MixedState) startWatchdog() {
	var tick func()
	tick = func() {
		if s.isStopped() {
			return
		}
		last := atomic.LoadInt64(&s.lastProgField)
		now := time.Now().UnixNano()
		limit := int64(20 * time.Second)
		if now-last > limit {
			s.fail("stall watchdog: no state machine progress for %v", time.Duration(now-last))
			return
		}
		s.timers.after(5*time.Second, func() { s.postUI(s.mainW, tick) })
	}
	s.timers.after(5*time.Second, func() { s.postUI(s.mainW, tick) })
}

// --- Main mixed scenario sequence ---

func (s *p34MixedState) stepOnce() {
	if s.isStopped() {
		return
	}
	s.touch()
	if s.action == 0 {
		s.seq++
	}
	rnd := s.seq
	switch s.action {
	case 0: // Multi-window heterogeneous DPI & theme on persistent windows
		dpis := []int32{96, 120, 144, 168, 192}
		dpi := dpis[rnd%len(dpis)]
		if err := s.setDPI(s.auxW, s.hwndAux, dpi); err != nil {
			s.fail("aux DPI: %v", err)
			return
		}
		s.applyTheme(s.auxW, s.auxView, rnd%2 == 1)
		s.auxW.Invalidate()
		win32.Update(s.hwndAux)
		s.applyTheme(s.mainW, s.mainView, rnd%2 == 1)
		s.mainW.Invalidate()
		win32.Update(s.hwndMain)
		if s.mainView.frames == 0 || s.auxView.frames == 0 {
			s.fail("base windows never drew frames")
			return
		}
		s.nextAction()
	case 1: // Open temp window with native EDIT + async bound search, then close window
		tv := &p34TempView{edit: host.Edit{Value: fmt.Sprintf("p34 tmp %d", s.rounds), Placeholder: "tmp"}, src: s.bigWrap}
		tmp, err := s.app.Open(host.Options{Title: fmt.Sprintf("P34 temp %d %d", os.Getpid(), rnd), Width: 380, Height: 300,
			Theme: gfx.DefaultTheme(rnd%2 == 0)}, tv)
		if err != nil {
			s.fail("temp open: %v", err)
			return
		}
		s.trackOpen(tmp)
		th := win32.Active()
		if th == 0 || th == s.hwndMain || th == s.hwndAux {
			s.fail("temp HWND invalid: th=%#x main=%#x aux=%#x", th, s.hwndMain, s.hwndAux)
			return
		}
		dpis := []int32{192, 168, 144, 120, 96}
		dpi := dpis[rnd%len(dpis)]
		if err := s.setDPI(tmp, th, dpi); err != nil {
			s.fail("temp DPI: %v", err)
			tmp.Close()
			return
		}
		tv.edit.RequestFocus()
		tmp.Invalidate()
		win32.Update(th)
		if tv.frames == 0 || p34CountEdits(th) != 1 {
			s.fail("temp draw/EDIT child missing: frames=%d edits=%d", tv.frames, p34CountEdits(th))
			tmp.Close()
			return
		}
		s.closedTVFrozenSet = false
		// BoundedLogSource triggers a real background worker; query matches every line and
		// MaxMatches is high so the worker is still scanning when tmp.Close() runs.
		tv.tv.SetSearch(tmp, s.bigLog, "plain", true, widget.SearchOptions{MaxMatches: 150_000, BatchLines: 1024})
		tmp.Close() // window close must cancel the bound background search via Done
		s.pendingTmp = tmp
		s.pendingTmpView = tv
		s.nextAction()
	case 2: // Wait temp Done + search worker exit, then verify frozen cache stays unchanged
		s.waitUntil(func() (bool, error) {
			doneClosed := false
			select {
			case <-s.pendingTmp.Done():
				doneClosed = true
			default:
			}
			st := s.pendingTmpView.tv.SearchStats()
			if !doneClosed || st.ActiveWorkers != 0 {
				return false, nil
			}
			if s.closedTVFrozenSet {
				if st.CachedMatches != s.closedTVFrozen {
					return false, fmt.Errorf("closed window search cache changed: %d -> %d", s.closedTVFrozen, st.CachedMatches)
				}
				s.closeCancels++
				s.untrackOpen(s.pendingTmp)
				s.pendingTmp = nil
				s.pendingTmpView = nil
				return true, nil
			}
			s.closedTVFrozenSet = true
			s.closedTVFrozen = st.CachedMatches
			// One extra delayed turn to prove no stale callback lands afterwards.
			s.pollDeadline = time.Now().Add(8 * time.Second)
			return false, nil
		})
	case 3: // EDIT focus & native child unmount/remount on aux window
		s.auxView.mountEdit = false
		s.auxW.Invalidate()
		win32.Update(s.hwndAux)
		if p34CountEdits(s.hwndAux) != 0 {
			s.fail("unmounted native EDIT child still present: count=%d", p34CountEdits(s.hwndAux))
			return
		}
		s.auxView.mountEdit = true
		s.auxW.Invalidate()
		win32.Update(s.hwndAux)
		child := p34FirstChild(s.hwndAux)
		if child == 0 || p34CountEdits(s.hwndAux) != 1 {
			s.fail("remounted native EDIT child missing: child=%#x", child)
			return
		}
		win32.SetFocus(child)
		if f := win32.Focus(); f != child && !win32.Descendant(s.hwndAux, f) {
			s.fail("aux EDIT focus failed: focus=%#x child=%#x", f, child)
			return
		}
		win32.SetFocus(s.hwndAux)
		s.nextAction()
	case 4: // Modal open + focus + close atomically, then async Done convergence
		mv := &p34ModalView{edit: host.Edit{Value: "p34 modal", Placeholder: "模态输入"}}
		m, err := s.mainW.OpenModal(host.Options{Title: fmt.Sprintf("P34 modal %d", rnd), Width: 340, Height: 200,
			Theme: gfx.DefaultTheme(rnd%2 == 1)}, mv)
		if err != nil {
			s.fail("OpenModal: %v", err)
			return
		}
		s.trackOpen(m)
		mh := win32.Active()
		mv.edit.RequestFocus()
		m.Invalidate()
		win32.Update(mh)
		focus := win32.Focus()
		if mh == 0 || mh == s.hwndMain || win32.Enabled(s.hwndMain) || mv.frames == 0 ||
			(focus != mh && !win32.Descendant(mh, focus)) {
			s.fail("modal open invariants failed: mh=%#x enabledOwner=%v frames=%d focus=%#x",
				mh, win32.Enabled(s.hwndMain), mv.frames, focus)
			m.Close()
			return
		}
		m.Close()
		s.pendingModal = m
		s.nextAction()
	case 5: // Wait modal close + owner enable/focus restore
		s.waitUntil(func() (bool, error) {
			select {
			case <-s.pendingModal.Done():
			default:
				return false, nil
			}
			if win32.Enabled(s.hwndMain) == false {
				return false, errors.New("owner still disabled after modal Done")
			}
			s.modals++
			s.untrackOpen(s.pendingModal)
			s.pendingModal = nil
			return true, nil
		})
	case 6: // Million-row table scroll + viewport-only CellText count proof
		v := s.mainView
		v.useMillion = true
		off := 1000 + (rnd*7919)%(p34MillionTotal-2000)
		v.table.Offset = off
		v.table.Selected = v.million.RowKey(off + 2)
		v.useBigLog = false
		s.mainW.Invalidate()
		win32.Update(s.hwndMain)
		vis := v.table.Visible
		curOff := v.table.Offset
		end := min(p34MillionTotal, curOff+vis)
		if vis <= 0 || v.lastCellCnt != int64(vis*len(v.cols)) ||
			v.lastMinCell < curOff || v.lastMaxCell >= end {
			s.fail("million table viewport violation: vis=%d cells=%d range=[%d,%d] want [%d,%d) cols=%d",
				vis, v.lastCellCnt, v.lastMinCell, v.lastMaxCell, curOff, end, len(v.cols))
			return
		}
		s.tableChecks++
		s.nextAction()
	case 7: // O(1) select-all & batch limit rejection on million cells, back to small
		m := s.mainView.million
		m.resetCounts()
		applyBefore := m.applyCalls
		if !s.bTable.SelectAllCells(m, p34MillionTotal, s.cols) || !s.bCS.Active() {
			s.fail("persistent fixture SelectAllCells failed")
			return
		}
		r, c := s.bCS.Size(s.cols)
		if r != p34MillionTotal || c != len(s.cols) || m.cellCalls != 0 {
			s.fail("SelectAllCells materialized or wrong size: rows=%d cols=%d cellCalls=%d", r, c, m.cellCalls)
			return
		}
		_, err := s.bBatch.Fill(&s.bTable, m, p34MillionTotal, s.cols, "fill-value")
		if !errors.Is(err, widget.ErrBatchLimit) {
			s.fail("million Fill err=%v want ErrBatchLimit", err)
			return
		}
		if m.applyCalls != applyBefore || m.cellCalls != 0 {
			s.fail("rejected Fill touched source cells/callbacks: cellCalls=%d apply=%d", m.cellCalls, m.applyCalls)
			return
		}
		s.bCS.Clear()
		s.batchRejects++
		v := s.mainView
		v.useMillion = false
		v.table.Offset = 0
		v.table.Selected = v.small.keys[3]
		s.mainW.Invalidate()
		win32.Update(s.hwndMain)
		s.nextAction()
	case 8: // Deterministic bounded large-text search, cancel and replace (chunked per UI turn)
		v := s.mainView
		if s.sub == 0 {
			v.useBigLog = true
			v.tv.SetSearch(nil, s.bigWrap, s.queryA, true, widget.SearchOptions{MaxMatches: 1024, BatchLines: 512})
			for i := 0; i < 3; i++ {
				v.tv.StepSearchBatch(s.bigWrap)
			}
			v.tv.CancelSearch()
			s.frozenMatches = v.tv.SearchStats().CachedMatches
			s.searchCancels++
			s.sub = 1
			s.stayStep()
			return
		}
		if s.sub == 1 {
			for i := 0; i < 4; i++ {
				v.tv.StepSearchBatch(s.bigWrap)
			}
			if got := v.tv.SearchStats().CachedMatches; got != s.frozenMatches || v.tv.SearchStats().Searching {
				s.fail("cancelled search advanced: frozen=%d now=%d searching=%v", s.frozenMatches, got, v.tv.SearchStats().Searching)
				return
			}
			v.tv.SetSearch(nil, s.bigWrap, s.queryB, false, widget.SearchOptions{MaxMatches: 4096, BatchLines: 1024})
			s.sub = 2
			s.stayStep()
			return
		}
		// sub == 2: bounded batches per UI turn so messages and timers keep flowing.
		more := false
		for i := 0; i < 16; i++ {
			if !v.tv.StepSearchBatch(s.bigWrap) {
				more = false
				break
			}
			more = true
		}
		if more && s.turn < 2000 {
			s.stayStep()
			return
		}
		if more {
			s.fail("large text search did not converge within turn budget")
			return
		}
		if got := v.tv.SearchStats().CachedMatches; got != s.expectedQBCapped {
			s.fail("replaced search matches=%d want %d", got, s.expectedQBCapped)
			return
		}
		// Sparse navigation beyond retained matches on capped search controller.
		navTV := &widget.TextView{}
		navTV.SetSearch(nil, s.bigWrap, s.queryA, true, widget.SearchOptions{MaxMatches: 16, BatchLines: 256})
		for i := 0; i < 3; i++ {
			navTV.NextMatch(nil, s.bigWrap)
			for navTV.StepSearchBatch(s.bigWrap) {
			}
			mch, ok := navTV.CurrentMatch()
			if !ok {
				s.fail("sparse NextMatch %d missing current match", i)
				return
			}
			txt := s.bigWrap.At(mch.Index).Text
			if mch.StartByte < 0 || mch.EndByte > len(txt) || mch.StartByte >= mch.EndByte {
				s.fail("sparse match invalid byte span: %+v", mch)
				return
			}
		}
		v.tv.ClearSearch()
		v.useBigLog = false
		v.tv.SetSource(s.mainW, s.smallWrap)
		s.textCompletions++
		s.nextAction()
	case 9: // DiffView swap to big diff, hunk jumps, draw
		v := s.mainView
		v.dv.Reset(s.bigDiff)
		s.mainW.Invalidate()
		win32.Update(s.hwndMain)
		for i := 0; i < 12; i++ {
			v.dv.NextHunk()
		}
		for i := 0; i < 3; i++ {
			v.dv.PrevHunk()
		}
		s.diffJumps += 15
		s.mainW.Invalidate()
		win32.Update(s.hwndMain)
		s.nextAction()
	case 10: // DiffView back to small + deterministic big backing release; log buffer Reset release
		v := s.mainView
		v.dv.Reset(smallCopySlice(s.smallDiff))
		v.dv.Offset = 0
		if len(v.dv.Lines) != len(s.smallDiff) || cap(v.dv.Lines) > len(s.smallDiff) {
			s.fail("DiffView did not replace Lines backing slice: len=%d cap=%d", len(v.dv.Lines), cap(v.dv.Lines))
			return
		}
		if v.dv.HunkCount() != s.smallHunks {
			s.fail("DiffView small hunk count=%d want %d", v.dv.HunkCount(), s.smallHunks)
			return
		}
		for i := 0; i < 300; i++ {
			s.scratchLog.AppendLine(fmt.Sprintf("scratch line %d", i))
		}
		if s.scratchLog.Len() != 300 {
			s.fail("scratch log len=%d want 300", s.scratchLog.Len())
			return
		}
		s.scratchLog.Reset()
		if s.scratchLog.Len() != 0 {
			s.fail("BoundedLogSource.Reset retained lines: %d", s.scratchLog.Len())
			return
		}
		s.mainW.Invalidate()
		win32.Update(s.hwndMain)
		s.nextAction()
	case 11: // Steady-state alignment and sample / finish boundary
		if !s.measuring {
			s.warmupRounds++
			if s.warmupRounds >= s.warmupTarget && s.warmupReclaims >= 1 {
				s.requestSteadySample("baseline")
			} else {
				s.action, s.sub, s.turn = 0, 0, 0
				s.scheduleStep()
			}
			return
		}
		// One completed full-scene pass at aligned steady state.
		s.rounds++
		elapsedNS := time.Since(s.measureStart).Nanoseconds()
		hardCapNS := s.targetNS*2 + int64(60*time.Second)
		if elapsedNS >= hardCapNS {
			s.fail("measurement hard cap exceeded: elapsed=%v target=%v reclaims=%d rounds=%d", time.Duration(elapsedNS), time.Duration(s.targetNS), s.reclaims, s.rounds)
			return
		}
		if elapsedNS >= s.targetNS && s.rounds >= s.minRounds && s.reclaims >= 1 {
			// Closing minute progress record guarantees >= floor(minutes) records.
			if s.minuteRecords < int(math.Ceil(s.requestedMinutes)) && s.rounds > s.lastMinuteRound {
				m := s.emitSample("minute", "minute", "minute-progress-config", 0)
				s.samples = append(s.samples, m)
				s.minuteRecords++
				s.lastMinuteRound = s.rounds
			}
			s.effectiveNS = elapsedNS
			s.requestSteadySample("final")
			return
		}
		if time.Since(s.lastSampleAt) >= s.sampleEvery {
			s.requestSteadySample("periodic")
			return
		}
		s.action, s.sub, s.turn = 0, 0, 0
		s.scheduleStep()
	}
}

func fCounter(s p34Sample) p34CounterSet { return p34CounterSetOf(s) }

func smallCopySlice(in []widget.DiffLine) []widget.DiffLine {
	out := make([]widget.DiffLine, len(in))
	copy(out, in)
	return out
}

// minuteDueTick is a precise-due timer callback avoiding cumulative drift.
func (s *p34MixedState) minuteDueTick() {
	// A queued tick may run while the final aligned sample waits for reclaim.
	if s.isStopped() || !s.measuring || s.effectiveNS != 0 {
		return
	}
	s.touch()
	s.minuteRecords++
	s.lastMinuteRound = s.rounds
	m := s.emitSample("minute", "minute", "minute-progress-config", 0)
	s.samples = append(s.samples, m)
	nextDue := s.measureStart.Add(time.Duration(s.minuteRecords+1) * time.Minute)
	d := time.Until(nextDue)
	if d < time.Second {
		d = time.Second
	}
	s.timers.after(d, func() { s.postUI(s.mainW, s.minuteDueTick) })
}

// TestP34MixedResources runs a complete mixed loop by default (~6s effective
// measurement after warmup, never 30 minutes and never skipped). Setting
// WINUI_P34_MIXED_MINUTES (script-driven) extends the effective measurement
// window using only monotonic time and UI-scheduled work.
func TestP34MixedResources(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	reqMinutes := 0.0
	if raw := strings.TrimSpace(os.Getenv(p34EnvMinutes)); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v <= 0 || v > 600 || math.IsNaN(v) || math.IsInf(v, 0) {
			t.Fatalf("invalid %s=%q", p34EnvMinutes, raw)
		}
		reqMinutes = v
	}
	sumMinutes := reqMinutes
	var targetNS int64
	var minRounds int
	var sampleEvery time.Duration
	if reqMinutes == 0 {
		// Default go test / gate mode: 6s effective target => 0.1 requested minutes.
		sumMinutes = 0.1
		targetNS = int64(6 * time.Second)
		minRounds = 4
		sampleEvery = time.Second
	} else {
		targetNS = int64(reqMinutes * float64(time.Minute))
		if targetNS < int64(5*time.Second) {
			targetNS = int64(5 * time.Second)
		}
		if reqMinutes >= 30 {
			minRounds = 30
		} else {
			minRounds = max(2, int(math.Ceil(reqMinutes)))
		}
		sampleEvery = 5 * time.Second
		if reqMinutes < 1 {
			sampleEvery = time.Second
		}
	}

	cols := []widget.Column{
		{Key: 1, Label: "编号", Width: 90},
		{Key: 2, Label: "内容", Width: 140},
		{Key: 3, Label: "状态", Width: 90},
	}
	// Fixture construction happens before warmup and measurement clock starts.
	bigLog, wantB := p34BuildSparseLog(120_000, 150_000, "P34_ALPHA", 211, "p34_beta", 353)
	bigWrap := &p34CountingLog{src: bigLog}
	smallLog := widget.NewBoundedLogSource(widget.BoundedLogConfig{MaxLines: 1000, MaxBytes: 2 << 20})
	for i := 0; i < p34SmallTotal; i++ {
		smallLog.AppendLine(fmt.Sprintf("small log line %03d deterministic", i))
	}
	smallWrap := &p34CountingLog{src: smallLog}

	queryB := "P34_BETA"
	refTV := &widget.TextView{}
	refOpt := widget.SearchOptions{MaxMatches: 4096, BatchLines: 1024}
	refTV.SetSearch(nil, bigWrap, queryB, false, refOpt)
	for refTV.StepSearchBatch(bigWrap) {
	}
	expectedQB := refTV.SearchStats().CachedMatches
	refTV.ClearSearch()
	if expectedQB != wantB || expectedQB == 0 {
		t.Fatalf("fixture search oracle mismatch ref=%d independent=%d", expectedQB, wantB)
	}

	bigDiff := make([]widget.DiffLine, 12000)
	poolL := make([]string, 256)
	poolR := make([]string, 256)
	for i := range poolL {
		poolL[i] = fmt.Sprintf("diff left payload line %d", i)
		poolR[i] = fmt.Sprintf("diff right payload line %d", i)
	}
	for i := range bigDiff {
		switch i % 7 {
		case 0:
			bigDiff[i] = widget.DiffLine{Op: widget.DiffInsert, RightNo: i + 1, RightText: poolR[i%256]}
		case 3:
			bigDiff[i] = widget.DiffLine{Op: widget.DiffDelete, LeftNo: i + 1, LeftText: poolL[i%256]}
		default:
			bigDiff[i] = widget.DiffLine{Op: widget.DiffEqual, LeftNo: i + 1, RightNo: i + 1, LeftText: poolL[i%256]}
		}
	}
	smallDiff := make([]widget.DiffLine, 24)
	for i := range smallDiff {
		op := widget.DiffEqual
		if i%6 == 2 {
			op = widget.DiffInsert
		}
		smallDiff[i] = widget.DiffLine{Op: op, LeftNo: i + 1, RightNo: i + 1, LeftText: poolL[i], RightText: poolR[i]}
	}
	smallHunks := func() int {
		var d widget.DiffView
		d.Reset(smallDiff)
		return d.HunkCount()
	}()
	if smallHunks < 1 {
		t.Fatal("small diff fixture has no hunks")
	}
	t.Logf("P34 fixture ready: bigLogLines=%d expectedQBMatches=%d bigDiffLines=%d smallHunks=%d target=%v minRounds=%d",
		bigLog.Len(), expectedQB, len(bigDiff), smallHunks, time.Duration(targetNS), minRounds)

	s := &p34MixedState{
		// Reserve sample records before the baseline, so slice growth is not
		// mistaken for a leak in the windows being measured.
		samples: make([]p34Sample, 0, int(math.Ceil(sumMinutes))*100+8),
		t:       t, timers: newP34Timers(), cols: cols,
		bigLog: bigLog, bigWrap: bigWrap, smallLog: smallLog, smallWrap: smallWrap,
		queryA: "P34_ALPHA", queryB: queryB, expectedQBCapped: expectedQB,
		bigDiff: bigDiff, smallDiff: smallDiff, smallHunks: smallHunks,
		warmupTarget: 6, targetNS: targetNS, requestedMinutes: sumMinutes,
		minRounds: minRounds, sampleEvery: sampleEvery,
		bEdit:      widget.CellEditor{Editable: func(uint64, uint64) bool { return true }, Apply: func(widget.CellTarget, string) error { return nil }},
		scratchLog: widget.NewBoundedLogSource(widget.BoundedLogConfig{MaxLines: 1000, MaxBytes: 1 << 20}),
	}
	s.bTable.CellSelection = &s.bCS
	s.bTable.Editor = &s.bEdit
	defer s.timers.stopAll()

	err := host.Run(func(a *host.App) error {
		s.app = a
		s.mainView = newP34View("main", cols)
		s.mainView.useMillion = false
		s.mainView.bigLog = bigWrap
		s.mainView.smallLog = smallWrap
		s.auxView = newP34View("aux", cols)
		s.auxView.useMillion = false
		s.auxView.dark = true
		s.auxView.bigLog = bigWrap
		s.auxView.smallLog = smallWrap
		s.rView = &p34View{tag: "reclaim", staticOnly: true, mountEdit: false, dark: false}

		var e error
		s.mainW, e = a.Open(host.Options{Title: fmt.Sprintf("P34 mixed main %d", os.Getpid()), Width: 540, Height: 620, Theme: gfx.DefaultTheme(false)}, s.mainView)
		if e != nil {
			return e
		}
		s.hwndMain = win32.Active()
		s.auxW, e = a.Open(host.Options{Title: fmt.Sprintf("P34 mixed aux %d", os.Getpid()), Width: 500, Height: 620, Theme: gfx.DefaultTheme(true)}, s.auxView)
		if e != nil {
			s.mainW.Close()
			return e
		}
		s.hwndAux = win32.Active()
		s.rw, e = a.Open(host.Options{Title: fmt.Sprintf("P34 mixed reclaim %d", os.Getpid()), Width: 360, Height: 240, Theme: gfx.DefaultTheme(false)}, s.rView)
		if e != nil {
			s.mainW.Close()
			s.auxW.Close()
			return e
		}
		s.hwndR = win32.Active()
		if s.hwndMain == 0 || s.hwndAux == 0 || s.hwndR == 0 || s.hwndMain == s.hwndAux || s.hwndMain == s.hwndR || s.hwndAux == s.hwndR {
			s.mainW.Close()
			s.auxW.Close()
			s.rw.Close()
			return fmt.Errorf("base HWNDs invalid: main=%#x aux=%#x r=%#x", s.hwndMain, s.hwndAux, s.hwndR)
		}
		if e := s.alignSteady(); e != nil {
			s.mainW.Close()
			s.auxW.Close()
			s.rw.Close()
			return e
		}
		s.rw.Hide()
		s.t0 = time.Now()
		atomic.StoreInt64(&s.lastProgField, s.t0.UnixNano())
		s.startWatchdog()
		s.postUI(s.rw, s.startReclaimCycle)
		s.postUI(s.mainW, s.stepOnce)
		return nil
	})
	s.timers.stopAll()
	s.mu.Lock()
	failMsg := s.failMsg
	s.mu.Unlock()

	// Post-run cleanup sample taken after all windows closed (clean convergence sample).
	var postErr error
	gPost, uPost, herr := p34Handles()
	privPost, wsPost, merr := p34ProcessMemory()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	if herr != nil || merr != nil {
		postErr = fmt.Errorf("post_run counter read failed: %v / %v", herr, merr)
	}
	if win32.IsWindowVisible(s.hwndMain) || win32.IsWindowVisible(s.hwndAux) || win32.IsWindowVisible(s.hwndR) {
		postErr = fmt.Errorf("a P34 window is still visible after host.Run returned")
	}
	if s.timers.live() != 0 {
		postErr = fmt.Errorf("live timers remain after stopAll: %d", s.timers.live())
	}
	postSet := p34CounterSet{GDI: gPost, User: uPost, HeapAlloc: ms.HeapAlloc, PrivateBytes: privPost,
		WorkingSet: wsPost, Goroutines: runtime.NumGoroutine(), DIBEst: 0}
	postRow := s.emitSampleLocked("sample", "post_run", "post_run_closed", s.rounds, s.relMinute(), 0, postSet)
	s.samples = append(s.samples, postRow)

	// Peak per metric across recorded time series (each metric's max, not summed).
	peak := p34CounterSet{}
	for _, r := range s.samples {
		peak.GDI = max(peak.GDI, r.GDI)
		peak.User = max(peak.User, r.User)
		peak.HeapAlloc = max(peak.HeapAlloc, r.HeapAlloc)
		peak.PrivateBytes = max(peak.PrivateBytes, r.PrivateBytes)
		peak.WorkingSet = max(peak.WorkingSet, r.WorkingSet)
		peak.Goroutines = max(peak.Goroutines, r.Goroutines)
		peak.DIBEst = max(peak.DIBEst, r.DIBEst)
	}
	segs := p34MakeSegments(s.samples)
	memStatus := "stable"
	growing := segs.Early.Count > 0 && segs.Mid.Count > 0 && segs.Late.Count > 0 &&
		segs.Late.PrivateAvg > segs.Early.PrivateAvg && segs.Late.PrivateAvg > segs.Mid.PrivateAvg &&
		s.finalSet.PrivateBytes > s.baseSet.PrivateBytes &&
		(segs.Late.HeapAvg > segs.Early.HeapAvg || s.finalSet.HeapAlloc > s.baseSet.HeapAlloc)
	if growing {
		memStatus = "needs_review"
	}
	memNote := fmt.Sprintf("same-config steady samples early(n=%d,avgPriv=%.0f,avgHeap=%.0f) mid(n=%d,avgPriv=%.0f,avgHeap=%.0f) late(n=%d,avgPriv=%.0f,avgHeap=%.0f); final-base private_delta=%d heap_delta=%d; no forced GC, no FreeOSMemory, no working-set trim; Private Bytes, Go HeapAlloc, Working Set and DIB estimate are separate metrics never summed",
		segs.Early.Count, segs.Early.PrivateAvg, segs.Early.HeapAvg,
		segs.Mid.Count, segs.Mid.PrivateAvg, segs.Mid.HeapAvg,
		segs.Late.Count, segs.Late.PrivateAvg, segs.Late.HeapAvg,
		int64(s.finalSet.PrivateBytes)-int64(s.baseSet.PrivateBytes), int64(s.finalSet.HeapAlloc)-int64(s.baseSet.HeapAlloc))

	sum := p34Summary{
		Arch: runtime.GOARCH, RequestedMinutes: s.requestedMinutes,
		EffectiveNS: s.effectiveNS, EffectiveSeconds: float64(s.effectiveNS) / 1e9, TargetNS: s.targetNS,
		WarmupRounds: s.warmupRounds, CompletedRounds: s.rounds, MinRounds: s.minRounds,
		ProgressSteps: atomic.LoadInt64(&s.progressField), MinuteRecords: s.minuteRecords,
		Samples: len(s.samples), Complete: s.completeOK && failMsg == "" && postErr == nil,
		Base: s.baseSet, Peak: peak, Final: s.finalSet, PostRun: postSet,
		Net: p34NetSet{
			GDI: int64(s.finalSet.GDI - s.baseSet.GDI), User: int64(s.finalSet.User - s.baseSet.User),
			HeapAlloc:    int64(s.finalSet.HeapAlloc) - int64(s.baseSet.HeapAlloc),
			PrivateBytes: int64(s.finalSet.PrivateBytes) - int64(s.baseSet.PrivateBytes),
			Goroutines:   int64(s.finalSet.Goroutines - s.baseSet.Goroutines),
			DIBEst:       s.finalSet.DIBEst - s.baseSet.DIBEst,
		},
		MaxSampleGapMS: p34MaxSampleGap(s.samples),
		Modals:         s.modals, Reclaims: s.reclaims, CloseCancels: s.closeCancels, BatchRejects: s.batchRejects,
		SearchCancels: s.searchCancels, TextCompletions: s.textCompletions, TableChecks: s.tableChecks,
		DiffJumps: s.diffJumps, TimersCreated: s.timers.created,
		Segments: segs, MemoryStatus: memStatus, MemoryNote: memNote,
	}
	p34EmitJSONLine("P34SUMMARY", sum)
	t.Logf("P34 mixed summary arch=%s effective_s=%.3f target_s=%.1f rounds=%d warmup_rounds=%d reclaims=%d modals=%d close_cancels=%d search_cancels=%d text_completions=%d batch_rejects=%d table_checks=%d diff_jumps=%d base_gdi=%d final_gdi=%d peak_gdi=%d base_user=%d final_user=%d samples=%d max_gap_ms=%d mem_status=%s goroutines=%d->%d->%d timers_live=%d",
		runtime.GOARCH, sum.EffectiveSeconds, float64(targetNS)/1e9, sum.CompletedRounds, sum.WarmupRounds,
		sum.Reclaims, sum.Modals, sum.CloseCancels, sum.SearchCancels, sum.TextCompletions, sum.BatchRejects,
		sum.TableChecks, sum.DiffJumps, sum.Base.GDI, sum.Final.GDI, sum.Peak.GDI, sum.Base.User, sum.Final.User,
		sum.Samples, sum.MaxSampleGapMS, sum.MemoryStatus, sum.Base.Goroutines, sum.Final.Goroutines, sum.PostRun.Goroutines, s.timers.live())
	t.Logf("P34 memory trend note: %s", sum.MemoryNote)

	if failMsg != "" {
		t.Errorf("P34 mixed failed: %s", failMsg)
	}
	if postErr != nil {
		t.Errorf("P34 post-run convergence failed: %v", postErr)
	}
	if !sum.Complete {
		t.Errorf("P34 mixed did not complete cleanly (complete=false)")
	}
	if err != nil {
		t.Errorf("host.Run returned error: %v", err)
	}
	if vErr := p34ValidateRun(s.samples, sum, runtime.GOARCH); vErr != nil {
		t.Errorf("P34 report validation failed: %v", vErr)
	}
}

// --- Fixed-viewport benchmarks comparing small vs large totals ---

type p34BenchLog struct {
	calls int64 // first word: 8-byte aligned on 386
	n     int
	pool  []string
}

func (l *p34BenchLog) Len() int { return l.n }
func (l *p34BenchLog) At(i int) widget.LogEntry {
	atomic.AddInt64(&l.calls, 1)
	return widget.LogEntry{Text: l.pool[(i*13)%len(l.pool)]}
}

func BenchmarkP34TableViewport(b *testing.B) {
	cols := []widget.Column{
		{Key: 1, Label: "编号", Width: 90},
		{Key: 2, Label: "内容", Width: 140},
		{Key: 3, Label: "状态", Width: 90},
	}
	var cellCallsSmall int64
	for _, tc := range []struct {
		name  string
		total int
	}{{"rows200", p34SmallTotal}, {"rows1000000", p34MillionTotal}} {
		tc := tc
		b.Run(tc.name, func(b *testing.B) {
			b.StopTimer()
			err := host.Run(func(a *host.App) error {
				// Fixture construction and window opening run outside measured time,
				// and all window calls stay on the host.Run UI thread.
				v := newP34View("bench-table", cols)
				v.onlyTable = true
				v.useMillion = true
				v.forceTotal = tc.total
				v.table.Offset = 20
				w, err := a.Open(host.Options{Title: "P34 bench table", Width: 540, Height: 360, Theme: gfx.DefaultTheme(false)}, v)
				if err != nil {
					return err
				}
				defer w.Close()
				h := win32.Active()
				if h == 0 {
					return errors.New("bench table HWND missing")
				}
				w.Invalidate()
				win32.Update(h)
				vis := v.table.Visible
				g0, u0, herr := p34Handles()
				if herr != nil {
					return herr
				}
				b.ReportAllocs()
				b.StartTimer()
				for i := 0; i < b.N; i++ {
					w.Invalidate()
					win32.Update(h)
				}
				b.StopTimer()
				perDraw := v.lastCellCnt
				b.ReportMetric(float64(perDraw), "cell_text_calls")
				b.ReportMetric(float64(vis), "visible_rows")
				b.Logf("P34BENCH case=%s total=%d visible=%d cell_text_calls=%d offset=%d", tc.name, tc.total, vis, perDraw, v.table.Offset)
				g1, u1, herr := p34Handles()
				if herr != nil || g1 > g0 || u1 > u0 {
					b.Errorf("bench handle growth: gdi %d->%d user %d->%d err=%v", g0, g1, u0, u1, herr)
				}
				if perDraw <= 0 || perDraw != int64(vis*len(cols)) {
					b.Errorf("cell_text_calls=%d want visible*cols=%d", perDraw, vis*len(cols))
				}
				if tc.total == p34SmallTotal {
					cellCallsSmall = perDraw
				} else if perDraw != cellCallsSmall {
					b.Errorf("cell_text_calls changed with total row count: small=%d large=%d", cellCallsSmall, perDraw)
				}
				return nil
			})
			if err != nil {
				b.Fatal(err)
			}
		})
	}
}

func BenchmarkP34TextViewViewport(b *testing.B) {
	pool := make([]string, 256)
	for i := range pool {
		pool[i] = fmt.Sprintf("2027-01-02 10:00:%02d INFO payload text %d alpha", i%60, i)
	}
	for _, n := range []int{200, 1_000_000} {
		n := n
		b.Run(fmt.Sprintf("lines%d", n), func(b *testing.B) {
			b.StopTimer()
			err := host.Run(func(a *host.App) error {
				src := &p34BenchLog{n: n, pool: pool}
				v := &p34TempView{edit: host.Edit{Value: "bench"}, tv: widget.TextView{ShowLineNo: true, Offset: n / 2}, src: src}
				w, err := a.Open(host.Options{Title: "P34 bench text", Width: 640, Height: 360, Theme: gfx.DefaultTheme(false)}, v)
				if err != nil {
					return err
				}
				defer w.Close()
				h := win32.Active()
				if h == 0 {
					return errors.New("bench text HWND missing")
				}
				w.Invalidate()
				win32.Update(h)
				g0, u0, herr := p34Handles()
				if herr != nil {
					return herr
				}
				b.ReportAllocs()
				b.StartTimer()
				for i := 0; i < b.N; i++ {
					w.Invalidate()
					win32.Update(h)
				}
				b.StopTimer()
				perDraw := float64(atomic.LoadInt64(&src.calls)) / float64(b.N)
				b.ReportMetric(perDraw, "at_calls_per_frame")
				b.ReportMetric(float64(v.tv.VisibleRows()), "visible_rows")
				b.Logf("P34BENCH text case=lines%d total=%d visible_rows=%d at_calls_per_frame=%.1f", n, n, v.tv.VisibleRows(), perDraw)
				g1, u1, herr := p34Handles()
				if herr != nil || g1 > g0 || u1 > u0 {
					b.Errorf("text bench handle growth: gdi %d->%d user %d->%d err=%v", g0, g1, u0, u1, herr)
				}
				return nil
			})
			if err != nil {
				b.Fatal(err)
			}
		})
	}
}

// --- Report validator tests: Go invariants + PowerShell -ValidateOnly ---

func p34BuildSyntheticReport(arch string) ([]p34Sample, p34Summary) {
	effNS := int64(30*time.Minute) + int64(25*time.Millisecond)
	effMS := effNS / 1_000_000
	const steadyCfg = "cfg-steady-A"
	base := p34Sample{
		Kind: "sample", Arch: arch, RelMS: 0, Stage: "baseline", Round: 0,
		GDI: 60, User: 40, HeapAlloc: 20 << 20, PrivateBytes: 120 << 20, WorkingSet: 140 << 20,
		Goroutines: 8, DIBEst: 2_000_000, EditChildren: 1, Config: steadyCfg,
	}
	finalRow := base
	finalRow.RelMS, finalRow.Stage, finalRow.Round = effMS, "final", 300
	finalRow.GDI, finalRow.User = 59, 39
	finalRow.HeapAlloc, finalRow.PrivateBytes, finalRow.WorkingSet = 21<<20, 121<<20, 141<<20
	postRow := base
	postRow.RelMS, postRow.Stage, postRow.Round = effMS+100, "post_run", 300
	postRow.Config, postRow.DIBEst, postRow.EditChildren = "post_run_closed", 0, 0
	postRow.GDI, postRow.User, postRow.Goroutines = 50, 34, 8
	postRow.PrivateBytes, postRow.HeapAlloc, postRow.WorkingSet = 110<<20, 18<<20, 130<<20

	samples := []p34Sample{base}
	step := effMS / 71
	for i := 0; i < 70; i++ {
		p := base
		p.RelMS = int64(i+1) * step
		p.Stage = "periodic"
		p.Round = min(299, (i+1)*4)
		samples = append(samples, p)
	}
	for c := 0; c < 10; c++ {
		r0 := int64(20_000 + c*160_000)
		b1 := p34Sample{Kind: "reclaim", Arch: arch, RelMS: r0, Stage: "reclaim_before", Round: (c + 1) * 30,
			GDI: 60, User: 40, HeapAlloc: 20 << 20, PrivateBytes: 120 << 20, WorkingSet: 140 << 20,
			Goroutines: 8, DIBEst: 2_000_000, Config: "cfg-rec-vis"}
		b2 := b1
		b2.RelMS, b2.Stage, b2.Config, b2.GDI = r0+5, "reclaim_hidden", "cfg-rec-hid", 54
		b3 := b1
		b3.RelMS, b3.Stage = r0+2305, "reclaim_restored"
		samples = append(samples, b1, b2, b3)
	}
	for i := 0; i < 30; i++ {
		m := base
		m.Kind, m.Stage = "minute", "minute"
		m.RelMS = int64(i+1) * 60_000
		m.Round = (i + 1) * 10
		m.Config = "minute-cfg"
		samples = append(samples, m)
	}
	samples = append(samples, finalRow, postRow)
	sort.SliceStable(samples, func(i, j int) bool { return samples[i].RelMS < samples[j].RelMS })

	peak := p34CounterSet{}
	for _, r := range samples {
		peak.GDI = max(peak.GDI, r.GDI)
		peak.User = max(peak.User, r.User)
		peak.HeapAlloc = max(peak.HeapAlloc, r.HeapAlloc)
		peak.PrivateBytes = max(peak.PrivateBytes, r.PrivateBytes)
		peak.WorkingSet = max(peak.WorkingSet, r.WorkingSet)
		peak.Goroutines = max(peak.Goroutines, r.Goroutines)
		peak.DIBEst = max(peak.DIBEst, r.DIBEst)
	}
	sum := p34Summary{
		Arch: arch, RequestedMinutes: 30, EffectiveNS: effNS, EffectiveSeconds: float64(effNS) / 1e9,
		TargetNS: int64(30 * time.Minute), WarmupRounds: 4, CompletedRounds: 300, MinRounds: 30,
		ProgressSteps: 90000, MinuteRecords: 30, Samples: len(samples), Complete: true,
		Base: p34CounterSetOf(base), Peak: peak, Final: p34CounterSetOf(finalRow), PostRun: p34CounterSetOf(postRow),
		Net: p34NetSet{GDI: -1, User: -1, HeapAlloc: int64(finalRow.HeapAlloc - base.HeapAlloc),
			PrivateBytes: int64(finalRow.PrivateBytes - base.PrivateBytes), DIBEst: 0},
		MaxSampleGapMS: p34MaxSampleGap(samples),
		Modals:         40, Reclaims: 10, CloseCancels: 40, BatchRejects: 40, SearchCancels: 40,
		TextCompletions: 40, TableChecks: 40, DiffJumps: 600, TimersCreated: 400,
		Segments: p34MakeSegments(samples), MemoryStatus: "stable", MemoryNote: "synthetic segment comparison ok",
	}
	return samples, sum
}

func p34CloneSamples(in []p34Sample) []p34Sample {
	out := make([]p34Sample, len(in))
	copy(out, in)
	return out
}

func p34RowIndexOf(samples []p34Sample, stage string) int {
	for i, s := range samples {
		if s.Stage == stage {
			return i
		}
	}
	return -1
}

func TestP34ReportValidationGo(t *testing.T) {
	samples, sum := p34BuildSyntheticReport("amd64")
	if err := p34ValidateRun(samples, sum, "amd64"); err != nil {
		t.Fatalf("synthetic valid fixture rejected: %v", err)
	}

	mutateSummary := func(fn func(s *p34Summary)) func([]p34Sample, *p34Summary) ([]p34Sample, p34Summary) {
		return func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := in
			su := *base
			fn(&su)
			return s, su
		}
	}
	cases := []struct {
		name string
		fn   func([]p34Sample, *p34Summary) ([]p34Sample, p34Summary)
	}{
		{"arch_mismatch", mutateSummary(func(s *p34Summary) { s.Arch = "386" })},
		{"incomplete_flag", mutateSummary(func(s *p34Summary) { s.Complete = false })},
		{"short_duration", mutateSummary(func(s *p34Summary) {
			s.EffectiveNS -= int64(time.Second)
			s.EffectiveSeconds = float64(s.EffectiveNS) / 1e9
		})},
		{"too_few_rounds", mutateSummary(func(s *p34Summary) { s.CompletedRounds = 12 })},
		{"min_rounds_zero", mutateSummary(func(s *p34Summary) { s.MinRounds = 0 })},
		{"sample_count_mismatch", mutateSummary(func(s *p34Summary) { s.Samples++ })},
		{"max_gap_over_30s", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := p34CloneSamples(in)
			su := *base
			idx := -1
			count := 0
			for i, r := range s {
				if r.Kind == "sample" && r.Stage == "periodic" {
					count++
					if count == 30 {
						idx = i
						break
					}
				}
			}
			s[idx].RelMS += 45_000
			sort.SliceStable(s, func(i, j int) bool { return s[i].RelMS < s[j].RelMS })
			su.MaxSampleGapMS = p34MaxSampleGap(s)
			return s, su
		}},
		{"max_gap_summary_mismatch", mutateSummary(func(s *p34Summary) { s.MaxSampleGapMS++ })},
		{"zero_private_bytes", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := p34CloneSamples(in)
			su := *base
			s[5].PrivateBytes = 0
			return s, su
		}},
		{"non_monotonic_rel_ms", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := p34CloneSamples(in)
			su := *base
			s[len(s)-1].RelMS = 0
			return s, su
		}},
		{"missing_required_stage", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			var s []p34Sample
			for _, r := range in {
				if r.Stage != "reclaim_hidden" {
					s = append(s, r)
				}
			}
			su := *base
			su.Samples = len(s)
			return s, su
		}},
		{"summary_base_counter_tamper", mutateSummary(func(s *p34Summary) { s.Base.GDI++ })},
		{"final_config_mismatch", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := p34CloneSamples(in)
			su := *base
			s[p34RowIndexOf(s, "final")].Config = "cfg-other"
			return s, su
		}},
		{"gdi_growth_final_over_base", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := p34CloneSamples(in)
			su := *base
			f := p34RowIndexOf(s, "final")
			s[f].GDI = base.Base.GDI + 3
			s[f].User = base.Base.User + 2
			su.Final.GDI = s[f].GDI
			su.Final.User = s[f].User
			su.Net.GDI = int64(s[f].GDI - base.Base.GDI)
			su.Net.User = int64(s[f].User - base.Base.User)
			return s, su
		}},
		{"periodic_not_steady", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := p34CloneSamples(in)
			su := *base
			for i := range s {
				if s[i].Stage == "periodic" {
					s[i].Config = "cfg-transient"
					break
				}
			}
			return s, su
		}},
		{"minute_progress_stagnant", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := p34CloneSamples(in)
			su := *base
			first, prev := -1, -1
			for i := range s {
				if s[i].Kind == "minute" {
					if first < 0 {
						first = i
					}
					prev = i
				}
			}
			s[prev].Round = s[first].Round
			return s, su
		}},
		{"minute_records_missing", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			var s []p34Sample
			removed := 0
			for _, r := range in {
				if r.Kind == "minute" && removed < 3 {
					removed++
					continue
				}
				s = append(s, r)
			}
			su := *base
			su.MinuteRecords -= 3
			su.Samples = len(s)
			return s, su
		}},
		{"reclaim_count_mismatch", mutateSummary(func(s *p34Summary) { s.Reclaims = 9 })},
		{"scenario_coverage_missing", mutateSummary(func(s *p34Summary) { s.Modals = 0 })},
		{"needs_review_invalid_status", mutateSummary(func(s *p34Summary) { s.MemoryStatus = "pass_no_data" })},
		{"memory_note_empty", mutateSummary(func(s *p34Summary) { s.MemoryNote = "" })},
		{"goroutine_leak_post_run", func(in []p34Sample, base *p34Summary) ([]p34Sample, p34Summary) {
			s := p34CloneSamples(in)
			su := *base
			p := p34RowIndexOf(s, "post_run")
			s[p].Goroutines = base.Base.Goroutines + 25
			su.PostRun.Goroutines = s[p].Goroutines
			return s, su
		}},
	}
	for _, tc := range cases {
		cs, cu := tc.fn(p34CloneSamples(samples), &sum)
		if err := p34ValidateRun(cs, cu, "amd64"); err == nil {
			t.Errorf("Go validator accepted corrupt variant %s", tc.name)
		}
	}
	t.Logf("Go report validator verified 1 valid + %d corrupt variants", len(cases))
}

func p34WriteScriptCase(t *testing.T, dir string, samples []p34Sample, sum p34Summary, rawKind string, meta map[string]any, omitSummary bool) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	const arch = "amd64"
	var jl, raw strings.Builder
	raw.WriteString("=== RUN   TestP34MixedResources\n")
	for _, s := range samples {
		data, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		jl.Write(data)
		jl.WriteByte('\n')
		if rawKind != "raw_samples_missing" {
			raw.WriteString("P34SAMPLE ")
			raw.Write(data)
			raw.WriteByte('\n')
		}
	}
	sumData, err := json.Marshal(sum)
	if err != nil {
		t.Fatal(err)
	}
	if rawKind != "no_summary_line" {
		raw.WriteString("P34SUMMARY ")
		raw.Write(sumData)
		raw.WriteByte('\n')
	}
	switch rawKind {
	case "truncated":
		// Process killed before test completion / package trailer.
	case "no_tests":
		raw.WriteString("testing: warning: no tests to run\nPASS\nok  \tgithub.com/soldors/winui/uitest\t0.050s\n")
	case "skip":
		raw.WriteString("--- SKIP: TestP34MixedResources (0.00s)\nPASS\nok  \tgithub.com/soldors/winui/uitest\t0.050s\n")
	case "fail":
		raw.WriteString("--- FAIL: TestP34MixedResources (5.00s)\nFAIL\nFAIL\tgithub.com/soldors/winui/uitest\t5.100s\n")
	default:
		fmt.Fprintf(&raw, "--- PASS: TestP34MixedResources (%.2fs)\nPASS\nok  \tgithub.com/soldors/winui/uitest\t%.3fs\n", sum.EffectiveSeconds, sum.EffectiveSeconds+0.1)
	}
	if err := os.WriteFile(filepath.Join(dir, "samples-"+arch+".jsonl"), []byte(jl.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "raw-"+arch+".log"), []byte(raw.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if omitSummary {
		return
	}
	m := map[string]any{}
	mData, _ := json.Marshal(sum)
	if err := json.Unmarshal(mData, &m); err != nil {
		t.Fatal(err)
	}
	m["process_exit_code"] = 0
	m["timed_out"] = false
	m["wall_seconds"] = sum.EffectiveSeconds + 8.5
	m["started_at"] = "2027-01-02T00:00:00Z"
	m["finished_at"] = "2027-01-02T00:30:20Z"
	m["go_test_timeout_seconds"] = 1980
	m["outer_timeout_seconds"] = 2220
	for k, v := range meta {
		m[k] = v
	}
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "summary-"+arch+".json"), out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestP34ReportValidation(t *testing.T) {
	const arch = "amd64"
	baseSamples, baseSum := p34BuildSyntheticReport(arch)

	type spec struct {
		name     string
		wantOK   bool
		omitSumm bool
		rawKind  string
		meta     map[string]any
		build    func() ([]p34Sample, p34Summary)
	}
	clonePair := func() ([]p34Sample, p34Summary) { return p34CloneSamples(baseSamples), baseSum }

	specs := []spec{
		{name: "good", wantOK: true, build: clonePair},
		{
			name: "arch_mismatch_row", rawKind: "ok",
			build: func() ([]p34Sample, p34Summary) {
				s, su := clonePair()
				s[3].Arch = "386"
				return s, su
			},
		},
		{
			name: "short_duration", rawKind: "ok",
			build: func() ([]p34Sample, p34Summary) {
				s, su := clonePair()
				su.EffectiveNS = int64(10 * time.Second)
				su.EffectiveSeconds = 10
				return s, su
			},
		},
		{
			name: "missing_reclaim_hidden_stage", rawKind: "ok",
			build: func() ([]p34Sample, p34Summary) {
				s, su := clonePair()
				out := make([]p34Sample, 0, len(s))
				for _, r := range s {
					if r.Stage != "reclaim_hidden" {
						out = append(out, r)
					}
				}
				su.Samples = len(out)
				return out, su
			},
		},
		{
			name: "gdi_growth_final_over_base", rawKind: "ok",
			build: func() ([]p34Sample, p34Summary) {
				s, su := clonePair()
				f := p34RowIndexOf(s, "final")
				s[f].GDI = baseSum.Base.GDI + 5
				su.Final.GDI = s[f].GDI
				su.Net.GDI = 5
				return s, su
			},
		},
		{
			name: "zero_private_bytes_row", rawKind: "ok",
			build: func() ([]p34Sample, p34Summary) {
				s, su := clonePair()
				s[10].PrivateBytes = 0
				return s, su
			},
		},
		{name: "truncated_raw_log", wantOK: false, rawKind: "truncated", build: clonePair},
		{name: "no_tests_to_run_log", wantOK: false, rawKind: "no_tests", build: clonePair},
		{name: "skip_in_log", wantOK: false, rawKind: "skip", build: clonePair},
		{name: "fail_in_log", wantOK: false, rawKind: "fail", build: clonePair},
		{name: "raw_samples_missing", wantOK: false, rawKind: "raw_samples_missing", build: clonePair},
		{name: "no_summary_line_in_raw", wantOK: false, rawKind: "no_summary_line", build: clonePair},
		{
			name: "nonzero_process_exit", wantOK: false, rawKind: "ok",
			meta: map[string]any{"process_exit_code": 7}, build: clonePair,
		},
		{
			name: "timed_out_true", wantOK: false, rawKind: "ok",
			meta: map[string]any{"timed_out": true}, build: clonePair,
		},
		{
			name: "wall_shorter_than_effective", wantOK: false, rawKind: "ok",
			meta: map[string]any{"wall_seconds": 12.0}, build: clonePair,
		},
		{name: "summary_file_tampered", wantOK: false, rawKind: "ok", build: clonePair},
		{name: "sample_changed_same_count", build: clonePair},
		{name: "partial_batch", build: clonePair},
		{name: "rounds_mismatch", build: func() ([]p34Sample, p34Summary) {
			s, su := clonePair()
			su.CompletedRounds++
			return s, su
		}},
		{name: "jsonl_truncated_vs_summary", wantOK: false, rawKind: "ok", build: clonePair},
		{name: "missing_summary_json", wantOK: false, omitSumm: true, rawKind: "ok", build: clonePair},
		{
			name: "sample_gap_over_30s", wantOK: false, rawKind: "ok",
			build: func() ([]p34Sample, p34Summary) {
				s, su := clonePair()
				// Shift tail of timeline so one sample-to-sample gap exceeds 30s.
				pIdx := make([]int, 0, 8)
				for i, r := range s {
					if r.Kind == "sample" {
						pIdx = append(pIdx, i)
					}
				}
				cut := s[pIdx[4]].RelMS
				for i := range s {
					if s[i].RelMS >= cut && s[i].Kind == "sample" {
						s[i].RelMS += 50_000
					}
				}
				su.EffectiveNS += int64(50 * time.Second)
				su.EffectiveSeconds = float64(su.EffectiveNS) / 1e9
				su.MaxSampleGapMS = p34MaxSampleGap(s)
				return s, su
			},
		},
	}
	want := map[string]bool{}
	for _, sp := range specs {
		want[sp.name] = sp.wantOK
	}

	root := t.TempDir()
	casesRoot := filepath.Join(root, "cases")
	for _, sp := range specs {
		s, su := sp.build()
		rawKind := sp.rawKind
		if rawKind == "" {
			rawKind = "ok"
		}
		dir := filepath.Join(casesRoot, sp.name)
		p34WriteScriptCase(t, dir, s, su, rawKind, sp.meta, sp.omitSumm)
		if sp.name == "summary_file_tampered" {
			// Rewrite summary JSON tampered only in the file while raw P34SUMMARY stays original.
			_, honestSum := clonePair()
			p34WriteScriptCase(t, dir, s, honestSum, rawKind, sp.meta, false)
			sData, _ := json.Marshal(honestSum)
			m := map[string]any{}
			_ = json.Unmarshal(sData, &m)
			m["process_exit_code"] = 0
			m["timed_out"] = false
			m["wall_seconds"] = honestSum.EffectiveSeconds + 8.5
			m["final"] = map[string]any{"gdi": 1, "user": 39}
			bad, _ := json.Marshal(m)
			_ = os.WriteFile(filepath.Join(dir, "summary-amd64.json"), bad, 0o644)
		}
		if sp.name == "sample_changed_same_count" {
			p := filepath.Join(dir, "samples-amd64.jsonl")
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			data = bytes.Replace(data, []byte(`"heap_alloc":20971520`), []byte(`"heap_alloc":20971521`), 1)
			if err := os.WriteFile(p, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if sp.name == "partial_batch" {
			if err := os.WriteFile(filepath.Join(dir, "summary.json"), []byte(`{"complete":true,"arch_selection":"all","arches":[{"arch":"amd64"},{"arch":"386"}]}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if sp.name == "jsonl_truncated_vs_summary" {
			p := filepath.Join(dir, "samples-amd64.jsonl")
			data, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if err := os.WriteFile(p, []byte(strings.Join(lines[:len(lines)-1], "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	scriptPath, err := filepath.Abs(filepath.Join("..", "scripts", "stress-mixed.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(scriptPath); err != nil {
		t.Fatalf("stress-mixed.ps1 not found at %s: %v", scriptPath, err)
	}

	// Run all cases in one Windows PowerShell 5.1 process (also proves direct '&'
	// invocation returns non-zero without killing the caller, as on Win7).
	ps1 := filepath.Join(root, "run_cases.ps1")
	resultsPath := filepath.Join(root, "results.json")
	psBody := `param([string]$ScriptPath, [string]$CasesRoot, [string]$OutJson)
$results = @()
Get-ChildItem -LiteralPath $CasesRoot -Directory | Sort-Object Name | ForEach-Object {
    $nm = $_.Name
    $ok = $false
    $info = ''
    try {
        $output = & $ScriptPath -ValidateOnly -ValidateDir $_.FullName 2>&1 | Out-String
        $code = $LASTEXITCODE
        $ok = ($code -eq 0)
        if ($output.Length -gt 600) { $output = $output.Substring($output.Length - 600) }
        $info = $output
    } catch {
        $ok = $false
        $info = $_.Exception.Message
    }
    $results += [pscustomobject]@{ name = $nm; ok = $ok; info = $info }
}
[System.IO.File]::WriteAllText($OutJson, ($results | ConvertTo-Json -Compress -Depth 4), [System.Text.UTF8Encoding]::new($false))
`
	if err := os.WriteFile(ps1, []byte(psBody), 0o644); err != nil {
		t.Fatal(err)
	}
	powerShell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(powerShell); err != nil {
		powerShell = "powershell.exe"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, powerShell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", ps1,
		"-ScriptPath", scriptPath, "-CasesRoot", casesRoot, "-OutJson", resultsPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("PowerShell case runner failed: %v\n%s", err, string(out))
	}
	resData, err := os.ReadFile(resultsPath)
	if err != nil {
		t.Fatal(err)
	}
	var results []struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
		Info string `json:"info"`
	}
	if err := json.Unmarshal(resData, &results); err != nil {
		t.Fatalf("parse PowerShell results: %v (%s)", err, string(resData))
	}
	if len(results) != len(specs) {
		t.Fatalf("PowerShell returned %d case results want %d", len(results), len(specs))
	}
	gotMap := map[string]struct {
		ok   bool
		info string
	}{}
	for _, r := range results {
		gotMap[r.Name] = struct {
			ok   bool
			info string
		}{r.OK, r.Info}
	}
	for name, wantOK := range want {
		got, ok := gotMap[name]
		if !ok {
			t.Errorf("case %s missing from PowerShell results", name)
			continue
		}
		if got.ok != wantOK {
			t.Errorf("script -ValidateOnly case %s ok=%v want %v; info=%s", name, got.ok, wantOK, strings.TrimSpace(got.info))
		}
	}

	// Also verify real process exit codes when invoked via powershell.exe -File.
	for _, check := range []struct {
		dir  string
		pass bool
	}{{"good", true}, {"gdi_growth_final_over_base", false}} {
		c2, cancel2 := context.WithTimeout(context.Background(), 60*time.Second)
		cmd2 := exec.CommandContext(c2, powerShell, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", scriptPath,
			"-ValidateOnly", "-ValidateDir", filepath.Join(casesRoot, check.dir))
		out2, runErr := cmd2.CombinedOutput()
		cancel2()
		if check.pass && runErr != nil {
			t.Errorf("-File good case failed: %v output=%s", runErr, string(out2))
		}
		if !check.pass && runErr == nil {
			t.Errorf("-File bad case %s unexpectedly exited 0", check.dir)
		}
	}
	t.Logf("PowerShell stress-mixed.ps1 -ValidateOnly verified %d batch cases (good + bad exit codes)", len(specs))
}

// TestP34ScriptLiveGuards exercises live-mode guards without running a real long test:
// existing directory overwrite refusal, repo-internal path refusal, fake child PASS
// (exit 0 without running TestP34MixedResources) and non-zero child exit, plus
// process environment restoration after failure.
func TestP34ScriptLiveGuards(t *testing.T) {
	scriptPath, err := filepath.Abs(filepath.Join("..", "scripts", "stress-mixed.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	moduleRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	powerShell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if _, err := os.Stat(powerShell); err != nil {
		powerShell = "powershell.exe"
	}
	root := t.TempDir()

	runPS := func(args ...string) (int, string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, powerShell, append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass"}, args...)...)
		out, runErr := cmd.CombinedOutput()
		if runErr != nil {
			if ee, ok := runErr.(*exec.ExitError); ok {
				return ee.ExitCode(), string(out)
			}
			return -999, string(out)
		}
		return 0, string(out)
	}

	// 1. Existing directory must be rejected and untouched.
	existDir := filepath.Join(root, "already-there")
	if err := os.MkdirAll(existDir, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(existDir, "keep.txt")
	if err := os.WriteFile(marker, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _ := runPS("-File", scriptPath, "-Minutes", "0.05", "-OutDir", existDir)
	if code == 0 {
		t.Errorf("existing -OutDir unexpectedly accepted (exit 0)")
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "untouched" {
		t.Errorf("existing OutDir content was modified: err=%v", err)
	}

	// 2. Repo-internal -OutDir must be rejected and never created.
	insideRepo := filepath.Join(moduleRoot, "p34-guard-must-not-exist")
	if _, err := os.Stat(insideRepo); !os.IsNotExist(err) {
		t.Fatalf("precondition: %s unexpectedly exists", insideRepo)
	}
	code, _ = runPS("-File", scriptPath, "-Minutes", "0.05", "-OutDir", insideRepo)
	if code == 0 {
		t.Errorf("repo-internal -OutDir unexpectedly accepted")
	}
	if _, err := os.Stat(insideRepo); !os.IsNotExist(err) {
		t.Errorf("script created rejected repo-internal directory %s", insideRepo)
	}

	// 3. Fake go tools returning exit 0 with PASS text but no matching test, and exit 7.
	fakeDir := filepath.Join(root, "fake-bin")
	if err := os.MkdirAll(fakeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fakeNoMatch := filepath.Join(fakeDir, "go-fake-nomatch.cmd")
	noMatchBody := "@echo off\r\necho PASS\r\necho ok  github.com/soldors/winui/uitest 1.000s\r\nexit /b 0\r\n"
	if err := os.WriteFile(fakeNoMatch, []byte(noMatchBody), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeExit7 := filepath.Join(fakeDir, "go-fake-exit7.cmd")
	exit7Body := "@echo off\r\necho --- PASS: TestP34MixedResources (1.00s)\r\necho P34SUMMARY {\"arch\":\"amd64\",\"complete\":true}\r\nexit /b 7\r\n"
	if err := os.WriteFile(fakeExit7, []byte(exit7Body), 0o644); err != nil {
		t.Fatal(err)
	}

	// Run via in-process '&' inside a child PowerShell so we can check env restoration after failure.
	checkScript := filepath.Join(root, "check_env_restore.ps1")
	checkBody := `param([string]$ScriptPath, [string]$FakeGo, [string]$OutDir, [string]$ExpectedArchEnv)
$env:GOARCH = 'sentinel-arch-before'
$env:WINUI_P34_MIXED_MINUTES = 'sentinel-minutes-before'
$failed = $false
try {
    & $ScriptPath -Minutes 0.05 -Arch 386 -GoExe $FakeGo -OutDir $OutDir | Out-Null
    if ($LASTEXITCODE -ne 0) { $failed = $true }
} catch {
    $failed = $true
}
if (-not $failed) { Write-Error 'expected non-zero failure'; exit 41 }
if ($env:GOARCH -ne 'sentinel-arch-before' -or $env:WINUI_P34_MIXED_MINUTES -ne 'sentinel-minutes-before') {
    Write-Error ("env not restored: GOARCH=$env:GOARCH MIN=$env:WINUI_P34_MIXED_MINUTES")
    exit 42
}
if ([Environment]::GetEnvironmentVariable('GOARCH', 'Process') -ne 'sentinel-arch-before') { exit 43 }
exit 0
`
	if err := os.WriteFile(checkScript, []byte(checkBody), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, fc := range []struct {
		name string
		exe  string
	}{
		{"fake_pass_without_matching_test", fakeNoMatch},
		{"child_nonzero_exit_7", fakeExit7},
	} {
		outDir := filepath.Join(root, "out-"+fc.name)
		code, out := runPS("-File", checkScript, "-ScriptPath", scriptPath, "-FakeGo", fc.exe, "-OutDir", outDir)
		if code != 0 {
			t.Errorf("live guard case %s failed guard check: exit=%d output=%s", fc.name, code, out)
		} else {
			t.Logf("live guard verified %s: script returned non-zero, child failure not disguised, env restored", fc.name)
		}
	}
}
