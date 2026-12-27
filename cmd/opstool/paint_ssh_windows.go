package main

// D39–D47 · SSH 原生会话：主机列表 + 会话标签 + 终端 + 每会话 SFTP 抽屉。
//
// 会话模型见 app_windows.go（sshState/sshSession/hostKeyPrompt）。此文件绘制三层：
// 左侧主机清单、顶部会话标签、终端区（右下可停靠 SFTP 抽屉）。动作见 ssh_ops。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) sshCards(r wapi.RECT) (sideCard, mainCard wapi.RECT) {
	if d.explorerCollapsed {
		return wapi.RECT{}, r
	}
	sideW := d.sshSidebarWidth(r)
	sideCard = box(r.Left, r.Top, sideW, max(0, r.Bottom-r.Top))
	mainCard = box(sideCard.Right, r.Top, max(0, r.Right-sideCard.Right), sideCard.Bottom-sideCard.Top)
	return
}

func (d *nativeWindow) paintSSH(dc uintptr, r wapi.RECT) {
	// 贴边无外框平铺分栏：侧栏与主工作区只靠底色差和 1px 发丝线区分。
	if d.live != nil && d.sshLive == nil {
		p, c := d.painter, d.painter.col()
		p.fillRect(dc, r, c.Panel)
		drawEmptyState(dc, p, c, r, "真实 SSH/SFTP 服务未就绪", "数据目录 SSH 服务初始化失败，请检查日志后重启。")
		return
	}
	pal := d.ws()
	sideCard, mainCard := d.sshCards(r)
	d.idePaneFill(dc, mainCard, pal, false)
	if d.explorerCollapsed {
		d.app.ssh.sidebar.view, d.app.ssh.filterRect = wapi.RECT{}, wapi.RECT{}
	} else {
		d.paintSSHHosts(dc, sideCard)
	}
	d.paintSSHMain(dc, mainCard)
	if !d.explorerCollapsed {
		sash := d.ideDividerHitRect(sideCard.Right, sideCard.Top, sideCard.Bottom, true)
		dragging := d.explorerDragging && d.explorerResizeKind == "ssh-side"
		d.paintIDEDivider(dc, sideCard.Right, sideCard.Top, sideCard.Bottom, true, dragging || d.hoverIn(sash))
		d.hits.add(sash, act("ssh-side-resize", "", 0), "拖动调整主机侧栏宽度")
	}
	// 指纹确认已改为统一模态弹窗（modalHostKey），此处不再叠加抹白旧页。
	// 同步 SSH 侧栏筛选框的原生 EDIT。
	d.syncSidebarFilterEdits()

}

// sshHostsEmptyCopy 区分「暂无主机」与「筛选无匹配」。
func sshHostsEmptyCopy(filtered bool) (string, string) {
	if filtered {
		return "无匹配主机", "按 Esc 或点击 × 清空筛选。"
	}
	return "暂无主机", "创建第一台 SSH 主机后即可打开终端。"
}

// paintSSHHostsEmpty 区分「暂无主机」与「筛选无匹配」。
func (d *nativeWindow) paintSSHHostsEmpty(dc uintptr, r wapi.RECT, filtered bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	title, _ := sshHostsEmptyCopy(filtered)
	cy := r.Top + (r.Bottom-r.Top)/2
	if filtered {
		p.textCenter(dc, box(r.Left, cy-px(10), r.Right-r.Left, px(20)), p.status, c.Muted, title)
		return
	}
	// 左侧只保留简洁提示与轻量按钮；终端语义图标与引导交给右侧主区，避免两套重复。
	p.textCenter(dc, box(r.Left, cy-px(34), r.Right-r.Left, px(20)), p.bodyStrong, c.Text, title)
	p.textCenter(dc, box(r.Left, cy-px(12), r.Right-r.Left, px(18)), p.status, c.Muted, "点击下方新建主机")
	btn := box((r.Left+r.Right)/2-px(58), cy+px(14), px(116), px(28))
	drawSecondaryButton(dc, p, c, btn, "+ 新建主机", true, d.hoverIn(btn))
	d.hits.addFocus(btn, act("ssh-host-new-empty", "", 0), "+ 新建主机")
}

// sshStatusBarSummary 返回 SSH 左下角状态栏文案与状态。
func (d *nativeWindow) sshStatusBarSummary() (string, sshSessionStatus) {
	sess := d.app.ssh.activeSession()
	if sess == nil {
		return "未连接 | 空闲", sshDisconnected
	}
	// 指纹确认期间给出准确语义（旧文案「预设确认 | 空闲」语义不通）。
	if sess.status == sshAwaitTrust || (d.app.ssh.prompt.open && d.app.ssh.prompt.session == sess.id) {
		return "待确认主机指纹", sshAwaitTrust
	}
	if sess.status == sshConnecting || sess.status == sshConnected {
		target := sess.title
		if h := d.sshHostByID(sess.hostID); h != nil {
			who := h.user
			if who == "" {
				who = "user"
			}
			target = who + "@" + h.host + ":" + h.port
		}
		if sess.status == sshConnecting {
			return "正在连接 " + target + "…", sess.status
		}
		return target + " · UTF-8", sess.status
	}
	return sshSessionLabel(sess) + " | 空闲", sess.status
}

