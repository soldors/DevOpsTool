package main

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestConfirmNoticeWrapsLongPathInsideWorkArea(t *testing.T) {
	dc := acquireDC(0)
	if dc == 0 {
		t.Fatal("cannot acquire the screen DC")
	}
	defer freeDC(0, dc)
	d := &nativeWindow{dpi: 192}
	d.painter.body = makeSpecFont(fontBody, d.dpi)
	defer procDeleteObject.Call(d.painter.body)
	path := `C:\OpsTool\` + strings.Repeat(`长工作区目录\`, 60) + "workbench"
	area := box(-640, 0, 640, 480)
	d.confirm = d.layoutConfirmNotice(dc, "工作区已在使用", "工作区目录\n"+path, area)
	notice := d.confirm.notice
	if strings.Join(notice.lines[1:], "") != path {
		t.Fatal("wrapped lines did not preserve the full path")
	}
	if d.confirm.w >= area.Right-area.Left || d.confirm.h >= area.Bottom-area.Top || !notice.scroll.Visible {
		t.Fatalf("notice dimensions %dx%d, scroll visible %t", d.confirm.w, d.confirm.h, notice.scroll.Visible)
	}
	for _, line := range notice.lines {
		if textWidth(dc, d.painter.body, line) > d.confirm.w-d.px(52) {
			t.Fatalf("line does not fit the body: %q", line)
		}
	}
	for range notice.lines {
		d.confirmNoticeInput(0, wapi.WM_KEYDOWN, vkDown, 0)
	}
	if notice.scroll.Pos+notice.scroll.Viewport != int64(len(notice.lines)) {
		t.Fatal("keyboard scrolling did not reach the last line")
	}
}
