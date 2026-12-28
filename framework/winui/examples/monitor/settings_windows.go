package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type preferences struct {
	d        *dashboard
	owner    *host.Window
	title    host.Edit
	interval time.Duration
	problem  string
}

func (d *dashboard) showSettings(owner *host.Window) (*host.Window, error) {
	p := &preferences{d: d, owner: owner, interval: d.rate(), title: host.Edit{Value: d.title, Placeholder: "输入窗口名称"}}
	p.title.RequestFocus()
	return owner.OpenModal(host.Options{Title: "监控设置", Width: 420, Height: 294}, p)
}

func (p *preferences) Draw(f *host.Frame) {
	c, b, px := f.Theme, f.Bounds, f.Px
	f.Fill(b, c.CardSurface)
	l, r, y := b.Left+px(22), b.Right-px(22), b.Top+px(18)
	f.Text(rect(l, y, r, y+px(20)), gfx.FontBodyBold, c.Text, "窗口名称", gfx.AlignLeft)
	editField(f, 90, &p.title, rect(l, y+px(26), r, y+px(60)))
	y += px(77)
	f.Text(rect(l, y, r, y+px(20)), gfx.FontBodyBold, c.Text, "刷新间隔", gfx.AlignLeft)
	y += px(26)
	for i, item := range [...]struct {
		cmd   host.CommandID
		rate  time.Duration
		label string
	}{
		{intervalOne, time.Second, "1 秒"}, {intervalTwo, 2 * time.Second, "2 秒"}, {intervalFive, 5 * time.Second, "5 秒"},
	} {
		step := (r - l + px(8)) / 3
		x := l + int32(i)*step
		option(f, rect(x, y, x+step-px(8), y+px(32)), item.cmd, item.label, item.rate == p.interval)
	}
	label, color := "仅对当前窗口生效，关闭窗口后恢复默认值。", c.Muted
	if p.problem != "" {
		label, color = p.problem, c.Danger
	}
	f.Text(rect(l, y+px(37), r, y+px(62)), gfx.FontSub, color, label, gfx.AlignLeft)
	button(f, rect(r-px(170), b.Bottom-px(50), r-px(92), b.Bottom-px(18)), cancelSettings, "取消")
	area := rect(r-px(82), b.Bottom-px(50), r, b.Bottom-px(18))
	st := f.Hit(f.ID(uint64(applySettings)), applySettings, area)
	bg := c.Primary
	if st.Hovered || st.Focused {
		bg = c.AccentHover
	}
	if st.Pressed {
		bg = c.AccentPressed
	}
	rounded(f, area, px(7), bg)
	f.Text(area, gfx.FontBodyBold, c.PrimaryText, "应用", gfx.AlignCenter)
}

func (p *preferences) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	switch cmd {
	case intervalOne:
		p.interval = time.Second
	case intervalTwo:
		p.interval = 2 * time.Second
	case intervalFive:
		p.interval = 5 * time.Second
	case cancelSettings:
		w.Close()
	case applySettings:
		name := strings.TrimSpace(p.title.Value)
		if name == "" || utf8.RuneCountInString(name) > 48 {
			p.problem = "请输入 1 到 48 个字符的窗口名称。"
			p.title.RequestFocus()
			return
		}
		if !p.owner.SetTitle(name) {
			p.problem = "无法更新窗口名称。"
			return
		}
		d := p.d
		d.title = name
		if p.interval != d.rate() {
			d.interval = p.interval
			if d.stop != nil {
				close(d.stop)
				d.start(p.owner)
			}
		}
		w.Close()
	}
}
