package main

import "github.com/twgh/xcgui/wapi"

var sshEmptyShortcuts = [][2]string{
	{"连接选中主机", "Enter / 双击"},
	{"新建 SSH 主机", "Ctrl + N"},
	{"复制选区 / 中断进程", "Ctrl + C"},
	{"切换左侧栏", "Ctrl + B"},
}

func sshMainEmptyCopy(_ bool) (string, string) {
	return "没有打开的终端会话", "双击左侧主机建立连接，或直接新建 SSH 主机"
}

func (d *nativeWindow) paintSSHMainEmpty(dc uintptr, card wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	host := d.sshEmptyTarget()
	cx := (card.Left + card.Right) / 2
	width := min(px(280), card.Right-card.Left-px(24))
	if width <= 0 {
		return
	}
	left := cx - width/2
	height := card.Bottom - card.Top
	showKeys := height >= px(430)
	recent := d.app.ssh.sidebar.History
	count := 0
	if showKeys && height >= px(525) {
		count = min(len(recent), 5, int((height-px(490))/px(30)))
	}
	total := px(44 + 14 + 22 + 6 + 20 + 18 + 34)
	if host != nil {
		total += px(10 + 24)
	}
	if showKeys {
		total += px(24 + 1 + 16 + 4*26)
	}
	if count > 0 {
		total += px(20+20) + int32(count)*px(30)
	}
	y := max(card.Top+px(24), card.Top+height*45/100-total/2)
	icon := box(cx-px(22), y, px(44), px(44))
	aaFillRoundRect(dc, p, icon, px(10), pal.Surface2)
	aaStrokeRoundRect(dc, p, icon, px(10), pal.Border, 1)
	p.textCenter(dc, icon, p.pageTitle, pal.Text2, ">_")
	y += px(44 + 14)
	title, sub := sshMainEmptyCopy(host != nil)
	p.textCenter(dc, box(card.Left, y, card.Right-card.Left, px(22)), p.bodyStrong, pal.Text, title)
	y += px(22 + 6)
	p.textCenter(dc, box(card.Left, y, card.Right-card.Left, px(20)), p.body, pal.Text2, sub)
	y += px(20 + 18)

	label := "+ 新建主机"
	primary := act("ssh-host-empty-new", "", 0)
	x := cx
	if host != nil {
		label, primary = "▶ 连接终端", act("ssh-host-open", host.id, 0)
		x -= px(61)
		add := box(cx+px(5), y, px(112), px(34))
		drawSecondaryButton(dc, p, d.painter.col(), add, "+ 新建主机", true, d.hoverIn(add))
		d.hits.addFocus(add, act("ssh-host-empty-new", "", 0), "+ 新建主机")
	}
	btn := box(x-px(56), y, px(112), px(34))
	from, to := pal.Accent, pal.AccentHover
	if d.hoverIn(btn) {
		from, to = pal.AccentHover, pal.Accent
		if d.mouseDown {
			from, to = pal.AccentPressed, pal.AccentPressed
		}
	}
	aaFillRoundRectGradient(dc, p, btn, px(7), from, to)
	aaStrokeRoundRect(dc, p, btn, px(7), blendColor(from, rgb(0, 0, 0), 0.25), 1)
	p.textCenter(dc, btn, p.bodyStrong, pal.AccentOnFill, label)
	d.hits.addFocus(btn, primary, label)
	y += px(34)

	if host != nil {
		y += px(10)
		dot := rgb(0x8A, 0x93, 0xA2)
		if d.sshHostConnected(host.id) {
			dot = rgb(0x16, 0xA3, 0x4A)
		}
		target := "当前目标: " + host.name + " (" + host.user + "@" + host.host + ")"
		d.paintEmptyTargetPill(dc, cx, y, width, target, dot)
		y += px(24)
	}

	if showKeys {
		y = d.paintEmptyShortcutRows(dc, left, y, width, sshEmptyShortcuts)
	}
	if count == 0 {
		return
	}
	y += px(20)
	p.textLeft(dc, box(left, y, width, px(18)), p.status, pal.Text3, "最近连接")
	y += px(20)
	for _, item := range recent[:count] {
		row := box(left, y, width, px(30))
		if d.hoverIn(row) {
			aaFillRoundRect(dc, p, row, px(6), pal.Surface2)
		}
		p.textLeft(dc, box(left+px(4), y, px(20), px(30)), p.tableMono, pal.Text3, ">_")
		when := item.ConnectedAt.Local().Format("01-02 15:04")
		timeW := textWidth(dc, p.status, when)
		p.textLeft(dc, box(left+px(27), y, width-timeW-px(42), px(30)), p.body, pal.Text, item.Name+" · "+item.Address)
		p.textRight(dc, box(row.Left, y, width-px(8), px(30)), p.status, pal.Text3, when)
		d.hits.addFocus(row, act("ssh-recent", item.HostID, 0), "连接 "+item.Name+" · "+item.Address+" · "+when)
		y += px(30)
	}
}
