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
	px := d.px
	pad, gap := px(12), px(12)
	sideW := d.sshSidebarWidth(r)
	sideCard = box(r.Left+pad, r.Top+pad, sideW, max(0, r.Bottom-r.Top-2*pad))
	mainCard = box(sideCard.Right+gap, sideCard.Top, max(0, r.Right-sideCard.Right-gap-pad), sideCard.Bottom-sideCard.Top)
	return
}

func (d *nativeWindow) paintSSH(dc uintptr, r wapi.RECT) {
	// 与 SQL 工作台一致的浅灰外画布 + 两张独立圆角卡片。
	if d.live != nil && d.sshLive == nil {
		p, c := d.painter, d.painter.col()
		p.fillRect(dc, r, c.Panel)
		drawEmptyState(dc, p, c, r, "真实 SSH/SFTP 服务未就绪", "数据目录 SSH 服务初始化失败，请检查日志后重启。")
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	p.fillRect(dc, r, pal.Bg)
	sideCard, mainCard := d.sshCards(r)
	gap := px(12)
	d.wsCard(dc, sideCard, pal)
	d.wsCard(dc, mainCard, pal)
	restoreSide := clipRoundRect(dc, sideCard, px(10))
	d.paintSSHHosts(dc, sideCard)
	restoreSide()
	sash := box(sideCard.Right, sideCard.Top, gap, sideCard.Bottom-sideCard.Top)
	p.vLine(dc, (sash.Left+sash.Right)/2, sash.Top+px(8), sash.Bottom-sash.Top-px(16), pal.Border)
	d.paintSQLSplitterHandle(dc, sash, pal, true, d.explorerDragging && d.explorerResizeKind == "ssh-side")
	d.hits.add(sash, act("ssh-side-resize", "", 0), "拖动调整主机侧栏宽度")
	restoreMain := clipRoundRect(dc, mainCard, px(10))
	d.paintSSHMain(dc, mainCard)
	restoreMain()
	if d.app.ssh.prompt.open {
		d.paintHostKeyPrompt(dc, r)
	}
	if d.app.ssh.hostForm.open {
		d.paintSSHHostForm(dc, r)
	}
}

// paintSSHHostForm 绘制新建主机的模态表单（D40）。
func (d *nativeWindow) paintSSHHostForm(dc uintptr, area wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	f := &d.app.ssh.hostForm
	_ = f
	p.fillRect(dc, area, c.Rail)
	w, h := px(480), px(384)
	cx := area.Left + (area.Right-area.Left-w)/2
	cy := area.Top + (area.Bottom-area.Top-h)/2
	card := box(cx, cy, w, h)
	p.roundRect(dc, card, px(radiusPanel), c.Panel)
	p.roundFrame(dc, card, px(radiusPanel), c.Border, 1)
	p.textLeft(dc, box(card.Left+px(20), card.Top+px(14), w-px(40), px(28)), p.pageTitle, c.Text, "新建 SSH 主机")
	fields := []struct{ key, label, val string }{
		{"name", "名称", f.name}, {"host", "主机", f.host}, {"port", "端口", f.port},
		{"user", "用户名", f.user}, {"cred", "凭据引用", f.credRef},
	}
	y := card.Top + px(54)
	for _, fl := range fields {
		p.textLeft(dc, box(card.Left+px(20), y, px(90), px(28)), p.table, c.Muted, fl.label)
		vr := box(card.Left+px(114), y, w-px(134), px(28))
		border := c.Border
		if f.editing == fl.key {
			border = c.Accent
		}
		p.roundRect(dc, vr, px(radiusControl), c.Canvas)
		p.roundFrame(dc, vr, px(radiusControl), border, condI32(f.editing == fl.key, 2, 1))
		shown := fl.val
		col := c.Text
		if shown == "" {
			shown, col = "—", c.DisabledText
		}
		p.textLeft(dc, inset(vr, px(10), 0), p.code, col, shown)
		d.hits.addFocus(vr, act("ssh-form-field", fl.key, 0), fl.label)
		y += px(34)
	}
	// 环境单选框：复用 SQL 新建连接的已优化分段单选样式（填充强调色药丸 + hover 反馈）。
	p.textLeft(dc, box(card.Left+px(20), y, px(90), px(28)), p.table, c.Muted, "环境")
	envSeg := box(card.Left+px(114), y, w-px(134), px(28))
	sel := 0 // 测试
	if f.envProd {
		sel = 1
	}
	if d.modal.connSegRects == nil {
		d.modal.connSegRects = map[string][]wapi.RECT{}
	}
	d.paintConnSegmented(dc, "ssh-env", envSeg, []string{"测试", "生产"}, sel, d.ws())
	if rects, okm := d.modal.connSegRects["ssh-env"]; okm && len(rects) == 2 {
		d.hits.addFocus(rects[0], act("ssh-form-env", "test", 0), "测试环境")
		d.hits.addFocus(rects[1], act("ssh-form-env", "prod", 0), "生产环境")
	}
	y += px(34)
	if f.err != "" {
		p.textLeft(dc, box(card.Left+px(20), y, w-px(40), px(20)), p.table, c.Danger, f.err)
	}
	by := card.Bottom - px(50)
	okR := box(card.Right-px(104), by, px(84), px(32))
	p.roundRect(dc, okR, px(radiusControl), c.Primary)
	p.textCenter(dc, okR, p.bodyStrong, c.PrimaryText, "连接")
	d.hits.addFocus(okR, act("ssh-form-connect", "", 0), "连接")
	cancelR := box(card.Right-px(200), by, px(84), px(32))
	drawSecondaryButton(dc, p, c, cancelR, "取消", true, d.hoverIn(cancelR))
	d.hits.addFocus(cancelR, act("ssh-form-cancel", "", 0), "取消")
}

// paintHostKeyPrompt 绘制首次指纹确认 / 变更阻断（D41）。
func (d *nativeWindow) paintHostKeyPrompt(dc uintptr, area wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pr := d.app.ssh.prompt
	// 半透明遮罩用填充表现。
	p.fillRect(dc, area, c.Rail)
	w := px(520)
	h := px(300)
	cx := area.Left + (area.Right-area.Left-w)/2
	cy := area.Top + (area.Bottom-area.Top-h)/2
	card := box(cx, cy, w, h)
	p.roundRect(dc, card, px(radiusPanel), c.Panel)
	p.roundFrame(dc, card, px(radiusPanel), c.Border, 1)
	title := "确认主机指纹"
	if pr.changed {
		title = "主机指纹已变化（已阻断）"
	}
	titleColor := c.Text
	if pr.changed {
		titleColor = c.Danger
	}
	p.textLeft(dc, box(card.Left+px(20), card.Top+px(16), w-px(40), px(30)), p.pageTitle, titleColor, title)
	y := card.Top + px(58)
	prop := func(k, v string, vc uint32) {
		p.textLeft(dc, box(card.Left+px(20), y, px(110), px(24)), p.table, c.Muted, k)
		p.textLeft(dc, box(card.Left+px(130), y, w-px(150), px(24)), p.code, vc, v)
		y += px(28)
	}
	prop("主机", pr.host+":"+pr.port, c.Text)
	prop("算法", pr.algorithm, c.Text)
	prop("指纹", pr.fingerprint, c.Text)
	if pr.changed {
		p.textLeft(dc, box(card.Left+px(20), y+px(4), w-px(40), px(40)), p.table, c.Danger,
			"服务器密钥与已记录不一致，连接被阻断。\n需独立人工验证处理，不提供就地接受。")
	} else {
		p.textLeft(dc, box(card.Left+px(20), y+px(4), w-px(40), px(24)), p.table, c.Muted,
			"首次连接此主机。请核对指纹后决定是否信任。")
	}
	// 按钮
	by := card.Bottom - px(52)
	if pr.changed {
		okR := box(card.Right-px(104), by, px(84), px(30))
		drawSecondaryButton(dc, p, c, okR, "知道了", true, d.hoverIn(okR))
		d.hits.addFocus(okR, act("hostkey-reject", "", 0), "关闭")
	} else {
		accept := box(card.Right-px(104), by, px(84), px(30))
		p.roundRect(dc, accept, px(radiusControl), c.Primary)
		p.textCenter(dc, accept, p.bodyStrong, c.PrimaryText, "接受")
		d.hits.addFocus(accept, act("hostkey-confirm", "", 0), "接受指纹")
		cancel := box(card.Right-px(200), by, px(84), px(30))
		drawSecondaryButton(dc, p, c, cancel, "取消", true, d.hoverIn(cancel))
		d.hits.addFocus(cancel, act("hostkey-reject", "", 0), "取消")
	}
}

func (d *nativeWindow) moduleContextRect(dc uintptr, r wapi.RECT, title, sub string) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	p.textLeft(dc, box(r.Left+px(uiV4ContextPadX), r.Top+px(uiV4TitleY), r.Right-r.Left-px(40), px(uiV4TitleH)), p.pageTitle, c.Text, title)
	p.textLeft(dc, box(r.Left+px(uiV4ContextPadX), r.Top+px(uiV4SubY), r.Right-r.Left-px(40), px(uiV4SubH)), p.table, c.Muted, sub)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, c.Border)
}

