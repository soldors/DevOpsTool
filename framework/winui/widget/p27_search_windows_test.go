package widget

import (
	"strings"
	"testing"
	"unicode/utf8"
)

const p27Token = "NEEDLE27"

func p27FillerUnit(kind string) string {
	switch kind {
	case "json":
		return `{"msg":"log value","n":123}, `
	case "xml":
		return `<log><msg>log value</msg></log> `
	case "sql":
		return `SELECT 'log value' FROM logs WHERE ok=1; `
	default:
		return "中文日志 普通内容 记录 "
	}
}

func p27FillerLine(kind string, size int) string {
	unit := p27FillerUnit(kind)
	raw := strings.Repeat(unit, size/len(unit)+1)
	if len(raw) > size {
		raw = raw[:size]
	}
	if kind == "chinese" {
		for len(raw) > 0 && !utf8.ValidString(raw) {
			raw = raw[:len(raw)-1]
		}
	}
	return raw
}

func p27InsertToken(line, token string, off int) (string, int) {
	b := []byte(line)
	if len(token) > len(b) {
		return line, -1
	}
	off = max(0, min(off, len(b)-len(token)))
	for off > 0 && !utf8.RuneStart(b[off]) {
		off--
	}
	copy(b[off:], token)
	for end := off + len(token); end < len(b) && !utf8.RuneStart(b[end]); end++ {
		b[end] = ' ' // terminate a replaced multi-byte rune cleanly
	}
	return string(b), off
}

func TestP27ChunkedLineFixtures(t *testing.T) {
	sizes := []int{1 << 20, 8 << 20, 32 << 20}
	kinds := []string{"json", "xml", "sql", "chinese"}
	for _, kind := range kinds {
		for _, size := range sizes {
			base := p27FillerLine(kind, size)
			if len(base) < size-4 {
				t.Fatalf("%s fixture too short: %d < %d", kind, len(base), size)
			}
			// Sparse hits at the beginning, around the default 64 KiB window
			// boundaries and at the very end; the inserted token is unique.
			offsets := []int{0, 65533, 1 << 20, len(base) - len(p27Token)}
			line := base
			want := []int{}
			for _, off := range offsets {
				if off < 0 || off >= len(line) {
					continue
				}
				next, at := p27InsertToken(line, p27Token, off)
				if at < 0 {
					continue
				}
				line = next
				if !containsInt(want, at) {
					want = append(want, at)
				}
			}
			for _, matchCase := range []bool{true, false} {
				query := p27Token
				if !matchCase {
					query = strings.ToLower(p27Token)
				}
				spans := p27CollectSpansBudget(t, line, query, matchCase, defaultSearchBatchBytes, 0)
				if len(spans) != len(want) {
					t.Fatalf("%s/%d case=%v spans=%v want offsets=%v", kind, size, matchCase, spans, want)
				}
				for i, sp := range spans {
					if sp[0] != want[i] || line[sp[0]:sp[1]] != p27Token {
						t.Fatalf("%s/%d case=%v span=%v want=%d slice=%q", kind, size, matchCase, sp, want[i], line[sp[0]:sp[1]])
					}
				}
			}
		}
	}
}

func containsInt(xs []int, v int) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func p27CollectSpansBudget(t *testing.T, line, query string, matchCase bool, budget, maxCount int) [][2]int {
	t.Helper()
	folded := foldQueryLower(query)
	var out [][2]int
	from := 0
	const maxIterations = 1 << 20
	for iter := 0; iter < maxIterations; iter++ {
		var part [][2]int
		var next int
		var exhausted bool
		var used int
		part, next, exhausted, used = lineSearchSpansBudget(line, query, folded, matchCase, from, maxCount, budget, nil)
		if budget >= 256 && used > budget+utf8.UTFMax {
			t.Fatalf("single chunk scanned %d bytes over budget %d (line kind len=%d)", used, budget, len(line))
		}
		out = append(out, part...)
		if exhausted {
			return out
		}
		if next <= from {
			t.Fatalf("no forward progress: from=%d next=%d used=%d", from, next, used)
		}
		from = next
	}
	t.Fatal("chunk scan did not finish")
	return nil
}

