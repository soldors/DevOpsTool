package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func wrapTextLinearReference(text string, maxW int32, trimCR bool, measure func(string) int32) []string {
	var out []string
	for _, raw := range strings.Split(text, "\n") {
		if trimCR {
			raw = strings.TrimRight(raw, "\r")
		}
		if raw == "" {
			out = append(out, "")
			continue
		}
		line := ""
		for _, r := range raw {
			next := line + string(r)
			if line != "" && measure(next) > maxW {
				out = append(out, line)
				line = string(r)
				continue
			}
			line = next
		}
		out = append(out, line)
	}
	return out
}

func TestWrapTextByMeasure(t *testing.T) {
	TestWrapTextByMeasureMatchesLinearReference(t)
}

func TestWrapTextByMeasureMatchesLinearReference(t *testing.T) {
	measure := func(s string) int32 {
		var w int32
		for _, r := range s {
			switch {
			case r == 'W':
				w += 24
			case r > 0x7f:
				w += 14
			case r == ' ':
				w += 4
			default:
				w += 8
			}
		}
		return w
	}
	inputs := []string{
		"",
		"\n",
		"\n\n\n",
		"short",
		"Supercalifragilisticexpialidocious_very_long_english_word",
		"这是一段较长的中文句子，用于验证折行算法与线性参照实现逐行完全一致。",
		"SELECT 名称, customer_name FROM orders WHERE 状态 = '成功' AND flag = 1",
		"first line\r\nsecond line\r\n\r\nthird line\r\n",
		"W超宽字符W与普通字符混排",
	}
	maxWidths := []int32{-100, 0, 1, 5, 8, 15, 24, 40, 120}
	for _, text := range inputs {
		for _, maxW := range maxWidths {
			for _, trimCR := range []bool{false, true} {
				got := wrapTextByMeasure(text, maxW, trimCR, measure)
				want := wrapTextLinearReference(text, maxW, trimCR, measure)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("text=%q maxW=%d trimCR=%t\n got=%q\nwant=%q", text, maxW, trimCR, got, want)
				}
				if trimCR && strings.Contains(strings.Join(got, "\n"), "\r") {
					t.Fatalf("trimCR=true kept trailing CR: text=%q maxW=%d lines=%q", text, maxW, got)
				}
			}
		}
	}

	// A rune wider than maxW must still make progress exactly once and never
	// drop characters or insert empty filler lines.
	wide := wrapTextByMeasure("W中A", 5, false, measure)
	if !reflect.DeepEqual(wide, []string{"W", "中", "A"}) {
		t.Fatalf("over-wide runes wrapped as %q, want [W 中 A]", wide)
	}
}

func truncateTextLinearReference(dc, font uintptr, text string, maxW int32, ellipsis string) string {
	if maxW <= 0 || text == "" {
		return ""
	}
	if textWidth(dc, font, text) <= maxW {
		return text
	}
	ellipsisW := textWidth(dc, font, ellipsis)
	var b []rune
	for _, ch := range text {
		next := string(b) + string(ch)
		if textWidth(dc, font, next)+ellipsisW > maxW {
			break
		}
		b = append(b, ch)
	}
	return string(b) + ellipsis
}

func TestTruncateTextByWidth(t *testing.T) {
	TestTruncateTextByWidthMatchesLinearReference(t)
}

func TestTruncateTextByWidthMatchesLinearReference(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	surface := testOffscreenSurface(t, 800)
	dc, font := surface.dc, d.painter.body
	const ellipsis = "…"

	texts := []string{
		"",
		"a",
		"SELECT customer_name FROM orders",
		"客户名称 customer_name 与状态",
		"WWWWWWWWWWWW",
	}
	for _, text := range texts {
		fullW := textWidth(dc, font, text)
		widths := []int32{-10, 0, 1, 5, 12, 24, 60, 120, 200, fullW - 1, fullW, fullW + 1}
		for _, maxW := range widths {
			got := truncateTextByWidth(dc, font, text, maxW, ellipsis)
			want := truncateTextLinearReference(dc, font, text, maxW, ellipsis)
			if got != want {
				t.Fatalf("text=%q maxW=%d got=%q want=%q", text, maxW, got, want)
			}
		}
	}

	mixed := "SELECT 名称 FROM orders WHERE 状态 = '成功'"
	fullW := textWidth(dc, font, mixed)
	if got := truncateTextByWidth(dc, font, mixed, fullW+20, ellipsis); got != mixed {
		t.Fatalf("fits case changed text: got=%q want=%q", got, mixed)
	}
	if got := truncateTextByWidth(dc, font, mixed, fullW, ellipsis); got != mixed {
		t.Fatalf("exact-fit case changed text: got=%q want=%q", got, mixed)
	}
	if got := truncateTextByWidth(dc, font, mixed, fullW-1, ellipsis); got != truncateTextLinearReference(dc, font, mixed, fullW-1, ellipsis) || !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("over-width case got=%q", got)
	}
	if narrow := textWidth(dc, font, ellipsis) - 1; narrow > 0 {
		if got := truncateTextByWidth(dc, font, mixed, narrow, ellipsis); got != ellipsis {
			t.Fatalf("narrow maxW=%d got=%q want=%q", narrow, got, ellipsis)
		}
	}
	for _, maxW := range []int32{-1, 0} {
		if got := truncateTextByWidth(dc, font, mixed, maxW, ellipsis); got != "" {
			t.Fatalf("maxW=%d got=%q want empty", maxW, got)
		}
	}
	if got := truncateTextByWidth(dc, font, "", 100, ellipsis); got != "" {
		t.Fatalf("empty text got=%q", got)
	}
}

func TestNoDuplicateCommonWin32Procs(t *testing.T) {
	procs := []string{
		"RegisterClassExW", "BeginPaint", "EndPaint", "GetDC", "ReleaseDC",
		"SetWindowPos", "EnableWindow", "SetTimer", "KillTimer", "DestroyWindow",
		"RedrawWindow", "InvalidateRect", "GetCaretBlinkTime", "GetClientRect",
		"TrackMouseEvent", "SetCapture", "ReleaseCapture", "SetCursor",
		"BeginDeferWindowPos", "DeferWindowPos", "EndDeferWindowPos",
		"SetWindowRgn", "SetForegroundWindow", "ScreenToClient", "LoadCursorW",
		"DeleteObject", "SelectObject", "CreateDIBSection",
		"CreateCompatibleDC", "DeleteDC", "BitBlt",
	}
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	counts := make(map[string]int, len(procs))
	fset := token.NewFileSet()
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "NewProc" || len(call.Args) != 1 {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			name, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			counts[name]++
			return true
		})
	}
	for _, proc := range procs {
		if got := counts[proc]; got != 1 {
			t.Errorf("Win32 proc %q has %d NewProc declarations in cmd/opstool, want 1", proc, got)
		}
	}
}

var wrapTextBenchmarkSink int

func BenchmarkWrapTextByMeasureLongSQL(b *testing.B) {
	const totalLen = 4000
	unit := "SELECT id, name FROM biz_visit_info WHERE id = 12345 AND name = 'alice'; "
	var builder strings.Builder
	builder.Grow(totalLen)
	for builder.Len() < totalLen {
		builder.WriteString(unit)
	}
	sqlText := builder.String()[:totalLen]
	measure := func(s string) int32 { return int32(len(s) * 8) }

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lines := wrapTextByMeasure(sqlText, 640, true, measure)
		wrapTextBenchmarkSink = len(lines)
	}
}
