package main

import (
	"github.com/twgh/xcgui/wapi"
	"strconv"
)

func (d *nativeWindow) homeRecent(dc uintptr, r wapi.RECT) {
	h, p, c, px := &d.home, d.painter, d.painter.col(), d.px
	r = inset(r, px(9), 0)
	w := r.Right - r.Left
	title := box(r.Left, r.Top, px(86), px(40))
	tabs := box(r.Right-min(w, px(225)), r.Top+px(7), min(w, px(225)), px(26))
	if w < px(310) {
		title.Bottom = r.Top + px(32)
		tabs = box(r.Left, title.Bottom, w, px(25))
	}
	p.textLeft(dc, title, p.font(FontPanelTitle), c.Text, "最近使用")
	p.roundRect(dc, tabs, px(radiusPanel), c.Rail)
	p.roundFrame(dc, tabs, px(radiusPanel), c.Border, 1)
	for i, name := range []string{"全部", "SQL", "API", "SSH", "追踪"} {
		b := tabs
		b.Left += int32(i) * (tabs.Right - tabs.Left) / 5
		b.Right = tabs.Left + int32(i+1)*(tabs.Right-tabs.Left)/5
		ink := c.Muted
		if i == h.filter {
			p.roundRect(dc, b, px(radiusPanel), c.Accent)
			ink = c.PrimaryText
		} else if d.hoverIn(b) {
			p.roundRect(dc, inset(b, 1, 1), px(radiusPanel), c.Hover)
			ink = c.Text
		}
		p.textCenter(dc, b, p.font(FontSub), ink, name)
		d.hits.addFocus(b, act("home", "filter", i), name)
	}
	y, rh := tabs.Bottom+px(7), px(31)
	listTop := y
	count := max(0, int((r.Bottom-y)/rh))
	h.sideLimit = max(0, len(h.items)-count)
	h.sideOffset = min(h.sideOffset, h.sideLimit)
	rowRight := r.Right
	if h.sideLimit > 0 {
		rowRight -= px(8)
	}
	rowW := rowRight - r.Left
	if len(h.items) == 0 {
		p.textCenter(dc, box(r.Left, y, w, r.Bottom-y), p.font(FontSub), c.Muted, "暂无最近使用记录")
	}
	for i := h.sideOffset; i < min(len(h.items), h.sideOffset+count); i++ {
		v := h.items[i]
		b := box(r.Left, y, rowW, rh)
		if d.hoverIn(b) {
			p.fillRect(dc, b, c.Hover)
		}
		p.hLine(dc, r.Left, y, rowW, c.SoftBorder)
		drawModuleGlyph(dc, p, box(r.Left+px(3), y+(rh-px(16))/2, px(16), px(16)), v.kind, c.Accent)
		stamp, sw := v.at.Format("01-02 15:04"), px(84)
		if rowW < px(245) {
			stamp, sw = v.at.Format("01-02"), px(42)
		}
		end := rowRight - sw
		if rowW >= px(320) {
			end -= px(50)
			p.textCenter(dc, box(end, y, px(50), rh), p.font(FontSub), c.Muted, topBarLabels[v.kind])
		}
		nameBox := box(r.Left+px(25), y, end-r.Left-px(29), rh)
		p.textLeft(dc, nameBox, p.font(FontBody), c.Text, v.name)
		hitLabel := v.name
		if v.detail != "" {
			nameW := textWidth(dc, p.font(FontBody), v.name)
			dx := nameBox.Left + nameW + px(8)
			if dx+px(24) < end {
				p.textLeft(dc, box(dx, y, end-dx, rh), p.font(FontSub), c.Muted, v.detail)
				hitLabel = v.name + " · " + v.detail
			}
		}
		p.textRight(dc, box(rowRight-sw, y, sw, rh), p.font(FontGroup), c.Muted, stamp)
		d.hits.addFocus(b, act("home", "item", i), hitLabel)
		y += rh
	}
	if h.sideLimit > 0 {
		track := box(r.Right-px(8), listTop, px(8), max(0, r.Bottom-listTop))
		h.sideBar.Vertical = true
		h.sideBar.DPI = d.dpi
		h.sideBar.SetTrack(track)
		h.sideBar.SetMetrics(int64(max(0, count)), int64(len(h.items)), int64(h.sideOffset))
		h.sideBar.Draw(p, dc, c.CardSurface, d.app.theme.dark)
		d.hits.addFocus(track, act("home", "sb-side", 0), "最近使用滚动条")
	} else {
		h.sideBar = SlimScrollBarCore{Vertical: true, DPI: d.dpi}
	}
}

