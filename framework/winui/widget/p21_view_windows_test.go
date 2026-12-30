package widget

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"golang.org/x/sys/windows"
)

type p21CountingSource struct {
	mu      sync.Mutex
	lines   []string
	calls   int
	nonUIAt atomic.Int32
	wantTID uint32
}

func (s *p21CountingSource) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.lines)
}

func (s *p21CountingSource) At(i int) LogEntry {
	if s.wantTID != 0 && windows.GetCurrentThreadId() != s.wantTID {
		s.nonUIAt.Add(1)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if i < 0 || i >= len(s.lines) {
		return LogEntry{}
	}
	return LogEntry{Level: LogInfo, Text: s.lines[i]}
}

func (s *p21CountingSource) setCallsZero() {
	s.mu.Lock()
	s.calls = 0
	s.mu.Unlock()
}

func (s *p21CountingSource) getCalls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func TestP21TextViewEvictionFollowSelectionAndLongLineWindow(t *testing.T) {
	f, _ := p15OffscreenDIB(t, 96, false, 900, 500)
	box := f.Bounds

	// Exact independent pure findLineWindow math on ASCII cellW=8:
	sb, eb, spx := findLineWindow(strings.Repeat("a", 1<<20), 5000, 800, 8, 16, 0, 0)
	if sb != 625 || spx != 5000 || eb <= sb || eb-sb > 200 {
		t.Fatalf("ASCII window math wrong: startB=%d startPx=%d endB=%d want startB=625 startPx=5000", sb, spx, eb)
	}

	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 100, MaxBytes: 1 << 20, MaxLineBytes: 4096})
	for i := 1; i <= 100; i++ {
		src.AppendLine(fmt.Sprintf("line-%03d", i))
	}
	tv := &TextView{Follow: true, ShowLineNo: true}
	tv.Draw(f, 1, 0, box, src)
	if !tv.Follow || tv.Offset != src.Len()-tv.VisibleRows() || tv.VisibleRows() <= 0 {
		t.Fatalf("initial follow offset=%d want %d", tv.Offset, src.Len()-tv.VisibleRows())
	}

	pt := gfx.Point{X: tv.ViewRect().Left + 10, Y: tv.ViewRect().Top + 10}
	if !tv.Wheel(pt, 120) || tv.Follow {
		t.Fatalf("wheel up should disable follow: offset=%d follow=%v", tv.Offset, tv.Follow)
	}
	tv.Offset = 40
	tv.Follow = false
	tv.Draw(f, 1, 0, box, src)
	topIDBefore := src.LineID(tv.Offset)
	topTextBefore := src.At(tv.Offset).Text

	for k := 0; k < 25; k++ {
		src.AppendLine(fmt.Sprintf("tail-%d", k))
	}
	tv.Draw(f, 1, 0, box, src)
	if src.LineID(tv.Offset) != topIDBefore || src.At(tv.Offset).Text != topTextBefore {
		t.Fatalf("head eviction moved surviving reading anchor: id %d->%d text %q->%q", topIDBefore, src.LineID(tv.Offset), topTextBefore, src.At(tv.Offset).Text)
	}
	// When read row itself is evicted (offset 10 < 25 evicted), Offset safely clamps to 0 (oldest surviving row):
	tv2 := &TextView{Follow: false, ShowLineNo: true}
	tv2.Draw(f, 4, 0, box, src)
	tv2.Offset = 5
	for k := 0; k < 20; k++ {
		src.AppendLine(fmt.Sprintf("evict-more-%d", k))
	}
	tv2.Draw(f, 4, 0, box, src)
	if tv2.Offset < 0 || src.LineID(tv2.Offset) != src.LineID(0) {
		t.Fatalf("evicted read row offset not clamped to surviving start: %d", tv2.Offset)
	}

	tv.ScrollToBottom()
	if !tv.Follow {
		t.Fatal("ScrollToBottom did not enable Follow")
	}
	src.AppendLine("newest")
	tv.Draw(f, 1, 0, box, src)
	if tv.Offset != tv.maxOffset() || src.At(tv.Offset+tv.VisibleRows()-1).Text != "newest" {
		t.Fatalf("Follow did not pin bottom after append: Offset=%d max=%d", tv.Offset, tv.maxOffset())
	}

	// Selection shrink/clear rule by exact ID interval:
	selSource := NewBoundedLogSource(BoundedLogConfig{MaxLines: 30, MaxBytes: 1 << 20})
	origLines := make([]string, 0, 100)
	for i := 0; i < 30; i++ {
		s := fmt.Sprintf("sel-%02d", i)
		origLines = append(origLines, s)
		selSource.AppendLine(s)
	}
	tvs := &TextView{Follow: false, ShowLineNo: true}
	tvs.Draw(f, 1, 0, box, selSource)
	tvs.SetSelection(5, 12)
	if txt, tr := tvs.SelectedTextBounded(selSource, 0); tr || txt != strings.Join(origLines[5:13], "\n") {
		t.Fatalf("initial selected copy wrong: %q trunc=%v", txt, tr)
	}
	for k := 0; k < 10; k++ {
		s := fmt.Sprintf("new-%d", k)
		origLines = append(origLines, s)
		selSource.AppendLine(s)
	}
	tvs.Draw(f, 1, 0, box, selSource)
	wantSurviving := strings.Join(origLines[10:13], "\n")
	if txt, tr := tvs.SelectedTextBounded(selSource, 0); tr || txt != wantSurviving {
		t.Fatalf("partially evicted selection wrong: got %q want %q", txt, wantSurviving)
	}
	for r := 0; r < 100; r++ {
		tvs.syncSourceState(selSource)
	}
	if txt, _ := tvs.SelectedTextBounded(selSource, 0); txt != wantSurviving {
		t.Fatalf("100 repeated syncs drifted selection: %q", txt)
	}
	for k := 0; k < 20; k++ {
		selSource.AppendLine(fmt.Sprintf("more-%d", k))
	}
	tvs.Draw(f, 1, 0, box, selSource)
	if txt, _ := tvs.SelectedTextBounded(selSource, 0); txt != "" {
		t.Fatalf("fully evicted selection not cleared, got %q", txt)
	}
	tvs.SetSelection(0, 2)
	selSource.Reset()
	tvs.Draw(f, 1, 0, box, selSource)
	if tvs.hasSelection() || tvs.Offset < 0 {
		t.Fatal("Reset generation did not clear selection cleanly")
	}

	// 1 MiB single line with multibyte chars: bounded slices on rune boundaries & constant allocations.
	bigSrc := NewBoundedLogSource(BoundedLogConfig{MaxLines: 4, MaxBytes: 8 << 20, MaxLineBytes: 2 << 20})
	unit := "ab中文cd😀ef0123456789"
	big := strings.Repeat(unit, (1<<20)/len(unit)+16)
	big = big[:alignRuneDown(big, 1<<20)] + " needleA tail"
	bigSrc.AppendLine(big)
	tvl := &TextView{Follow: false, ShowLineNo: true}
	tvl.Draw(f, 2, 0, box, bigSrc)
	tvl.SetSearch(nil, bigSrc, "needle", true)
	for tvl.StepSearchBatch(bigSrc) {
	}
	if st := tvl.SearchStats(); st.CachedMatches < 1 || st.Searching {
		t.Fatalf("expected >=1 match on 1MiB line, got %+v", st)
	}
	maxVisBytes := 0
	viewW := tvl.ViewRect().Right - tvl.ViewRect().Left - 8
	maxOffPx := int32(tvl.charW) * int32(len(big))
	// Pure helper checked at 2000 monotonic offsets with frame-to-frame hint chaining (like smooth scroll):
	var prevB int
	var prevP int32
	for k := int32(0); k < 2000; k++ {
		off := int32(int64(maxOffPx) * int64(k) / 2000)
		b0, b1, spx := findLineWindow(big, off, viewW, tvl.charW, tvl.cjkW, prevB, prevP)
		prevB, prevP = b0, spx
		if b1-b0 > maxVisBytes {
			maxVisBytes = b1 - b0
		}
		if b0 < 0 || b1 < b0 || b1 > len(big) || (b0 < len(big) && !utf8.RuneStart(big[b0])) || (b1 < len(big) && !utf8.RuneStart(big[b1])) || !utf8.ValidString(big[b0:b1]) {
			t.Fatalf("window slice invalid UTF-8 boundary: [%d:%d] at off=%d", b0, b1, off)
		}
	}
	// Full Draw verified at 40 spread offsets including start, middle and end:
	for k := int32(0); k < 40; k++ {
		tvl.OffsetX = int32(int64(maxOffPx) * int64(k) / 40)
		tvl.Draw(f, 2, 0, box, bigSrc)
	}
	if maxVisBytes <= 0 || maxVisBytes > 16*1024 {
		t.Fatalf("max visible slice bytes = %d, expected bounded small window (<16 KiB vs 1 MiB line)", maxVisBytes)
	}

	shortSrc := NewBoundedLogSource(BoundedLogConfig{MaxLines: 100, MaxBytes: 1 << 20})
	for i := 0; i < 100; i++ {
		shortSrc.AppendLine(fmt.Sprintf("short line %d", i))
	}
	tvsShort := &TextView{ShowLineNo: true}
	tvsShort.Draw(f, 3, 0, box, shortSrc)
	aShort := testing.AllocsPerRun(20, func() { tvsShort.Draw(f, 3, 0, box, shortSrc) })
	tvl.OffsetX = 500000
	aLong := testing.AllocsPerRun(20, func() { tvl.Draw(f, 2, 0, box, bigSrc) })
	t.Logf("Draw allocations per frame: short-line=%.1f 1MiB-line=%.1f maxVisibleSlice=%d bytes (1MiB line size=%d)", aShort, aLong, maxVisBytes, len(big))
	if aLong > aShort+30 || maxVisBytes > 1024 {
		t.Fatalf("1MiB line Draw slice/alloc grew with line size: long=%.1f short=%.1f maxSlice=%d", aLong, aShort, maxVisBytes)
	}
}