// paintSSHMain 绘制会话标签 + 终端 + SFTP 抽屉。
func (d *nativeWindow) paintSSHMain(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	s := &d.app.ssh
	p.fillRect(dc, r, pal.Surface)
	if len(s.sessions) == 0 {
		d.hideSSHBroadcastEdit()
		d.paintSSHMainEmpty(dc, r)
		return
	}
	// 会话标签栏 + 明确的「新建主机」动作。
	tabH := px(sessionBarHeight)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, tabH), c.TabStripBg)
	p.hLine(dc, r.Left, r.Top+tabH-1, r.Right-r.Left, pal.Border)
	newW := px(104)
	newR := box(r.Right-px(10)-newW, r.Top+px(5), newW, tabH-px(10))
	drawSecondaryButton(dc, p, c, newR, "+ 新建主机", true, d.hoverIn(newR))
	d.hits.addFocus(newR, act("ssh-host-new-top", "", 0), "+ 新建主机")
	tabsRight := newR.Left - px(8)
	tx := r.Left + px(PaneContentPad)
	// 先按「不溢出」估算所需宽度：只有确实放不下才启用 < > ▾ 溢出控件。
	const tabGap = 4
	tabW := func(title string) int32 {
		w := textWidth(dc, p.bodyStrong, title) + px(56)
		if w < px(120) {
			w = px(120)
		}
		return w
	}
	totalW := int32(0)
	widths := make([]int32, len(s.sessions))
	for i, sess := range s.sessions {
		widths[i] = tabW(sess.title)
		totalW += widths[i] + px(tabGap)
	}
	overflow := totalW > tabsRight-tx
	ctrlW := px(30)*3 + px(8)
	if overflow {
		tabsRight -= ctrlW
	}
	available := max(0, tabsRight-tx)
	s.tabScroll = min(max(0, s.tabScroll), max(0, len(s.sessions)-1))
	if !overflow {
		s.tabScroll = 0
	}
	if active := s.activeSession(); active != nil && (active.id != s.tabActiveID || available != s.tabWidth) {
		s.tabActiveID, s.tabWidth = active.id, available
		s.tabScroll = min(s.tabScroll, s.active)
		used := min(widths[s.active], available)
		for i := s.active - 1; i >= s.tabScroll; i-- {
			used += min(widths[i], available) + px(tabGap)
			if used > available {
				s.tabScroll = i + 1
				break
			}
		}
	}
	drawn := 0
	for i := s.tabScroll; i < len(s.sessions); i++ {
		sess := s.sessions[i]
		w := min(widths[i], available)
		if w <= 0 || tx+w > tabsRight {
			break // 严格不越过可视区右缘（更不允许画到 > 右侧）
		}
		drawn++
		tr := d.workspaceTabRect(box(r.Left, r.Top, r.Right-r.Left, tabH), tx, w)
		font, tc := d.paintWorkspaceTab(dc, tr, i == s.active)
		dotColor := sshStatusColor(c, sess.status)
		p.dot(dc, tr.Left+px(14), (tr.Top+tr.Bottom)/2, px(3), dotColor)
		// 关闭按钮槽位与 SQL/追踪标签统一：右侧内缩 20、18×18 槽位。
		cl := box(tr.Right-px(20), tr.Top+(tr.Bottom-tr.Top-px(18))/2, px(18), px(18))
		nameX := tr.Left + px(24)
		p.textLeft(dc, box(nameX, tr.Top, max(0, cl.Left-nameX-px(4)), tr.Bottom-tr.Top), font, tc, sess.title)
		// 先登记标签切换区，关闭 × 随后登记 —— 后登记者优先命中，
		// 保证 × 的命中优先级严格高于外层标签（此前 × 被标签吞掉无法关闭）。
		d.hits.addFocus(tr, act("ssh-sess", "", i), sess.title)
		// 关闭 ×：激活标签常显；非激活标签悬停时显示（对齐 SQL/追踪标签）。
		if i == s.active || d.hoverIn(tr) {
			closeHover := d.hoverIn(cl)
			if closeHover {
				aaFillRoundRect(dc, p, cl, px(4), pal.Surface3)
			}
			ink := pal.Text3
			if closeHover {
				ink = pal.RedHard
			}
			aaLine(dc, cl.Left+px(5), cl.Top+px(5), cl.Right-px(5), cl.Bottom-px(5), ink, 1.2)
			aaLine(dc, cl.Left+px(5), cl.Bottom-px(5), cl.Right-px(5), cl.Top+px(5), ink, 1.2)
			d.hits.addFocus(cl, act("ssh-sess-close", "", i), "关闭会话")
		}
		tx = tr.Right + px(tabGap)
	}
	// 溢出控件固定在最右侧，绝不与标签交错。
	if overflow {
		ovX := tabsRight + px(4)
		prev := box(ovX, r.Top+px(7), px(28), tabH-px(16))
		count := len(s.sessions)
		if s.tabScroll > 0 {
			d.hits.addFocus(prev, act("ssh-tab-prev", "", 0), "上一组标签")
		}
		d.drawAPIGhostButton(dc, prev, "<", apiGhostButtonStyle{hover: d.hoverIn(prev), disabled: s.tabScroll <= 0})
		next := box(prev.Right+px(2), prev.Top, px(28), prev.Bottom-prev.Top)
		if s.tabScroll+drawn < count {
			d.hits.addFocus(next, act("ssh-tab-next", "", 0), "下一组标签")
		}
		d.drawAPIGhostButton(dc, next, ">", apiGhostButtonStyle{hover: d.hoverIn(next), disabled: s.tabScroll+drawn >= count})
		more := box(next.Right+px(2), prev.Top, px(28), prev.Bottom-prev.Top)
		s.tabAllAnchor = more
		d.hits.addFocus(more, act("ssh-tab-all", "", 0), "全部会话")
		d.drawAPIGhostButton(dc, more, "▾", apiGhostButtonStyle{hover: d.hoverIn(more)})
	}

	sess := s.activeSession()
	content := box(r.Left, r.Top+tabH, r.Right-r.Left, r.Bottom-(r.Top+tabH))
	if sess == nil {
		d.hideSSHBroadcastEdit()
		d.paintSSHMainEmpty(dc, content)
		return
	}
	// 工具条
	tb := box(content.Left, content.Top, content.Right-content.Left, px(44))
	p.fillRect(dc, tb, c.Panel)
	p.hLine(dc, tb.Left, tb.Bottom-1, tb.Right-tb.Left, c.Border)
	bx := content.Left + px(PaneContentPad)
	right := tb.Right - px(10)
	moreW := min(px(72), max(0, right-bx))
	more := box(right-moreW, tb.Top+px(8), moreW, px(28))
	d.sshMoreAnchor = more
	badgeW := min(px(120), more.Left-bx-px(12))
	if badgeW > 0 {
		drawMiniBadge(dc, p, c, box(bx, tb.Top+px(11), badgeW, px(22)), sshSessionLabel(sess), sshStatusColor(c, sess.status))
		bx += badgeW + px(12)
	}
	d.sshToolsShown = 0
	tools := d.sshToolbarActions(sess)
	for _, tool := range tools {
		if tool.icon == nil {
			break
		}
		w := sshToolWidth(d, dc, tool.title)
		if bx+w+px(4) > more.Left {
			break
		}
		btn := box(bx, more.Top, w, px(28))
		sshToolButtonState(d, dc, btn, tool.title, tool.icon, !tool.disabled, tool.checked)
		if !tool.disabled {
			d.hits.addFocus(btn, act(tool.value, "", 0), tool.title)
		}
		bx = btn.Right + px(4)
		d.sshToolsShown++
	}
	active := sshRecordingActive(sess) || s.broadcastOn || s.splitMode != ""
	d.drawAPIGhostButton(dc, more, "更多 ▾", apiGhostButtonStyle{hover: d.hoverIn(more), active: active})
	if active {
		FillAACircle(dc, more.Right-px(5), more.Top+px(5), px(3), c.Danger)
	}
	d.hits.addFocus(more, act("ssh-more", "", 0), "更多 SSH 工具")
	term := d.sshTerminalBody(r)
	// G-TC-M2：任务中心打开时替换终端+SFTP 抽屉区域。
	if s.downloadsOpen {
		d.hideSSHBroadcastEdit()
		d.paintTaskCenter(dc, term)
		return
	}
	if d.sshBroadcastBarVisible() {
		bar := box(r.Left, term.Top-px(sshBroadcastBarHeight), r.Right-r.Left, px(sshBroadcastBarHeight))
		d.paintSSHBroadcastBar(dc, bar)
	} else {
		d.hideSSHBroadcastEdit()
	}
	if s.splitActive() {
		d.paintSSHSplitPanes(dc, term)
		if s.find.open {
			d.paintSSHTermFindBar(dc, sess)
		}
		return
	}
	// P2-2：监控条位于工具栏下缘、终端正文顶部；正文区扣除条高后重新同步 PTY 行列。
	if strip := d.sshRemoteMonitorStripRect(term, sess); strip.Right > strip.Left {
		sess.monitor.strip = strip
		d.paintSSHRemoteMonitorStrip(dc, strip, sess)
	} else {
		sess.monitor.strip = wapi.RECT{}
	}
	body := d.sshTerminalContentRect(term, sess)
	d.paintTerminal(dc, d.sshTerminalViewport(body, sess), sess)
	if s.find.open {
		d.paintSSHTermFindBar(dc, sess)
	}
	if sess.sftpOpen {
		sftpRect := d.sshSFTPRect(body)
		d.paintSFTP(dc, sftpRect)
		// SFTP 面板左侧 1px 发丝线 + 隐形拖拽热区。
		paneSash := d.ideDividerHitRect(sftpRect.Left, body.Top, body.Bottom, true)
		dragging := d.explorerDragging && d.explorerResizeKind == "ssh-sftp"
		d.paintIDEDivider(dc, sftpRect.Left, body.Top, body.Bottom, true, dragging || d.hoverIn(paneSash))
		d.hits.add(paneSash, act("ssh-sftp-resize", "", 0), "拖动调整 SFTP 面板宽度")
	}
}

