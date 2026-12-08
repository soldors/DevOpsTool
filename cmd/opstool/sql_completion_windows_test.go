package main

import (
	"context"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
)

func completionTestWindow(t *testing.T) (*nativeWindow, *session, *editor.Pane) {
	t.Helper()
	d := d24EditorWindow(t)
	dll := windows.NewLazySystemDLL("comctl32.dll")
	setSubclass, remove, def := dll.NewProc("SetWindowSubclass"), dll.NewProc("RemoveWindowSubclass"), dll.NewProc("DefSubclassProc")
	callback := syscall.NewCallback(func(hwnd, message, wParam, lParam, _, _ uintptr) uintptr {
		if message == 0x004E {
			editor.HandleCompletionNotification(unsafe.Pointer(messagePointer[byte](lParam)))
		}
		result, _, _ := def.Call(hwnd, message, wParam, lParam)
		return result
	})
	if ok, _, err := setSubclass.Call(d.hwnd, callback, 2, 0); ok == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() { remove.Call(d.hwnd, callback, 2) })
	s := d.app.currentSession()
	if err := d.ensurePane(s); err != nil {
		t.Fatal(err)
	}
	pane := d.panes[s.id]
	pane.Resize(12, 12, 520, 300)
	t.Cleanup(d.dismissSQLCompletion)
	return d, s, pane
}

func TestSQLCompletionNativeTypingAndKeyboard(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	pane.SetText("")
	pane.SetCaret(0)
	for _, ch := range "sel" {
		wapi.SendMessageW(pane.Hwnd(), 0x0102, uintptr(ch), 1)
	}
	d.drainPending()
	view := d.sqlCompletion.view
	if pane.GetText() != "sel" || view == nil || !d.completionPopup.open ||
		len(view.labels) == 0 || !strings.HasPrefix(view.labels[0], "SELECT ") {
		t.Fatalf("native typing did not open ranked completion: text=%q view=%+v", pane.GetText(), view)
	}

	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkReturn, 1)
	wapi.SendMessageW(pane.Hwnd(), 0x0102, vkReturn, 1)
	d.drainPending()
	if pane.GetText() != "SELECT" || d.completionPopup.open || d.sqlCompletion.view != nil {
		t.Fatalf("Enter did not accept exactly one item: %q", pane.GetText())
	}

	pane.SetText("SELECT couX;")
	pane.SetCaret(len("SELECT cou"))
	d.updateSQLCompletion(s, pane, true)
	if !d.completionPopup.open {
		t.Fatal("manual expression did not open completion")
	}
	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkTabKey, 1)
	wapi.SendMessageW(pane.Hwnd(), 0x0102, vkTabKey, 1)
	d.drainPending()
	start, end := pane.Selection()
	if pane.GetText() != "SELECT COUNT();" || start != len("SELECT COUNT(") || end != start {
		t.Fatalf("completion should replace a full token and position the caret: %q %d-%d", pane.GetText(), start, end)
	}
	wapi.SendMessageW(pane.Hwnd(), 2176, 0, 0) // SCI_UNDO
	if pane.GetText() != "SELECT couX;" {
		t.Fatalf("native undo did not restore the edit: %q", pane.GetText())
	}

	pane.SetText("s")
	pane.SetCaret(len(pane.GetText()))
	user32 := windows.NewLazySystemDLL("user32.dll")
	getKeys, setKeys := user32.NewProc("GetKeyboardState"), user32.NewProc("SetKeyboardState")
	var saved [256]byte
	if ok, _, err := getKeys.Call(uintptr(unsafe.Pointer(&saved[0]))); ok == 0 {
		t.Fatal(err)
	}
	keys := saved
	keys[0x11] |= 0x80
	if ok, _, err := setKeys.Call(uintptr(unsafe.Pointer(&keys[0]))); ok == 0 {
		t.Fatal(err)
	}
	wapi.SendMessageW(pane.Hwnd(), 0x0100, 0x20, 1) // Ctrl+Space
	wapi.SendMessageW(pane.Hwnd(), 0x0102, 0, 1)
	setKeys.Call(uintptr(unsafe.Pointer(&saved[0])))
	d.drainPending()
	view = d.sqlCompletion.view
	if !d.completionPopup.open || view == nil || len(view.labels) < 2 || pane.GetText() != "s" {
		t.Fatal("Ctrl+Space did not open the list without typing a space")
	}
	want := view.items[view.labels[1]].Name
	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkDown, 1)
	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkReturn, 1)
	d.drainPending()
	if pane.GetText() != want {
		t.Fatalf("Down must highlight the next item: %q, want %q", pane.GetText(), want)
	}

	pane.SetText("SELECT su")
	pane.SetCaret(len(pane.GetText()))
	d.updateSQLCompletion(s, pane, true)
	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkEscape, 1)
	d.drainPending()
	if d.completionPopup.open || d.sqlCompletion.view != nil || pane.GetText() != "SELECT su" {
		t.Fatal("Escape should dismiss without editing")
	}
}