// paintSSHHosts 绘制左侧主机卡片清单。
func (d *nativeWindow) paintSSHHosts(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	s := &d.app.ssh
	p.fillRect(dc, r, pal.Surface)
	headerH := px(v4HeaderH)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), pal.Surface2)
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, pal.Border)
	bar := box(r.Left+px(14), r.Top+(headerH-px(11))/2, px(3), px(11))
	aaFillRoundRect(dc, p, bar, px(2), c.Accent)
	p.textLeft(dc, box(bar.Right+px(8), r.Top, r.Right-bar.Right-px(92), headerH), p.panelTitle, c.Text, "主机")
	addR := box(r.Right-px(10)-px(24), r.Top+(headerH-px(24))/2, px(24), px(24))
	refR := box(addR.Left-px(6)-px(24), addR.Top, px(24), px(24))
	apiIconButton(d, dc, c, refR, func(ir wapi.RECT) { v4RefreshIcon(dc, ir, c.Muted) })
	apiIconButton(d, dc, c, addR, func(ir wapi.RECT) { v4PlusIcon(dc, ir, c.Muted) })
	d.hits.addFocus(refR, act("ssh-host-refresh", "", 0), "刷新主机")
	d.hits.addFocus(addR, act("ssh-host-new", "", 0), "新建主机")

	searchR := box(r.Left+px(v4SearchPadH), r.Top+headerH+px(v4SearchPadV),
		r.Right-r.Left-px(2*v4SearchPadH), px(v4SearchH))
	d.paintSSHHostSearch(dc, searchR)
	d.hits.addFocus(searchR, act("ssh-host-filter", "", 0), "筛选主机")

	listTop := searchR.Bottom + px(v4SearchPadV+v4ContentPadTop)
	rowH := px(sshHostRowH)
	visible := s.sshFilteredHosts()
	viewH := int32(r.Bottom - listTop - px(v4ContentPadBottom))
	maxScroll := int32(0)
	if int32(len(visible))*rowH > viewH {
		maxScroll = int32(len(visible))*rowH - viewH
	}
	if int32(s.hostScroll) > maxScroll {
		s.hostScroll = int(maxScroll)
	}
	if s.hostScroll < 0 {
		s.hostScroll = 0
	}
	if len(visible) == 0 {
		d.paintSSHHostsEmpty(dc, box(r.Left+px(v4ContentPadH), listTop, r.Right-r.Left-px(2*v4ContentPadH), viewH), strings.TrimSpace(s.hostFilter) != "")
		return
	}
	y := listTop - int32(s.hostScroll)
	for _, hi := range visible {
		h := s.hosts[hi]
		if y+rowH <= listTop {
			y += rowH
			continue
		}
		if y >= r.Bottom {
			break
		}
		row := box(r.Left+px(v4ContentPadH), y, r.Right-r.Left-px(2*v4ContentPadH), rowH-px(2))
		activeHost := s.activeSession() != nil && s.activeSession().hostID == h.id
		switch {
		case hi == s.hostSel || activeHost:
			aaFillRoundRect(dc, p, row, px(6), c.AccentSoft)
		case d.hoverIn(row):
			aaFillRoundRect(dc, p, row, px(6), c.Hover)
		}
		badgeText := "SSH"
		badgeColor := c.Accent
		if h.credRef != "" {
			badgeText, badgeColor = "KEY", c.Warning
		}
		drawMiniBadge(dc, p, c, box(row.Left+px(8), row.Top+px(8), px(30), px(17)), badgeText, badgeColor)
		textX := row.Left + px(46)
		textW := row.Right - textX - px(64)
		p.textLeft(dc, box(textX, row.Top+px(5), textW, px(18)), p.status, c.Text, h.name)
		who := h.user
		if who == "" {
			who = "user"
		}
		addr := who + "@" + h.host + ":" + h.port
		if h.env == envProd {
			addr += " · 生产"
		}
		p.textLeft(dc, box(textX, row.Top+px(24), textW, px(16)), p.status, c.Muted, addr)
		// 右侧在线点 + 测试连接（轻量图标按钮）。
		dotColor := c.Muted
		if activeHost && s.activeSession() != nil {
			dotColor = sshStatusColor(c, s.activeSession().status)
		}
		p.dot(dc, row.Right-px(58), row.Top+(rowH-px(2))/2, px(3), dotColor)
		tr := box(row.Right-px(36), row.Top+(rowH-px(26))/2, px(28), px(24))
		if d.hoverIn(tr) {
			p.roundRect(dc, tr, px(radiusControl), c.Hover)
		}
		p.textCenter(dc, tr, p.status, c.Accent, "测")
		if y >= listTop {
			d.hits.add(tr, act2("ssh-host-probe", h.id, ""), "测试连接 "+h.name)
			d.hits.addFocus(row, act2("ssh-host", h.id, ""), h.name)
		}
		y += rowH
	}
}

