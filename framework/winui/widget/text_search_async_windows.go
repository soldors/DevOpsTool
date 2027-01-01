package widget

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/soldors/winui/host"
)

// SearchStats is a value snapshot of TextView's literal search state.
type SearchStats struct {
	Query         string
	MatchCase     bool
	Searching     bool  // initial, incremental or navigation scan in flight
	Partial       bool  // retained cache hit MaxMatches cap while unscanned source may remain
	CachedMatches int   // len of retained matches (<= MaxMatches)
	TotalFound    int64 // cumulative matches appended/retained counter for current query
	ScanCursor    int   // next row index to scan in initial continuation
	ScannedLines  int64 // cumulative source rows read for initial + incremental scans of this query
	ActiveWorkers int   // live background worker goroutines for this TextView search (0 or 1)
	Generation    uint64
}

type lineIDIndexer interface {
	LineID(index int) uint64
	IndexOfLineID(id uint64) (int, bool)
}

func sourceLineID(src LogSource, row int) uint64 {
	if src == nil || row < 0 || row >= src.Len() {
		return 0
	}
	if lids, ok := src.(interface{ LineID(int) uint64 }); ok {
		return lids.LineID(row)
	}
	return 0
}

func boundedSourceOf(src LogSource) *BoundedLogSource {
	if b, ok := src.(*BoundedLogSource); ok {
		return b
	}
	return nil
}

// textSearchController holds all UI-thread search state. The ONLY fields touched
// by background workers are activeWorkers (atomic) and workerDone closure (via
// close in worker defer); workers never read mutable controller fields directly
// because generation/query/source/epoch are captured as locals at spawn time.
type textSearchController struct {
	opts      SearchOptions
	query     string
	folded    string
	matchCase bool

	gen    uint64 // search generation: bumps on SetSearch, Clear, Cancel, source reset/restart
	epoch  uint64 // source epoch from owning view
	src    LogSource
	srcGen uint64 // source Generation() at last search (for Reset detection)

	matches    []LineMatch
	cursor     int // selected match index in matches (-1 when none)
	totalFound int64

	scanPos      int // next row for initial continuation / Next beyond cache
	scanByte     int // byte offset inside scanPos row
	scanLineID   uint64
	knownLen     int
	tailLen      int
	maxScannedID uint64 // highest line ID scanned so far on ID sources

	searching bool // initial async scan in flight
	partial   bool // retained cache may not cover all matches
	nav       *matchNavigation

	// Incremental pass state (runs via same single-flight UI Post scheduler when initial idle):
	incrActive    bool
	incrFrom      int
	incrTo        int
	incrRescanRow int // first row index in incremental range being re-scanned (tail change), -1 if pure new rows
	incrRowCount  int

	batchQueued bool
	batchGen    uint64
	retryCancel context.CancelFunc

	cancel        context.CancelFunc
	activeWorkers atomic.Int32
	workerDone    chan struct{} // closed when current background worker exits

	scannedLinesTotal int64
	charW             int32 // measured monospace char advance from last Draw (fallback 8)

	batchBytes int // per-turn source byte budget (zero -> defaultSearchBatchBytes)

	// In-module diagnostics for P27 tests/benchmarks; never exposed as public
	// debug counters and never read by rendering/search decisions.
	batchRuns      atomic.Int64
	batchBytesUsed atomic.Int64
	maxBatchBytes  atomic.Int64
}

func (t *textSearchController) ensureDefaults() {
	t.opts = normalizeSearchOptions(t.opts)
	if t.charW <= 0 {
		t.charW = 8
	}
	if t.batchBytes <= 0 {
		t.batchBytes = defaultSearchBatchBytes
	}
	if t.matches == nil {
		t.matches = make([]LineMatch, 0, min(t.opts.MaxMatches, 64))
	}
}

func (t *textSearchController) noteBatch(bytes int64) {
	if bytes < 0 {
		bytes = 0
	}
	t.batchRuns.Add(1)
	t.batchBytesUsed.Add(bytes)
	for {
		old := t.maxBatchBytes.Load()
		if bytes <= old || t.maxBatchBytes.CompareAndSwap(old, bytes) {
			break
		}
	}
}

type searchWorkStats struct {
	Runs      int64
	BytesUsed int64
	MaxBytes  int64
}

func (t *textSearchController) workStats() searchWorkStats {
	return searchWorkStats{Runs: t.batchRuns.Load(), BytesUsed: t.batchBytesUsed.Load(), MaxBytes: t.maxBatchBytes.Load()}
}

// stopTasks cancels background worker (if any) and stops UI search flags. Must be UI thread.
func (t *textSearchController) stopTasks() {
	if t.retryCancel != nil {
		t.retryCancel()
		t.retryCancel = nil
	}
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	t.searching = false
	t.incrActive = false
}

