package widget

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// A single UI/worker search turn scans at most this many source bytes in a
// single line. Normal short lines take the original whole-line fast path; a
// multi-megabyte line is resumed through scanByte so it can never monopolize
// the message thread.
const defaultSearchBatchBytes = 64 << 10

func searchOverlapBytes(query, foldedQuery string, matchCase, asciiCI bool) int {
	if matchCase || asciiCI {
		return max(1, len(query))
	}
	// One folded byte can come from at most a 4-byte UTF-8 rune; add UTFMax for
	// conservative rune-boundary slack.
	return max(1, len(foldedQuery)*4+utf8.UTFMax)
}

// Leave the next row for a fresh turn if a complete overlap would exceed
// what is left of this turn. A fresh turn must always make progress.
func searchTurnFull(used, budget int, query, folded string, matchCase bool) bool {
	return used > 0 && budget-used <= searchOverlapBytes(query, folded, matchCase, false)
}

// lineSearchSpansBudget is the byte-budgeted counterpart of lineSearchSpans.
// It finds non-overlapping literal matches in line at original UTF-8 byte
// offsets, scanning at most byteBudget source bytes of line per call. A line
// larger than the budget resumes from nextByte. A match that starts near the
// end of one window is found by the overlapping next window; no duplicate or
// dropped match may occur across windows.
//
// maxCount semantics match lineSearchSpans, plus lastSpanOnly (-1): retain only
// the last match in the window (used by reverse navigation).
func lineSearchSpansBudget(line, query, foldedQuery string, matchCase bool, fromByte, maxCount, byteBudget int, out [][2]int) (spans [][2]int, nextByte int, exhausted bool, bytesUsed int) {
	if query == "" || fromByte >= len(line) {
		return out, len(line), true, 0
	}
	if fromByte < 0 {
		fromByte = 0
	}
	if byteBudget <= 0 {
		byteBudget = len(line) - fromByte
	}
	// Never classify the entire line for every chunk. Even the final window
	// must not rescan its prefix when deciding whether to fold ASCII.
	overlap := searchOverlapBytes(query, foldedQuery, matchCase, false)
	winLen := byteBudget
	if winLen <= overlap {
		// A tiny caller budget still needs one byte of forward progress past the
		// overlap. The reported bytesUsed reflects the actual window scanned.
		winLen = overlap + 1
	}
	start := fromByte
	if !utf8.RuneStart(line[start]) {
		start = alignRuneDown(line, start)
	}
	winEnd := start + min(len(line)-start, winLen)
	if winEnd < len(line) {
		winEnd = alignRuneDown(line, winEnd)
	}
	if winEnd <= start {
		// At least one whole rune must be scanned for forward progress.
		_, sz := utf8.DecodeRuneInString(line[start:])
		if sz <= 0 {
			sz = 1
		}
		winEnd = min(len(line), start+sz)
	}
	window := line[start:winEnd]
	asciiCI := !matchCase && isASCIIBytes(query) && isASCIIBytes(window)
	if asciiCI {
		overlap = searchOverlapBytes(query, foldedQuery, false, true)
	}
	lastEnd := fromByte
	stopped := false
	limitLast := maxCount == lastSpanOnly
	emit := func(winStart, winEndMatch int) bool {
		os, oe := start+winStart, start+winEndMatch
		if os < fromByte || os < start || os >= winEnd || oe > winEnd {
			return false
		}
		if limitLast {
			out = appendSearchSpan(out, lastSpanOnly, os, oe)
			lastEnd = oe
			return false
		}
		if maxCount > 0 && os < lastEnd {
			return false
		}
		out = appendSearchSpan(out, maxCount, os, oe)
		lastEnd = oe
		if maxCount > 0 && len(out) >= maxCount {
			stopped = true
			return true
		}
		return false
	}

	switch {
	case matchCase:
		pos := 0
		for pos <= len(window)-len(query) {
			i := strings.Index(window[pos:], query)
			if i < 0 {
				break
			}
			ms := pos + i
			me := ms + len(query)
			if emit(ms, me) {
				stopped = true
				break
			}
			pos = me
		}
	case asciiCI:
		qLen := len(query)
		pos := 0
		for pos <= len(window)-qLen {
			ok := true
			for k := 0; k < qLen; k++ {
				if asciiLowerByte(window[pos+k]) != asciiLowerByte(query[k]) {
					ok = false
					break
				}
			}
			if ok {
				if emit(pos, pos+qLen) {
					stopped = true
					break
				}
				pos += qLen
				continue
			}
			pos++
		}
	default:
		if foldedQuery != "" {
			// Build only the folded window (bounded by byteBudget), then map
			// folded match positions back to original bytes in one streaming
			// rune pass; no per-window full-line offset arrays are retained.
			low := make([]byte, 0, len(window))
			for off := 0; off < len(window); {
				r, sz := utf8.DecodeRuneInString(window[off:])
				if sz <= 0 {
					sz = 1
				}
				low = utf8.AppendRune(low, unicode.ToLower(r))
				off += sz
			}
			lowStr := string(low)
			origPos, foldPos := 0, 0
			advance := func(target int) (int, bool) {
				for foldPos < target {
					if origPos >= len(window) {
						return 0, false
					}
					r, sz := utf8.DecodeRuneInString(window[origPos:])
					if sz <= 0 {
						sz = 1
					}
					n := utf8.RuneLen(unicode.ToLower(r))
					if n < 0 || foldPos+n > target {
						return 0, false
					}
					origPos += sz
					foldPos += n
				}
				if foldPos != target {
					return 0, false
				}
				return origPos, true
			}
			searchPos := 0
			for searchPos <= len(lowStr)-len(foldedQuery) {
				i := strings.Index(lowStr[searchPos:], foldedQuery)
				if i < 0 {
					break
				}
				fa := searchPos + i
				fb := fa + len(foldedQuery)
				oa, okA := advance(fa)
				ob, okB := advance(fb)
				if okA && okB {
					if emit(oa, ob) {
						stopped = true
						break
					}
				}
				searchPos = fb
			}
		}
	}

	used := len(window)
	if winEnd >= len(line) {
		if stopped {
			return out, max(lastEnd, fromByte), false, used
		}
		return out, len(line), true, used
	}
	if stopped {
		return out, max(lastEnd, fromByte), false, used
	}
	next := winEnd - overlap
	if next < start {
		next = start
	}
	if lastEnd > next {
		next = lastEnd
	}
	next = alignRuneDown(line, next)
	if next <= fromByte {
		// Guarantee forward progress even for pathological tiny budgets.
		next = fromByte
		if next < len(line) {
			_, sz := utf8.DecodeRuneInString(line[next:])
			if sz <= 0 {
				sz = 1
			}
			next += sz
		}
	}
	if next > winEnd {
		next = winEnd
	}
	return out, next, false, used
}
