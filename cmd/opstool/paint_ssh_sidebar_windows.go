package main

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) paintSSHHosts(dc uintptr, r wapi.RECT) {
	p, px, pal := d.painter, d.px, d.ideSidePanel()
	s := &d.app.ssh
	header, search, content, footer := d.v4Geometry(r)
	p.fillRect(dc, r, pal.Surface)
	p.fillRect(dc, header, pal.Surface2)
	p.hLine(dc, header.Left, header.Bottom-1, header.Right-header.Left, pal.Border)
	bar := box(r.Left+px(14), r.Top+(header.Bottom-header.Top-px(11))/2, px(3), px(11))
	aaFillRoundRect(dc, p, bar, px(2), pal.Accent)
	p.textLeft(dc, box(bar.Right+px(8), r.Top, r.Right-bar.Right-px(76), header.Bottom-header.Top), p.panelTitle, pal.Text2, "主机浏览器")
	add := box(r.Right-px(34), bar.Top-px(6), px(24), px(24))
	refresh := box(add.Left-px(30), add.Top, px(24), px(24))
	switch s.sidebar.tab {
	case sshSidebarHosts:
		v4IconButton(d, dc, refresh, pal, func(ir wapi.RECT) { v4RefreshIcon(dc, ir, pal.Text3) })
		d.hits.addFocus(refresh, act("ssh-host-refresh", "", 0), "刷新主机")
		v4IconButton(d, dc, add, pal, func(ir wapi.RECT) { v4PlusIcon(dc, ir, pal.Text3) })
		d.hits.addFocus(add, act("ssh-host-new", "", 0), "新建主机")
	case sshSidebarSnippets:
		v4IconButton(d, dc, add, pal, func(ir wapi.RECT) { v4PlusIcon(dc, ir, pal.Text3) })
		d.hits.addFocus(add, act("ssh-snippet-new", "", 0), "新建命令片段")
	}
	s.filterRect = search
	d.hits.addFocus(search, act("ssh-host-filter", "", 0), d.sidebarFilterCue(sidebarFilterSSH))
	d.paintSSHHostSearch(dc, search)
	s.sidebar.view = box(r.Left, content.Top, r.Right-r.Left, footer.Top-content.Top)
	d.paintSSHSidebarRows(dc, content, pal)

	p.fillRect(dc, footer, pal.Surface2)
	p.hLine(dc, footer.Left, footer.Top, footer.Right-footer.Left, pal.Border)
	labels := [...]string{"主机", "片段", "历史"}
	icons := [...]func(uintptr, wapi.RECT, uint32){v4DatabaseIcon, nil, v4ClockIcon}
	for i, label := range labels {
		btn := d.v4TabRect(r, i)
		fill, frame, fg := pal.Surface, pal.BorderStrong, pal.Text2
		if s.sidebar.tab == i {
			fill, frame, fg = pal.AccentSoft, blendColor(pal.AccentSoft, pal.Accent, 0.35), pal.Accent
		} else if d.hoverIn(btn) {
			fill = pal.Surface3
		}
		aaFillRoundRect(dc, p, btn, px(7), fill)
		aaStrokeRoundRect(dc, p, btn, px(7), frame, 1)
		labelW := textWidth(dc, p.status, label)
		iconW := px(13)
		if btn.Right-btn.Left >= labelW+iconW+px(16) {
			x := (btn.Left + btn.Right - labelW - iconW - px(6)) / 2
			icon := box(x, (btn.Top+btn.Bottom-iconW)/2, iconW, iconW)
			if icons[i] != nil {
				icons[i](dc, icon, fg)
			} else {
				v4StarIcon(dc, icon, fg, false)
			}
			p.textLeft(dc, box(icon.Right+px(6), btn.Top, labelW+px(2), btn.Bottom-btn.Top), p.status, fg, label)
		} else {
			p.textCenter(dc, btn, p.status, fg, label)
		}
		d.hits.addFocus(btn, act("ssh-sidebar-tab", "", i), label)
	}
}