// cancelGeneration invalidates all outstanding w.Post closures and worker results.
func (t *textSearchController) cancelGeneration() {
	t.gen++
	t.batchQueued = false
	t.nav = nil
	t.stopTasks()
}

func (t *textSearchController) setQuery(w *host.Window, src LogSource, query string, matchCase bool, opt SearchOptions, epoch uint64) {
	t.cancelGeneration() // also t.gen++
	t.opts = normalizeSearchOptions(opt)
	t.query = query
	t.folded = foldQueryLower(query)
	t.matchCase = matchCase
	t.epoch = epoch
	t.src = src
	t.srcGen = sourceGenerationOf(src)
	t.matches = t.matches[:0]
	t.cursor = -1
	t.totalFound = 0
	t.scannedLinesTotal = 0
	t.scanPos = 0
	t.scanByte = 0
	t.scanLineID = 0
	t.partial = false
	t.batchQueued = false
	t.incrActive = false
	t.incrFrom = 0
	t.incrTo = 0
	t.incrRescanRow = -1
	t.maxScannedID = 0
	t.batchRuns.Store(0)
	t.batchBytesUsed.Store(0)
	t.maxBatchBytes.Store(0)
	if src != nil {
		n := src.Len()
		t.knownLen = n
		t.tailLen = tailTextLen(src, n)
	} else {
		t.knownLen = 0
		t.tailLen = 0
	}
	if query == "" || src == nil {
		return
	}
	t.searching = true
	if w == nil {
		return // synchronous caller drives via StepSearchBatch(src)
	}
	if bsrc := boundedSourceOf(src); bsrc != nil {
		t.startWorker(w, bsrc)
	} else {
		t.scheduleUIBatch(w)
	}
}

func sourceGenerationOf(src LogSource) uint64 {
	if src == nil {
		return 0
	}
	if g, ok := src.(interface{ Generation() uint64 }); ok {
		return g.Generation()
	}
	return 0
}

func tailTextLen(src LogSource, n int) int {
	if src == nil || n <= 0 {
		return 0
	}
	return len(src.At(n - 1).Text)
}

func (t *textSearchController) clearSearch() {
	t.cancelGeneration()
	t.query = ""
	t.folded = ""
	t.matches = t.matches[:0]
	t.cursor = -1
	t.totalFound = 0
	t.partial = false
	t.scanPos = 0
	t.scanByte = 0
	t.scannedLinesTotal = 0
	t.batchRuns.Store(0)
	t.batchBytesUsed.Store(0)
	t.maxBatchBytes.Store(0)
}

func (t *textSearchController) stats() SearchStats {
	return SearchStats{
		Query:         t.query,
		MatchCase:     t.matchCase,
		Searching:     t.searching || t.incrActive || t.nav != nil,
		Partial:       t.partial,
		CachedMatches: len(t.matches),
		TotalFound:    t.totalFound,
		ScanCursor:    t.scanPos,
		ScannedLines:  t.scannedLinesTotal,
		ActiveWorkers: int(t.activeWorkers.Load()),
		Generation:    t.gen,
	}
}

// scheduleUIBatch posts one single-flight batch closure via w.Post.
func (t *textSearchController) scheduleUIBatch(w *host.Window) {
	if w == nil || t.batchQueued {
		return
	}
	if !t.searching && !t.incrActive && t.nav == nil {
		return
	}
	t.batchQueued = true
	g := t.gen
	t.batchGen = g
	run := func() { t.runPostedBatch(w, g) }
	if !w.Post(run) {
		if w.Done() == nil {
			t.batchQueued = false
			t.nav = nil
			t.stopTasks()
			return
		}
		// Only retry queue insertion in the background. External sources
		// and the controller remain exclusively on the UI thread.
		ctx, cancel := context.WithCancel(context.Background())
		t.retryCancel = cancel
		go func() { defer cancel(); postSearchResult(ctx, w, run) }()
	}
}

func (t *textSearchController) runPostedBatch(w *host.Window, g uint64) {
	if t.batchGen == g {
		t.batchQueued = false
	}
	if t.gen != g {
		return
	}
	if t.src == nil || t.query == "" {
		return
	}
	select {
	case <-w.Done():
		return
	default:
	}
	var more bool
	canScan := !t.incrActive && !t.searching
	if t.incrActive {
		more = t.stepIncrBatch(t.src)
	} else if t.searching {
		more = t.stepInitialBatch(t.src)
	} else if t.nav == nil {
		return
	}
	t.stepNavigation(canScan)
	w.Invalidate()
	if more || t.nav != nil {
		t.scheduleUIBatch(w)
	}
}

