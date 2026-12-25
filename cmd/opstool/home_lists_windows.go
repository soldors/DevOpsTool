package main

import (
	"fmt"
	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) homePrograms(dc uintptr, r wapi.RECT) {
	h, p, c, px := &d.home, d.painter, d.painter.col(), d.px
	last := h.latest()
	remote := h.target != ""
	r = inset(r, px(10), 0)
	rows := last.Programs
	if remote && h.host != "" {
		rows = nil
		for _, v := range last.Programs {
			if v.Host == h.host {
				rows = append(rows, v)
			}
		}
	}
	title := "本机进程 · 专用内存"
	labels := []string{"进程名", "PID", "线程", "内存 MB"}
	widths := []int32{41, 20, 16, 23}
	if remote {
		title = "SQL 程序 · 可见会话"
		labels = []string{"应用程序", "客户端主机", "连接", "活跃", "阻塞", "最长秒"}
		if a := d.app.assetFor(h.target); a != nil && a.driver == "MySQL" {
			labels[0] = "账号"
		}
		widths = []int32{25, 25, 11, 11, 11, 17}
		d.homeButton(dc, box(r.Right-px(105), r.Top+px(7), px(105), px(26)), "hosts", firstNonEmpty(h.host, "全部主机")+" ▾", 0, false)
	}
	rh := px(30)
	count := max(0, int((r.Bottom-r.Top-px(70))/rh))
	h.limit = max(0, len(rows)-count)
	h.offset = min(h.offset, h.limit)
	if h.limit > 0 {
		title += fmt.Sprintf("  %d–%d / %d", h.offset+1, h.offset+count, len(rows))
	}
	w := r.Right - r.Left
	if h.limit > 0 {
		w -= px(8) // reserve right gutter for the slim scrollbar
	}
	tw := w
	if remote {
		tw -= px(110)
		if tw < px(170) {
			title = "SQL 程序"
		}
	}
	p.textLeft(dc, box(r.Left, r.Top, tw, px(40)), p.font(FontPanelTitle), c.Text, title)
	y := r.Top + px(40)
	line := func(fields []string, heading bool) {
		x := r.Left
		if heading {
			p.fillRect(dc, box(x, y, w, rh), c.Rail)
		}
		if remote && w < px(390) {
			widths = []int32{39, 15, 15, 15, 16}
			fields = []string{fields[0], fields[2], fields[3], fields[4], fields[5]}
			if heading {
				fields = []string{labels[0], "连接", "活跃", "阻塞", "秒"}
			}
		} else if !remote && w < px(285) {
			widths = []int32{44, 25, 31}
			fields = []string{fields[0], fields[1], fields[3]}
			if heading {
				fields[2] = "MB"
			}
		}
		for i, text := range fields {
			cw := widths[i] * w / 100
			cell := box(x+px(4), y, cw-px(8), rh)
			ink := c.Text
			if heading {
				ink = c.Muted
			} else if remote && i == len(fields)-2 && text != "0" {
				ink = c.Warning
			}
			if i == 0 || remote && len(fields) == 6 && i == 1 {
				p.textLeft(dc, cell, p.font(FontSub), ink, text)
			} else if heading {
				p.textRight(dc, cell, p.font(FontSub), ink, text)
			} else {
				// 数值列统一等宽字体，消除定时刷新时的横向抖动。
				p.textRight(dc, cell, p.tableMono, ink, text)
			}
			x += cw
		}
		y += rh
		p.hLine(dc, r.Left, y-1, w, c.SoftBorder)
	}
	line(labels, true)
	if len(rows) == 0 {
		msg := condStr(remote, "暂无可见会话", "暂无进程数据")
		if h.mon.Refreshing {
			msg = "正在采集…"
		} else if last.Warning != "" {
			msg = last.Warning
		}
		p.textCenter(dc, box(r.Left, y, w, r.Bottom-y), p.font(FontSub), c.Muted, msg)
	}
	for _, v := range rows[h.offset:min(len(rows), h.offset+count)] {
		if remote {
			line([]string{v.Name, v.Host, fmt.Sprint(v.Sessions), fmt.Sprint(v.Active), fmt.Sprint(v.Blocked), fmt.Sprintf("%.1f", v.Seconds)}, false)
		} else {
			line([]string{v.Name, fmt.Sprint(v.PID), fmt.Sprint(v.Threads), fmt.Sprintf("%.1f", float64(v.Bytes)/1048576)}, false)
		}
	}
	if h.limit > 0 {
		trackTop := r.Top + px(40) + rh
		track := box(r.Right-px(8), trackTop, px(8), max(0, r.Bottom-trackTop))
		h.progBar.Vertical = true
		h.progBar.DPI = d.dpi
		h.progBar.SetTrack(track)
		h.progBar.SetMetrics(int64(max(0, count)), int64(len(rows)), int64(h.offset))
		h.progBar.Draw(p, dc, c.CardSurface, d.app.theme.dark)
		d.hits.addFocus(track, act("home", "sb-prog", 0), "本机进程滚动条")
	} else {
		h.progBar = SlimScrollBarCore{Vertical: true, DPI: d.dpi}
	}
}
