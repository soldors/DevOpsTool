package main

import (
	"strings"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

func TestObjectSearchCaretFollowsTextAndFocus(t *testing.T) {
	d, _ := v4TestSession()
	defer d.painter.release()
	d.hwnd = v22CreateParent(t)
	t.Cleanup(d.destroyObjectSearchCaret)
	wapi.SetFocus(d.hwnd)
	if got, _, _ := uiaNativeFocus.Call(); got != d.hwnd {
		t.Fatal("test window did not get keyboard focus")
	}
	surface, _, ok := newIconBitmap(0, 320)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	getCaretPos := user32.NewProc("GetCaretPos")
	field := box(12, 10, 230, 34)
	paint := func() {
		d.hits.reset()
		d.paintObjectSearch(surface.dc, field, d.painter.status, "筛选对象", 0xffffff, 0xcbd5e1, 0x111827, 0x475569)
		d.syncObjectSearchCaret()
	}
	d.keyboardFocus = true
	d.focusIndex = 0
	paint()
	checkCaret := func(want int32) {
		t.Helper()
		var pos wapi.POINT
		got, _, _ := getCaretPos.Call(uintptr(unsafe.Pointer(&pos)))
		if got == 0 || d.objectSearch.nativeCaret != d.objectSearch.caret || pos.X != want {
			t.Fatalf("caret exists=%d x=%d want=%d field=%+v native=%+v", got, pos.X, want, field, d.objectSearch.nativeCaret)
		}
	}
	checkCaret(field.Left + d.px(28))
	d.sqlObjSearchAppend("查")
	paint()
	checkCaret(field.Left + d.px(28) + textWidth(surface.dc, d.painter.status, "查"))
	d.app.sidebarFilter = strings.Repeat("查", 80)
	paint()
	clearX := field.Right - d.px(18)
	hit, ok := d.hits.at(clearX, (field.Top+field.Bottom)/2)
	if !ok || hit.action.kind != "sql-obj-search-clear" {
		t.Fatalf("clear button lost mouse hit: %+v", hit)
	}
	if r := d.objectSearch.nativeCaret; r.Left <= field.Left+d.px(28) || r.Right >= field.Right-d.px(26) {
		t.Fatalf("long filter caret was clipped or overlaps clear: %+v", r)
	}
	d.dispatch(hit.action)
	paint()
	if d.app.sidebarFilter != "" {
		t.Fatal("clear action did not clear filter")
	}
	checkCaret(field.Left + d.px(28))
	d.keyboardFocus = false
	d.syncObjectSearchCaret()
	if d.objectSearch.nativeCaret != (wapi.RECT{}) {
		t.Fatal("unfocused search still owns the native caret")
	}
}
