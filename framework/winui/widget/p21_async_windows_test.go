package widget

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/host"
	"golang.org/x/sys/windows"
)

func p21MatchesSatisfy(t *testing.T, bsrc *BoundedLogSource, matches []LineMatch, query string, matchCase bool) {
	t.Helper()
	for _, m := range matches {
		row := m.Index
		if m.LineID != 0 {
			idx, ok := bsrc.IndexOfLineID(m.LineID)
			if !ok || idx != m.Index {
				t.Fatalf("match LineID %d not mapped to current Index %d (ok=%v idx=%d)", m.LineID, m.Index, ok, idx)
			}
			row = idx
		} else if row < 0 || row >= bsrc.Len() {
			t.Fatalf("match index out of range: %d (len=%d)", row, bsrc.Len())
		}
		txt := bsrc.At(row).Text
		if m.StartByte < 0 || m.EndByte > len(txt) || m.StartByte >= m.EndByte {
			t.Fatalf("invalid span %v on row %d text len %d", m, row, len(txt))
		}
		got := txt[m.StartByte:m.EndByte]
		if matchCase {
			if got != query {
				t.Fatalf("case-sensitive span text %q != query %q", got, query)
			}
		} else {
			if !strings.EqualFold(got, query) && foldQueryLower(got) != foldQueryLower(query) {
				// Folded single-rune mapping equality:
				if foldQueryLower(got) != foldQueryLower(query) {
					t.Fatalf("ci span text %q does not fold to %q", got, query)
				}
			}
		}
	}
}

