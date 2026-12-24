package editor

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

const sciGetBufferedDraw = 2034

func TestDocPointerMultipleDocumentsIndependentUndoAndHighlight(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	parent := wapi.CreateWindowEx(0, "STATIC", "editor doc pointer test", 0x80000000, 0, 0, 900, 620,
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

	doc1 := pane.CreateDocument()
	doc2 := pane.CreateDocument()
	if doc1 == 0 || doc2 == 0 || doc1 == doc2 {
		t.Fatalf("doc pointers invalid: %#x %#x", doc1, doc2)
	}
	defer pane.ReleaseDocument(doc1)
	defer pane.ReleaseDocument(doc2)
	checkIndent := func(width int) {
		t.Helper()
		const getTabWidth, getIndent, getUseTabs = 2121, 2123, 2125
		if tab, indent, tabs := pane.send(getTabWidth, 0, 0), pane.send(getIndent, 0, 0), pane.send(getUseTabs, 0, 0); tab != width || indent != width || tabs != 0 {
			t.Fatalf("tab=%d indent=%d useTabs=%d, want %d spaces", tab, indent, tabs, width)
		}
	}
	pane.SetEditorOptions(Options{TabWidth: 2})
	pane.SetDocPointer(doc1)
	checkIndent(2)
	if got := pane.DocPointer(); got != doc1 {
		t.Fatalf("DocPointer after SetDocPointer = %#x want %#x", got, doc1)
	}
	if err := pane.AttachSQLLexer(); err != nil {
		t.Fatal(err)
	}
	pane.SetText("select alpha")
	pane.EmptyUndoBuffer()
	pane.SetCaret(pane.TextLength())
	wapi.SendMessageW(pane.Hwnd(), wmChar, 'x', 1)
	if got := pane.GetText(); got != "select alphax" {
		t.Fatalf("doc1 after typing = %q", got)
	}

	pane.SetDocPointer(doc2)
	checkIndent(2)
	pane.SetEditorOptions(Options{TabWidth: 4})
	if err := pane.AttachSQLLexer(); err != nil {
		t.Fatal(err)
	}
	pane.SetText("select beta")
	pane.EmptyUndoBuffer()
	pane.SetCaret(pane.TextLength())
	wapi.SendMessageW(pane.Hwnd(), wmChar, 'y', 1)
	if got := pane.GetText(); got != "select betay" {
		t.Fatalf("doc2 after typing = %q", got)
	}

	pane.SetDocPointer(doc1)
	checkIndent(4)
	if got := pane.GetText(); got != "select alphax" {
		t.Fatalf("doc1 text after switch back = %q", got)
	}
	pane.Undo()
	if got := pane.GetText(); got != "select alpha" {
		t.Fatalf("doc1 undo = %q, want select alpha", got)
	}
	pane.SetDocPointer(doc2)
	if got := pane.GetText(); got != "select betay" {
		t.Fatalf("doc2 text changed by doc1 undo = %q", got)
	}

	// 每个新文档都必须重新挂 SQL 词法器，并在两套主题下保持 style 5/10。
	for _, dark := range []bool{false, true} {
		pane.ApplyTheme(dark, 96)
		for _, doc := range []uintptr{doc1, doc2} {
			pane.SetDocPointer(doc)
			pane.SetText("select * from t where a = 1")
			if got := int(pane.send(sciGetStyleAt, 0, 0)); got != 5 {
				t.Fatalf("dark=%v doc=%#x keyword style=%d want 5", dark, doc, got)
			}
			if got := int(pane.send(sciGetStyleAt, 7, 0)); got != 10 {
				t.Fatalf("dark=%v doc=%#x operator style=%d want 10", dark, doc, got)
			}
			wantFore := rgb(0xA6, 0x26, 0xA4)
			if dark {
				wantFore = rgb(0xC7, 0x92, 0xEA)
			}
			if got := uiFore(pane, 5); got != wantFore {
				t.Fatalf("dark=%v doc=%#x keyword fore=%#x want=%#x", dark, doc, got, wantFore)
			}
		}
	}
}

func TestDocPointerBufferedDrawMatchesTechnology(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	parent := wapi.CreateWindowEx(0, "STATIC", "editor buffered draw test", 0x80000000, 0, 0, 900, 620,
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

	if tech := pane.SetTechnology(technologyDirectWrite); tech == technologyDirectWrite {
		pane.ApplyTheme(false, 96)
		if got := int(pane.send(sciGetBufferedDraw, 0, 0)); got != 0 {
			t.Fatalf("DirectWrite buffered draw=%d want 0", got)
		}
	}
	if tech := pane.SetTechnology(technologyDefault); tech == technologyDefault {
		pane.ApplyTheme(false, 96)
		if got := int(pane.send(sciGetBufferedDraw, 0, 0)); got != 1 {
			t.Fatalf("GDI buffered draw=%d want 1", got)
		}
	}
}