func TestP27ChunkBoundaryCrossMatchesNonOverlapAndCaseFold(t *testing.T) {
	// Cross a window boundary from both ASCII and UTF-8 fillers.
	for _, kind := range []string{"ascii", "chinese"} {
		unit := "a"
		if kind == "chinese" {
			unit = "中文日志内容"
		}
		line := strings.Repeat(unit, 20000)
		var at int
		line, at = p27InsertToken(line, p27Token, 1021)
		if at < 0 || !utf8.ValidString(line) {
			t.Fatalf("%s fixture invalid", kind)
		}
		for _, budget := range []int{64, 256, 1024, 4096} {
			for _, caseSensitive := range []bool{true, false} {
				q := p27Token
				if !caseSensitive {
					q = "needle27"
				}
				spans := p27CollectSpansBudget(t, line, q, caseSensitive, budget, 0)
				found := false
				for _, sp := range spans {
					if sp[0] == at && sp[1] == at+len(p27Token) && line[sp[0]:sp[1]] == p27Token {
						found = true
					}
				}
				if !found {
					t.Fatalf("%s budget=%d case=%v missed cross-boundary token at %d: %v", kind, budget, caseSensitive, at, spans)
				}
			}
		}
	}

	// Existing Unicode case-folding edge cases must produce identical original
	// byte spans when scanned with tiny, chunked budgets.
	cases := []struct {
		text, query string
		matchCase   bool
	}{
		{"xȺ中文Ⱥy", "ⱥ", false},
		{"aİbİc", "i", false},
		{"aİbİc", "İ", false},
		{"kKK", "k", false},
		{"Error ERROR error", "error", true},
		{"Error ERROR error", "error", false},
		{"中文😀Emoji测试", "😀", true},
		{"aaaa", "aa", true},
	}
	for _, tc := range cases {
		want, _, _ := lineSearchSpans(tc.text, tc.query, foldQueryLower(tc.query), tc.matchCase, 0, 0, nil)
		for _, budget := range []int{2, 4, 8, 16, 64} {
			got := p27CollectSpansBudget(t, tc.text, tc.query, tc.matchCase, budget, 0)
			if len(got) != len(want) {
				t.Fatalf("case %q/%q budget=%d got=%v want=%v", tc.text, tc.query, budget, got, want)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("case %q/%q budget=%d got=%v want=%v", tc.text, tc.query, budget, got, want)
				}
			}
		}
	}

	// Dense non-overlapping matches on a huge single line: the first window
	// returns only maxCount spans and a precise continuation cursor.
	dense := strings.Repeat("ab", (1<<20)/2)
	for _, maxCount := range []int{1, 2, 100} {
		spans, next, exhausted, used := lineSearchSpansBudget(dense, "ab", "ab", true, 0, maxCount, 4096, nil)
		if len(spans) != maxCount || exhausted || next != maxCount*2 || used != 4096 {
			t.Fatalf("dense max=%d spans=%d next=%d exhausted=%v used=%d", maxCount, len(spans), next, exhausted, used)
		}
		for i, sp := range spans {
			if sp != [2]int{i * 2, i*2 + 2} {
				t.Fatalf("dense non-overlap span %d = %v", i, sp)
			}
		}
	}
}