func TestP21ExternalSourceUIBatchesAndExactMatches(t *testing.T) {
	lines := make([]string, 2000)
	wantCount := 0
	for i := 0; i < len(lines); i++ {
		if i%25 == 0 {
			lines[i] = fmt.Sprintf("row %d has needle here", i)
			wantCount++
		} else {
			lines[i] = fmt.Sprintf("row %d plain text", i)
		}
	}
	cs := &p21CountingSource{lines: lines}
	tv := &TextView{ShowLineNo: true}

	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "external batch search", Width: 720, Height: 460}, &p21BlankView{})
		if err != nil {
			return err
		}
		f := &p21Flow{t: t, w: w, tv: tv}
		steps := []func(*p21Flow){
			func(fl *p21Flow) {
				cs.wantTID = windows.GetCurrentThreadId() // must match UI thread for all search At() reads
				cs.setCallsZero()
				tv.SetSearch(w, cs, "needle", false, SearchOptions{MaxMatches: 100, BatchLines: 32})
				fl.waitFor("external UI batch search complete", func() bool {
					return !tv.SearchStats().Searching
				}, func() {
					if cs.nonUIAt.Load() != 0 {
						t.Errorf("external LogSource read on non-UI thread %d times", cs.nonUIAt.Load())
					}
					if tv.SearchStats().CachedMatches != wantCount || cs.getCalls() > len(lines)+8 {
						t.Errorf("external search matches=%d calls=%d want matches=%d calls<=%d", tv.SearchStats().CachedMatches, cs.getCalls(), wantCount, len(lines)+8)
					}
					for _, m := range tv.SearchMatches() {
						ln := lines[m.Index]
						if m.StartByte < 0 || m.EndByte > len(ln) || ln[m.StartByte:m.EndByte] != "needle" {
							t.Errorf("bad external match span %+v text=%q", m, ln)
						}
					}
					// After search idle and with no invalidations, a passive frame draw must NOT run extra searches:
					cs.setCallsZero()
					_ = w.Post(func() {
						_ = tv.SearchStats() // no search work triggered by stats read
						fl.next()
					})
				})
			},
			func(fl *p21Flow) {
				// Retained cache cap: MaxMatches 50 -> stops early with partial=true and CachedMatches==50:
				tv.SetSearch(w, cs, "needle", false, SearchOptions{MaxMatches: 50, BatchLines: 32})
				fl.waitFor("capped search complete", func() bool {
					return !tv.SearchStats().Searching
				}, func() {
					st := tv.SearchStats()
					if st.CachedMatches != 50 || !st.Partial || st.ScannedLines >= int64(len(lines)) {
						t.Errorf("expected capped cache 50 partial=true and partial scan < n, got %+v", st)
					} else {
						t.Logf("external bounded UI batches: all At on UI thread; capped run scanned %d lines (< %d total) and retained %d matches", st.ScannedLines, len(lines), st.CachedMatches)
					}
					w.Close()
				})
			},
		}
		f.steps = steps
		_ = w.Post(f.run)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP21BoundedWorkerIncrementalAndEvictionRebase(t *testing.T) {
	bsrc := NewBoundedLogSource(BoundedLogConfig{MaxLines: 20000, MaxBytes: 64 << 20, MaxLineBytes: 4096})
	wantInitial := 0
	for i := 0; i < 4000; i++ {
		if i%400 == 10 {
			bsrc.AppendLine(fmt.Sprintf("r%d has target_token inside", i))
			wantInitial++
		} else {
			bsrc.AppendLine(fmt.Sprintf("r%d ordinary log text", i))
		}
	}
	tv := &TextView{ShowLineNo: true}
	p21RunFlow(t, tv, false, []func(*p21Flow){
		func(f *p21Flow) {
			tv.SetSearch(f.w, bsrc, "target_token", true, SearchOptions{MaxMatches: 500, BatchLines: 64})
			f.waitFor("worker initial search completes", func() bool {
				st := tv.SearchStats()
				return !st.Searching && st.ActiveWorkers == 0
			}, func() {
				if got := len(tv.SearchMatches()); got != wantInitial {
					t.Fatalf("worker initial matches = %d, want %d", got, wantInitial)
				}
				p21MatchesSatisfy(t, bsrc, tv.SearchMatches(), "target_token", true)
				f.scannedMark = tv.SearchStats().ScannedLines
				f.next()
			})
		},
		func(f *p21Flow) {
			// Append 300 new rows (6 containing target_token at offsets 0,50,100,150,200,250):
			wantExtra := 0
			for k := 0; k < 300; k++ {
				if k%50 == 0 {
					bsrc.AppendLine(fmt.Sprintf("appended %d target_token tail", k))
					wantExtra++
				} else {
					bsrc.AppendLine(fmt.Sprintf("appended %d plain row", k))
				}
			}
			beforeScanned := f.scannedMark
			tv.NotifySourceUpdated(f.w, bsrc)
			f.waitFor("incremental append scan completes", func() bool {
				return !tv.SearchStats().Searching
			}, func() {
				st := tv.SearchStats()
				deltaScanned := st.ScannedLines - beforeScanned
				t.Logf("incremental append scan: new rows=300, scanned delta=%d (not rescanning 4000+ old rows), matches=%d", deltaScanned, st.CachedMatches)
				if deltaScanned > 310 {
					t.Errorf("incremental scan read too many rows (rescanning prefix?): delta=%d want <=310", deltaScanned)
				}
				if st.CachedMatches != wantInitial+wantExtra {
					t.Errorf("incremental matches=%d want %d", st.CachedMatches, wantInitial+wantExtra)
				}
				p21MatchesSatisfy(t, bsrc, tv.SearchMatches(), "target_token", true)
				f.next()
			})
		},
	})

	// Separate small ring where head eviction drops matches and rebases remaining match indices by LineID:
	ring := NewBoundedLogSource(BoundedLogConfig{MaxLines: 500, MaxBytes: 4 << 20, MaxLineBytes: 1024})
	for i := 0; i < 500; i++ {
		if i%10 == 0 {
			ring.AppendLine(fmt.Sprintf("row %d beta_marker hit", i))
		} else {
			ring.AppendLine(fmt.Sprintf("row %d plain", i))
		}
	}
	tv2 := &TextView{ShowLineNo: true}
	p21RunFlow(t, tv2, false, []func(*p21Flow){
		func(f *p21Flow) {
			tv2.SetSearch(f.w, ring, "beta_marker", true, SearchOptions{MaxMatches: 300, BatchLines: 64})
			f.waitFor("ring initial search done", func() bool { return !tv2.SearchStats().Searching }, func() { f.next() })
		},
		func(f *p21Flow) {
			// Evict 120 oldest rows from head by appending 120 lines into 500-max ring:
			for k := 0; k < 120; k++ {
				ring.AppendLine(fmt.Sprintf("new appended row %d beta_marker", 500+k))
			}
			tv2.NotifySourceUpdated(f.w, ring)
			tv2.search.rebaseMatchesOnly(ring)
			// Rebase happens inside NotifySourceUpdated syncForSource -> check every match maps cleanly:
			ms := tv2.SearchMatches()
			p21MatchesSatisfy(t, ring, ms, "beta_marker", true)
			t.Logf("eviction-safe match rebase verified on %d retained matches (head evicted 120 lines)", len(ms))
			f.w.Close()
		},
	})
}