// resolveInitialStart computes current row and byte offset after eviction/rebase.
func (t *textSearchController) resolveInitialStart(src LogSource) (int, int) {
	row := min(max(0, t.scanPos), max(0, src.Len()))
	boff := t.scanByte
	if bsrc := boundedSourceOf(src); bsrc != nil && t.scanLineID != 0 {
		if idx, ok := bsrc.IndexOfLineID(t.scanLineID); ok {
			return idx, min(boff, len(bsrc.At(idx).Text))
		}
		// Line ID already evicted: resume from next surviving row with ID > scanLineID:
		baseID := bsrc.BaseLineID()
		n := bsrc.Len()
		if t.scanLineID < baseID {
			return 0, 0
		}
		nextID := t.scanLineID + 1
		if nextID > baseID && nextID-baseID >= uint64(n) {
			return n, 0
		}
		rel := int(nextID - baseID)
		if rel < 0 || rel >= n {
			return n, 0
		}
		return rel, 0
	}
	return row, boff
}

// stepInitialBatch runs one bounded batch of initial scan on UI thread.
func (t *textSearchController) stepInitialBatch(src LogSource) bool {
	if src == nil || !sameLogSource(src, t.src) || t.query == "" {
		t.searching = false
		return false
	}
	startRow, startByte := t.resolveInitialStart(src)
	n := src.Len()
	if startRow >= n && startByte == 0 {
		t.scanPos = n
		t.scanByte = 0
		t.searching = false
		t.updateKnownTail(src, n)
		return false
	}
	room := t.opts.MaxMatches - len(t.matches)
	if room <= 0 {
		t.searching = false
		t.partial = true
		t.scanPos, t.scanByte = startRow, startByte
		return false
	}
	count := min(t.opts.BatchLines, n-startRow)
	out := runSearchBatchBudget(nil, func(r int) (string, uint64) {
		return src.At(r).Text, sourceLineID(src, r)
	}, startRow, startByte, count, t.query, t.folded, t.matchCase, room, t.batchBytes, nil)
	t.noteBatch(out.bytesRead)

	t.mergeMatches(out.matches, false)
	t.scannedLinesTotal += int64(out.linesRead)
	if startByte > 0 && out.linesRead > 0 {
		t.scannedLinesTotal--
	} // continuation of the same logical row
	t.scanPos = out.nextRow
	t.scanByte = out.nextByte
	if out.lastReadID != 0 && out.lastReadID > t.maxScannedID {
		t.maxScannedID = out.lastReadID
	}
	if out.nextByte == 0 {
		t.scanLineID = sourceLineID(src, out.nextRow)
	} else if out.lastReadID != 0 {
		t.scanLineID = out.lastReadID
	} else {
		t.scanLineID = sourceLineID(src, out.nextRow)
	}
	if t.scanPos >= n && t.scanByte == 0 {
		t.searching = false
		t.partial = false
		t.updateKnownTail(src, src.Len())
		return false
	}
	if out.cacheFull {
		t.searching = false
		t.partial = true
		return false
	}
	return t.searching && t.scanPos < n || t.scanByte > 0
}

func (t *textSearchController) updateKnownTail(src LogSource, n int) {
	t.knownLen = n
	t.tailLen = tailTextLen(src, n)
}

// rebaseMatchesOnly drops matches whose LineID was evicted and updates Index
// fields to current row indices, keeping current match cursor on same LineID.
// Pure integer slice compaction over <= MaxMatches entries; never calls src.At.
func (t *textSearchController) rebaseMatchesOnly(src LogSource) {
	if t == nil || src == nil {
		return
	}
	if idxSrc, ok := src.(lineIDIndexer); ok {
		curMatch, hasCur := t.currentMatch()
		write := 0
		for _, m := range t.matches {
			if m.LineID != 0 {
				if row, found := idxSrc.IndexOfLineID(m.LineID); found {
					m.Index = row
					t.matches[write] = m
					write++
				}
			}
		}
		t.matches = t.matches[:write]
		t.cursor = -1
		if hasCur {
			// Restore cursor by full match identity (LineID + byte span), NOT LineID alone
			// because one line can contain multiple distinct matches sharing LineID.
			for i, m := range t.matches {
				if sameMatchIdentity(m, curMatch) {
					t.cursor = i
					break
				}
			}
		}
	}
}