// paintSSHHostSearch 复用 SQL 对象浏览器搜索框样式与放大镜。
func (d *nativeWindow) paintSSHHostSearch(dc uintptr, r wapi.RECT) {
	if r.Right <= r.Left {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	aaFillRoundRect(dc, p, r, px(7), c.Raised)
	aaStrokeRoundRect(dc, p, r, px(7), c.BorderStrong, 1)
	iconR := box(r.Left+px(9), r.Top+(r.Bottom-r.Top-px(13))/2, px(13), px(13))
	v4SearchIcon(dc, iconR, c.Muted)
	textR := box(iconR.Right+px(6), r.Top, r.Right-iconR.Right-px(14), r.Bottom-r.Top)
	txt := d.app.ssh.hostFilter
	if txt == "" {
		p.textLeft(dc, textR, p.status, c.Text3, "筛选主机名 / 地址 / 端口")
	} else {
		p.textLeft(dc, textR, p.status, c.Text, objectSearchVisibleTail(dc, p.status, txt, textR.Right-textR.Left))
	}
}

// sshHostsEmptyCopy 区分「暂无主机」与「筛选无匹配」。
func sshHostsEmptyCopy(filtered bool) (string, string) {
	if filtered {
		return "无匹配主机", ""
	}
	return "暂无主机", "创建第一台 SSH 主机后即可打开终端。"
}

// paintSSHHostsEmpty 区分「暂无主机」与「筛选无匹配」。
func (d *nativeWindow) paintSSHHostsEmpty(dc uintptr, r wapi.RECT, filtered bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	title, detail := sshHostsEmptyCopy(filtered)
	cy := r.Top + (r.Bottom-r.Top)/2
	if filtered {
		p.textCenter(dc, box(r.Left, cy-px(10), r.Right-r.Left, px(20)), p.status, c.Muted, title)
		return
	}
	iconR := box((r.Left+r.Right)/2-px(14), cy-px(58), px(28), px(28))
	aaStrokeRoundRect(dc, p, iconR, px(7), c.SoftBorder, 1)
	p.textCenter(dc, iconR, p.code, c.Muted, ">_")
	p.textCenter(dc, box(r.Left, cy-px(20), r.Right-r.Left, px(22)), p.bodyStrong, c.Text, title)
	p.textCenter(dc, box(r.Left, cy+px(2), r.Right-r.Left, px(18)), p.status, c.Muted, detail)
	btn := box((r.Left+r.Right)/2-px(58), cy+px(28), px(116), px(28))
	drawSecondaryButton(dc, p, c, btn, "+ 新建主机", true, d.hoverIn(btn))
	d.hits.addFocus(btn, act("ssh-host-new-empty", "", 0), "+ 新建主机")
}

// sshStatusBarSummary 返回 SSH 左下角状态栏文案与状态。
func (d *nativeWindow) sshStatusBarSummary() (string, sshSessionStatus) {
	sess := d.app.ssh.activeSession()
	if sess == nil {
		return "未连接 | 空闲", sshDisconnected
	}
	if sess.status == sshConnected {
		if h := d.sshHostByID(sess.hostID); h != nil {
			who := h.user
			if who == "" {
				who = "user"
			}
			return who + "@" + h.host + ":" + h.port + " · UTF-8", sess.status
		}
		return sess.title + " · UTF-8", sess.status
	}
	return sshSessionLabel(sess) + " | 空闲", sess.status
}

// sshMainEmptyCopy 返回主区空态标题/说明。
func sshMainEmptyCopy(hasHosts bool) (string, string) {
	if hasHosts {
		return "选择一台主机", "点击左侧主机快速建立会话，或使用快速连接。"
	}
	return "暂无主机", "创建第一台 SSH 主机后即可打开终端。"
}

// paintSSHMainEmpty 绘制可操作的主区空态：终端语义图标 + 主/次按钮。
func (d *nativeWindow) paintSSHMainEmpty(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	cy := r.Top + (r.Bottom-r.Top)/2
	iconR := box((r.Left+r.Right)/2-px(22), cy-px(86), px(44), px(44))
	aaFillRoundRect(dc, p, iconR, px(10), c.Raised)
	aaStrokeRoundRect(dc, p, iconR, px(10), c.SoftBorder, 1)
	p.textCenter(dc, iconR, p.pageTitle, c.Muted, ">_")
	title, sub := sshMainEmptyCopy(len(d.app.ssh.hosts) > 0)
	p.textCenter(dc, box(r.Left, cy-px(24), r.Right-r.Left, px(24)), p.bodyStrong, c.Text, title)
	p.textCenter(dc, box(r.Left, cy+px(2), r.Right-r.Left, px(20)), p.table, c.Muted, sub)
	primaryLabel := "快速连接"
	if len(d.app.ssh.hosts) == 0 {
		primaryLabel = "+ 新建主机"
	}
	primary := box((r.Left+r.Right)/2-px(104), cy+px(36), px(100), px(30))
	p.roundRect(dc, primary, px(radiusControl), c.Primary)
	p.textCenter(dc, primary, p.bodyStrong, c.PrimaryText, primaryLabel)
	primaryAct := "ssh-quick-connect"
	if len(d.app.ssh.hosts) == 0 {
		primaryAct = "ssh-host-empty-new"
	}
	d.hits.addFocus(primary, act(primaryAct, "", 0), primaryLabel)
	secondary := box((r.Left+r.Right)/2+px(4), cy+px(36), px(100), px(30))
	secondaryLabel, secondaryAct := "快速连接", "ssh-quick-connect"
	if len(d.app.ssh.hosts) > 0 {
		secondaryLabel, secondaryAct = "+ 新建主机", "ssh-host-empty-new"
	}
	drawSecondaryButton(dc, p, c, secondary, secondaryLabel, true, d.hoverIn(secondary))
	d.hits.addFocus(secondary, act(secondaryAct, "", 0), secondaryLabel)
}

// paintSSHMain 绘制会话标签 + 终端 + SFTP 抽屉。
func (d *nativeWindow) paintSSHMain(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	s := &d.app.ssh
	p.fillRect(dc, r, pal.Surface)
	// 会话标签栏 + 明确的「新建主机」动作。
	tabH := px(38)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, tabH), pal.Surface2)
	p.hLine(dc, r.Left, r.Top+tabH-1, r.Right-r.Left, pal.Border)
	newW := px(104)
	newR := box(r.Right-px(10)-newW, r.Top+px(5), newW, tabH-px(10))
	drawSecondaryButton(dc, p, c, newR, "+ 新建主机", true, d.hoverIn(newR))
	d.hits.addFocus(newR, act("ssh-host-new-top", "", 0), "+ 新建主机")
	tabsRight := newR.Left - px(8)
	tx := r.Left + px(8)
	for i, sess := range s.sessions {
		w := textWidth(dc, p.body, sess.title) + px(56)
		if w < px(120) {
			w = px(120)
		}
		if tx+w > tabsRight {
			break
		}
		tr := box(tx, r.Top+px(5), w, tabH-px(8))
		if i == s.active {
			p.roundRect(dc, tr, px(radiusControl), c.Canvas)
			p.hLine(dc, tr.Left+px(8), tr.Bottom-1, tr.Right-tr.Left-px(16), c.Accent)
		} else if d.hoverIn(tr) {
			p.roundRect(dc, tr, px(radiusControl), c.Hover)
		}
		dotColor := sshStatusColor(c, sess.status)
		p.dot(dc, tr.Left+px(14), (tr.Top+tr.Bottom)/2, px(3), dotColor)
		tc := c.Text
		if i != s.active {
			tc = c.Muted
		}
		p.textLeft(dc, box(tr.Left+px(24), tr.Top, w-px(46), tr.Bottom-tr.Top), p.body, tc, sess.title)
		// 关闭
		cl := box(tr.Right-px(24), tr.Top+(tr.Bottom-tr.Top-px(16))/2, px(16), px(16))
		p.stroke(dc, cl.Left+px(5), cl.Top+px(5), cl.Right-px(5), cl.Bottom-px(5), c.Muted)
		p.stroke(dc, cl.Left+px(5), cl.Bottom-px(5), cl.Right-px(5), cl.Top+px(5), c.Muted)
		d.hits.addFocus(tr, act("ssh-sess", "", i), sess.title)
		d.hits.add(cl, act("ssh-sess-close", "", i), "关闭会话")
		tx = tr.Right + px(4)
	}

	sess := s.activeSession()
	content := box(r.Left, r.Top+tabH, r.Right-r.Left, r.Bottom-(r.Top+tabH))
	if sess == nil {
		d.paintSSHMainEmpty(dc, content)
		return
	}
	// 工具条
	tb := box(content.Left, content.Top, content.Right-content.Left, px(44))
	p.fillRect(dc, tb, c.Panel)
	p.hLine(dc, tb.Left, tb.Bottom-1, tb.Right-tb.Left, c.Border)
	bx := content.Left + px(16)
	// 状态徽标
	drawMiniBadge(dc, p, c, box(bx, tb.Top+px(11), px(120), px(22)), sshSessionLabel(sess), sshStatusColor(c, sess.status))
	bx += px(132)
	// 连接/断开
	label := "断开会话"
	connectIcon := drawStopGlyph
	if sess.status == sshDisconnected || sess.status == sshFailed || sess.status == sshIdle {
		label, connectIcon = "连接", drawPlayGlyph
	}
	w := sshToolWidth(d, dc, label)
	tog := box(bx, tb.Top+px(8), w, px(28))
	sshToolButton(d, dc, tog, label, connectIcon, true)
	d.hits.addFocus(tog, act("ssh-toggle", "", 0), label)
	bx += w + px(4)
	// 重连
	re := box(bx, tb.Top+px(8), sshToolWidth(d, dc, "重连"), px(28))
	sshToolButton(d, dc, re, "重连", drawRefreshGlyph, sess.status != sshConnecting)
	d.hits.addFocus(re, act("ssh-reconnect", "", 0), "重连")
	bx += re.Right - re.Left + px(4)
	// 清屏
	clr := box(bx, tb.Top+px(8), sshToolWidth(d, dc, "清屏"), px(28))
	sshToolButton(d, dc, clr, "清屏", drawSSHClearIcon, true)
	d.hits.addFocus(clr, act("ssh-clear", "", 0), "清屏")
	bx += clr.Right - clr.Left + px(8)
	p.vLine(dc, bx, tb.Top+px(10), px(24), c.Border)
	bx += px(10)
	// SFTP 抽屉开关
	sfLabel := "打开文件"
	if sess.sftpOpen {
		sfLabel = "收起文件"
	}
	sf := box(bx, tb.Top+px(8), sshToolWidth(d, dc, sfLabel), px(28))
	sshToolButton(d, dc, sf, sfLabel, drawFolderGlyph, true)
	d.hits.addFocus(sf, act("sftp-toggle", "", 0), sfLabel)
	bx += sf.Right - sf.Left + px(4)
	// G-TC-M2：下载任务中心开关（只读面板，重启后离线可查）。
	tcLabel := "下载任务"
	if s.downloadsOpen {
		tcLabel = "退出任务"
	}
	tc := box(bx, tb.Top+px(8), sshToolWidth(d, dc, tcLabel), px(28))
	sshToolButton(d, dc, tc, tcLabel, drawFileGlyph, true)
	d.hits.addFocus(tc, act("taskcenter-toggle", "", 0), tcLabel)

	term := box(content.Left, content.Top+px(44), content.Right-content.Left, content.Bottom-(content.Top+px(44)))
	// G-TC-M2：任务中心打开时替换终端+SFTP 抽屉区域。
	if s.downloadsOpen {
		d.paintTaskCenter(dc, box(term.Left+px(12), term.Top+px(8), term.Right-term.Left-px(24), term.Bottom-term.Top-px(20)))
		return
	}
	termRight := term.Right
	if sess.sftpOpen {
		drawW := d.sshSftpWidth(term)
		sftpRect := box(term.Right-px(12)-drawW, term.Top+px(8), drawW, term.Bottom-term.Top-px(16))
		// SFTP 面板左侧居中拖柄。
		paneSash := box(sftpRect.Left-px(12), term.Top+px(8), px(12), term.Bottom-term.Top-px(16))
		d.paintSQLSplitterHandle(dc, paneSash, d.ws(), true, d.explorerDragging && d.explorerResizeKind == "ssh-sftp")
		d.hits.add(paneSash, act("ssh-sftp-resize", "", 0), "拖动调整 SFTP 面板宽度")
		termRight = sftpRect.Left - px(12)
		d.paintSFTP(dc, sftpRect)
	}
	d.paintTerminal(dc, box(term.Left+px(12), term.Top+px(8), termRight-term.Left-px(16), term.Bottom-term.Top-px(20)), sess)
}

