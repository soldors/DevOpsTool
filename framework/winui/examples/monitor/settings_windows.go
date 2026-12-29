package main

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

type preferences struct {
	d        *dashboard
	owner    *host.Window
	title    host.Edit
	interval time.Duration
	problem  string
}

func (d *dashboard) showSettings(owner *host.Window) (*host.Window, error) {
	p := &preferences{d: d, owner: owner, interval: d.rate(), title: host.Edit{Value: d.title, Placeholder: "输入窗口名称", Submit: applySettings}}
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
	var active host.CommandID
	var tabs [3]widget.Tab
	for i, item := range rates() {
		tabs[i] = widget.Tab{Command: item.cmd, Label: item.label}
		if item.rate == p.interval {
			active = item.cmd
		}
	}
	widget.Tabs(f, f.ID(80), rect(l, y, r, y+px(32)), tabs[:], active)
	label, color := "仅对当前窗口生效，关闭窗口后恢复默认值。", c.Muted
	if p.problem != "" {
		label, color = p.problem, c.Danger
	}
	f.Text(rect(l, y+px(37), r, y+px(62)), gfx.FontSub, color, label, gfx.AlignLeft)
	button(f, rect(r-px(170), b.Bottom-px(50), r-px(92), b.Bottom-px(18)), cancelSettings, "取消", 0)
	area := rect(r-px(82), b.Bottom-px(50), r, b.Bottom-px(18))
	button(f, area, applySettings, "应用", widget.Primary)
}

func (p *preferences) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	switch cmd {
	case intervalOne, intervalTwo, intervalFive:
		p.interval = chosenRate(cmd)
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
		d.setRate(p.owner, p.interval)
		w.Close()
	}
}

type rateChoice struct {
	cmd   host.CommandID
	rate  time.Duration
	label string
}

func rates() [3]rateChoice {
	return [...]rateChoice{{intervalOne, time.Second, "1 秒"}, {intervalTwo, 2 * time.Second, "2 秒"}, {intervalFive, 5 * time.Second, "5 秒"}}
}

func chosenRate(cmd host.CommandID) time.Duration {
	for _, item := range rates() {
		if item.cmd == cmd {
			return item.rate
		}
	}
	return 0
}

func (d *dashboard) openRates(w *host.Window) bool {
	var items [3]widget.MenuItem
	for i, item := range rates() {
		items[i] = widget.MenuItem{Command: item.cmd, Label: "每 " + item.label + "刷新", Checked: item.rate == d.rate()}
	}
	return widget.OpenMenu(w, d.rateID, items[:])
}

func (d *dashboard) setRate(w *host.Window, interval time.Duration) {
	if interval <= 0 || interval == d.rate() {
		return
	}
	d.interval = interval
	if d.stop != nil {
		close(d.stop)
		d.start(w)
	}
}