func sftpPaintRowLayout(row wapi.RECT, h int32, dir bool, px func(int32) int32) (sftpRowColumns, wapi.RECT) {
	cols := sftpRowLayout(row, h, dir, px)
	cols.name.Left = min(cols.name.Right, cols.name.Left+px(4))
	badge := box(row.Left+px(16), row.Top+h/2, px(10), px(10))
	return cols, badge
}

// SSH glyphs use the toolbar's 16-unit grid.
func sshToolPath(dc uintptr, r wapi.RECT, ink uint32, points ...[2]int32) {
	size := min(r.Right-r.Left, r.Bottom-r.Top)
	coord := func(n int32) int32 { return (n*size + IconGridSize/2) / IconGridSize }
	for j := 1; j < len(points); j++ {
		a, b := points[j-1], points[j]
		DrawAALine(dc, r.Left+coord(a[0]), r.Top+coord(a[1]), r.Left+coord(b[0]), r.Top+coord(b[1]), ink, float32(size)*IconStrokeWidth/IconGridSize)
	}
}

func drawSSHDisconnect(dc uintptr, _ nativePainter, r wapi.RECT, ink uint32) {
	sshToolPath(dc, r, ink, [2]int32{6, 2}, [2]int32{2, 2}, [2]int32{2, 14}, [2]int32{6, 14})
	sshToolPath(dc, r, ink, [2]int32{6, 8}, [2]int32{15, 8})
	sshToolPath(dc, r, ink, [2]int32{11, 4}, [2]int32{15, 8}, [2]int32{11, 12})
}

func sshToolWidth(d *nativeWindow, dc uintptr, label string) int32 {
	px := d.px
	return px(14) + px(6) + textWidth(dc, d.painter.status, label) + px(16)
}

// nil icon marks actions always shown in the menu. Build fresh state when opening it.
type sshToolbarAction struct {
	toolPopupItem
	icon func(uintptr, nativePainter, wapi.RECT, uint32)
}

func (d *nativeWindow) sshToolbarActions(sess *sshSession) []sshToolbarAction {
	s := &d.app.ssh
	conn := sess.status == sshConnected
	busy := sess.status == sshConnecting || sess.status == sshAwaitTrust
	var tools []sshToolbarAction
	add := func(kind, label string, icon func(uintptr, nativePainter, wapi.RECT, uint32), enabled, checked bool) {
		tools = append(tools, sshToolbarAction{toolPopupItem{title: label, value: kind, disabled: !enabled, checked: checked}, icon})
	}
	if conn || busy {
		add("ssh-toggle", "断开会话", drawSSHDisconnect, true, false)
	} else {
		add("ssh-toggle", "连接", drawPlayGlyph, true, false)
	}
	if conn || busy || sess.status == sshFailed {
		add("ssh-reconnect", "重连", drawRefreshGlyph, !busy, false)
	}
	add("ssh-interrupt", "中断", drawStopGlyph, conn, false)
	add("ssh-clear", "清屏", drawSSHClearIcon, conn, false)
	sf := "SFTP 文件"
	if sess.sftpOpen {
		sf = "收起文件"
	}
	add("sftp-toggle", sf, drawFolderGlyph, conn, false)
	add("ssh-monitor", "监控", drawSSHMonitorGlyph, conn || sess.monitor.on, sess.monitor.on)
	tunnel := "隧道"
	if n := d.sshTunnelRunningCount(); n > 0 {
		tunnel += " " + itoaSmall(n)
	}
	add("ssh-tunnel-menu", tunnel, drawSSHTunnelGlyph, true, false)
	rec, on := sshRecordingStatusText(sess)
	if on {
		rec = "停止录制 " + rec
	}
	add("ssh-record-toggle", rec, nil, conn, on)
	tasks := "下载任务"
	if s.downloadsOpen {
		tasks = "退出任务"
	}
	add("taskcenter-toggle", tasks, nil, conn || s.downloadsOpen, s.downloadsOpen)
	add("ssh-broadcast-toggle", "广播", nil, true, s.broadcastOn)
	if s.splitMode != "" {
		add("ssh-unsplit", "取消分屏", nil, true, false)
	}
	return tools
}