func (d *nativeWindow) paintSSHSidebarRows(dc uintptr, view wapi.RECT, pal v4Palette) {
	s := &d.app.ssh
	p, px := d.painter, d.px
	needle := lowerTrim(d.sidebarFilterKeyword(sidebarFilterSSH))
	type rowItem struct {
		id, title, detail, when string
		hostIndex               int
	}
	var rows []rowItem
	var kind, empty string
	switch s.sidebar.tab {
	case sshSidebarHosts:
		kind, empty = "ssh-host", "暂无主机"
		for _, i := range s.sshFilteredHosts() {
			h := s.hosts[i]
			rows = append(rows, rowItem{h.id, h.name, sshDisplayAddress(h), "", i})
		}
	case sshSidebarSnippets:
		kind, empty = "ssh-snippet", "暂无命令片段"
		for _, item := range s.sidebar.Snippets {
			if sidebarFilterContains(strings.ToLower(item.Name+" "+item.Command), needle) {
				rows = append(rows, rowItem{item.ID, item.Name, strings.SplitN(item.Command, "\n", 2)[0], "", -1})
			}
		}
	case sshSidebarHistory:
		kind, empty = "ssh-history", "暂无连接历史"
		for _, item := range s.sidebar.History {
			if sidebarFilterContains(strings.ToLower(item.Name+" "+item.Address), needle) {
				rows = append(rows, rowItem{item.HostID, item.Name, item.Address, item.ConnectedAt.Local().Format("01-02 15:04"), -1})
			}
		}
	}
	rowH := px(sshHostRowH)
	s.hostScroll = max(0, min(s.hostScroll, len(rows)*int(rowH)-int(view.Bottom-view.Top)))
	if blockedRect(view) {
		return
	}
	if len(rows) == 0 {
		if s.sidebar.tab == sshSidebarHosts {
			d.paintSSHHostsEmpty(dc, view, needle != "")
			return
		}
		if needle != "" {
			empty = "没有匹配的记录"
		}
		y := (view.Top+view.Bottom)/2 - px(20)
		p.textCenter(dc, box(view.Left, y, view.Right-view.Left, px(20)), p.status, pal.Text3, empty)
		if s.sidebar.tab == sshSidebarSnippets && needle == "" {
			btn := box((view.Left+view.Right-px(130))/2, y+px(28), px(130), px(28))
			drawSecondaryButton(dc, p, d.painter.col(), btn, "+ 新建命令片段", true, d.hoverIn(btn))
			d.hits.addFocus(btn, act("ssh-snippet-new", "", 0), "新建命令片段")
		}
		return
	}
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(view.Left), uintptr(view.Top), uintptr(view.Right), uintptr(view.Bottom))
		defer gdiRestoreDC.Call(dc, saved)
	}
	for i, item := range rows {
		y := view.Top + int32(i)*rowH - int32(s.hostScroll)
		if y+rowH <= view.Top {
			continue
		}
		if y >= view.Bottom {
			break
		}
		row := box(view.Left, y, view.Right-view.Left, rowH-px(2))
		a := act(kind, item.id, 0)
		d.hits.addFocus(intersectRect(row, view), a, item.title)
		if item.hostIndex >= 0 {
			d.paintSSHHostRow(dc, row, view, s.hosts[item.hostIndex], item.hostIndex == s.hostSel, pal)
			continue
		}
		if s.sidebar.tab == sshSidebarHistory && s.sidebar.historySel == item.id {
			aaFillRoundRect(dc, p, row, px(7), pal.AccentSoft)
		} else if d.hoverIn(row) {
			aaFillRoundRect(dc, p, row, px(7), pal.Surface3)
		}
		icon := box(row.Left+px(9), row.Top+px(15), px(14), px(14))
		if s.sidebar.tab == sshSidebarHistory {
			v4ClockIcon(dc, icon, pal.Text3)
		} else {
			v4StarIcon(dc, icon, pal.Text3, false)
		}
		text := icon.Right + px(8)
		titleW := row.Right - text - px(8)
		if item.when != "" {
			whenW := textWidth(dc, p.status, item.when) + px(3)
			p.textRight(dc, box(row.Right-px(8)-whenW, row.Top+px(4), whenW, px(18)), p.status, pal.Text3, item.when)
			titleW -= whenW + px(8)
		}
		p.textLeft(dc, box(text, row.Top+px(4), titleW, px(18)), p.bodyStrong, pal.Text, item.title)
		p.textLeft(dc, box(text, row.Top+px(23), row.Right-text-px(8), px(16)), p.status, pal.Text3, item.detail)
	}
}