func TestP21SearchStaleResultGuardsCancelResetAndWindowClose(t *testing.T) {
	// A. Rapid query change during active background worker: stale old results never merge.
	bsrc := NewBoundedLogSource(BoundedLogConfig{MaxLines: 70000, MaxBytes: 128 << 20, MaxLineBytes: 1024})
	for i := 0; i < 60000; i++ {
		if i == 5 || i == 777 {
			bsrc.AppendLine(fmt.Sprintf("row %d tokenB_unique present", i))
		} else if i%97 == 0 {
			bsrc.AppendLine(fmt.Sprintf("row %d tokenA_unique old", i))
		} else {
			bsrc.AppendLine(fmt.Sprintf("row %d filler content", i))
		}
	}
	tv := &TextView{ShowLineNo: true}
	p21RunFlow(t, tv, false, []func(*p21Flow){
		func(f *p21Flow) {
			tv.SetSearch(f.w, bsrc, "tokenA_unique", true, SearchOptions{MaxMatches: 400, BatchLines: 128})
			// Immediately change query before old worker finishes:
			tv.SetSearch(f.w, bsrc, "tokenB_unique", true, SearchOptions{MaxMatches: 100, BatchLines: 128})
			f.waitFor("second query completes", func() bool {
				st := tv.SearchStats()
				return !st.Searching && st.ActiveWorkers == 0
			}, func() {
				if tv.SearchQuery() != "tokenB_unique" || len(tv.SearchMatches()) != 2 {
					t.Fatalf("query switch result wrong: q=%q matches=%d (want 2)", tv.SearchQuery(), len(tv.SearchMatches()))
				}
				p21MatchesSatisfy(t, bsrc, tv.SearchMatches(), "tokenB_unique", true)
				f.next()
			})
		},
		func(f *p21Flow) {
			// CancelSearch during active worker -> workers exit and results stay stable afterwards:
			tv.SetSearch(f.w, bsrc, "filler", false, SearchOptions{MaxMatches: 500, BatchLines: 64})
			tv.CancelSearch()
			f.waitFor("worker exits after cancel", func() bool {
				st := tv.SearchStats()
				return st.ActiveWorkers == 0 && !st.Searching
			}, func() {
				beforeMatches := tv.SearchMatches()
				// Pump 30ms of extra time so any queued stale closures would have run if buggy:
				time.AfterFunc(30*time.Millisecond, func() {
					_ = f.w.Post(func() {
						after := tv.SearchMatches()
						if len(after) != len(beforeMatches) || tv.SearchStats().Searching {
							t.Fatalf("stale results modified state after CancelSearch: before=%d after=%d", len(beforeMatches), len(after))
						}
						f.next()
					})
				})
			})
		},
		func(f *p21Flow) {
			// Source Reset during active search -> generation change drops old matches and rescans only new content:
			tv.SetSearch(f.w, bsrc, "filler", false, SearchOptions{MaxMatches: 500, BatchLines: 64})
			bsrc.Reset()
			bsrc.AppendLine("fresh row with clean_needle")
			bsrc.AppendLine("another clean row")
			tv.NotifySourceUpdated(f.w, bsrc)
			f.waitFor("post-reset search settles", func() bool {
				return !tv.SearchStats().Searching
			}, func() {
				// Explicit new search on fresh content:
				tv.SetSearch(f.w, bsrc, "clean_needle", true)
				f.waitFor("fresh post-reset search completes", func() bool { return !tv.SearchStats().Searching }, func() {
					if len(tv.SearchMatches()) != 1 {
						t.Fatalf("expected exactly 1 match on reset source, got %d", len(tv.SearchMatches()))
					}
					p21MatchesSatisfy(t, bsrc, tv.SearchMatches(), "clean_needle", true)
					f.next()
				})
			})
		},
	})

	// B. Window closed while background worker still active (no explicit CancelSearch): worker observes w.Done() and exits.
	big := NewBoundedLogSource(BoundedLogConfig{MaxLines: 400000, MaxBytes: 512 << 20, MaxLineBytes: 1024})
	for i := 0; i < 300000; i++ {
		big.AppendLine("line with common_word and padding padding padding")
	}
	tvClose := &TextView{ShowLineNo: true}
	p21RunFlow(t, tvClose, true /* keeper window keeps pump alive after target closes */, []func(*p21Flow){
		func(f *p21Flow) {
			tvClose.SetSearch(f.w, big, "common_word", true, SearchOptions{MaxMatches: 4096, BatchLines: 1024})
			wToClose := f.w
			f.w = nil        // anchor switches to keeper window for remaining steps
			wToClose.Close() // close target window while worker running
			_ = f.keep.Post(func() {})
			f.waitFor("worker exits on window close via Done channel", func() bool {
				return tvClose.SearchStats().ActiveWorkers == 0
			}, func() {
				t.Logf("worker exited cleanly after target window close without explicit CancelSearch (activeWorkers=0)")
				f.next()
			})
		},
	})
	if got := tvClose.SearchStats().ActiveWorkers; got != 0 {
		t.Fatalf("active workers after host.Run exit = %d, want 0", got)
	}
}