// sshToolButtonState 绘制工具项，active 表示开关类工具的开启态。
func sshToolButtonState(d *nativeWindow, dc uintptr, r wapi.RECT, label string, icon func(uintptr, nativePainter, wapi.RECT, uint32), enabled, active bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	ink := c.Text
	if !enabled {
		ink = c.DisabledText
	}
	if active {
		ink = c.AccentText
	}
	if enabled && (d.hoverIn(r) || active) {
		bg := c.Hover
		if active {
			bg = c.AccentSoft
		}
		p.roundRect(dc, r, px(RadiusControl), bg)
	}
	iconR := box(r.Left+px(6), r.Top+(r.Bottom-r.Top-px(IconGridSize))/2, px(IconGridSize), px(IconGridSize))
	if icon != nil {
		icon(dc, p, iconR, condU32(enabled, ink, c.DisabledText))
	}
	p.textLeft(dc, box(iconR.Right+px(6), r.Top, r.Right-iconR.Right-px(8), r.Bottom-r.Top), p.status, ink, label)
}

// drawSSHMonitorGlyph 绘制远程监控图标（显示器 + 脉搏线）。
func drawSSHMonitorGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	i.rect(dc, p, 4, 5, 20, 17, color)
	i.line(dc, p, 9, 17, 9, 20, color)
	i.line(dc, p, 15, 17, 15, 20, color)
	i.line(dc, p, 6, 20, 18, 20, color)
	i.path(dc, p, color, iconPoint{6, 11}, iconPoint{9, 11}, iconPoint{11, 7}, iconPoint{13, 14}, iconPoint{15, 11}, iconPoint{18, 11})
}

func drawSSHClearIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	_ = p
	inset := px3(r)
	top := r.Top + inset
	bottom := r.Bottom - inset
	if bottom < top {
		bottom = top
	}
	// 三条水平线按可用高度三等分等距分布，线宽随 DPI 走 IconStrokeWidth 抗锯齿。
	step := (bottom - top) / 2
	for i := int32(0); i < 3; i++ {
		y := top + i*step
		aaLine(dc, r.Left+inset, y, r.Right-inset, y, color, IconStrokeWidth)
	}
}

// drawSSHTunnelGlyph 「隧道」专属矢量图标：两端节点圆 + 中间双壁通道（24 网格抗锯齿）。
func drawSSHTunnelGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	i := newIcon(p, r)
	rad := max(int32(1), i.size/8)
	cx1, cx2, cy := i.x(5), i.x(19), i.y(12)
	stroke := float32(i.strokeWidth())
	// 透视通道上下壁（连接左右端点圆内侧）与中线双向导向。
	aaLine(dc, cx1+rad, i.y(9), cx2-rad, i.y(8), color, stroke)
	aaLine(dc, cx1+rad, i.y(15), cx2-rad, i.y(16), color, stroke)
	aaLine(dc, cx1+rad, cy, cx2-rad, cy, color, stroke)
	aaCircleStroke(dc, cx1, cy, rad, color, stroke)
	aaCircleStroke(dc, cx2, cy, rad, color, stroke)
}

func px3(r wapi.RECT) int32 { return max(2, (r.Right-r.Left)/6) }

func sshStatusColor(c colorToken, st sshSessionStatus) uint32 {
	switch st {
	case sshConnected:
		return c.Success
	case sshConnecting, sshAwaitTrust:
		return c.Accent
	case sshFailed:
		return c.Danger
	}
	return c.Muted
}

func sshSessionLabel(sess *sshSession) string {
	if sess.status == sshAwaitTrust {
		return "等待确认"
	}
	return sess.status.label()
}

// paintSSHSplitPanes 绘制 2–4 个独立窗格：每格自带终端几何/命中/选区与焦点描边。
func (d *nativeWindow) paintSSHSplitPanes(dc uintptr, term wapi.RECT) {
	s := &d.app.ssh
	rects := d.sshSplitRects(term)
	n := min(len(rects), len(s.splitPanes), sshSplitMaxPanes)
	if n < 2 {
		if sess := s.activeSession(); sess != nil {
			d.paintTerminal(dc, d.sshTerminalViewport(term, sess), sess)
		}
		return
	}
	focus := s.splitFocusSafe()
	p, pal, px := d.painter, d.painter.col(), d.px
	s.splitPaneRects = [4]wapi.RECT{}
	for i := 0; i < n; i++ {
		rect := rects[i]
		s.splitPaneRects[i] = rect
		sess := d.sshSessionByID(s.splitPanes[i])
		if sess == nil || blockedRect(rect) {
			continue
		}
		// 先登记窗格聚焦区；终端/SFTP 等内部命中的后登记优先。
		d.hits.add(rect, act("ssh-pane-focus", "", i), "聚焦窗格")
		view := d.sshPaneViewport(rect, sess, i)
		d.paintTerminalPane(dc, view, sess, i)
		if i == focus && sess.sftpOpen {
			sftpRect := d.sshSFTPRect(rect)
			d.paintSFTP(dc, sftpRect)
			paneSash := d.ideDividerHitRect(sftpRect.Left, rect.Top, rect.Bottom, true)
			dragging := d.explorerDragging && d.explorerResizeKind == "ssh-sftp"
			d.paintIDEDivider(dc, sftpRect.Left, rect.Top, rect.Bottom, true, dragging || d.hoverIn(paneSash))
			d.hits.add(paneSash, act("ssh-sftp-resize", "", 0), "拖动调整 SFTP 面板宽度")
		}
		if i == focus {
			// 焦点窗格：主题强调色 2px 描边（SDF 原语）。
			inner := box(rect.Left+1, rect.Top+1, max(0, rect.Right-rect.Left-2), max(0, rect.Bottom-rect.Top-2))
			aaStrokeRoundRect(dc, p, inner, 0, pal.Accent, max(1, px(2)))
		}
	}
	for _, dv := range d.sshSplitDividers(term) {
		active := d.explorerDragging && d.explorerResizeKind == dv.dragKind
		d.paintIDEDivider(dc, dv.pos, dv.from, dv.to, dv.vertical, active || d.hoverIn(dv.hit))
		d.hits.add(dv.hit, act(dv.action, "", dv.axis), dv.label)
	}
}

// paintTerminal 绘制终端输出与输入行（单窗）。
func (d *nativeWindow) paintTerminal(dc uintptr, r wapi.RECT, sess *sshSession) {
	d.paintTerminalPane(dc, r, sess, -1)
}