// syncForSource re-bases cached match indices by stable line ID and handles
// generation reset, incremental appends and changed tail lines. Called on UI thread.
func (t *textSearchController) syncForSource(w *host.Window, src LogSource, epoch uint64) {
	t.ensureDefaults()
	if !sameLogSource(t.src, src) {
		if t.query != "" {
			t.setQuery(w, src, t.query, t.matchCase, t.opts, epoch)
		} else {
			t.src = src
			t.srcGen = sourceGenerationOf(src)
			t.epoch = epoch
			t.matches = t.matches[:0]
			t.cursor = -1
		}
		return
	}
	if src == nil {
		return
	}
	// A named slice can grow in place. Keep its latest length for posted batches.
	t.src = src
	// Source generation changed (Reset/clear) -> stale line IDs & results invalid.
	if sg := sourceGenerationOf(src); sg != t.srcGen {
		if t.query != "" {
			t.setQuery(w, src, t.query, t.matchCase, t.opts, epoch+1)
		} else {
			t.srcGen = sg
			t.matches = t.matches[:0]
			t.cursor = -1
		}
		return
	}

	n := src.Len()
	t.rebaseMatchesOnly(src)
	if _, ok := src.(lineIDIndexer); !ok {
		// External LogSource: if count shrank below selection of matches, drop out-of-range or restart search on shrink.
		if n < t.knownLen {
			if t.query != "" {
				t.setQuery(w, src, t.query, t.matchCase, t.opts, epoch+1)
			} else {
				t.matches = t.matches[:0]
				t.cursor = -1
				t.knownLen = n
			}
			return
		}
	}
	// Incremental scan scheduling when initial search idle and query non-empty:
	if t.query == "" || src == nil {
		t.updateKnownTail(src, n)
		return
	}
	// After wrapping, even a short cache may have unseen rows between its
	// last match and the tail. Don't append a nonadjacent incremental hit.
	if t.searching || t.incrActive || t.batchQueued || t.nav != nil || (t.partial && len(t.matches) > 0) {
		// Initial scan reads forward and naturally sees appended rows on subsequent batches.
		return
	}

	if _, ok := src.(interface{ LineID(int) uint64 }); ok {
		// Incremental new rows: rows with LineID > maxScannedID.
		start := n
		bsrc := boundedSourceOf(src)
		if bsrc != nil {
			baseID := bsrc.BaseLineID()
			if t.maxScannedID+1 <= baseID {
				start = 0
			} else if t.maxScannedID >= baseID {
				rel := t.maxScannedID + 1 - baseID
				if rel >= uint64(n) {
					start = n
				} else {
					start = int(rel)
				}
			}
			if start >= n {
				t.knownLen = n
				return
			}
			t.incrActive = true
			t.incrFrom = start
			t.incrTo = n
			t.incrRescanRow = -1
			if w != nil {
				t.scheduleUIBatch(w)
			}
			return
		}
	}

	// External LogSource without line IDs: incremental rows [knownLen, n), plus tail row if its length changed.
	start := min(t.knownLen, n)
	rescanRow := -1
	if t.knownLen > 0 && t.knownLen <= n {
		if tl := tailTextLen(src, t.knownLen); tl != t.tailLen {
			start = max(0, t.knownLen-1)
			rescanRow = start
		}
	}
	if start >= n {
		t.updateKnownTail(src, n)
		return
	}
	if rescanRow >= 0 {
		t.removeMatchesInRow(rescanRow)
	}
	t.incrActive = true
	t.incrFrom = start
	t.incrTo = n
	t.incrRescanRow = rescanRow
	if w != nil {
		t.scheduleUIBatch(w)
	}
}

func (t *textSearchController) removeMatchesInRow(row int) {
	out := t.matches[:0]
	for _, m := range t.matches {
		if m.Index != row {
			out = append(out, m)
		}
	}
	t.matches = out
	if t.cursor >= len(t.matches) {
		t.cursor = len(t.matches) - 1
	}
}

// stepIncrBatch scans bounded rows of the incremental range (only new/changed rows).
func (t *textSearchController) stepIncrBatch(src LogSource) bool {
	if src == nil || !sameLogSource(src, t.src) || !t.incrActive || t.query == "" {
		t.incrActive = false
		return false
	}
	// Reuse the initial scan cursor so a dense row can span several
	// batches, including when the retained match budget runs out mid-row.
	if t.incrFrom >= 0 {
		t.scanPos, t.scanByte = t.incrFrom, 0
		t.scanLineID = sourceLineID(src, t.scanPos)
		t.incrFrom = -1
	}
	t.searching = true
	more := t.stepInitialBatch(src)
	t.incrActive = more
	return more
}

type workerBatchMsg struct {
	gen        uint64
	epoch      uint64
	query      string
	matchCase  bool
	src        *BoundedLogSource
	srcGen     uint64
	matches    []LineMatch
	linesRead  int
	lastReadID uint64 // line ID of last row read in this batch
	done       bool   // reached current end of source (whole rows only)
	resumeID   uint64 // line ID of row to resume from when resuming mid-row
	resumeByte int    // byte offset inside resumeID row (0 = fresh row)
}