func (d *nativeWindow) paintSSHHostRow(dc uintptr, row, view wapi.RECT, host sshHost, selected bool, pal v4Palette) {
	p, px := d.painter, d.px
	fill := pal.Surface
	active := d.app.ssh.activeSession()
	if selected || active != nil && active.hostID == host.id {
		fill = pal.AccentSoft
	} else if d.hoverIn(row) {
		fill = pal.Surface3
	}
	aaFillRoundRect(dc, p, row, px(7), fill)
	label, badgeColor := sshHostBadgeText(host), pal.Accent
	if label == "KEY" {
		badgeColor = rgb(0x27, 0x68, 0x87)
	}
	badge := box(row.Left+px(9), (row.Top+row.Bottom-px(20))/2, px(22), px(20))
	aaFillRoundRect(dc, p, badge, px(5), badgeColor)
	p.textCenter(dc, badge, p.badge, rgb(255, 255, 255), label)
	if d.sshHostConnected(host.id) {
		x, y := badge.Right-px(1), badge.Bottom-px(1)
		aaCircleFill(dc, x, y, px(5), fill)
		aaCircleFill(dc, x, y, px(3), pal.Green)
	}
	more := box(row.Right-px(31), (row.Top+row.Bottom-px(22))/2, px(23), px(22))
	moreFill := blendColor(fill, pal.Text3, 0.08)
	if d.hoverIn(more) {
		moreFill = blendColor(fill, pal.Text3, 0.19)
	}
	aaFillRoundRect(dc, p, more, px(5), moreFill)
	for offset := int32(-4); offset <= 4; offset += 4 {
		aaCircleFill(dc, (more.Left+more.Right)/2+px(offset), (more.Top+more.Bottom)/2, px(1), pal.Text3)
	}
	x := badge.Right + px(9)
	p.textLeft(dc, box(x, row.Top+px(5), more.Left-x-px(5), px(18)), p.bodyStrong, pal.Text, host.name)
	p.textLeft(dc, box(x, row.Top+px(24), more.Left-x-px(5), px(15)), p.status, pal.Text3, sshDisplayAddress(host))
	d.hits.addFocus(intersectRect(more, view), act("ssh-host-more", host.id, 0), host.name+" · 更多")
}

func (d *nativeWindow) sshHostConnected(id string) bool {
	for _, sess := range d.app.ssh.sessions {
		if sess.hostID == id && sess.status == sshConnected {
			return true
		}
	}
	return false
}

func (d *nativeWindow) paintSSHHostSearch(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ideSidePanel(), d.px
	focused := false
	if h := d.sidebarFilter.sshHwnd; h != 0 {
		f, _, _ := uiaNativeFocus.Call()
		focused = f == h
	}
	frame := pal.BorderStrong
	if focused {
		frame = pal.Accent
	}
	aaFillRoundRect(dc, p, r, px(7), d.ideSearchFill())
	aaStrokeRoundRect(dc, p, r, px(7), frame, condI32(focused, 2, 1))
	icon := box(r.Left+px(9), (r.Top+r.Bottom-px(13))/2, px(13), px(13))
	v4SearchIcon(dc, icon, pal.Text3)
	value := d.sidebarFilterKeyword(sidebarFilterSSH)
	if !d.sidebarFilterEditActive(sidebarFilterSSH) {
		text := box(r.Left+px(28), r.Top, r.Right-r.Left-px(36), r.Bottom-r.Top)
		if value == "" {
			p.textLeft(dc, text, p.body, pal.Text3, d.sidebarFilterCue(sidebarFilterSSH))
		} else {
			p.textLeft(dc, text, p.body, pal.Text, value)
		}
	}
	if value != "" {
		clear := box(r.Right-px(26), (r.Top+r.Bottom-px(18))/2, px(18), px(18))
		if d.hoverIn(clear) {
			aaFillRoundRect(dc, p, clear, px(4), pal.AccentSoft)
		}
		aaLine(dc, clear.Left+px(5), clear.Top+px(5), clear.Right-px(5), clear.Bottom-px(5), pal.Text3, 1.3)
		aaLine(dc, clear.Left+px(5), clear.Bottom-px(5), clear.Right-px(5), clear.Top+px(5), pal.Text3, 1.3)
		d.hits.addFocus(clear, act("ssh-host-filter-clear", "", 0), "清空筛选")
	}
}