// paintTerminalPane 绘制一个窗格的终端；pane<0 表示单窗（沿用全局几何）。
func (d *nativeWindow) paintTerminalPane(dc uintptr, r wapi.RECT, sess *sshSession, pane int) {
	p, c, px := d.painter, d.painter.col(), d.px
	s := &d.app.ssh
	focused := pane < 0 || pane == s.splitFocusSafe()
	hitPane := pane
	if pane < 0 {
		hitPane = 0
	}
	prefs := d.preferences()
	termTheme := sshTermThemeFor(prefs.SSHBackground, d.app.theme.dark)
	c = sshTermPalette(c, termTheme)
	font := d.sshTerminalFont()
	s.paintPaneTag = pane + 1
	defer func() { s.paintPaneTag = 0 }()
	if focused {
		s.termCaret = wapi.RECT{}
	}
	p.fillRect(dc, r, termTheme.Bg)
	// 未连接 / 已断开：统一展示引导卡片（可点击「重新连接」），避免空白画布。
	// 同时仍把整块正文登记为终端焦点命中（未连接时也可点击聚焦/发起连接）。
	if sess.status != sshConnected {
		view := box(r.Left+px(8), r.Top+px(10), r.Right-r.Left-px(16), r.Bottom-r.Top-px(20))
		if pane >= 0 {
			if pane < len(s.splitViews) {
				s.splitViews[pane] = view
			}
			if focused {
				s.termView = view
			}
		} else {
			s.termView = view
		}
		d.hits.addFocus(view, act("ssh-term-focus", "", hitPane), "终端（点击后直接输入）")
		d.paintSSHTermDisconnected(dc, r, sess, c, font)
		return
	}
	metrics := d.sshViewportMetrics(dc, r, font)
	d.applySSHViewportSize(sess, metrics)
	if sess.grid != nil {
		metrics.start = sshTermViewStart(sess, metrics.rows)
	}
	cols, rows := metrics.cols, metrics.rows
	textX, termTop, charW, lineH := metrics.textX, metrics.textY, metrics.charW, metrics.lineH
	textW, termBottom := int32(cols)*charW, termTop+int32(rows)*lineH
	view := box(textX, termTop, textW, termBottom-termTop)
	if pane >= 0 {
		if pane < len(s.splitMetrics) {
			s.splitMetrics[pane] = metrics
		}
		if pane < len(s.splitViews) {
			s.splitViews[pane] = view
		}
		if focused {
			s.termMetrics = metrics
			s.termView = view
		}
	} else {
		s.termMetrics = metrics
		s.termView = view
	}
	d.hits.addFocus(r, act("ssh-term-focus", "", hitPane), "终端（点击后直接输入）")

	// 2D 网格渲染：主题 ANSI 调色板 + Run 批量绘制 + 词级局部高亮 + 光标（备用屏/滚动区同源）。
	if sess.grid != nil {
		d.paintTermGridArea(dc, sess, textX, termTop, lineH, charW, cols, rows, c, font, termTheme)
		d.paintSSHZmodemBar(dc, r, sess, hitPane)
		return
	}

	// 软换行后的可视行（不省略号截断；长行按列折行完整展示）。
	// 关闭终端文本色彩后，本地状态行与关键词补色一并退回纯单色。
	color := d.app.settings.SSHTermColor
	var vis []sshLine
	for _, ln := range sess.lines {
		for _, seg := range sshTermSoftWrap(sshTermRenderRow([]rune(ln.value)), cols) {
			vis = append(vis, sshLine{seg, ln.tone})
		}
	}
	maxLines := rows
	start := 0
	if len(vis) > maxLines && maxLines > 0 {
		start = len(vis) - maxLines - sess.scroll
		if start < 0 {
			start = 0
		}
	}
	if pane >= 0 && pane < len(s.splitMetrics) {
		s.splitMetrics[pane].start = start
	}
	if focused {
		s.termMetrics.start = start
	}
	ly := termTop
	for _, ln := range vis[start:] {
		if ly+lineH > termBottom {
			break
		}
		p.textLeft(dc, box(textX, ly, textW, lineH), font, sshTerminalLineColor(c, ln, color, color && prefs.SSHHighlight), ln.value)
		ly += lineH
	}
	// 远端光标：按 (row, col) 定位，供系统闪烁光标与 IME 候选窗锚定。
	caretRow, caretCol := sess.curRow, sess.curCol
	if len(vis) > 0 && start > 0 {
		caretRow -= start
	}
	if focused && caretRow >= 0 && caretRow < rows {
		cx := textX + int32(caretCol)*charW
		cy := termTop + int32(caretRow)*lineH
		if cx < textX+textW {
			s.termCaret = box(cx, cy+px(2), max(px(2), charW), lineH-px(4))
		}
	}
	d.paintSSHZmodemBar(dc, r, sess, hitPane)
}

func (d *nativeWindow) sshTerminalFont() uintptr {
	if d.sshPreferenceFont == 0 {
		p := d.preferences()
		spec := fontSpec{p.SSHSize, p.SSHSize + 9, 400}
		quality := fontRenderingQuality(d.app.settings.FontRendering)
		d.sshPreferenceFont = makeStackFontQuality([]string{p.SSHFont, "Consolas", "Courier New"}, spec, d.dpi, "terminal", quality)
		if d.sshPreferenceFont != 0 {
			d.sshPreferenceCJKFont = makeStackFontQuality(fontStackUI, spec, d.dpi, "terminal-cjk", quality)
			registerMonoFallback(d.sshPreferenceFont, d.sshPreferenceCJKFont)
		}
	}
	if d.sshPreferenceFont == 0 {
		return d.painter.code
	}
	return d.sshPreferenceFont
}

func (d *nativeWindow) releaseSSHPreferenceFont() {
	if d.sshPreferenceFont != 0 {
		unregisterMonoFallback(d.sshPreferenceFont)
		procDeleteObject.Call(d.sshPreferenceFont)
		d.sshPreferenceFont = 0
	}
	if d.sshPreferenceCJKFont != 0 {
		procDeleteObject.Call(d.sshPreferenceCJKFont)
		d.sshPreferenceCJKFont = 0
	}
}

// sshTerminalLineColor 返回旧版逐行渲染的行前景色：color 为 false（关闭终端文本
// 色彩）时一律为默认前景色；否则本地状态行按语义着色，普通行在开启补色时按行首
// 词着色。
func sshTerminalLineColor(c colorToken, line sshLine, color, highlight bool) uint32 {
	if !color {
		return c.Text
	}
	if !highlight || line.tone != "" {
		return sshTone(c, line.tone)
	}
	text := strings.TrimSpace(line.value)
	word, _, _ := strings.Cut(text, " ")
	word = strings.Trim(strings.ToLower(word), "[]:")
	switch word {
	case "error", "fatal", "failed":
		return c.Danger
	case "warning", "warn":
		return c.Warning
	case "ok", "success":
		return c.Success
	}
	if strings.Contains(word, "@") && strings.HasSuffix(word, "$") {
		return c.Accent
	}
	return c.Text
}

