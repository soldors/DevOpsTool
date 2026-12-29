package main

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

type confirmNotice struct {
	modalText
	message string
}

func noticeOptions(title string, dpi, workW, workH int32, theme themeState) host.Options {
	if dpi <= 0 {
		dpi = 96
	}
	return host.Options{Title: title, Theme: modalTheme(theme),
		Width: max(240, min(480, workW*96/dpi-24)), Height: max(150, min(320, workH*96/dpi-24)), MinHeight: 150}
}

func showConfirmNotice(title, message string, dpi int32, theme themeState) bool {
	work := monitorInfo(0).RcWork
	opts := noticeOptions(title, dpi, work.Right-work.Left, work.Bottom-work.Top, theme)
	return host.Run(func(a *host.App) error {
		_, err := a.Open(opts, &confirmNotice{message: message})
		return err
	}) == nil
}

func (n *confirmNotice) Draw(f *host.Frame) {
	b, px := f.Bounds, f.Px
	body := gfx.Rect{Left: b.Left + px(18), Top: b.Top + px(8), Right: b.Right - px(12), Bottom: b.Bottom - px(56)}
	n.draw(f, body, gfx.FontBody, n.message)
	dialogButton(f, 1, dialogBox(b.Right-px(102), b.Bottom-px(44), px(84), px(30)), "确定", widget.Primary)
}

func (n *confirmNotice) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if cmd == 1 {
		w.Close()
	}
}

func (n *confirmNotice) KeyDown(w *host.Window, key uint32) bool {
	if key == 13 || key == 27 || key == 32 {
		w.Close()
		return true
	}
	return n.modalScroll.KeyDown(w, key)
}
