package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func day26ResultWindow(t *testing.T) (*nativeWindow, *session, wapi.RECT) {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(d.painter.release)
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "run", columns: []column{{key: "c", label: "值"}}}
	for i := 0; i < 24; i++ {
		s.result.rows = append(s.result.rows, cellRow{"c": fmt.Sprintf("值%02d", i)})
	}
	frame := wapi.RECT{Right: 1280, Bottom: 800}
	d.paintFrame(0, frame, false)
	return d, s, frame
}

func day26FirstRow(t *testing.T, d *nativeWindow) hitRegion {
	t.Helper()
	for _, hit := range d.hits.regions {
		if (hit.action.kind == "grid-row" || hit.action.kind == "cell") && hit.action.n == 0 {
			return hit
		}
	}
	t.Fatal("missing first result row in painted frame")
	return hitRegion{}
}

func TestDay26ResultShortcutRespectsFocus(t *testing.T) {
	d, s, frame := day26ResultWindow(t)
	d.dispatch(day26FirstRow(t, d).action)
	d.find.open = true
	d.paintFrame(0, frame, false)

	var copied []string
	write := clipboardWriter
	t.Cleanup(func() { clipboardWriter = write })
	clipboardWriter = func(_ uintptr, text string) bool {
		copied = append(copied, text)
		return true
	}
	for _, kind := range []string{"sql-obj-search", "sql-find-input", "filter", "conn-open"} {
		focusV6Action(t, d, kind, 0)
		if d.copyResultRowShortcut() || len(copied) != 0 {
			t.Fatalf("focus %s sent a result row to the clipboard", kind)
		}
	}
	focusV6Action(t, d, "result-copy-row", 0)
	d.queryClosePrompt = true
	if d.copyResultRowShortcut() {
		t.Fatal("result copy bypassed a confirmation")
	}
	d.queryClosePrompt = false
	if !d.copyResultRowShortcut() || len(copied) != 1 || copied[0] != s.result.rows[0]["c"] {
		t.Fatalf("result copy control wrote %q", copied)
	}
	d.focusIndex = -1 // Mouse-selected rows are outside the Tab chain.
	if !d.copyResultRowShortcut() || len(copied) != 2 || copied[1] != copied[0] {
		t.Fatalf("selected row shortcut wrote %q", copied)
	}
}

func TestDay26ResultRowIgnoresStaleHits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*nativeWindow, *session)
	}{
		{"replacement with same run and first row", func(_ *nativeWindow, s *session) {
			replacement := *s.result
			replacement.rows = append([]cellRow(nil), s.result.rows...)
			replacement.rows[1] = cellRow{"c": "新结果"}
			s.result = &replacement
		}},
		{"sort", func(_ *nativeWindow, s *session) { s.view.sortKey, s.view.sortAsc = "c", false }},
		{"filter", func(_ *nativeWindow, s *session) { s.view.filter = "值01" }},
		{"page", func(_ *nativeWindow, s *session) { s.view.page = 2 }},
		{"message tab", func(_ *nativeWindow, s *session) { s.view.resultTab = 1 }},
		{"other session", func(d *nativeWindow, s *session) {
			d.app.active = 1
			other := d.app.currentSession()
			other.result, other.view = s.result, s.view
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, s, _ := day26ResultWindow(t)
			if d.app.inspector {
				t.Fatal("unexpected initial inspector")
			}
			row := day26FirstRow(t, d).action
			tc.change(d, s)
			d.dispatch(row)
			if d.app.inspector || d.app.currentSession().view.selected != -1 {
				t.Fatal("stale row action changed the current selection")
			}
		})
	}
}

func TestDay26ResultRowCannotRetargetClickDuringRepaint(t *testing.T) {
	d, s, frame := day26ResultWindow(t)
	hit := day26FirstRow(t, d)
	x, y := hit.rect.Left+4, hit.rect.Top+4
	point := uintptr(x) | uintptr(y)<<16
	d.onMouseDown(point)
	replacement := *s.result
	s.result = &replacement
	d.paintFrame(0, frame, false)
	d.onMouseUp(point)
	if d.app.inspector || s.view.selected != -1 {
		t.Fatal("click started on the old result and opened the new one")
	}
	d.onMouseDown(point)
	d.onMouseUp(point)
	if !d.app.inspector || s.view.selected != 0 {
		t.Fatal("click did not open the current result")
	}
}

func TestDay26ResultExportUsesOriginalSnapshotAfterPicker(t *testing.T) {
	d := d18win()
	s := d.app.currentSession()
	dir := t.TempDir()
	path := filepath.Join(dir, "result.csv")
	d.exportDialogTarget = func(_, _ string) string {
		replacement := *s.result
		replacement.rows = []cellRow{{"a": "新结果", "b": "99"}}
		s.result = &replacement
		return path
	}
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	got, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(got), `"中文,值",42`) || strings.Contains(string(got), "新结果") {
		t.Fatalf("unexpected file after result replacement: %q, %v", got, err)
	}
	if d.exportUI.phase != exportDone || d.focusAfterPaint.kind == "export" {
		t.Fatalf("export state=%v restore target=%+v", d.exportUI.phase, d.focusAfterPaint)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("unexpected export directory state: %v, %v", files, err)
	}
}