func sshTone(c colorToken, tone string) uint32 {
	switch tone {
	case "quiet":
		return c.DisabledText
	case "muted":
		return c.Muted
	case "good":
		return c.Success
	case "danger":
		return c.Danger
	}
	return c.Text
}

// paintSFTP 绘制当前会话的 SFTP 抽屉：图标工具栏（跟随终端目录 / 上传 /
// 显示隐藏文件）、可编辑路径栏（上级目录 / 刷新）、文件列表（首行「..」、
// 单击选中、双击进入）、底部传输进度与悬停图标提示。
func (d *nativeWindow) paintSFTP(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	sess := d.app.ssh.activeSession()
	if sess == nil {
		return
	}
	p.fillRect(dc, r, c.Panel)
	titleR, pathR, list, footer, rowH := d.sftpChromeLayoutFor(r, sess)
	p.textLeft(dc, titleR, p.panelTitle, c.Text, "文件传输")

	// 标题行：标题右侧为跟随开关；右端依次为上传、显示/隐藏隐藏文件。
	btn := px(24)
	followTip := "跟随终端目录"
	if sess.sftpFollow {
		followTip = "停止跟随终端目录"
	}
	d.sftpIconButton(dc, box(r.Left+px(74), r.Top+px(7), btn, btn), iconLink, sess.sftpFollow, true, act("sftp-follow", "", 0), followTip)
	hiddenR := box(r.Right-px(12)-btn, r.Top+px(7), btn, btn)
	hiddenTip, hiddenIcon := "显示隐藏文件", iconEye
	if sess.sftpShowHidden {
		hiddenTip, hiddenIcon = "隐藏以 . 开头的文件", iconEyeOff
	}
	d.sftpIconButton(dc, box(hiddenR.Left-px(2)-btn, hiddenR.Top, btn, btn), iconUpload, false, true, act("sftp-upload", "", 0), "上传文件")
	d.sftpIconButton(dc, hiddenR, hiddenIcon, sess.sftpShowHidden, true, act("sftp-hidden", "", 0), hiddenTip)

	// 路径行右侧：上级目录（根目录置灰）与刷新。
	refreshR := box(r.Right-px(14)-btn, pathR.Top+(pathR.Bottom-pathR.Top-btn)/2, btn, btn)
	upR := box(refreshR.Left-px(2)-btn, refreshR.Top, btn, btn)
	d.sftpIconButton(dc, upR, iconArrowUp, false, sftpHasParent(sess.sftpPath), act("sftp-up", "", 0), "上级目录")
	d.sftpIconButton(dc, refreshR, drawRefreshGlyph, false, true, act("sftp-refresh", "", 0), "刷新目录")

	// 路径栏：编辑态由原生 EDIT 覆盖显示，否则自绘路径文本。
	if sess.sftpPathEditing && !sess.sftpFiltering {
		p.roundRect(dc, pathR, px(radiusControl), c.Search)
		p.roundFrame(dc, pathR, px(radiusControl), c.Accent, 1)
	} else {
		p.roundRect(dc, pathR, px(radiusControl), c.Raised)
		p.roundFrame(dc, pathR, px(radiusControl), c.Border, 1)
		p.textLeft(dc, box(pathR.Left+px(8), pathR.Top, max(0, pathR.Right-pathR.Left-px(14)), pathR.Bottom-pathR.Top), p.code, c.Muted, sess.sftpPath)
	}
	d.hits.addFocus(pathR, act("sftp-path", "", 0), "点击编辑路径并按 Enter 跳转")

	filter := d.sftpFilterRect(pathR)
	d.paintModalFieldShell(dc, filter, sess.sftpPathEditing && sess.sftpFiltering, px)
	if !sess.sftpPathEditing || !sess.sftpFiltering {
		label := sess.sftpFilter
		if label == "" {
			label = "筛选文件名…"
		}
		p.textLeft(dc, box(filter.Left+px(7), filter.Top, max(0, filter.Right-filter.Left-px(12)), px(26)), p.status, c.Muted, label)
	}
	d.hits.addFocus(filter, act("sftp-filter", "", 0), "筛选文件名（Esc 清空）")
	sortR := box(filter.Right+px(4), filter.Top, px(76), px(26))
	order := []string{"名称", "时间", "大小"}[sess.sftpSortField]
	if sess.sftpSortDesc {
		order += " ↓"
	} else {
		order += " ↑"
	}
	d.drawAPIGhostButton(dc, sortR, order, apiGhostButtonStyle{hover: d.hoverIn(sortR)})
	d.hits.addFocus(sortR, act("sftp-sort", "", 0), "切换排序字段和方向")
	// 首行「..」+ 过滤隐藏项 + 排序（目录在前、文件在后，组内名称升序）。
	// 目录请求在途时不绘制也不登记旧条目（避免把新路径与旧列表混在一起点击），
	// 只显示加载提示；绝不出现「（空目录）」。
	var entries []sftpEntry
	if !sess.sftpLoading {
		entries = sftpVisibleEntries(sess)
	}
	rows := d.sftpListRows(list)
	maxScroll := max(0, len(entries)-rows)
	if sess.sftpScroll < 0 {
		sess.sftpScroll = 0
	}
	if sess.sftpScroll > maxScroll {
		sess.sftpScroll = maxScroll
	}
	ly := list.Top
	end := min(len(entries), sess.sftpScroll+rows)
	for i := sess.sftpScroll; i < end; i++ {
		e := entries[i]
		rowR := box(list.Left, ly, list.Right-list.Left, rowH)
		cols, badge := sftpPaintRowLayout(rowR, rowH, e.isDir, px)
		rowHover := d.hoverIn(rowR)
		if !e.isDir {
			d.hoverIn(cols.download)
		}
		selected := sess.sftpSelectedSet[e.name] || e.name == sess.sftpSelected
		if selected || rowHover {
			bg := c.Hover
			if selected {
				bg = c.Selected
			}
			aaFillRoundRect(dc, p, rowR, px(4), bg)
			if selected {
				// 选中指示条叠在行底色之上。
				aaFillRoundRect(dc, p, box(rowR.Left, rowR.Top+px(7), px(3), rowH-px(14)), px(1), c.Accent)
			}
		}
		iconR := box(rowR.Left+px(8), rowR.Top+(rowH-px(16))/2, px(16), px(16))
		switch {
		case e.isParent:
			iconFolderUp(dc, p, iconR, c.Accent)
		case e.isDir:
			drawFolderGlyph(dc, p, iconR, c.Warning)
		default:
			drawFileGlyph(dc, p, iconR, c.Muted)
		}
		if e.isSymlink {
			// 指向目录的软链以快捷方式箭头标记；垫底色保证叠加在图标上仍可读。

			aaFillRoundRect(dc, p, badge, px(3), c.Panel)
			iconSymlink(dc, p, badge, c.Accent)
		}
		showMeta := d.sftpMetaVisible(rowR.Right - rowR.Left)
		nameW := max(0, cols.name.Right-cols.name.Left)
		if e.isParent {
			nameW = min(nameW, textWidth(dc, p.code, e.name))
		}
		nameRect, metaRect := sftpNameMetaRects(rowR, cols.name.Left, nameW, rowH, showMeta, e.isParent, px)
		if e.isParent {
			p.textLeft(dc, nameRect, p.code, c.Text, e.name)
			// 空间足够时在名称右侧附浅灰辅助字。
			const aux = "上级目录"
			if auxLeft := nameRect.Right + px(8); auxLeft+textWidth(dc, p.status, aux) <= cols.name.Right {
				p.textLeft(dc, box(auxLeft, nameRect.Top, cols.name.Right-auxLeft, nameRect.Bottom-nameRect.Top), p.status, c.Muted, aux)
			}
			d.hits.addFocus(rowR, act("sftp-parent", sftpParentName, 0), "打开上级目录")
		} else {
			name := e.name
			if e.isDir {
				name += "/"
			}
			p.textLeft(dc, nameRect, p.code, c.Text, name)
			if metaRect.Bottom > metaRect.Top {
				if meta := sftpEntryMetaText(e); meta != "" {
					p.textLeft(dc, metaRect, p.status, c.Muted, meta)
				}
			}
			if e.isDir {
				d.hits.addFocus(rowR, act2("sftp-dir", e.name, ""), e.name)
			} else {
				d.hits.add(rowR, act2("sftp-file", e.name, ""), e.name)
				p.textRight(dc, cols.size, p.status, c.Muted, formatBytes(e.size))
				d.sftpIconButton(dc, cols.download, iconDownload, false, true, act2("sftp-download", e.name, ""), "下载 "+e.name)
			}
		}
		ly += rowH
	}
	// 加载中 / 空目录 / 仅有隐藏项：提示画在最后一个可见行之下（非根目录时
	// 「..」行仍占据首行），不会与它重叠。仅有隐藏项的提示分两行，保证最窄
	// 抽屉下引导文字完整可读。
	if hint := sftpListHint(sess); hint != "" {
		textW := max(0, r.Right-r.Left-px(28))
		if hidden := sftpHiddenOnlyCount(sess); hidden > 0 && sess.sftpFilter == "" && !sess.sftpLoading {
			p.textLeft(dc, box(r.Left+px(14), ly, textW, px(20)), p.status, c.Muted, fmt.Sprintf("当前目录仅有 %d 个隐藏项", hidden))
			p.textLeft(dc, box(r.Left+px(14), ly+px(20), textW, px(18)), p.status, c.Muted, "（"+sftpHiddenHintHow+"）")
		} else {
			p.textLeft(dc, box(r.Left+px(14), ly, textW, px(22)), p.status, c.Muted, hint)
		}
	}
	// 可视滚动条（仅条目超出可视行数时出现）。
	if maxScroll > 0 && list.Bottom > list.Top {
		track := box(list.Right+px(6), list.Top+px(2), px(4), list.Bottom-list.Top-px(4))
		aaFillRoundRect(dc, p, track, px(2), c.Border)
		viewH := list.Bottom - list.Top - px(4)
		thumbH := int32(float64(viewH) * float64(rows) / float64(len(entries)))
		if thumbH < px(24) {
			thumbH = min(px(24), viewH)
		}
		travel := viewH - thumbH
		thumbY := track.Top
		if travel > 0 && maxScroll > 0 {
			thumbY += int32(float64(travel) * float64(sess.sftpScroll) / float64(maxScroll))
		}
		aaFillRoundRect(dc, p, box(track.Left, thumbY, px(4), thumbH), px(2), c.Muted)
	}

	if n := len(sess.sftpSelectedSet); n > 1 {
		selR := box(footer.Left, r.Bottom-px(24), footer.Right-footer.Left, px(18))
		if sess.sftpTrans != nil {
			selR = box(footer.Left, footer.Top-px(18), footer.Right-footer.Left, px(18))
		}
		p.textLeft(dc, selR, p.status, c.AccentText, fmt.Sprintf("已选 %d 项", n))
	}
	if sess.sftpTrans != nil {
		d.paintSFTPTransfer(dc, footer, sess.sftpTrans)
	}
	// 悬停图标提示绘制在最上层。
	d.paintSFTPTooltip(dc, r)
}