// A temporary full UI queue must not strand a query in Searching.
func postSearchResult(ctx context.Context, w *host.Window, fn func()) bool {
	for ctx.Err() == nil {
		if w.Post(fn) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-w.Done():
			return false
		case <-time.After(10 * time.Millisecond):
		}
	}
	return false
}

// startWorker spawns one background goroutine processing ONLY owned immutable
// snapshot slices ([]string + []uint64). Results are delivered via w.Post with
// generation/epoch/source/query/source-generation guards and bounded buffered ack.
// The worker never touches mutable controller fields, View, Frame or HWND.
func (t *textSearchController) startWorker(w *host.Window, bsrc *BoundedLogSource) {
	ctx, cancel := context.WithCancel(context.Background())
	t.cancel = cancel
	doneCh := make(chan struct{})
	t.workerDone = doneCh

	g := t.gen
	epoch := t.epoch
	query := t.query
	folded := t.folded
	matchCase := t.matchCase
	batchLines := t.opts.BatchLines
	batchBytes := t.batchBytes
	if batchBytes <= 0 {
		batchBytes = defaultSearchBatchBytes
	}
	maxMatches := t.opts.MaxMatches
	batchMatchCap := min(maxMatches, 256)
	wDone := w.Done()
	srcGen0 := bsrc.Generation()

	t.activeWorkers.Add(1)
	go func() {
		defer func() {
			t.activeWorkers.Add(-1)
			close(doneCh)
		}()
		reqID := uint64(1) // all line IDs start at 1
		reqByte := 0
		for {
			if ctx.Err() != nil {
				return
			}
			texts, ids, firstRow, srcGen := bsrc.snapshotFromLineID(reqID, batchLines)
			if srcGen != srcGen0 {
				return // source Reset -> exit; view restarts search on next sync
			}
			if len(texts) == 0 {
				// Reached current end with zero remaining rows -> notify UI to mark initial complete.
				ack := make(chan bool, 1)
				posted := postSearchResult(ctx, w, func() {
					keep := false
					if t.gen == g && t.epoch == epoch && t.src == bsrc && t.query == query && mSourceGenOK(t.src, srcGen) {
						select {
						case <-w.Done():
							keep = false
						default:
							t.searching = false
							t.partial = false
							t.scanPos = bsrc.Len()
							t.scanByte = 0

							t.updateKnownTail(t.src, bsrc.Len())
							w.Invalidate()
						}
					}
					ack <- keep
				})
				if !posted {
					return
				}
				select {
				case <-ack:
				case <-ctx.Done():
				case <-wDone:
				}
				return
			}

			startByte := reqByte
			if ids[0] != reqID {
				startByte = 0 // partial row evicted before snapshot -> start at this surviving row beginning
			}
			out := runSearchBatchBudget(ctx, func(r int) (string, uint64) {
				li := r - firstRow
				return texts[li], ids[li]
			}, firstRow, startByte, len(texts), query, folded, matchCase, batchMatchCap, batchBytes, nil)
			t.noteBatch(out.bytesRead)
			if out.canceled {
				return
			}

			nextReqID := reqID
			nextReqByte := 0
			resumeID := uint64(0)
			resumeByte := 0
			if out.linesRead > 0 {
				lastLocal := min(out.linesRead-1, len(ids)-1)
				lastScannedID := ids[lastLocal]
				if out.nextByte > 0 {
					nextReqID = lastScannedID
					nextReqByte = out.nextByte
					resumeID = lastScannedID
					resumeByte = out.nextByte
				} else {
					nextReqID = lastScannedID + 1
					nextReqByte = 0
				}
			}
			lastReadID := uint64(0)
			if out.linesRead > 0 && out.linesRead-1 < len(ids) {
				lastReadID = ids[out.linesRead-1]
			}
			matchesCopy := make([]LineMatch, len(out.matches))
			copy(matchesCopy, out.matches)

			// done = snapshot returned fewer rows than batchLines (current source end reached)
			// and we scanned all of them without hitting match budget.
			logicalLines := out.linesRead
			if startByte > 0 && logicalLines > 0 {
				logicalLines--
			}
			msg := workerBatchMsg{
				gen: g, epoch: epoch, query: query, matchCase: matchCase,
				src: bsrc, srcGen: srcGen, matches: matchesCopy, linesRead: logicalLines,
				lastReadID: lastReadID, done: out.linesRead == len(texts) && len(texts) < batchLines && out.nextByte == 0 && !out.cacheFull,
				resumeID: resumeID, resumeByte: resumeByte,
			}

			ack := make(chan bool, 1)
			posted := postSearchResult(ctx, w, func() {
				keep := t.applyWorkerBatch(w, msg)
				ack <- keep // buffered channel: never blocks even if worker already exited
			})
			if !posted {
				return // window closed or Post queue full -> exit without touching UI state
			}
			select {
			case keepGoing := <-ack:
				if !keepGoing {
					return
				}
				reqID = nextReqID
				reqByte = nextReqByte
			case <-ctx.Done():
				return
			case <-wDone:
				return
			}
		}
	}()
}

