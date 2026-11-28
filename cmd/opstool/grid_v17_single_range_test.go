package main

import (
	"strings"
	"testing"
)

func TestV17SingleCellRangeHasNoTrailingNewline(t *testing.T) {
	d, s := gridFixture(t, 4, 3)
	out, restore := captureCopy(t)
	defer restore()
	s.view.selMode = selRange
	s.view.selAnchorRow, s.view.selAnchorCol = 2, 1
	s.view.selRow, s.view.selCol = 2, 1
	d.copySelection(s)
	key := s.result.columns[1].key
	if *out != s.result.rows[2][key] {
		t.Fatalf("1×1 选区复制=%q want %q", *out, s.result.rows[2][key])
	}
	if strings.HasSuffix(*out, "\r\n") || strings.Contains(*out, "\t") {
		t.Fatalf("1×1 选区不应带换行/制表符: %q", *out)
	}
}