// sftpIconButton 绘制 SFTP 抽屉的图标按钮：常态无框无填色，悬停浅底，开关
// 开启态 AccentSoft 底 + Accent 图标，禁用时置灰且不登记命中。
func (d *nativeWindow) sftpIconButton(dc uintptr, r wapi.RECT, icon func(uintptr, nativePainter, wapi.RECT, uint32), active, enabled bool, a action, tip string) {
	p, c, px := d.painter, d.painter.col(), d.px
	hover := enabled && d.hoverIn(r)
	glyph := box(r.Left+(r.Right-r.Left-px(16))/2, r.Top+(r.Bottom-r.Top-px(16))/2, px(16), px(16))
	if active || hover {
		bg, ink := c.Hover, c.Accent
		if active {
			bg = c.AccentSoft
		}
		aaFillRoundRect(dc, p, r, px(RadiusControl), bg)
		icon(dc, p, glyph, ink)
	} else {
		ink := c.Muted
		if !enabled {
			ink = c.DisabledText
		}
		icon(dc, p, glyph, ink)
	}
	if enabled {
		d.hits.addFocus(r, a, tip)
	}
}

// sftpTooltipAnchor 返回鼠标当前悬停的最上层图标按钮命中；只有最上层命中是
// 抽屉图标按钮（或行内下载图标）时才提示。
func (d *nativeWindow) sftpTooltipAnchor() (hitRegion, bool) {
	hover := d.paintHover
	if hover == nil || !hover.active {
		return hitRegion{}, false
	}
	h, ok := d.hits.at(hover.x, hover.y)
	if !ok {
		return hitRegion{}, false
	}
	switch h.action.kind {
	case "sftp-follow", "sftp-upload", "sftp-hidden", "sftp-up", "sftp-refresh", "sftp-download", "sftp-trans-dismiss":
		return h, true
	}
	return hitRegion{}, false
}

