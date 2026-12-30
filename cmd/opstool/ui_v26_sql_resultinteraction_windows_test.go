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
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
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
	t.Skip("旧 SQL 右侧属性抽屉的 result-copy-row 焦点回归已随抽屉移除")
	d, s, frame := day26ResultWindow(t)
	d.dispatch(day26FirstRow(t, d).action)
	// 结果行「复制本行原值」按钮位于详情栏；结果面板本身由 Ctrl+C 复制选中行。
	d.app.inspector = true
	d.find.open = true
	d.paintFrame(0, frame, false)

	var copied []string
	write := clipboardWriter
	t.Cleanup(func() { clipboardWriter = write })
	clipboardWriter = func(_ uintptr, text string) bool {
		copied = append(copied, text)
		return true
	}
	// 输入框、查找框、结果工具条按钮与连接选择器拥有焦点时都不复制结果行。
	for _, kind := range []string{"sql-obj-search", "sql-find-input", "export", "conn-open"} {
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
		// 虚拟滚动取代翻页后，不再有“旧页码命中”；等价的失效场景是结果被清空，
		// 旧行下标在新顺序里已不存在。
		{"empty result", func(_ *nativeWindow, s *session) { s.result.rows = nil }},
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
	// 现行契约：点击结果行只选中当前结果，不再自动弹出详情栏。
	if d.app.inspector || s.view.selected != 0 || s.view.selMode != selCell {
		t.Fatal("click did not select the current result")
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