func mSourceGenOK(src LogSource, wantGen uint64) bool {
	return sourceGenerationOf(src) == wantGen
}

// applyWorkerBatch runs on UI thread (via w.Post). Validates generation, epoch,
// query, source identity and source generation before merging any worker data.
func (t *textSearchController) applyWorkerBatch(w *host.Window, m workerBatchMsg) bool {
	if w == nil || t.gen != m.gen || t.epoch != m.epoch || t.query != m.query || t.src != m.src {
		return false
	}
	if !mSourceGenOK(t.src, m.srcGen) {
		return false // source was Reset since worker snapshot -> stale
	}
	select {
	case <-w.Done():
		return false
	default:
	}

	if t.nav != nil {
		defer func() {
			t.stepNavigation(false)
			if t.nav != nil && !t.searching {
				t.scheduleUIBatch(w)
			}
		}()
	}
	valid := make([]LineMatch, 0, len(m.matches))
	for _, mm := range m.matches {
		if mm.LineID != 0 {
			row, ok := m.src.IndexOfLineID(mm.LineID)
			if !ok {
				continue // line already evicted between snapshot and delivery -> never select wrong row
			}
			mm.Index = row
		}
		valid = append(valid, mm)
	}
	// A worker batch may be larger than the remaining cache space.
	// Never advance past matches we could not retain.
	if room := max(0, t.opts.MaxMatches-len(t.matches)); len(valid) > room {
		next := valid[room]
		t.mergeMatches(valid[:room], false)
		t.scanPos, t.scanByte, t.scanLineID = next.Index, next.StartByte, next.LineID
		t.scannedLinesTotal += int64(m.linesRead)
		t.searching, t.partial = false, true
		w.Invalidate()
		return false
	}
	t.mergeMatches(valid, false)
	t.scannedLinesTotal += int64(m.linesRead)
	if m.lastReadID > t.maxScannedID {
		t.maxScannedID = m.lastReadID
	}
	// Continuation cursor for beyond-cache navigation:
	if m.resumeByte > 0 && m.resumeID != 0 {
		if row, ok := m.src.IndexOfLineID(m.resumeID); ok {
			t.scanPos = row
			t.scanByte = m.resumeByte
			t.scanLineID = m.resumeID
		} else {
			t.scanPos = m.src.Len()
			t.scanByte = 0
			t.scanLineID = 0
		}
	} else if m.lastReadID != 0 {
		if row, ok := m.src.IndexOfLineID(m.lastReadID); ok {
			t.scanPos = row + 1
		} else {
			t.scanPos = m.src.Len()
		}
		t.scanByte = 0
		t.scanLineID = sourceLineID(t.src, t.scanPos)
	}

	if m.done && m.lastReadID < sourceLineID(m.src, m.src.Len()-1) {
		w.Invalidate()
		return true
	}
	if m.done {
		t.searching = false
		t.partial = false
		t.updateKnownTail(t.src, m.src.Len())
		w.Invalidate()
		return false
	}
	if len(t.matches) >= t.opts.MaxMatches {
		t.searching = false
		t.partial = true
		w.Invalidate()
		return false
	}
	w.Invalidate()
	return true
}

// matchKey identifies a match uniquely within a source for deduplication.
type matchKey [3]int64 // lineID or -row-2 when LineID==0, startByte, endByte

func matchKeyOf(m LineMatch) matchKey {
	idKey := int64(m.LineID)
	if m.LineID == 0 {
		idKey = -int64(m.Index) - 2
	}
	return matchKey{idKey, int64(m.StartByte), int64(m.EndByte)}
}

