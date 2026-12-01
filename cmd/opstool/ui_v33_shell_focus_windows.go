package main

// focusView identifies the surface that owns a remembered keyboard action.
type focusView struct {
	module  module
	session int
}

func (d *nativeWindow) currentFocusView() focusView {
	view := focusView{module: d.app.module}
	if d.app.module == moduleSQL {
		view.session = d.sessionID()
	}
	return view
}

func (d *nativeWindow) focusTargetForPaint() action {
	view := d.currentFocusView()
	previous, hadPrevious := d.hits.focusRect(d.focusIndex)
	changed := d.hasPaintedFocusView && d.paintedFocusView != view
	d.paintedFocusView, d.hasPaintedFocusView = view, true
	target := d.focusAfterPaint
	if changed {
		d.focusIndex = -1
	}
	if target.kind != "" || !d.keyboardFocus {
		return target
	}
	if changed {
		return d.focusMemory[view]
	}
	if hadPrevious {
		return previous.action
	}
	return action{}
}

func (d *nativeWindow) restorePaintedFocus(target action) {
	if target.kind != "" {
		d.focusIndex = -1
		for i := 0; i < d.hits.focusCount(); i++ {
			row, _ := d.hits.focusRect(i)
			if row.action == target || sameFocusControl(row.action, target) || target.kind == "object" &&
				row.action.kind == "catalog-item" && row.action.catalog.isRelation() &&
				row.action.a == target.a && row.action.b == target.b {
				d.focusIndex = i
				break
			}
			if target.kind == "object" && row.action.kind == "sql-obj-search" {
				d.focusIndex = i
			}
		}
		d.focusAfterPaint = action{}
	}
	if !d.keyboardFocus {
		return
	}
	if row, ok := d.hits.focusRect(d.focusIndex); ok {
		if d.focusMemory == nil {
			d.focusMemory = make(map[focusView]action)
		}
		d.focusMemory[d.paintedFocusView] = row.action
	}
}

// sameFocusControl 判断两个动作是否指向同一个键盘焦点控件。
// 结果行以“可见行号 + 列”为控件身份；结果快照换代不应让同一行丢失焦点，
// 但行本身消失时必须保持无焦点（由 restorePaintedFocus 的 -1 兜底）。
func sameFocusControl(a, b action) bool {
	if a.kind != b.kind || a.a != b.a || a.b != b.b || a.n != b.n {
		return false
	}
	switch a.kind {
	case "grid-row", "cell", "row":
		return true
	case "result-copy-row":
		return a.resultRow.sourceIndex == b.resultRow.sourceIndex
	}
	return false
}