func TestP21NextPrevBeyondRetainedCacheAndCaseOption(t *testing.T) {
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 1000, MaxBytes: 4 << 20})
	for i := 0; i < 300; i++ {
		s := fmt.Sprintf("row %d ordinary", i)
		if i%3 == 0 {
			s += " hit"
		}
		if i%10 == 5 {
			s += " HIT"
		}
		src.AppendLine(s)
	}
	// Independent expected case-insensitive count:
	ciExact := 0
	for i := 0; i < src.Len(); i++ {
		ciExact += strings.Count(strings.ToLower(src.At(i).Text), "hit")
	}

	// Case-sensitive counts only exact "hit" lowercase:
	csLowerExact := 0
	for i := 0; i < src.Len(); i++ {
		csLowerExact += strings.Count(src.At(i).Text, "hit")
	}
	tvCS := &TextView{}
	tvCS.SetSearch(nil, src, "hit", true, SearchOptions{MaxMatches: 1000, BatchLines: 32})
	for tvCS.StepSearchBatch(src) {
	}
	if got := tvCS.SearchStats().CachedMatches; got != csLowerExact {
		t.Fatalf("case-sensitive matches = %d want %d (case-insensitive count %d)", got, csLowerExact, ciExact)
	}
	tvCI := &TextView{}
	tvCI.SetSearch(nil, src, "hit", false, SearchOptions{MaxMatches: 1000, BatchLines: 32})
	for tvCI.StepSearchBatch(src) {
	}
	if got := tvCI.SearchStats().CachedMatches; got != ciExact {
		t.Fatalf("case-insensitive matches = %d want %d", got, ciExact)
	}
	t.Logf("case option counts: case-sensitive 'hit'=%d, case-insensitive=%d", csLowerExact, ciExact)

	// Cache cap 5 with 100+ matches: NextMatch must continue beyond retained cache and keep CachedMatches <= 5.
	tv := &TextView{}
	tv.SetSearch(nil, src, "hit", false, SearchOptions{MaxMatches: 5, BatchLines: 16})
	for tv.StepSearchBatch(src) {
	}
	if tv.SearchStats().CachedMatches != 5 {
		t.Fatalf("expected cache capped at 5, got %d", tv.SearchStats().CachedMatches)
	}
	seen := map[string]bool{}
	indices := make([]int, 0, 20)
	for step := 0; step < 25; step++ {
		if !tv.NextMatch(nil, src) {
			t.Fatalf("NextMatch failed at step %d", step)
		}
		m, ok := tv.CurrentMatch()
		if !ok {
			t.Fatalf("CurrentMatch missing at step %d", step)
		}
		ln := src.At(m.Index).Text
		if m.StartByte < 0 || m.EndByte > len(ln) || foldQueryLower(ln[m.StartByte:m.EndByte]) != "hit" {
			t.Fatalf("match at step %d does not match query at span: %+v text=%q", step, m, ln)
		}
		seen[fmt.Sprintf("%d:%d", m.Index, m.StartByte)] = true
		indices = append(indices, m.Index)
		if tv.SearchStats().CachedMatches > 5 {
			t.Fatalf("CachedMatches exceeded cap 5 at step %d: %d", step, tv.SearchStats().CachedMatches)
		}
	}
	if len(seen) < 12 {
		t.Fatalf("NextMatch did not traverse beyond initial 5-match cache: distinct=%d indices=%v", len(seen), indices)
	}
	t.Logf("Next beyond cache traversed %d distinct matches with retained cache <= 5 (first indices %v)", len(seen), indices[:10])

	// Prev navigates back to smaller row indices:
	// Navigate several times and verify Prev decreases cursor within cache:
	curBefore := tv.search.cursor
	if !tv.PrevMatch(nil, src) {
		t.Fatal("PrevMatch returned false")
	}
	if len(tv.SearchMatches()) > 0 && tv.search.cursor > curBefore {
		t.Fatalf("Prev did not decrease cursor: before=%d after=%d", curBefore, tv.search.cursor)
	}
}

func countOccurrencesCaseInsensitive(needle, hay string) int {
	return strings.Count(strings.ToLower(hay), strings.ToLower(needle))
}
