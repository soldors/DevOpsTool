package editor

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

const sciStyleGetFore = 2481

func TestSQLHighlightingThemeColors(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	parent := wapi.CreateWindowEx(0, "STATIC", "editor test", 0x80000000, 0, 0, 900, 620,
		0, 0, wapi.GetModuleHandleW(""), 0)
	if parent == 0 {
		t.Fatal("cannot create parent window")
	}
	defer wapi.DestroyWindow(parent)
	pane, err := lib.NewPane(parent, "", 96, false, func(Shortcut) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer pane.Destroy()
	pane.SetEditorOptions(Options{Font: "Consolas", FontSize: 13, TabWidth: 4, LineNumbers: true, WordWrap: false, FontQuality: 0})
	styleAt := func(pos int) int { return int(pane.send(sciGetStyleAt, uintptr(pos), 0)) }
	check := func(dark bool, keywordColor uint32) {
		t.Helper()
		pane.ApplyTheme(dark, 96)
		text := "select * from biz_visit_info where a=1; BEGIN NULL; END; EXEC p; SELECT 1"
		pane.SetText(text)
		positions := map[string]int{
			"select": 0, "*": 7, "from": 9, "where": 29,
			"BEGIN": strings.Index(text, "BEGIN"), "END": strings.Index(text, "END"),
			"EXEC": strings.Index(text, "EXEC"), "SELECT": strings.LastIndex(text, "SELECT"),
		}
		for tok, pos := range positions {
			want := 5
			if tok == "*" {
				want = 10
			}
			if got := styleAt(pos); got != want {
				t.Fatalf("dark=%v token %q style=%d want %d", dark, tok, got, want)
			}
		}
		kwFore := uiFore(pane, 5)
		defaultFore := uiFore(pane, styleDefault)
		if kwFore != keywordColor || kwFore == defaultFore {
			t.Fatalf("dark=%v keyword fore=%#x want=%#x default=%#x", dark, kwFore, keywordColor, defaultFore)
		}
	}
	check(false, rgb(0xA6, 0x26, 0xA4))
	check(true, rgb(0xC7, 0x92, 0xEA))

	// Simulated typing must update styles immediately, without waiting for paint.
	pane.ApplyTheme(false, 96)
	pane.SetText("")
	for _, r := range "select * from biz_visit_info" {
		wapi.SendMessageW(pane.hwnd, wmChar, uintptr(r), 1)
	}
	if got := styleAt(0); got != 5 {
		t.Fatalf("typed select style=%d want 5", got)
	}
	if got := styleAt(7); got != 10 {
		t.Fatalf("typed operator * style=%d want 10", got)
	}
}

func TestSQLHighlightingLargeDocumentTypingColourisesImmediately(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	parent := wapi.CreateWindowEx(0, "STATIC", "large editor test", 0x80000000, 0, 0, 900, 620,
		0, 0, wapi.GetModuleHandleW(""), 0)
	if parent == 0 {
		t.Fatal("cannot create parent window")
	}
	defer wapi.DestroyWindow(parent)
	body := strings.Repeat("SELECT 1;\n", 2100)
	if len(body) <= 16*1024 {
		t.Fatalf("fixture must exceed the small-document fast path: %d bytes", len(body))
	}
	pane, err := lib.NewPane(parent, body, 96, false, func(Shortcut) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer pane.Destroy()
	if lines := pane.LineCount(); lines < 2100 {
		t.Fatalf("fixture line count=%d, want >= 2100", lines)
	}
	typedAt := len(body)
	pane.SetCaret(typedAt)
	const typed = "select * from t"
	for _, r := range typed {
		wapi.SendMessageW(pane.hwnd, wmChar, uintptr(r), 1)
	}
	styleAt := func(pos int) int { return int(pane.send(sciGetStyleAt, uintptr(pos), 0)) }
	if got := styleAt(typedAt); got != 5 {
		t.Fatalf("typed keyword 'select' style=%d want 5", got)
	}
	if got := styleAt(typedAt + 7); got != 10 {
		t.Fatalf("typed operator '*' style=%d want 10", got)
	}
	if got := styleAt(typedAt + len("select * ")); got != 5 {
		t.Fatalf("typed keyword 'from' style=%d want 5", got)
	}
}

func uiFore(p *Pane, style uintptr) uint32 {
	return uint32(p.send(sciStyleGetFore, style, 0))
}
