package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestD22ExportRestoresControlAfterFilePicker(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		name := "cancel"
		if confirm {
			name = "confirm"
		}
		t.Run(name, func(t *testing.T) {
			d := makeAnchorWindow()
			t.Cleanup(func() { p17ReleaseWindowGDI(d) })
			d.hwnd = 1
			d.mock = newMockService()
			d.app.module = moduleSQL
			d.paintHover = &d.windowHover
			s := d.app.currentSession()
			s.view.resultTab = 0
			s.result = &resultSnapshot{
				status: statusDone, runID: "saved-result",
				columns: []column{{key: "c", label: "Column"}}, rows: []cellRow{{"c": "value"}},
			}
			action := act("export", "", 0)
			frame := wapi.RECT{Right: 1000, Bottom: 720}
			d.paintFrame(0, frame, false)
			target := filepath.Join(t.TempDir(), "saved.csv")
			pickerCalls := 0
			d.exportDialogTarget = func(_, _ string) string {
				pickerCalls++
				// A modal dialog pumps paints while its original action is disabled.
				d.paintFrame(0, frame, false)
				d.focusIndex = -1
				if confirm {
					return target
				}
				return ""
			}

			d.dispatch(action)
			if confirm {
				t.Cleanup(func() {
					if d.exportUI.busy() {
						waitExport(t, d)
					}
				})
			}
			if d.focusAfterPaint != action {
				t.Fatalf("focus target after the picker = %+v, want %+v", d.focusAfterPaint, action)
			}
			d.paintFrame(0, frame, false)
			if hit, ok := d.hits.focusRect(d.focusIndex); !ok || hit.action != action {
				t.Fatalf("restored hit = %+v", hit.action)
			}
			if confirm {
				// A completed background write must respect later user focus.
				d.focusIndex = 0
				waitExport(t, d)
				d.paintFrame(0, frame, false)
				if d.focusIndex != 0 {
					t.Fatalf("completed write moved focus: %d", d.focusIndex)
				}
				if _, err := os.Stat(target); err != nil || d.exportUI.phase != exportDone {
					t.Fatalf("export did not finish: phase=%d err=%v", d.exportUI.phase, err)
				}
			} else if !d.onKeyDown(vkReturn) || pickerCalls != 2 || d.exportUI.phase != exportCanceled {
				t.Fatalf("Enter did not reopen the canceled picker: calls=%d phase=%d", pickerCalls, d.exportUI.phase)
			}
		})
	}
}

func TestD22ExportLeavesNewSessionFocusAlone(t *testing.T) {
	d := d18win()
	d.exportDialogTarget = func(_, _ string) string {
		d.app.active = 1
		d.focusAfterPaint = act("restab", "", 2)
		return ""
	}
	d.exportCSV()
	if d.focusAfterPaint != act("restab", "", 2) {
		t.Fatalf("export replaced the new session focus: %+v", d.focusAfterPaint)
	}
}
