package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV12PopupVerticalGap(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	text := "\n\n\nSELECT * FROM biz_visit_info WHERE vi"
	pane.SetText(text)
	pane.SetCaret(len(text))
	d.updateSQLCompletion(s, pane, true)
	d.drainPending()
	if !d.completionPopup.open {
		t.Skip("无候选")
	}
	_, sy := pane.ScreenPointFromPosition(d.sqlCompletion.view.ctx.Start)
	lineH := pane.LineHeightAtPosition(d.sqlCompletion.view.ctx.Start)
	var pop wapi.RECT
	wapi.GetWindowRect(d.completionPopup.hwnd, &pop)
	gap := pop.Top - (sy + lineH)
	if gap < -1 || gap > 5 {
		t.Fatalf("弹窗上沿与输入行底部间隙异常: %d", gap)
	}
	d.dismissSQLCompletion()
}