func (d *nativeWindow) homeCardHeader(dc uintptr, r wapi.RECT, title, label string, a action) int32 {
	p, c, px := d.painter, d.painter.col(), d.px
	height := min(px(36), (r.Bottom-r.Top)*43/100)
	width := px(66)
	if a.a == "manage" {
		width = px(42)
	}
	link := box(r.Right-width, r.Top, width, height)
	p.textLeft(dc, box(r.Left, r.Top, link.Left-r.Left, height), p.font(FontPanelTitle), c.Text, title)
	if d.hoverIn(link) {
		p.roundRect(dc, inset(link, 0, px(3)), px(radiusPanel), c.AccentSoft)
	}
	p.textCenter(dc, link, p.font(FontSub), c.AccentText, label)
	d.hits.addFocus(link, a, label)
	d.home.anchors[a.a] = link
	p.hLine(dc, r.Left, link.Bottom, r.Right-r.Left, c.SoftBorder)
	return link.Bottom
}

func (d *nativeWindow) homeFavorites(dc uintptr, r wapi.RECT) {
	h, p, c, px := &d.home, d.painter, d.painter.col(), d.px
	r = inset(r, px(9), 0)
	y := d.homeCardHeader(dc, r, "常用资产", "管理", act("home", "manage", 0))
	rows := d.homePins()
	available := r.Bottom - y - px(2)
	count := max(1, int(available/px(26)))
	rh := min(px(32), available/int32(count))
	h.pinLimit = max(0, len(rows)-count)
	h.pinOffset = min(h.pinOffset, h.pinLimit)
	listTop := y
	listRight := r.Right
	if h.pinLimit > 0 {
		listRight -= px(8)
	}
	rowW := listRight - r.Left
	if len(rows) == 0 {
		p.textCenter(dc, box(r.Left, y, rowW, available), p.font(FontSub), c.Muted, "点击管理添加常用资产")
	}
	for _, v := range rows[h.pinOffset:min(len(rows), h.pinOffset+count)] {
		a := d.app.assetFor(v.id)
		b := box(r.Left, y, max(0, rowW-px(26)), rh)
		star := box(b.Right, y, min(px(26), max(0, listRight-b.Right)), rh)
		if d.hoverIn(b) {
			p.fillRect(dc, b, c.Hover)
		}
		if d.hoverIn(star) {
			p.fillRect(dc, star, c.Hover)
		}
		badge := topBarLabels[v.kind]
		if v.kind == moduleSQL {
			badge = driverBadgeText(a.driver)
		}
		bh := min(px(20), rh-px(2))
		tag := box(b.Left, y+(rh-bh)/2, px(36), bh)
		p.roundRect(dc, tag, px(radiusPanel), c.AccentSoft)
		p.textCenter(dc, tag, p.font(FontGroup), c.AccentText, badge)
		end := b.Right
		if b.Right-b.Left >= px(230) {
			end -= px(80)
			p.textRight(dc, box(end, y, px(80), rh), p.font(FontSub), c.Muted, a.driver)
		}
		p.textLeft(dc, box(tag.Right+px(6), y, end-tag.Right-px(9), rh), p.font(FontBodyBold), c.Text, v.name)
		p.textCenter(dc, star, p.font(FontBodyBold), c.Warning, "★")
		d.hits.addFocus(b, act2("home", "pin", v.id), v.name)
		d.hits.addFocus(star, act2("home", "unpin", v.id), "取消常用 · "+v.name)
		y += rh
	}
	if h.pinLimit > 0 {
		track := box(r.Right-px(8), listTop, px(8), max(0, r.Bottom-listTop))
		h.pinBar.Vertical = true
		h.pinBar.DPI = d.dpi
		h.pinBar.SetTrack(track)
		h.pinBar.SetMetrics(int64(max(0, count)), int64(len(rows)), int64(h.pinOffset))
		h.pinBar.Draw(p, dc, c.CardSurface, d.app.theme.dark)
		d.hits.addFocus(track, act("home", "sb-pin", 0), "常用资产滚动条")
	} else {
		h.pinBar = SlimScrollBarCore{Vertical: true, DPI: d.dpi}
	}
}

func (d *nativeWindow) homeOverview(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	y := d.homeCardHeader(dc, inset(r, px(9), 0), "资产概览", "查看全部", act2("home", "overview", "all"))
	counts := assetCategoryCounts(d.app.assets)
	w := (r.Right - r.Left) / 3
	for i, key := range []string{"sql", "api", "ssh"} {
		label := []string{"数据库", "API 集合", "SSH 主机"}[i]
		if w < px(64) {
			label = []string{"数据库", "API", "SSH"}[i]
		}
		b := box(r.Left+int32(i)*w, y, w, r.Bottom-y)
		if d.hoverIn(b) {
			p.roundRect(dc, inset(b, px(2), px(2)), px(radiusPanel), c.Hover)
		}
		mid := (b.Top + b.Bottom) / 2
		font := p.font(FontEmptyTitle)
		if b.Bottom-b.Top < px(44) {
			font = p.font(FontBodyBold)
		}
		p.textCenter(dc, box(b.Left, b.Top, w, mid-b.Top), font, c.AccentText, strconv.Itoa(counts[key]))
		p.textCenter(dc, box(b.Left, mid, w, b.Bottom-mid), p.font(FontSub), c.Muted, label)
		d.hits.addFocus(b, act2("home", "overview", key), label)
	}
}
