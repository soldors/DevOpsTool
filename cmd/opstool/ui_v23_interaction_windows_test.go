package main

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func TestD23ScintillaRestoresReverseSelectionAndTopOfDocument(t *testing.T) {
	parent := v22CreateParent(t)
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	d := &nativeWindow{hwnd: parent, dpi: 96, app: newAppState(), editorLib: lib, panes: map[int]*editor.Pane{}}
	t.Cleanup(d.releaseAllPanes)

	first, second := d.app.sessions[0], d.app.sessions[1]
	prefix := strings.Repeat("SELECT 1;\n", 45)
	selection := "中文😀"
	longSQL := prefix + selection + "\n" + prefix
	first.text = longSQL
	d.activateSession(0)
	original := d.panes[first.id]
	if original == nil {
		t.Fatal("first session did not create an editor")
	}
	firstDoc := first.docPtr
	if got := original.GetText(); got != first.text {
		t.Fatalf("initial editor text has %d bytes, want %d", len(got), len(first.text))
	}

	anchor, caret := len(prefix)+len(selection), len(prefix)
	original.SetSelection(anchor, caret)
	original.SetFirstVisibleLine(0)
	if gotAnchor, gotCaret := original.SelectionEndpoints(); gotAnchor != anchor || gotCaret != caret {
		t.Fatalf("could not set test selection: anchor/caret = %d/%d, want %d/%d", gotAnchor, gotCaret, anchor, caret)
	}
	d.activateSession(1)
	if first.text != longSQL {
		t.Fatalf("saved text has %d bytes, want %d", len(first.text), len(longSQL))
	}
	other := d.panes[second.id]
	if other == nil {
		t.Fatal("second session did not create an editor")
	}
	if other != original {
		t.Fatal("all SQL tabs must share one physical editor pane")
	}
	other.SetText("SELECT 'neighbor';")
	d.releasePane(first.id)
	if first.docPtr != 0 {
		t.Fatal("releasePane did not clear the document pointer")
	}
	d.activateSession(0)
	restored := d.panes[first.id]
	if restored == nil || restored != original || !v22WindowExists(restored.Hwnd()) {
		t.Fatal("session did not recreate its document in the shared editor pane")
	}
	if first.docPtr == 0 || first.docPtr == firstDoc {
		t.Fatal("recreated document pointer was not new")
	}
	if got := restored.GetText(); got != longSQL {
		t.Errorf("recreated editor text has %d bytes, want %d", len(got), len(longSQL))
	}
	if gotAnchor, gotCaret := restored.SelectionEndpoints(); gotAnchor != anchor || gotCaret != caret {
		t.Errorf("restored anchor/caret = %d/%d, want %d/%d", gotAnchor, gotCaret, anchor, caret)
	}
	if got := restored.FirstVisibleLine(); got != 0 {
		t.Errorf("restored first visible line = %d, want 0", got)
	}
	if d.currentTabText(second) != "SELECT 'neighbor';" {
		t.Fatalf("recreating the first editor changed its neighbor: %q", d.currentTabText(second))
	}

	d.activateSession(1)
	d.releasePane(first.id)
	// The shorter draft ends before the old anchor. The old caret now falls inside a CJK character.
	first.text = strings.Repeat(" ", caret-1) + "中文"
	d.activateSession(0)
	if gotAnchor, gotCaret := d.panes[first.id].SelectionEndpoints(); gotAnchor != len(first.text) || gotCaret != caret-1 {
		t.Errorf("restored offsets in edited text = %d/%d, want %d/%d", gotAnchor, gotCaret, len(first.text), caret-1)
	}
}

func TestD23SidebarAssetBadgesLeaveSpaceForText(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144} {
		d := nativeWindow{dpi: dpi}
		for _, width := range []int32{208, 268} {
			row := box(d.px(8), d.px(100), d.px(width)-2*d.px(8), d.px(44))
			for _, badgeWidth := range []int32{0, 36, 46} {
				icon, title, detail, badge := d.sidebarAssetRowGeometry(row, badgeWidth)
				right := row.Right
				if badgeWidth != 0 {
					if badge.Right != row.Right-d.px(8) || badge.Right-badge.Left != d.px(badgeWidth) {
						t.Fatalf("DPI %d width %d badge %d: bad badge bounds %+v", dpi, width, badgeWidth, badge)
					}
					right = badge.Left
				}
				for _, textRect := range []wapi.RECT{title, detail} {
					if textRect.Right <= textRect.Left || textRect.Left <= icon.Right || textRect.Right >= right {
						t.Fatalf("DPI %d width %d badge %d: bad text bounds %+v", dpi, width, badgeWidth, textRect)
					}
				}
			}
		}
	}
}

func TestD23SidebarKeyboardActivatesPaintedRows(t *testing.T) {
	d := makeAnchorWindow()
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	frame := wapi.RECT{Right: 1280, Bottom: 800}
	s := d.app.currentSession()
	s.browse = ""
	s.assetID = "inventory-staging"
	s.runID = "in-flight"

	paint := func() { d.paintFrame(0, frame, false) }
	focus := func(want action) {
		t.Helper()
		for i := 0; i < d.hits.focusCount(); i++ {
			row, _ := d.hits.focusRect(i)
			if row.action == want {
				d.focusIndex = i
				return
			}
		}
		t.Fatalf("painted action %+v is missing from the focus chain", want)
	}

	browse := act2("browse", "orders-prod", "")
	object := act2("object", "orders-prod", "sales.orders")
	paint()
	focus(browse)
	if !d.onKeyDown(vkReturn) || s.browse != "orders-prod" {
		t.Fatal("Enter did not expand the connection")
	}
	paint()
	focus(object)
	if !d.onKeyDown(vkReturn) || s.object != "sales.orders" || s.objectAsset != "orders-prod" {
		t.Fatal("Enter did not open the object")
	}
	if s.assetID != "inventory-staging" || s.runID != "in-flight" {
		t.Fatal("object navigation changed the execution target or run")
	}
	d.connPicker.open = true
	focus(browse)
	d.onKeyDown(vkReturn)
	if s.browse != "orders-prod" {
		t.Fatal("an open connection picker allowed a stale resource row to handle Enter")
	}
}

func TestD23ExportKeepsFocusAfterChangingResultPage(t *testing.T) {
	d := d18win()
	want := act("restab", "", 1)
	d.exportDialogTarget = func(_, _ string) string {
		d.dispatch(want)
		d.focusAfterPaint = want
		return ""
	}
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled || d.focusAfterPaint != want {
		t.Fatalf("export cancel after page change: phase=%v focus=%+v", d.exportUI.phase, d.focusAfterPaint)
	}
}
