package main

// v12 补全弹窗定位：词首对齐 / 屏幕坐标 / 不越界。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV12CompletionPopupAlignedToWordStart(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	text := "SELECT * FROM biz_visit_info WHERE vis"
	pane.SetText(text)
	pane.SetCaret(len(text))
	d.updateSQLCompletion(s, pane, true)
	d.drainPending()
	if !d.completionPopup.open || d.completionPopup.hwnd == 0 {
		t.Skip("补全弹窗未打开（无候选）")
	}
	ctx := d.sqlCompletion.view.ctx
	sx, sy := pane.ScreenPointFromPosition(ctx.Start)
	var popup wapi.RECT
	wapi.GetWindowRect(d.completionPopup.hwnd, &popup)
	textOffset := d.px(4 + 8 + 16 + 8)
	if diff := int(popup.Left + textOffset - sx); diff < int(d.px(32)) || diff > int(d.px(38)) {
		t.Fatalf("弹窗水平偏移异常: popupLeft=%d offset=%d wordX=%d diff=%d", popup.Left, textOffset, sx, diff)
	}
	if popup.Top <= sy {
		t.Fatalf("弹窗未在光标行下方: popupTop=%d wordY=%d", popup.Top, sy)
	}
	if popup.Left == 0 && popup.Top == 0 {
		t.Fatal("弹窗仍钉在 (0,0)")
	}
	d.dismissSQLCompletion()
}