// sftpTooltipRectFor 按提示文案测量宽度（封顶于面板宽度）后计算提示框矩形。
func (d *nativeWindow) sftpTooltipRectFor(dc uintptr, panel, anchor wapi.RECT, label string) wapi.RECT {
	w := min(textWidth(dc, d.painter.status, label)+d.px(16), panel.Right-panel.Left-d.px(8))
	return sftpTooltipRect(panel, anchor, w, d.px(22), d.px)
}

// paintSFTPTooltip 在抽屉最上层绘制悬停图标按钮的中文名称提示：紧贴按钮
// 正下方并水平居中，夹紧在面板内；下方放不下时翻转到按钮正上方。
func (d *nativeWindow) paintSFTPTooltip(dc uintptr, panel wapi.RECT) {
	anchor, ok := d.sftpTooltipAnchor()
	if !ok || anchor.label == "" {
		return
	}
	pal := d.ws()
	tip := d.sftpTooltipRectFor(dc, panel, anchor.rect, anchor.label)
	d.paintTooltipCard(dc, tip, anchor.label, pal)
	d.recordTooltipRect(tip)
	d.tooltipFrameShown = true
}

// paintSFTPTransfer 绘制底部传输进度卡（下载/上传方向与结果文案区分）。
func (d *nativeWindow) paintSFTPTransfer(dc uintptr, pr wapi.RECT, t *sftpTransfer) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.roundRect(dc, pr, px(radiusControl), c.Raised)
	p.roundFrame(dc, pr, px(radiusControl), c.Border, 1)
	status := sftpTransferStatusText(t)
	if t.pending && !t.canceling && !t.canceled && t.err == "" {
		verb := "下载"
		if t.upload {
			verb = "上传"
		}
		p.textLeft(dc, box(pr.Left+px(10), pr.Top+px(6), max(0, pr.Right-pr.Left-px(110)), px(20)), p.table, c.Text, status)
		p.textRight(dc, box(pr.Left, pr.Top+px(6), max(0, pr.Right-pr.Left-px(10)), px(20)), p.table, c.Muted, fmt.Sprintf("%d%%", int(t.progress*100)))
		bar := box(pr.Left+px(10), pr.Top+px(30), max(0, pr.Right-pr.Left-px(80)), px(8))
		p.roundRect(dc, bar, 4, c.Border)
		fill := box(bar.Left, bar.Top, int32(float64(bar.Right-bar.Left)*t.progress), 8)
		if fill.Right > fill.Left {
			p.roundRect(dc, fill, 4, c.Accent)
		}
		cancel := box(pr.Right-px(66), pr.Top+px(26), px(56), px(22))
		drawSecondaryButton(dc, p, c, cancel, "取消", true, d.hoverIn(cancel))
		d.hits.addFocus(cancel, act("sftp-cancel", "", 0), "取消"+verb)
		return
	}
	ink := c.Success
	switch {
	case t.err != "":
		ink = c.Danger
	case t.canceled || t.canceling:
		ink = c.Muted
	}
	p.textLeft(dc, box(pr.Left+px(10), pr.Top+px(6), max(0, pr.Right-pr.Left-px(38)), px(20)), p.table, ink, status)
	if !t.pending || t.canceled || t.err != "" {
		dismiss := box(pr.Right-px(26), pr.Top+px(6), px(20), px(20))
		if d.hoverIn(dismiss) {
			aaFillRoundRect(dc, p, dismiss, px(4), c.Hover)
		}
		inkX := c.Muted
		if d.hoverIn(dismiss) {
			inkX = c.Text
		}
		p.stroke(dc, dismiss.Left+px(6), dismiss.Top+px(6), dismiss.Right-px(6), dismiss.Bottom-px(6), inkX)
		p.stroke(dc, dismiss.Right-px(6), dismiss.Top+px(6), dismiss.Left+px(6), dismiss.Bottom-px(6), inkX)
		d.hits.addFocus(dismiss, act("sftp-trans-dismiss", "", 0), "关闭提示")
	}
}
func drawRefreshGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeRefresh, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{20, 11}, iconPoint{19, 16}, iconPoint{15, 20}, iconPoint{10, 20}, iconPoint{6, 17}, iconPoint{4, 12}, iconPoint{6, 7}, iconPoint{10, 4}, iconPoint{15, 4}, iconPoint{20, 8})
		i.path(dc, p, ink, iconPoint{20, 3}, iconPoint{20, 8}, iconPoint{15, 8})
	})
}

func drawFolderGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	drawModuleGlyph(dc, p, r, moduleAssets, color)
}

func formatBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%.0f %s", v, units[i])
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

// paintSSHTermDisconnected 绘制未连接/已断开的终端空态卡片（含真实可点击的重新连接）。
func (d *nativeWindow) paintSSHTermDisconnected(dc uintptr, r wapi.RECT, sess *sshSession, c colorToken, font uintptr) {
	p, px := d.painter, d.px
	cy := r.Top + (r.Bottom-r.Top)/2
	title := "会话已断开"
	sub := "连接已关闭。点击下方按钮重新连接该主机。"
	switch sess.status {
	case sshConnecting:
		title = "正在连接…"
		sub = "正在与远端建立 SSH 会话，请稍候。"
	case sshAwaitTrust:
		title = "等待确认主机指纹"
		sub = "请在弹窗中核对主机指纹后决定是否信任。"
	case sshIdle:
		title = "尚未连接"
		sub = "点击下方按钮发起 SSH 连接。"
	}
	p.textCenter(dc, box(r.Left, cy-px(58), r.Right-r.Left, px(24)), p.bodyStrong, c.Text, title)
	p.textCenter(dc, box(r.Left, cy-px(32), r.Right-r.Left, px(20)), p.table, c.Muted, sub)
	if sess.status == sshDisconnected || sess.status == sshFailed || sess.status == sshIdle {
		btnW, btnH := px(140), px(32)
		btn := box((r.Left+r.Right)/2-btnW/2, cy+px(2), btnW, btnH)
		hover := d.hoverIn(btn)
		bg := c.Primary
		if hover {
			bg = c.AccentHover
		}
		p.roundRect(dc, btn, px(radiusControl), bg)
		p.textCenter(dc, btn, p.bodyStrong, c.PrimaryText, "▶ 重新连接")
		d.hits.addFocus(btn, act("ssh-reconnect-card", "", 0), "重新连接")
	}
}
