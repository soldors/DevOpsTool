package editor

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestEditorDirectWriteAndFontQualityApplied(t *testing.T) {
	// Reject SCI_COPYALLOWLINE before instantiating a control. It writes to
	// the window station clipboard even if the HWND is never shown.
	if sciSetCaretLineVisibleAlways != 2655 {
		t.Fatalf("unexpected SCI_SETCARETLINEVISIBLEALWAYS=%d", sciSetCaretLineVisibleAlways)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	parent := wapi.CreateWindowEx(0, "STATIC", "editor clarity test", 0x80000000, 0, 0, 900, 620,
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

	if got := pane.send(sciGetTechnology, 0, 0); got != technologyDefault {
		t.Fatalf("NewPane(d2d=false) technology = %d, want GDI %d", got, technologyDefault)
	}
	if got := pane.Technology(); got != technologyDefault {
		t.Fatalf("default Pane.Technology()=%d want %d", got, technologyDefault)
	}
	if got := pane.send(sciGetBufferedDraw, 0, 0); got != 1 {
		t.Fatalf("GDI buffered draw=%d, want 1", got)
	}

	for _, quality := range []int{2, 3, 1, 3} {
		pane.SetEditorOptions(Options{Font: "Consolas", FontSize: 13, TabWidth: 2,
			LineNumbers: true, WordWrap: false, FontQuality: quality})
		if got := pane.send(sciGetFontQuality, 0, 0); got != quality {
			t.Fatalf("SCI_GETFONTQUALITY = %d, want %d", got, quality)
		}
	}

	// A freshly created blank SQL tab must colourise immediately in both themes.
	for _, tc := range []struct {
		dark       bool
		keyword    uint32
		operatorFg uint32
	}{
		{false, rgb(0xA6, 0x26, 0xA4), rgb(0x01, 0x84, 0xBC)},
		{true, rgb(0xC7, 0x92, 0xEA), rgb(0x89, 0xDD, 0xFF)},
	} {
		pane.ApplyTheme(tc.dark, 96)
		if got := pane.send(2654 /* SCI_GETCARETLINEVISIBLEALWAYS */, 0, 0); got != 1 {
			t.Fatalf("dark=%v caret line always visible=%d", tc.dark, got)
		}
		pane.SetText("")
		pane.SetText("select * from t where a = 1")
		if got := int(pane.send(sciGetStyleAt, 0, 0)); got != 5 {
			t.Fatalf("dark=%v keyword style=%d want 5", tc.dark, got)
		}
		if got := int(pane.send(sciGetStyleAt, 7, 0)); got != 10 {
			t.Fatalf("dark=%v operator style=%d want 10", tc.dark, got)
		}
		if got := uiFore(pane, 5); got != tc.keyword {
			t.Fatalf("dark=%v keyword colour=%#x want %#x", tc.dark, got, tc.keyword)
		}
		if got := uiFore(pane, 10); got != tc.operatorFg {
			t.Fatalf("dark=%v operator colour=%#x want %#x", tc.dark, got, tc.operatorFg)
		}
	}

	if directWriteAvailable() {
		if got := pane.SetTechnology(technologyDirectWrite); got != technologyDirectWrite {
			t.Fatalf("SetTechnology(DirectWrite) = %d, want %d", got, technologyDirectWrite)
		}
		if got := pane.send(sciGetBufferedDraw, 0, 0); got != 0 {
			t.Fatalf("DirectWrite buffered draw=%d, want 0", got)
		}
		if got := pane.SetTechnology(technologyDefault); got != technologyDefault {
			t.Fatalf("SetTechnology(GDI) = %d, want %d", got, technologyDefault)
		}
		if got := pane.send(sciGetBufferedDraw, 0, 0); got != 1 {
			t.Fatalf("GDI buffered draw after switch=%d, want 1", got)
		}
	}

	// Explicit d2d=true selects DirectWrite only on systems that expose it.
	d2dPane, err := lib.NewPane(parent, "select * from t where a = 1", 96, true, func(Shortcut) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	defer d2dPane.Destroy()
	want := technologyDefault
	wantBuffered := 1
	if directWriteAvailable() {
		want = technologyDirectWrite
		wantBuffered = 0
	}
	if got := d2dPane.send(sciGetTechnology, 0, 0); got != want {
		t.Fatalf("NewPane(d2d=true) technology=%d want %d", got, want)
	}
	if got := d2dPane.Technology(); got != want {
		t.Fatalf("NewPane(d2d=true) Pane.Technology()=%d want %d", got, want)
	}
	if got := d2dPane.send(sciGetBufferedDraw, 0, 0); got != wantBuffered {
		t.Fatalf("NewPane(d2d=true) buffered draw=%d want %d", got, wantBuffered)
	}
}
