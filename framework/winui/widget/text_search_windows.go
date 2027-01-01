package widget

import (
	"context"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// LineMatch is one literal match location. StartByte and EndByte are byte offsets
// into the ORIGINAL UTF-8 line text [StartByte, EndByte) (never folded offsets, so
// slicing line[StartByte:EndByte] always lands on UTF-8 rune boundaries even when
// case folding changes byte length). Index is the row index when recorded and
// LineID is the source's stable monotonic line ID when available (0 otherwise).
type LineMatch struct {
	Index     int
	LineID    uint64
	StartByte int
	EndByte   int
}

// SearchOptions configures literal search limits on TextView.
type SearchOptions struct {
	// MatchCase true means case-sensitive; false folds with unicode.ToLower.
	MatchCase bool
	// MaxMatches caps retained matches in memory (default 4096). Navigation can
	// still move beyond retained matches by scanning further batches on demand.
	MaxMatches int
	// BatchLines caps lines scanned per async batch or synchronous nav step
	// (default 128). External LogSource is always read in these bounded batches
	// on the UI thread.
	BatchLines int
}

func normalizeSearchOptions(opt SearchOptions) SearchOptions {
	if opt.MaxMatches <= 0 {
		opt.MaxMatches = 4096
	}
	if opt.BatchLines <= 0 {
		opt.BatchLines = 128
	}
	return opt
}

func isASCIIBytes(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func asciiLowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

func foldQueryLower(query string) string {
	return strings.Map(unicode.ToLower, query)
}

func alignRuneDown(s string, off int) int {
	if off <= 0 {
		return 0
	}
	if off >= len(s) {
		return len(s)
	}
	for off > 0 && !utf8.RuneStart(s[off]) {
		off--
	}
	return off
}

func alignRuneUp(s string, off int) int {
	if off <= 0 {
		return 0
	}
	if off >= len(s) {
		return len(s)
	}
	for off < len(s) && !utf8.RuneStart(s[off]) {
		off++
	}
	return off
}

// Retain only the last non-overlapping span while backfilling a bounded
// match cache. Scanning forward preserves the same UTF-8 offsets as Next.
const lastSpanOnly = -1

func appendSearchSpan(out [][2]int, limit, start, end int) [][2]int {
	if limit == lastSpanOnly {
		out = out[:0]
	}
	return append(out, [2]int{start, end})
}

// lineSearchSpans finds non-overlapping literal matches in line starting at
// byte offset fromByte. Returns up to maxCount spans (maxCount <= 0 means no
// count limit within line), nextByte to resume from (end of last returned span),
// and exhausted=true when no more matches exist in line. Spans are appended to
// out (pass out[:0] to reuse) and always use original UTF-8 byte coordinates.
func lineSearchSpans(line, query, foldedQuery string, matchCase bool, fromByte, maxCount int, out [][2]int) (spans [][2]int, nextByte int, exhausted bool) {
	if query == "" || fromByte >= len(line) {
		return out, len(line), true
	}
	if fromByte < 0 {
		fromByte = 0
	}
	// Case-sensitive literal search: stdlib Index gives exact byte offsets, zero alloc.
	if matchCase {
		pos := fromByte
		for pos <= len(line)-len(query) {
			i := strings.Index(line[pos:], query)
			if i < 0 {
				return out, len(line), true
			}
			start := pos + i
			out = appendSearchSpan(out, maxCount, start, start+len(query))
			pos = start + len(query) // non-overlapping
			if maxCount > 0 && len(out) >= maxCount {
				if pos <= len(line)-len(query) {
					return out, pos, false
				}
				return out, pos, true
			}
		}
		return out, len(line), true
	}

	// ASCII case-insensitive fast path: zero allocations, direct original byte offsets.
	if isASCIIBytes(query) && isASCIIBytes(line) {
		qLen := len(query)
		if qLen == 0 {
			return out, len(line), true
		}
		first := asciiLowerByte(query[0])
		pos := fromByte
		limit := len(line) - qLen
		for pos <= limit {
			if asciiLowerByte(line[pos]) == first {
				ok := true
				for k := 1; k < qLen; k++ {
					if asciiLowerByte(line[pos+k]) != asciiLowerByte(query[k]) {
						ok = false
						break
					}
				}
				if ok {
					out = appendSearchSpan(out, maxCount, pos, pos+qLen)
					pos += qLen
					if maxCount > 0 && len(out) >= maxCount {
						if pos <= limit {
							return out, pos, false
						}
						return out, pos, true
					}
					continue
				}
			}
			pos++
		}
		return out, len(line), true
	}

	// General Unicode case-insensitive: scan bounded windows so even a 1 MiB line
	// never builds a full-line folded string. Overlap covers worst-case original
	// byte span of a folded match plus rune boundary alignment slack.
	if foldedQuery == "" {
		return out, len(line), true
	}
	const segTarget = 32 * 1024
	overlap := len(foldedQuery)*4 + 64
	step := segTarget - overlap
	if step < 1024 {
		step = 1024
	}

	segStart := alignRuneDown(line, fromByte)
	for segStart < len(line) {
		segEnd := min(len(line), segStart+step)
		segEnd = alignRuneDown(line, segEnd)
		if segEnd <= segStart {
			segEnd = min(len(line), segStart+4)
		}
		winEnd := alignRuneUp(line, min(len(line), segEnd+overlap))
		w := line[segStart:winEnd]

		// Build folded runes with exact rune-parallel byte offsets (O(len(w)) bounded memory).
		var lowB []byte
		origOff := make([]int, 0, len(w)+1)
		foldOff := make([]int, 0, len(w)+1)
		for off := 0; off < len(w); {
			r, sz := utf8.DecodeRuneInString(w[off:])
			if sz <= 0 {
				sz = 1
			}
			origOff = append(origOff, off)
			foldOff = append(foldOff, len(lowB))
			lowB = utf8.AppendRune(lowB, unicode.ToLower(r))
			off += sz
		}
		origOff = append(origOff, len(w))
		foldOff = append(foldOff, len(lowB))
		low := string(lowB)

		// Scan whole bounded window and emit matches starting in this segment
		// [max(fromByte,segStart), segEnd) so adjacent segments never duplicate.
		pos := 0
		for pos <= len(low)-len(foldedQuery) {
			i := strings.Index(low[pos:], foldedQuery)
			if i < 0 {
				break
			}
			fa := pos + i
			fb := fa + len(foldedQuery)
			riA := sort.Search(len(foldOff), func(k int) bool { return foldOff[k] >= fa })
			riB := sort.Search(len(foldOff), func(k int) bool { return foldOff[k] >= fb })
			if riA >= len(origOff) || riB >= len(origOff) || foldOff[riA] != fa || foldOff[riB] != fb {
				// Partial-rune edge (should not occur for valid UTF-8 query): skip safely.
				pos = fa + 1
				continue
			}
			os := segStart + origOff[riA]
			oe := segStart + origOff[riB]
			if os >= fromByte && os >= segStart && (os < segEnd || segEnd == len(line)) {
				out = appendSearchSpan(out, maxCount, os, oe)
				fromByte = oe
				if maxCount > 0 && len(out) >= maxCount {
					return out, oe, false
				}
			}
			pos = fb // non-overlapping in folded text
		}
		if segEnd == len(line) {
			break
		}
		segStart = max(segEnd, fromByte)
	}
	return out, len(line), true
}

type batchOutcome struct {
	matches     []LineMatch // fresh owned slice
	nextRow     int         // row index to resume from
	nextByte    int         // byte offset inside nextRow (0 = fresh row)
	linesRead   int         // exact number of getLine(row) calls made
	bytesRead   int64       // source bytes actually scanned by line chunking in this batch
	lastReadRow int         // last row index read (-1 if none)
	lastReadID  uint64      // line ID of lastReadRow (0 if none)
	cacheFull   bool        // stopped early due to maxNewMatches cap
	canceled    bool        // ctx canceled before completion
}

// runSearchBatch scans count rows starting at startRow (byte startByte inside
// startRow) using getLine(row) -> (text, lineID). getLine is the ONLY source
// access: UI-thread callers read at most count rows of LogSource on UI thread;
// worker callers capture owned immutable []string/[]uint64 slices and never
// touch mutable sources or UI objects. Returned matches slice is fresh owned
// and has at most maxNewMatches entries (when maxNewMatches > 0); per-line span
// slices are bounded to <= 128 entries so huge lines never allocate giant spans.
func runSearchBatch(ctx context.Context, getLine func(row int) (string, uint64), startRow, startByte, count int, query, foldedQuery string, matchCase bool, maxNewMatches int, spanPool [][2]int) batchOutcome {
	return runSearchBatchBudget(ctx, getLine, startRow, startByte, count, query, foldedQuery, matchCase, maxNewMatches, defaultSearchBatchBytes, spanPool)
}

func runSearchBatchBudget(ctx context.Context, getLine func(row int) (string, uint64), startRow, startByte, count int, query, foldedQuery string, matchCase bool, maxNewMatches, byteBudget int, spanPool [][2]int) batchOutcome {
	res := batchOutcome{nextRow: startRow, nextByte: startByte, lastReadRow: -1}
	if count <= 0 || query == "" {
		res.canceled = ctx != nil && ctx.Err() != nil
		return res
	}
	if spanPool == nil || cap(spanPool) > 256 {
		spanPool = make([][2]int, 0, 32)
	} else {
		spanPool = spanPool[:0]
	}
	if byteBudget <= 0 {
		byteBudget = defaultSearchBatchBytes
	}
	// Reuse one local span buffer per batch (<= 128 entries, never retained).
	spans := make([][2]int, 0, 32)
	for i := 0; i < count; i++ {
		if ctx != nil && ctx.Err() != nil {
			res.nextRow = startRow + i
			res.nextByte = 0
			res.canceled = true
			return res
		}
		row := startRow + i
		if searchTurnFull(int(res.bytesRead), byteBudget, query, foldedQuery, matchCase) {
			res.nextRow = row
			res.nextByte = 0
			return res
		}
		text, lid := getLine(row)
		res.linesRead++
		res.lastReadRow = row
		res.lastReadID = lid

		from := 0
		if i == 0 && startByte > 0 {
			from = min(startByte, len(text))
		}
		budget := 128
		if maxNewMatches > 0 {
			room := maxNewMatches - len(res.matches)
			if room <= 0 {
				res.cacheFull = true
				res.nextRow = row
				res.nextByte = from
				return res
			}
			if room < budget {
				budget = room
			}
		}
		spans = spans[:0]
		remaining := byteBudget - int(res.bytesRead)
		if remaining < 1 {
			remaining = 1
		}
		var lineExhausted bool
		var used int
		var nextByte int
		spans, nextByte, lineExhausted, used = lineSearchSpansBudget(text, query, foldedQuery, matchCase, from, budget, remaining, spans)
		res.bytesRead += int64(used)
		for _, sp := range spans {
			res.matches = append(res.matches, LineMatch{Index: row, LineID: lid, StartByte: sp[0], EndByte: sp[1]})
		}
		if maxNewMatches > 0 && len(res.matches) >= maxNewMatches {
			if lineExhausted {
				res.nextRow = row + 1
				res.nextByte = 0
			} else {
				res.nextRow = row
				if nextByte > 0 {
					res.nextByte = nextByte
				} else if len(spans) > 0 {
					res.nextByte = spans[len(spans)-1][1]
				} else {
					res.nextByte = from
				}
			}
			res.cacheFull = true
			return res
		}
		if !lineExhausted {
			// Byte or span budget exhausted inside this line -> continue inside the line next batch.
			res.nextRow = row
			if nextByte > 0 {
				res.nextByte = nextByte
			} else if len(spans) > 0 {
				res.nextByte = spans[len(spans)-1][1]
			} else {
				res.nextByte = from
			}
			return res
		}
	}
	res.nextRow = startRow + count
	res.nextByte = 0
	return res
}
