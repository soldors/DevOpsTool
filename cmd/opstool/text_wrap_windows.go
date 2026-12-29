package main

import "strings"

// wrapTextByMeasure splits text into paragraphs on '\n' and word-wraps each
// paragraph to maxW using measure. Each non-empty paragraph advances by at
// least one rune per line even when that rune alone is wider than maxW, so
// wrapping always terminates without emitting empty filler lines.
func wrapTextByMeasure(text string, maxW int32, trimCR bool, measure func(string) int32) []string {
	var out []string
	for _, raw := range strings.Split(text, "\n") {
		if trimCR {
			raw = strings.TrimRight(raw, "\r")
		}
		if raw == "" {
			out = append(out, "")
			continue
		}
		runes := []rune(raw)
		for start := 0; start < len(runes); {
			// Binary-search the largest fitting prefix, reserving at least
			// one rune of progress for this line.
			// Bound each probe to the current line. Repeatedly measuring
			// half the remaining SQL is quadratic on a long single line.
			lo, hi := start+1, start+min(64, len(runes)-start)
			for hi < len(runes) && measure(string(runes[start:hi])) <= maxW {
				lo = hi
				hi += min(hi-start, len(runes)-hi)
			}
			for lo < hi {
				mid := (lo + hi + 1) / 2
				if measure(string(runes[start:mid])) <= maxW {
					lo = mid
				} else {
					hi = mid - 1
				}
			}
			out = append(out, string(runes[start:lo]))
			start = lo
		}
	}
	return out
}

// truncateTextByWidth returns text unchanged when it fits maxW, otherwise the
// widest rune prefix plus ellipsis that fits maxW. It never splits a rune.
func truncateTextByWidth(dc, font uintptr, text string, maxW int32, ellipsis string) string {
	if maxW <= 0 || text == "" {
		return ""
	}
	if textWidth(dc, font, text) <= maxW {
		return text
	}
	ellipsisW := textWidth(dc, font, ellipsis)
	runes := []rune(text)
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if textWidth(dc, font, string(runes[:mid]))+ellipsisW <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return string(runes[:lo]) + ellipsis
}