func TestP21SourceAtCallsProportionalToVisibleNotTotal(t *testing.T) {
	f, _ := p15OffscreenDIB(t, 96, false, 800, 480)
	callsByN := map[int]int{}
	for _, n := range []int{1000, 1000000} {
		lines := make([]string, n)
		for i := 0; i < n; i++ {
			lines[i] = fmt.Sprintf("row %d message", i)
		}
		cs := &p21CountingSource{lines: lines}
		tv := &TextView{Follow: true, ShowLineNo: true}
		tv.Draw(f, 1, 0, f.Bounds, cs)
		cs.setCallsZero()
		tv.Draw(f, 1, 0, f.Bounds, cs)
		c := cs.getCalls()
		callsByN[n] = c
		if c == 0 || c > tv.VisibleRows()+8 {
			t.Fatalf("n=%d Draw called At %d times, expected <= visible+8 (%d)", n, c, tv.VisibleRows()+8)
		}
		pt := gfx.Point{X: tv.ViewRect().Left + 5, Y: tv.ViewRect().Top + 5}
		tv.Wheel(pt, 120)
		cs.setCallsZero()
		tv.Draw(f, 1, 0, f.Bounds, cs)
		c2 := cs.getCalls()
		if c2 == 0 || c2 > tv.VisibleRows()+8 {
			t.Fatalf("n=%d scrolled Draw called At %d times, expected <= visible+8", n, c2)
		}
		t.Logf("source n=%d: steady Draw At calls=%d, scrolled Draw At calls=%d, visible=%d", n, c, c2, tv.VisibleRows())
	}
	if callsByN[1000] != callsByN[1000000] {
		t.Fatalf("At calls vary with total N: n=1000 -> %d, n=1M -> %d", callsByN[1000], callsByN[1000000])
	}

	lv := &LogView{Follow: true, Anchor: -1, Active: -1}
	lines := make([]string, 1000000)
	for i := range lines {
		lines[i] = "log message"
	}
	cs := &p21CountingSource{lines: lines}
	lv.Draw(f, 1, 0, f.Bounds, cs)
	cs.setCallsZero()
	lv.Draw(f, 1, 0, f.Bounds, cs)
	if got := cs.getCalls(); got == 0 || got > lv.visible+1 {
		t.Fatalf("LogView At calls=%d visible=%d", got, lv.visible)
	}
}

