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
	title := "本机进程 · 工作集"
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
	p.textLeft(dc, box(r.Left, r.Top, w-px(110), px(40)), p.font(FontPanelTitle), c.Text, title)
	y := r.Top + px(40)
	line := func(fields []string, heading bool) {
		x := r.Left
		if heading {
			p.fillRect(dc, box(x, y, w, rh), c.Rail)
		}
		for i, text := range fields {
			cw := widths[i] * w / 100
			cell := box(x+px(4), y, cw-px(8), rh)
			ink := c.Text
			if heading {
				ink = c.Muted
			} else if remote && i == 4 && text != "0" {
				ink = c.Warning
			}
			if i == 0 || remote && i == 1 {
				p.textLeft(dc, cell, p.font(FontSub), ink, text)
			} else {
				p.textRight(dc, cell, p.font(FontSub), ink, text)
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

}
func (d *nativeWindow) homeItems(dc uintptr, r wapi.RECT) {
	h, p, c, px := &d.home, d.painter, d.painter.col(), d.px
	r = inset(r, px(8), 0)
	w := r.Right - r.Left
	bw := min(px(85), (w-px(50))/2)
	for i, label := range []string{"最近使用", "常用资产"} {
		d.homeButton(dc, box(r.Left+int32(i)*(bw+px(3)), r.Top+px(7), bw, px(26)), "tab", label, i, h.pins == (i == 1))
	}
	rows := h.items
	if h.pins {
		rows = d.homePins()
		d.homeButton(dc, box(r.Right-px(42), r.Top+px(7), px(42), px(26)), "manage", "管理", 0, false)
	}
	y := r.Top + px(41)
	rh := px(34)
	count := max(0, int((r.Bottom-y)/rh))
	h.sideLimit = max(0, len(rows)-count)
	h.sideOffset = min(h.sideLimit, h.sideOffset)
	if len(rows) == 0 {
		p.textCenter(dc, box(r.Left, y, w, r.Bottom-y), p.font(FontSub), c.Muted, condStr(h.pins, "点击管理添加常用资产", "暂无最近使用记录"))
	}
	for i := h.sideOffset; i < min(len(rows), h.sideOffset+count); i++ {
		v := rows[i]
		b := box(r.Left, y, w, rh)
		if d.hoverIn(b) {
			p.fillRect(dc, b, c.Hover)
		}
		p.hLine(dc, r.Left, y, w, c.SoftBorder)
		drawModuleGlyph(dc, p, box(r.Left+px(4), y+px(9), px(16), px(16)), v.kind, c.Accent)
		sub := topBarLabels[v.kind]
		if !h.pins {
			sub = v.at.Format("01-02 15:04")
		}
		sw := min(px(84), w/3)
		p.textLeft(dc, box(r.Left+px(26), y, w-sw-px(30), rh), p.font(FontBody), c.Text, v.name)
		p.textRight(dc, box(r.Right-sw, y, sw, rh), p.font(FontGroup), c.Muted, sub)
		d.hits.addFocus(b, act("home", "item", i), v.name)
		y += rh
	}
}