func TestP27SearchBudgetLongLineEmptyLinesCapsAndNavigation(t *testing.T) {
	// 15,000 empty lines followed by one multi-MiB line. Every StepSearchBatch
	// turn must stay within the byte budget, and no CachedMatches partial result
	// may be reported as a global total.
	src := NewBoundedLogSource(BoundedLogConfig{MaxLines: 20000, MaxBytes: 24 << 20, MaxLineBytes: 12 << 20})
	for range 15000 {
		src.AppendLine("")
	}
	base := p27FillerLine("sql", 4<<20)
	line, at := p27InsertToken(base, p27Token, len(base)-64)
	src.AppendLine(line)
	tv := &TextView{}
	tv.SetSearch(nil, src, p27Token, true, SearchOptions{MaxMatches: 8, BatchLines: 64})
	steps := 0
	for tv.StepSearchBatch(src) {
		steps++
		if steps > 100000 {
			t.Fatal("search did not terminate")
		}
	}
	st := tv.SearchStats()
	ws := tv.search.workStats()
	if steps < 2 || ws.Runs < 2 || ws.MaxBytes <= 0 || ws.MaxBytes > defaultSearchBatchBytes {
		t.Fatalf("long line was not chunked: steps=%d work=%+v stats=%+v", steps, ws, st)
	}
	if st.CachedMatches != 1 || st.Searching || st.Partial {
		t.Fatalf("single sparse hit stats=%+v", st)
	}
	tv.NextMatch(nil, src)
	m, ok := tv.CurrentMatch()
	if !ok || m.Index != 15000 || m.StartByte != at || m.EndByte != at+len(p27Token) {
		t.Fatalf("match=%+v ok=%v want row=15000 byte=%d", m, ok, at)
	}
	lineNo, col, ok := tv.CurrentMatchPosition(src)
	wantCol := utf8.RuneCountInString(line[:at]) + 1
	if !ok || lineNo != 15001 || col != wantCol {
		t.Fatalf("match position=%d:%d ok=%v want 15001:%d", lineNo, col, ok, wantCol)
	}
	if !tv.JumpToLine(15001) || tv.Offset != 15000 || tv.Follow {
		t.Fatalf("JumpToLine(15001) offset=%d follow=%v", tv.Offset, tv.Follow)
	}
	before := tv.Offset
	if tv.JumpToLine(0) || tv.JumpToLine(15002) || tv.Offset != before {
		t.Fatal("invalid JumpToLine changed original position")
	}
	if _, _, ok := tv.CurrentMatchPosition(NewBoundedLogSource(BoundedLogConfig{})); ok {
		t.Fatal("match position resolved against unrelated source")
	}

	// Dense hits with MaxMatches 1/2/1024 on a single 1 MiB line stop at the
	// cap and keep searching partial.
	dense := strings.Repeat("ab", (1<<20)/2)
	dsrc := NewBoundedLogSource(BoundedLogConfig{MaxLines: 4, MaxBytes: 2 << 20, MaxLineBytes: 2 << 20})
	dsrc.AppendLine(dense)
	for _, capN := range []int{1, 2, 1024} {
		v := &TextView{}
		v.SetSearch(nil, dsrc, "ab", true, SearchOptions{MaxMatches: capN, BatchLines: 4})
		for n := 0; v.StepSearchBatch(dsrc); n++ {
			if n > 100000 {
				t.Fatalf("cap=%d dense search did not stop", capN)
			}
		}
		s := v.SearchStats()
		if s.CachedMatches != capN || !s.Partial || s.Searching {
			t.Fatalf("cap=%d dense stats=%+v", capN, s)
		}
		if ws := v.search.workStats(); ws.MaxBytes > defaultSearchBatchBytes {
			t.Fatalf("cap=%d max batch bytes=%d > %d", capN, ws.MaxBytes, defaultSearchBatchBytes)
		}
	}

	// Reverse navigation over the huge sparse line must not wrap early and
	// must find the preceding/next real document boundaries only.
	longBase := p27FillerLine("json", 2<<20)
	longLine := longBase
	var offStart, offMid, offEnd int
	longLine, offStart = p27InsertToken(longLine, p27Token, 16)
	longLine, offMid = p27InsertToken(longLine, p27Token, 1<<20)
	longLine, offEnd = p27InsertToken(longLine, p27Token, len(longLine)-32)
	nsrc := NewBoundedLogSource(BoundedLogConfig{MaxLines: 4, MaxBytes: 4 << 20, MaxLineBytes: 4 << 20})
	nsrc.AppendLine(longLine)
	nav := &TextView{}
	nav.search.batchBytes = 4096 // make large-line navigation visibly multi-turn
	nav.SetSearch(nil, nsrc, p27Token, true, SearchOptions{MaxMatches: 1, BatchLines: 4})
	for nav.StepSearchBatch(nsrc) {
	}
	nav.NextMatch(nil, nsrc)
	if m, ok := nav.CurrentMatch(); !ok || m.StartByte != offStart {
		t.Fatalf("initial long-line match=%+v ok=%v want start=%d", m, ok, offStart)
	}
	drive := func(next bool) (int, int) {
		t.Helper()
		if next {
			nav.NextMatch(nil, nsrc)
		} else {
			nav.PrevMatch(nil, nsrc)
		}
		turns := 0
		for nav.SearchStats().Searching {
			if !nav.StepSearchBatch(nsrc) && !nav.SearchStats().Searching {
				break
			}
			turns++
			if turns > 100000 {
				t.Fatal("long line navigation did not terminate")
			}
		}
		m, ok := nav.CurrentMatch()
		if !ok {
			t.Fatal("navigation lost current match")
		}
		if ws := nav.search.workStats(); ws.MaxBytes > 4096+utf8.UTFMax {
			t.Fatalf("navigation batch bytes=%d > budget+overlap", ws.MaxBytes)
		}
		return m.StartByte, m.EndByte
	}
	if s, _ := drive(true); s != offMid {
		t.Fatalf("next after first = %d want mid %d", s, offMid)
	}
	if s, _ := drive(true); s != offEnd {
		t.Fatalf("next after mid = %d want end %d", s, offEnd)
	}
	if s, _ := drive(false); s != offMid {
		t.Fatalf("prev after end = %d want mid %d", s, offMid)
	}
	if s, _ := drive(false); s != offStart {
		t.Fatalf("prev after mid = %d want start %d", s, offStart)
	}
	if s, _ := drive(false); s != offEnd {
		t.Fatalf("prev from document start should wrap to end %d, got %d", offEnd, s)
	}
}
