package main

import "testing"

func TestDay28ResultArrowsFollowGridFocus(t *testing.T) {
	d, s, frame := day26ResultWindow(t)
	d.find.open = true
	d.paintFrame(0, frame, false)

	for _, kind := range []string{"sql-obj-search", "sql-find-input", "conn-open", "export"} {
		focusV6Action(t, d, kind, 0)
		d.onKeyDown(vkDown)
		if s.view.selected != -1 {
			t.Fatalf("%s focus moved the result selection: %d", kind, s.view.selected)
		}
	}

	// 表格行焦点（虚拟滚动的实际焦点单元）才移动选中。
	focusV6Action(t, d, "grid-row", 0)
	if !d.onKeyDown(vkDown) || s.view.selected != 0 || !d.onKeyDown(vkDown) || s.view.selected != 1 {
		t.Fatalf("result-grid arrows did not select sequential rows: %d", s.view.selected)
	}
	d.queryClosePrompt = true
	d.onKeyDown(vkDown)
	if s.view.selected != 1 {
		t.Fatal("result navigation changed selection while confirmation was open")
	}
}

func TestDay28ResultCopyMouseIdentity(t *testing.T) {
	t.Skip("旧 SQL 右侧属性抽屉的 result-copy-row 命中已随抽屉移除")
	for _, name := range []string{"same row", "snapshot replaced before repaint", "snapshot replaced after repaint", "selected row changed", "release only"} {
		t.Run(name, func(t *testing.T) {
			d, s, frame := day26ResultWindow(t)
			d.app.inspector = true
			d.dispatch(day26FirstRow(t, d).action)
			d.paintFrame(0, frame, false)
			focusV6Action(t, d, "result-copy-row", 0)
			hit, _ := d.hits.focusRect(d.focusIndex)
			point := uintptr(hit.rect.Left+4) | uintptr(hit.rect.Top+4)<<16
			var copied []string
			write := clipboardWriter
			t.Cleanup(func() { clipboardWriter = write })
			clipboardWriter = func(_ uintptr, text string) bool {
				copied = append(copied, text)
				return true
			}
			if name != "release only" {
				d.onMouseDown(point)
			}
			switch name {
			case "snapshot replaced before repaint", "snapshot replaced after repaint":
				next := *s.result
				next.rows = []cellRow{{"c": "new result"}}
				s.result = &next
				if name == "snapshot replaced after repaint" {
					d.paintFrame(0, frame, false)
				}
			case "selected row changed":
				s.view.selected = 1
			}
			d.onMouseUp(point)
			if name == "same row" {
				if len(copied) != 1 || copied[0] != s.result.rows[0]["c"] {
					t.Fatalf("copy wrote %q", copied)
				}
			} else if len(copied) != 0 {
				t.Fatalf("stale mouse interaction wrote %q", copied)
			}
		})
	}
}
