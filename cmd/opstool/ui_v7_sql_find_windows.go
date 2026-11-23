package main

import "unicode/utf8"

func utf8RangeValid(text string, start, end int) bool {
	if start < 0 || end < start || end > len(text) {
		return false
	}
	isBoundary := func(i int) bool {
		return i == len(text) || utf8.RuneStart(text[i])
	}
	return isBoundary(start) && isBoundary(end)
}