type p21Flow struct {
	t           *testing.T
	w           *host.Window
	keep        *host.Window
	tv          *TextView
	scannedMark int64
	steps       []func(*p21Flow)
	idx         int
}

func (f *p21Flow) anchor() *host.Window {
	if f.w != nil && f.w.Done() != nil {
		select {
		case <-f.w.Done():
			return f.keep
		default:
		}
		return f.w
	}
	return f.keep
}

func (f *p21Flow) next() {
	f.idx++
	_ = f.anchor().Post(f.run)
}

func (f *p21Flow) run() {
	if f.idx >= len(f.steps) {
		if f.w != nil {
			f.w.Close()
		}
		if f.keep != nil {
			f.keep.Close()
		}
		return
	}
	f.steps[f.idx](f)
}

func (f *p21Flow) waitFor(desc string, cond func() bool, done func()) {
	f.poll(desc, cond, done, time.Now().Add(10*time.Second))
}

func (f *p21Flow) poll(desc string, cond func() bool, done func(), deadline time.Time) {
	if cond() {
		done()
		return
	}
	if time.Now().After(deadline) {
		st := SearchStats{}
		if f.tv != nil {
			st = f.tv.SearchStats()
		}
		f.t.Errorf("timed out waiting for: %s (stats=%+v)", desc, st)
		if f.w != nil {
			f.w.Close()
		}
		if f.keep != nil {
			f.keep.Close()
		}
		return
	}
	time.AfterFunc(10*time.Millisecond, func() { _ = f.anchor().Post(func() { f.poll(desc, cond, done, deadline) }) })
}

func p21RunFlow(t *testing.T, tv *TextView, keepWindow bool, steps []func(*p21Flow)) {
	t.Helper()
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "p21 flow target", Width: 760, Height: 480}, &p21BlankView{})
		if err != nil {
			return err
		}
		var keep *host.Window
		if keepWindow {
			keep, err = a.Open(host.Options{Title: "p21 flow keeper", Width: 420, Height: 300}, &p21BlankView{})
			if err != nil {
				w.Close()
				return err
			}
		}
		f := &p21Flow{t: t, w: w, keep: keep, tv: tv, steps: steps}
		_ = w.Post(f.run)
		return nil
	})
	if err != nil {
		t.Fatalf("host.Run error: %v", err)
	}
}

type p21BlankView struct{}

func (*p21BlankView) Draw(*host.Frame)                                     {}
func (*p21BlankView) Activate(*host.Window, host.WidgetID, host.CommandID) {}
