package main

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

// Notes are local to the window and keyed by record, never by display index.
type noteEditor struct {
	desk    *desk
	key     uint64
	edit    host.Edit
	message string
}

func (d *desk) openNote(w *host.Window) (*host.Window, error) {
	k := d.selected()
	if k == 0 {
		return nil, errors.New("请先选择一条工单")
	}
	p := &noteEditor{desk: d, key: k, edit: host.Edit{Value: d.notes[k], Placeholder: "输入备注，留空可删除", Submit: 2}}
	p.edit.RequestFocus()
	return w.OpenModal(host.Options{Title: fmt.Sprintf("本地备注  ·  #%07d", k), Width: 446, Height: 220}, p)
}
func (p *noteEditor) Draw(f *host.Frame) {
	px, b, c := f.Px, f.Bounds, f.Theme
	f.Fill(b, c.CardSurface)
	l, r, y := b.Left+px(20), b.Right-px(20), b.Top+px(16)
	f.Text(box(l, y, r, y+px(22)), gfx.FontBodyBold, c.Text, "工单备注", gfx.AlignLeft)
	_, err := widget.TextField(f, f.ID(1), &p.edit, box(l, y+px(28), r, y+px(62)))
	label, ink := "最多 80 个字符，关闭浏览器后清除。", c.Muted
	if p.message != "" {
		label, ink = p.message, c.Danger
	}
	style := widget.Primary
	if err != nil {
		label, ink, style = "无法创建编辑框，请取消后重试。", c.Danger, widget.Disabled
	}
	f.Text(box(l, y+px(66), r, y+px(94)), gfx.FontSub, ink, label, gfx.AlignLeft)
	widget.Button(f, f.ID(2), 1, box(r-px(172), b.Bottom-px(50), r-px(92), b.Bottom-px(18)), "取消", 0)
	widget.Button(f, f.ID(3), 2, box(r-px(80), b.Bottom-px(50), r, b.Bottom-px(18)), "应用", style)
}
func (p *noteEditor) apply() bool {
	s := strings.TrimSpace(p.edit.Value)
	if utf8.RuneCountInString(s) > 80 {
		p.message = "备注不能超过 80 个字符"
		p.edit.RequestFocus()
		return false
	}
	if s == "" {
		delete(p.desk.notes, p.key)
	} else {
		if p.desk.notes == nil {
			p.desk.notes = make(map[uint64]string)
		}
		p.desk.notes[p.key] = strings.Clone(s)
	}
	return true
}
func (p *noteEditor) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if cmd == 1 || cmd == 2 && p.apply() {
		w.Close()
	}
}