func TestSQLCompletionLargeScriptOnBackgroundParser(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	script := strings.Repeat("SELECT '早先的语句';\n", 60000) + "sel"
	pane.SetText(script)
	pane.SetCaret(len(script))
	d.updateSQLCompletion(s, pane, true)
	if !d.sqlCompletion.parsing || d.sqlCompletion.view != nil {
		t.Fatal("large script was parsed on the UI thread")
	}
	deadline := time.Now().Add(4 * time.Second)
	for d.sqlCompletion.parsing && time.Now().Before(deadline) {
		d.drainPending()
		time.Sleep(time.Millisecond)
	}
	view := d.sqlCompletion.view
	if view == nil || !d.completionPopup.open || view.ctx.Start != len(script)-3 ||
		len(view.labels) == 0 || !strings.HasPrefix(view.labels[0], "SELECT ") {
		t.Fatal("background parse did not locate the final statement")
	}
}

type sqlCompletionTestReader struct {
	core.CatalogReader
	calls chan sqlCompletionScope
}

func (r sqlCompletionTestReader) Complete(_ context.Context, target core.Target, _ core.Secrets, req browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	r.calls <- sqlCompletionScope{target: target, req: req}
	if req.List != browse.CompletionColumns {
		return nil, nil
	}
	return []sqltext.CompletionItem{{Name: "客户名称", Kind: sqltext.CompletionColumn, Detail: "text"}}, nil
}

func TestSQLCompletionLazyBoundMetadataAndTabIsolation(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "completion", Name: "fixture", Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "localhost", Port: 5432, Database: "default_db", CredentialRef: "fixture", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	calls := make(chan sqlCompletionScope, 6)
	results := make(chan core.Event, 6)
	dispatcher := core.NewDispatcher()
	defer dispatcher.Subscribe(func(ev core.Event) {
		if ev.Kind == core.EventBrowse && core.BrowseState(ev.State).Terminal() {
			results <- ev
		}
	})()
	catalog := browse.NewService(dispatcher, v7CatalogCredentials{})
	catalog.RegisterReader(core.DriverPostgres, sqlCompletionTestReader{calls: calls})
	t.Cleanup(func() {
		d.dismissSQLCompletion()
		catalog.Close()
	})
	d.live = &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog}
	s.assetID, s.queryDatabase = "completion", "editor_db"
	s.browse = "another-asset"
	read := func() core.Event {
		t.Helper()
		select {
		case event := <-results:
			return event
		case <-time.After(3 * time.Second):
			t.Fatal("completion catalog did not return")
		}
		return core.Event{}
	}
	pane.SetText("SELECT u. FROM public.users AS u")
	pane.SetCaret(len("SELECT u."))
	d.updateSQLCompletion(s, pane, true)
	first := read()
	req := <-calls
	if req.target.AssetID != "completion" || req.target.Database != "editor_db" || !req.target.ReadOnly ||
		req.req != (browse.CompletionRequest{List: browse.CompletionColumns, Schema: "public", Table: "users"}) {
		t.Fatalf("completion resolved from an unrelated browse scope: %+v", req)
	}
	d.onLiveBrowse(first)
	if !d.completionPopup.open || len(d.sqlCompletion.view.labels) != 1 {
		t.Fatalf("qualified column did not appear: %+v", d.sqlCompletion.view)
	}
	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkTabKey, 1)
	d.drainPending()
	if pane.GetText() != `SELECT u."客户名称" FROM public.users AS u` {
		t.Fatalf("accepted column damaged the qualifier or suffix: %q", pane.GetText())
	}
	pane.SetText("SELECT u.客 FROM public.users AS u")
	pane.SetCaret(len("SELECT u.客"))
	d.updateSQLCompletion(s, pane, true)
	if !d.completionPopup.open || len(d.sqlCompletion.loads) != 0 {
		t.Fatal("changing the prefix should reuse loaded column metadata")
	}

	pane.SetText("SELECT v. FROM public.other_table AS v")
	pane.SetCaret(len("SELECT v."))
	d.updateSQLCompletion(s, pane, true)
	late := read()
	<-calls
	pane.SetText("SELECT w. FROM public.other_table AS w")
	pane.SetCaret(len("SELECT w."))
	d.onLiveBrowse(late)
	if d.completionPopup.open {
		t.Fatal("a reply to an edited draft reopened completion")
	}
	pane.SetText("SELECT x. FROM public.later_table AS x")
	pane.SetCaret(len("SELECT x."))
	d.updateSQLCompletion(s, pane, true)
	late = read()
	<-calls
	d.activateSession(1)
	d.onLiveBrowse(late)
	if d.sqlCompletion.view != nil || d.completionPopup.open || len(d.sqlCompletion.loads) != 0 {
		t.Fatal("late catalog event revived completion in an inactive editor")
	}
}