// mergeMatches deduplicates by (LineID or Index, StartByte, EndByte) and keeps
// retained len(matches) <= MaxMatches. When evictFront is true and cache is full,
// oldest front entries are dropped to admit newer navigation matches and cursor
// shifts accordingly. Returns number of newly added matches.
func (t *textSearchController) mergeMatches(newOnes []LineMatch, evictFront bool) int {
	if len(newOnes) == 0 {
		return 0
	}
	t.ensureDefaults()
	// Hybrid dedup: linear scan for small cross product (zero map allocation on
	// hot single-match navigation); hash map for large batches.
	useMap := int64(len(newOnes))*int64(len(t.matches)) > 2048
	var seen map[matchKey]struct{}
	if useMap {
		seen = make(map[matchKey]struct{}, len(t.matches))
		for _, m := range t.matches {
			seen[matchKeyOf(m)] = struct{}{}
		}
	}
	containsMatch := func(m LineMatch) bool {
		if useMap {
			_, ok := seen[matchKeyOf(m)]
			return ok
		}
		for _, x := range t.matches {
			if sameMatchIdentity(x, m) {
				return true
			}
		}
		return false
	}
	dropped := 0
	added := 0
	for _, m := range newOnes {
		if containsMatch(m) {
			continue
		}
		if len(t.matches) >= t.opts.MaxMatches {
			if !evictFront || len(t.matches) == 0 {
				continue
			}
			if useMap {
				delete(seen, matchKeyOf(t.matches[0]))
			}
			copy(t.matches, t.matches[1:])
			t.matches = t.matches[:len(t.matches)-1]
			dropped++
		}
		if useMap {
			seen[matchKeyOf(m)] = struct{}{}
		}
		t.matches = append(t.matches, m)
		added++
	}
	if dropped > 0 {
		t.cursor = max(0, t.cursor-dropped)
	}
	t.totalFound += int64(added)
	return added
}

func sameMatchIdentity(a, b LineMatch) bool {
	if a.StartByte != b.StartByte || a.EndByte != b.EndByte {
		return false
	}
	if a.LineID != 0 || b.LineID != 0 {
		return a.LineID == b.LineID
	}
	return a.Index == b.Index
}

// Navigation is single-flight. Keep the scan cursor separate from the initial
// search, and leave the selection untouched until the adjacent match is known.
// A nil window uses StepSearchBatch instead of posting another UI turn.
type matchNavigation struct {
	view                   *TextView
	prev, started, wrapped bool
	row, offset            int // offset is exclusive in reverse; -1 means a full row
	baseID                 uint64
	length                 int

	// Reverse navigation scans a possibly huge prefix in bounded windows,
	// remembering the last hit found so far and the next byte to scan.
	revPos      int
	revFound    bool
	revSpan     [2]int
	lastCounted int
}

func (v *TextView) navigate(w *host.Window, src LogSource, prev bool) bool {
	if v == nil || src == nil || v.search.query == "" {
		return false
	}
	v.syncSourceState(src)
	t := &v.search
	t.syncForSource(w, src, v.srcEpoch)
	if t.nav != nil && t.nav.prev == prev {
		if !t.searching && !t.incrActive {
			t.scheduleUIBatch(w)
		}
		return true
	}
	t.nav = nil // changing direction abandons an unfinished scan
	if t.moveCached(prev) {
		v.scrollToCurrentMatch()
		return true
	}
	if len(t.matches) == 0 && !t.searching && !t.incrActive {
		return false
	}
	t.nav = &matchNavigation{view: v, prev: prev, lastCounted: -1}
	// An initial scan may still deliver the adjacent hit. Its next batch
	// resumes this request without racing a second scan against the worker.
	if !t.searching && !t.incrActive {
		t.stepNavigation(true)
		if t.nav != nil {
			t.scheduleUIBatch(w)
		}
	}
	return true
}

func (t *textSearchController) moveCached(prev bool) bool {
	n := len(t.matches)
	if n == 0 {
		return false
	}
	switch {
	case prev && t.cursor > 0:
		t.cursor--
	case !prev && t.cursor+1 < n:
		t.cursor++
	case t.partial || t.searching || t.incrActive:
		return false
	case prev:
		t.cursor = n - 1
	default:
		t.cursor = 0
	}
	return true
}

