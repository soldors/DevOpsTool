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
	add := box(r.Right-px(34), bar.Top-px(6), px(24), px(24))
	refresh := box(add.Left-px(30), add.Top, px(24), px(24))
	importBtn := box(refresh.Left-px(4)-px(40), add.Top, px(40), px(24))
	titleRight := add.Left - px(4)
	if s.sidebar.tab == sshSidebarHosts {
		titleRight = importBtn.Left - px(6)
	}
	p.textLeft(dc, box(bar.Right+px(8), r.Top, max(0, titleRight-(bar.Right+px(8))), header.Bottom-header.Top), p.panelTitle, pal.Text2, "主机浏览器")
	switch s.sidebar.tab {
	case sshSidebarHosts:
		if d.hoverIn(importBtn) {
			aaFillRoundRect(dc, p, importBtn, px(RadiusControl), pal.Surface3)
		}
		p.textCenter(dc, importBtn, p.status, pal.Text2, "导入")
		d.hits.addFocus(importBtn, act("ssh-config-import", "", 0), "导入 SSH Config…")
		v4IconButton(d, dc, refresh, pal, func(ir wapi.RECT) { v4RefreshIcon(dc, ir, pal.Text3) })
		d.hits.addFocus(refresh, act("ssh-host-refresh", "", 0), "刷新主机")
		v4IconButton(d, dc, add, pal, func(ir wapi.RECT) { v4PlusIcon(dc, ir, pal.Text3) })
		s.sidebar.newAnchor = add
		d.hits.addFocus(add, act("ssh-host-new", "", 0), "新建主机或分组")
	case sshSidebarSnippets:
		v4IconButton(d, dc, add, pal, func(ir wapi.RECT) { v4PlusIcon(dc, ir, pal.Text3) })
		d.hits.addFocus(add, act("ssh-snippet-new", "", 0), "新建命令片段")
	}
	s.filterRect = search
	d.hits.addFocus(search, act("ssh-host-filter", "", 0), d.sidebarFilterCue(sidebarFilterSSH))
	d.paintSSHHostSearch(dc, search)
	s.sidebar.view = box(r.Left, content.Top, r.Right-r.Left, footer.Top-content.Top)
	d.paintSSHSidebarRows(dc, content, pal)

	d.paintSidebarSegments(dc, r, footer, pal, s.sidebar.tab, [3]sidebarSegment{
		{"主机", v4DatabaseIcon, act("ssh-sidebar-tab", "", sshSidebarHosts)},
		{"片段", v4FavoriteSegmentIcon, act("ssh-sidebar-tab", "", sshSidebarSnippets)},
		{"历史", v4ClockIcon, act("ssh-sidebar-tab", "", sshSidebarHistory)},
	})
}

func (d *nativeWindow) paintSSHSidebarRows(dc uintptr, view wapi.RECT, pal v4Palette) {
	s := &d.app.ssh
	p, px := d.painter, d.px
	needle := lowerTrim(d.sidebarFilterKeyword(sidebarFilterSSH))
	rowH := px(sshHostRowH)
	groupH := px(sshGroupRowH)
	if s.sidebar.tab == sshSidebarHosts {
		groups := s.sshHostGroups(needle)
		if blockedRect(view) {
			return
		}
		if len(groups) == 0 {
			d.paintSSHHostsEmpty(dc, view, needle != "")
			return
		}
		totalH := int32(0)
		for _, g := range groups {
			if !g.Flat {
				totalH += groupH
			}
			if !g.Collapsed {
				totalH += int32(len(g.Hosts)) * rowH
			}
		}
		s.hostScroll = max(0, min(s.hostScroll, int(totalH-(view.Bottom-view.Top))))
		saved, _, _ := gdiSaveDC.Call(dc)
		if saved != 0 {
			gdiIntersectClipRect.Call(dc, uintptr(view.Left), uintptr(view.Top), uintptr(view.Right), uintptr(view.Bottom))
			defer gdiRestoreDC.Call(dc, saved)
		}
		y := view.Top - int32(s.hostScroll)
		for _, g := range groups {
			if !g.Flat && y+groupH > view.Top && y < view.Bottom {
				row := box(view.Left, y, view.Right-view.Left, groupH)
				d.hits.addFocus(intersectRect(row, view), act("ssh-group", g.Name, 0), g.Label)
				d.paintSSHGroupHeader(dc, row, g, pal)
			}
			if !g.Flat {
				y += groupH
			}
			if g.Collapsed {
				continue
			}
			for _, hi := range g.Hosts {
				if y+rowH > view.Top && y < view.Bottom {
					row := box(view.Left, y, view.Right-view.Left, rowH-px(2))
					d.hits.addFocus(intersectRect(row, view), act("ssh-host", s.hosts[hi].id, 0), s.hosts[hi].name)
					d.paintSSHHostRow(dc, row, view, s.hosts[hi], hi == s.hostSel, pal)
				}
				y += rowH
			}
		}
		return
	}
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
			if sidebarFilterContains(strings.ToLower(item.Name+" "+item.Group+" "+item.Command), needle) {
				detail := strings.SplitN(item.Command, "\n", 2)[0]
				if strings.TrimSpace(item.Group) != "" {
					detail = item.Group + " · " + detail
				}
				rows = append(rows, rowItem{item.ID, item.Name, detail, "", -1})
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
	s.hostScroll = max(0, min(s.hostScroll, len(rows)*int(rowH)-int(view.Bottom-view.Top)))
	if blockedRect(view) {
		return
	}
	if len(rows) == 0 {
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

// paintSSHGroupHeader 绘制可折叠分组标题：箭头 + 分组名 + 数量。
func (d *nativeWindow) paintSSHGroupHeader(dc uintptr, row wapi.RECT, g sshHostGroup, pal v4Palette) {
	p, px := d.painter, d.px
	if d.hoverIn(row) {
		aaFillRoundRect(dc, p, row, px(6), pal.Surface3)
	}
	drawChevron(dc, p, row.Left+px(16), (row.Top+row.Bottom)/2, px(4), !g.Collapsed, pal.Text3)
	p.textLeft(dc, box(row.Left+px(28), row.Top, row.Right-row.Left-px(62), row.Bottom-row.Top),
		p.bodyStrong, pal.Text2, g.Label)
	p.textRight(dc, box(row.Right-px(32), row.Top, px(22), row.Bottom-row.Top),
		p.status, pal.Text3, itoa(len(g.Hosts)))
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
	// 环境色条（仅语义主题色）：生产 Danger / 测试 Accent / 开发 Success / 自定义 Muted。
	if bar := box(row.Left+px(3), row.Top+px(9), px(3), row.Bottom-row.Top-px(18)); bar.Bottom > bar.Top {
		aaFillRoundRect(dc, p, bar, px(2), envRiskColor(d.painter.col(), host.env))
	}
	label, badgeColor := sshHostBadgeText(host), pal.Accent
	if label == "KEY" {
		badgeColor = themeSSHKeyBadge
	}
	// 徽标 + 右下角在线点走公共绘制入口（与 SQL 连接节点、追踪连接行同源）。
	badge := d.paintSidebarBadge(dc, row, row.Left+px(9), label, badgeColor, fill, pal.Green, d.sshHostConnected(host.id))
	more := d.paintSidebarMore(dc, row, fill, pal)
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