func TestSQLCompletionSelectAndUpdateInsertBareColumns(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "completion", Name: "fixture", Environment: core.EnvTesting, Driver: core.DriverMSSQL,
		Host: "localhost", Port: 1433, Database: "fixture", CredentialRef: "fixture"}); err != nil {
		t.Fatal(err)
	}
	d.live = &liveWorkbench{assets: store}
	s.assetID = "completion"
	target, ok := d.liveSQLTarget(s)
	if !ok {
		t.Fatal("missing SQL Server completion target")
	}
	for table, column := range map[string]string{"biz_visit_info": "visit_no", "visit_notes": "visit_note"} {
		d.cacheSQLCompletion(sqlCompletionScope{
			target: target,
			req:    browse.CompletionRequest{List: browse.CompletionColumns, Table: table},
		}, []sqltext.CompletionItem{{Name: column, Table: table, Schema: "dbo", Kind: sqltext.CompletionColumn, Detail: "varchar"}}, time.Minute)
	}
	const pendingSet = "SELECT * FROM biz_visit_info\r\nUPDATE biz_visit_info "
	pane.SetText(pendingSet + "se")
	pane.SetCaret(len(pendingSet + "se"))
	d.updateSQLCompletion(s, pane, false)
	if rows := d.completionPopup.rows; !d.completionPopup.open || len(rows) == 0 ||
		rows[0].label != "SET" || rows[0].kind != sqltext.CompletionKeyword {
		t.Fatalf("SET should be the first candidate after the UPDATE target: %+v", rows)
	}
	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkTabKey, 1)
	d.drainPending()
	if got := pane.GetText(); got != pendingSet+"SET" {
		t.Fatalf("Tab did not complete SET: %q", got)
	}

	const selectSQL = "SELECT vis, * FROM biz_visit_info WHERE visit_no = '1'"
	const sameTable = selectSQL + "\r\n\r\nUPDATE biz_visit_info SET vis = NULL"
	const otherTable = selectSQL + "\r\n\r\nUPDATE visit_notes SET vis = NULL"
	show := func(text string, caret int, want string) {
		t.Helper()
		pane.SetText(text)
		pane.SetCaret(caret)
		d.updateSQLCompletion(s, pane, true)
		rows := d.completionPopup.rows
		if !d.completionPopup.open || len(rows) != 1 || rows[0].label != want {
			t.Fatalf("want only %q at %d in %q, got %+v", want, caret, text, rows)
		}
	}
	selectCaret := len("SELECT vis")
	updateCaret := strings.LastIndex(sameTable, "SET vis") + len("SET vis")
	show(sameTable, selectCaret, "visit_no")
	show(sameTable, updateCaret, "visit_no")
	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkTabKey, 1)
	d.drainPending()
	if got, want := pane.GetText(), strings.Replace(sameTable, "SET vis", "SET visit_no", 1); got != want {
		t.Fatalf("Tab inserted %q, want %q", got, want)
	}
	show(otherTable, selectCaret, "visit_no")
	pane.SetCaret(strings.LastIndex(otherTable, "SET vis") + len("SET vis"))
	d.updateSQLCompletion(s, pane, true)
	rows := d.completionPopup.rows
	if !d.completionPopup.open || len(rows) != 1 || rows[0].label != "visit_note" {
		t.Fatalf("moving within the same draft reused the previous statement's fields: %+v", rows)
	}
	show(otherTable, selectCaret, "visit_no")
	wapi.SendMessageW(pane.Hwnd(), 0x0100, vkReturn, 1)
	d.drainPending()
	if got, want := pane.GetText(), strings.Replace(otherTable, "SELECT vis,", "SELECT visit_no,", 1); got != want {
		t.Fatalf("Enter inserted %q, want %q", got, want)
	}
}