// One turn reads at most BatchLines rows. Exhausting the budget must not
// wrap the cursor: only the actual beginning/end of the source can do that.
func (t *textSearchController) stepNavigation(canScan bool) {
	nav, src := t.nav, t.src
	if nav == nil {
		return
	}
	n := src.Len()
	if t.srcGen != sourceGenerationOf(src) || (nav.started && (nav.baseID != baseLineIDOf(src) || n < nav.length)) {
		t.nav = nil // the row numbers in the pending scan are no longer valid
		return
	}
	if !nav.started {
		if t.moveCached(nav.prev) {
			t.nav = nil
			nav.view.scrollToCurrentMatch()
			return
		}
		if t.searching || t.incrActive {
			return
		}
		if len(t.matches) == 0 {
			t.nav = nil
			return
		}
		if !canScan {
			// The initial/incremental search spent this turn's line budget.
			return
		}
		nav.started = true
		nav.baseID = baseLineIDOf(src)
		nav.length = n
		nav.revPos, nav.revFound, nav.revSpan = 0, false, [2]int{}
		if cur, ok := t.currentMatch(); ok {
			nav.row, nav.offset = cur.Index, cur.EndByte
			if nav.prev {
				nav.offset = cur.StartByte
			}
		} else if nav.prev {
			nav.row, nav.offset, nav.wrapped = n-1, -1, true
		} else {
			nav.row, nav.offset = 0, 0
		}
	}
	var buf [1][2]int
	budget := t.batchBytes
	if budget <= 0 {
		budget = defaultSearchBatchBytes
	}
	used := 0
	touched := false
	countRow := func(row int) {
		if nav.lastCounted != row {
			nav.lastCounted = row
			t.scannedLinesTotal++
		}
	}
	for iter := 0; iter < t.opts.BatchLines && !searchTurnFull(used, budget, t.query, t.folded, t.matchCase); iter++ {
		if nav.row < 0 || nav.row >= n {
			if nav.wrapped || n == 0 {
				if touched {
					t.noteBatch(int64(used))
				}
				t.nav = nil
				return
			}
			nav.wrapped = true
			nav.row, nav.offset = 0, 0
			if nav.prev {
				nav.row, nav.offset = n-1, -1
			}
			nav.revPos, nav.revFound, nav.revSpan = 0, false, [2]int{}
		}
		row := nav.row
		if row < 0 || row >= n {
			continue
		}
		countRow(row)
		touched = true
		text := src.At(row).Text
		if !nav.prev {
			from := max(0, nav.offset)
			if from > len(text) {
				from = len(text)
			}
			remaining := budget - used
			spans, nextByte, exhausted, bytes := lineSearchSpansBudget(text, t.query, t.folded, t.matchCase, from, 1, remaining, buf[:0])
			used += bytes
			if len(spans) > 0 {
				m := LineMatch{Index: row, LineID: sourceLineID(src, row), StartByte: spans[0][0], EndByte: spans[0][1]}
				t.noteBatch(int64(used))
				t.retainNeighbor(m, false, nav.wrapped)
				t.nav = nil
				nav.view.scrollToCurrentMatch()
				return
			}
			if !exhausted {
				nav.offset = nextByte
				break
			}
			nav.row++
			nav.offset = 0
		} else {
			limit := -1
			if nav.offset >= 0 {
				limit = min(len(text), nav.offset)
			}
			if limit == 0 || len(text) == 0 {
				nav.row--
				nav.offset = -1
				nav.revPos, nav.revFound, nav.revSpan = 0, false, [2]int{}
				continue
			}
			prefix := text
			if limit >= 0 {
				prefix = text[:limit]
			}
			from := min(max(0, nav.revPos), len(prefix))
			remaining := budget - used
			spans, nextByte, exhausted, bytes := lineSearchSpansBudget(prefix, t.query, t.folded, t.matchCase, from, lastSpanOnly, remaining, buf[:0])
			used += bytes
			if len(spans) > 0 {
				nav.revFound = true
				nav.revSpan = spans[len(spans)-1]
			}
			if !exhausted {
				nav.revPos = nextByte
				break
			}
			if nav.revFound {
				m := LineMatch{Index: row, LineID: sourceLineID(src, row), StartByte: nav.revSpan[0], EndByte: nav.revSpan[1]}
				t.noteBatch(int64(used))
				t.retainNeighbor(m, true, nav.wrapped)
				t.nav = nil
				nav.view.scrollToCurrentMatch()
				return
			}
			nav.row--
			nav.offset = -1
			nav.revPos, nav.revFound, nav.revSpan = 0, false, [2]int{}
		}
	}
	if touched {
		t.noteBatch(int64(used))
	}
}

// The cache always represents a contiguous run of matches in document order.
// After wrapping, a missing endpoint starts a new run; keeping the old run
// beside it would silently skip every evicted match in between.
func (t *textSearchController) retainNeighbor(m LineMatch, prev, wrapped bool) {
	if wrapped {
		for i, x := range t.matches {
			if sameMatchIdentity(x, m) {
				t.cursor = i
				return
			}
		}
		t.matches = t.matches[:0]
	}
	if prev {
		if len(t.matches) < t.opts.MaxMatches {
			t.matches = append(t.matches, LineMatch{})
		}
		copy(t.matches[1:], t.matches)
		t.matches[0] = m
		t.cursor = 0
	} else {
		t.mergeMatches([]LineMatch{m}, true)
		t.cursor = len(t.matches) - 1
	}
	last := t.matches[len(t.matches)-1]
	t.scanPos, t.scanByte, t.scanLineID = last.Index, last.EndByte, last.LineID
}

// currentMatch returns the currently selected match value if any.
func (t *textSearchController) currentMatch() (LineMatch, bool) {
	if t == nil || t.cursor < 0 || t.cursor >= len(t.matches) {
		return LineMatch{}, false
	}
	return t.matches[t.cursor], true
}