func sshToolWidth(d *nativeWindow, dc uintptr, label string) int32 {
	px := d.px
	return px(14) + px(6) + textWidth(dc, d.painter.status, label) + px(16)
}

// sshToolButton 绘制 SQL 风格的无底框图标+文字工具项。
func sshToolButton(d *nativeWindow, dc uintptr, r wapi.RECT, label string, icon func(uintptr, nativePainter, wapi.RECT, uint32), enabled bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	ink := c.Text
	if !enabled {
		ink = c.DisabledText
	}
	if enabled && d.hoverIn(r) {
		p.roundRect(dc, r, px(5), c.Hover)
	}
	iconR := box(r.Left+px(6), r.Top+(r.Bottom-r.Top-px(14))/2, px(14), px(14))
	if icon != nil {
		icon(dc, p, iconR, condU32(enabled, ink, c.DisabledText))
	}
	p.textLeft(dc, box(iconR.Right+px(6), r.Top, r.Right-iconR.Right-px(8), r.Bottom-r.Top), p.status, ink, label)
}

func drawSSHClearIcon(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.stroke(dc, r.Left+px3(r), r.Top+px3(r), r.Right-px3(r), r.Top+px3(r), color)
	p.stroke(dc, r.Left+px3(r), r.Top+px3(r)+4, r.Right-px3(r), r.Top+px3(r)+4, color)
	p.stroke(dc, r.Left+px3(r), r.Bottom-px3(r), r.Right-px3(r), r.Bottom-px3(r), color)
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

// paintTerminal 绘制终端输出与输入行。
func (d *nativeWindow) paintTerminal(dc uintptr, r wapi.RECT, sess *sshSession) {
	p, c, px := d.painter, d.painter.col(), d.px
	prefs := d.preferences()
	switch prefs.SSHBackground {
	case "dark":
		c = newThemeAccent(true, d.app.theme.accent).color
	case "light":
		c = newThemeAccent(false, d.app.theme.accent).color
	}
	font := d.sshTerminalFont()
	p.roundRect(dc, r, px(radiusPanel), c.Canvas)
	p.roundFrame(dc, r, px(radiusPanel), c.Border, 1)
	lineH := px(prefs.SSHSize + 9)
	ly := r.Top + px(10)
	maxLines := int((r.Bottom - px(40) - ly) / lineH)
	start := 0
	if len(sess.lines) > maxLines && maxLines > 0 {
		start = len(sess.lines) - maxLines - sess.scroll
		if start < 0 {
			start = 0
		}
	}
	for _, ln := range sess.lines[start:] {
		if ly+lineH > r.Bottom-px(40) {
			break
		}
		p.textLeft(dc, box(r.Left+px(14), ly, r.Right-r.Left-px(28), lineH), font, sshTerminalLineColor(c, ln, prefs.SSHHighlight), ln.value)
		ly += lineH
	}
	// 输入行
	inR := box(r.Left+px(12), r.Bottom-px(38), r.Right-r.Left-px(24), px(28))
	prompt := "ops@host:~$"
	p.textLeft(dc, box(inR.Left, inR.Top, px(140), px(28)), font, c.Accent, prompt)
	pw := textWidth(dc, font, prompt)
	inputBox := box(inR.Left+pw+px(8), inR.Top, inR.Right-inR.Left-pw-px(16), px(28))
	p.roundRect(dc, inputBox, px(radiusControl), c.Rail)
	p.roundFrame(dc, inputBox, px(radiusControl), c.Border, 1)
	enabled := sess.status == sshConnected
	txt := sess.input
	col := c.Text
	if !enabled {
		txt, col = "会话未连接", c.DisabledText
	} else if txt == "" {
		txt, col = "输入命令…", c.Muted
	}
	p.textLeft(dc, box(inputBox.Left+px(8), inputBox.Top, inputBox.Right-inputBox.Left-px(14), px(28)), font, col, txt)
	d.hits.addFocus(inputBox, act("ssh-input", "", 0), "终端输入")
}

func (d *nativeWindow) sshTerminalFont() uintptr {
	if d.sshPreferenceFont == 0 {
		p := d.preferences()
		d.sshPreferenceFont = makeStackFont([]string{p.SSHFont, "Consolas", "Courier New"},
			fontSpec{p.SSHSize, p.SSHSize + 9, 400}, d.dpi, "terminal")
	}
	if d.sshPreferenceFont == 0 {
		return d.painter.code
	}
	return d.sshPreferenceFont
}

func (d *nativeWindow) releaseSSHPreferenceFont() {
	if d.sshPreferenceFont != 0 {
		deleteObject.Call(d.sshPreferenceFont)
		d.sshPreferenceFont = 0
	}
}

func sshTerminalLineColor(c colorToken, line sshLine, highlight bool) uint32 {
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

// paintSFTP 绘制当前会话的 SFTP 抽屉（D45/D46）。
func (d *nativeWindow) paintSFTP(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	sess := d.app.ssh.activeSession()
	if sess == nil {
		return
	}
	p.roundRect(dc, r, px(radiusPanel), c.Panel)
	p.roundFrame(dc, r, px(radiusPanel), c.Border, 1)
	p.textLeft(dc, box(r.Left+px(14), r.Top+px(8), px(160), px(22)), p.panelTitle, c.Text, "文件传输")
	upR := box(r.Right-px(72), r.Top+px(9), px(24), px(22))
	if d.hoverIn(upR) {
		p.roundRect(dc, upR, px(4), c.Hover)
	}
	drawChevron(dc, p, (upR.Left+upR.Right)/2, (upR.Top+upR.Bottom)/2, px(4), false, c.Muted)
	d.hits.addFocus(upR, act("sftp-up", "", 0), "上级目录")
	refreshR := box(r.Right-px(42), r.Top+px(9), px(24), px(22))
	if d.hoverIn(refreshR) {
		p.roundRect(dc, refreshR, px(4), c.Hover)
	}
	drawRefreshGlyph(dc, p, box(refreshR.Left+px(5), refreshR.Top+px(4), px(14), px(14)), c.Muted)
	d.hits.addFocus(refreshR, act("sftp-refresh", "", 0), "刷新")
	pathR := box(r.Left+px(14), r.Top+px(38), r.Right-r.Left-px(28), px(26))
	p.roundRect(dc, pathR, px(radiusControl), c.Raised)
	p.textLeft(dc, box(pathR.Left+px(8), pathR.Top, pathR.Right-pathR.Left-px(14), pathR.Bottom-pathR.Top), p.code, c.Muted, sess.sftpPath)
	ly := pathR.Bottom + px(8)
	rowH := px(32)
	if len(sess.sftpEntries) == 0 {
		p.textLeft(dc, box(r.Left+px(14), ly, r.Right-r.Left-px(28), px(22)), p.table, c.Muted, "（空目录）")
	}
	for _, e := range sess.sftpEntries {
		if ly+rowH > r.Bottom-px(70) {
			break
		}
		rowR := box(r.Left+px(10), ly, r.Right-r.Left-px(20), rowH)
		if d.hoverIn(rowR) {
			p.roundRect(dc, rowR, px(4), c.Hover)
		}
		if e.isDir {
			drawFolderGlyph(dc, p, box(rowR.Left+px(8), rowR.Top+px(9), px(14), px(14)), c.Warning)
			p.textLeft(dc, box(rowR.Left+px(30), rowR.Top, rowR.Right-rowR.Left-px(110), rowH), p.code, c.Text, e.name+"/")
			d.hits.addFocus(rowR, act2("sftp-dir", e.name, ""), e.name)
		} else {
			drawFileGlyph(dc, p, box(rowR.Left+px(8), rowR.Top+px(9), px(14), px(14)), c.Muted)
			p.textLeft(dc, box(rowR.Left+px(30), rowR.Top, rowR.Right-rowR.Left-px(160), rowH), p.code, c.Text, e.name)
			p.textRight(dc, box(rowR.Right-px(150), rowR.Top, px(50), rowH), p.status, c.Muted, formatBytes(e.size))
			dl := box(rowR.Right-px(90), rowR.Top+px(5), px(80), px(22))
			drawSecondaryButton(dc, p, c, dl, "下载", true, d.hoverIn(dl))
			d.hits.addFocus(dl, act2("sftp-download", e.name, ""), "下载 "+e.name)
		}
		ly += rowH
	}
	if sess.sftpTrans != nil {
		t := sess.sftpTrans
		pr := box(r.Left+px(12), r.Bottom-px(60), r.Right-r.Left-px(24), px(50))
		p.roundRect(dc, pr, px(radiusControl), c.Raised)
		switch {
		case t.canceling:
			p.textLeft(dc, inset(pr, px(10), 0), p.table, c.Muted, "正在取消下载…")
		case t.canceled:
			p.textLeft(dc, inset(pr, px(10), 0), p.table, c.Muted, "已取消下载")
		case t.err != "":
			p.textLeft(dc, box(pr.Left+px(10), pr.Top+px(6), pr.Right-pr.Left-px(20), px(20)), p.table, c.Danger, "下载失败："+t.err)
		case t.pending:
			p.textLeft(dc, box(pr.Left+px(10), pr.Top+px(6), pr.Right-pr.Left-px(110), px(20)), p.table, c.Text, "正在下载 "+t.name)
			p.textRight(dc, box(pr.Left, pr.Top+px(6), pr.Right-pr.Left-px(10), px(20)), p.table, c.Muted, fmt.Sprintf("%d%%", int(t.progress*100)))
			bar := box(pr.Left+px(10), pr.Top+px(30), pr.Right-pr.Left-px(80), px(8))
			p.roundRect(dc, bar, 4, c.Border)
			fill := box(bar.Left, bar.Top, int32(float64(bar.Right-bar.Left)*t.progress), 8)
			if fill.Right > fill.Left {
				p.roundRect(dc, fill, 4, c.Accent)
			}
			cancel := box(pr.Right-px(66), pr.Top+px(26), px(56), px(22))
			drawSecondaryButton(dc, p, c, cancel, "取消", true, d.hoverIn(cancel))
			d.hits.addFocus(cancel, act("sftp-cancel", "", 0), "取消下载")
		default:
			p.textLeft(dc, inset(pr, px(10), 0), p.table, c.Success, "下载完成 "+t.name)
		}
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
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KB", float64(n)/1024)
}

var _ = strings.TrimSpace
var _ = wapi.RECT{}
