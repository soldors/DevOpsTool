package main

import "github.com/twgh/xcgui/wapi"

func (s *session) resultPaneAvailable() bool {
	return s != nil && (s.editTable != nil || s.result != nil || s.running || s.status != statusIdle ||
		s.planText != "" || s.view.resultTab != resultTabResults)
}

func (s *session) resultPaneExpanded() bool {
	return s.resultPaneAvailable() && (s.editTable != nil || !s.view.resultPaneCollapsed)
}

func (d *nativeWindow) revealResultPane(s *session) {
	s.view.resultPaneCollapsed = false
	d.syncResultPaneLayout(s)
}

// Sync the native editor bounds only when the active tab changes pane shape.
// An execution finishing in another tab must not resize the active editor.
func (d *nativeWindow) syncResultPaneLayout(s *session) {
	if d.app.module != moduleSQL || s == nil || s != d.app.currentSession() {
		return
	}
	expanded := s.resultPaneExpanded()
	reveal := s.resultPaneAvailable() && !expanded
	if expanded != (d.layout.results != (wapi.RECT{})) ||
		reveal != (d.layout.resultReveal != (wapi.RECT{})) {
		d.relayout()
	}
}

func (d *nativeWindow) toggleResultPane(a action) {
	s := d.app.currentSession()
	if d.app.module != moduleSQL || !s.resultPaneAvailable() || s.id != a.n || s.editTable != nil {
		return
	}
	d.finishGridCellInput(true)
	d.endGridDrag()
	d.endGridSelection(true)
	d.gridScrollbarLeaveHover()
	d.closeContextMenu()
	d.closeToolPopup()
	d.sqlHistory = sqlHistoryState{}
	d.gridPaint = resultGridPaint{}
	d.gridFocused = false
	s.view.resultPaneCollapsed = !s.view.resultPaneCollapsed
	d.focusAfterPaint = a
	d.relayout()
}

func resultPaneToggleLabel(expanded bool) string {
	if expanded {
		return "收起结果区"
	}
	return "展开结果区"
}

// resultPaneToggleWidth sizes the toggle from its actual label so wide DPI
// fonts never truncate. Narrow result panes keep the 28px icon-only control.
func (d *nativeWindow) resultPaneToggleWidth(dc uintptr, expanded bool, available int32) int32 {
	px := d.px
	if available < px(630) {
		return px(28)
	}
	return max(px(110), textWidth(dc, d.painter.body, resultPaneToggleLabel(expanded))+px(38))
}

func (d *nativeWindow) paintResultPaneToggle(dc uintptr, r wapi.RECT, s *session, expanded bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	label := resultPaneToggleLabel(expanded)
	d.toolbarAction(dc, r, "", true, d.hoverIn(r))
	cx, cy := r.Left+px(14), (r.Top+r.Bottom)/2
	dy := px(3)
	if !expanded {
		dy = -dy
	}
	if r.Right-r.Left >= px(90) {
		p.textLeft(dc, box(r.Left+px(27), r.Top, r.Right-r.Left-px(35), r.Bottom-r.Top), p.body, c.Text, label)
	}
	aaLine(dc, cx-px(4), cy-dy/2, cx, cy+dy/2, c.Text, 1.4)
	aaLine(dc, cx, cy+dy/2, cx+px(4), cy-dy/2, c.Text, 1.4)
	d.hits.addFocus(r, act("result-pane-toggle", "", s.id), label)
}
