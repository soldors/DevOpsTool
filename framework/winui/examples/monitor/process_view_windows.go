package main

import (
	"fmt"
	"strconv"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func editField(f *host.Frame, key uint64, e *host.Edit, r gfx.Rect) {
	c, px := f.Theme, f.Px
	_, line := f.Fonts.Font(gfx.FontBody).MeasureText(f.DC, "输入")
	top := (r.Top + r.Bottom - line) / 2
	box := rect(r.Left+px(10), top, r.Right-px(10), top+line)
	st, err := f.Edit(f.ID(key), e, box, r)
	edge := c.Border
	if st.Focused {
		edge = c.Accent
	}
	rounded(f, r, px(7), edge)
	rounded(f, inset(r, 1), px(7)-1, c.Search)
	if err != nil {
		f.Text(box, gfx.FontSub, c.Danger, "输入框暂不可用", gfx.AlignLeft)
	}
}

func (t *processTable) draw(f *host.Frame, b gfx.Rect) {
	c, px := f.Theme, f.Px
	t.prepare()
	b.Bottom -= px(15)
	rounded(f, b, px(11), c.CardBorder)
	rounded(f, inset(b, 1), px(11)-1, c.CardSurface)
	l, r, top := b.Left+px(16), b.Right-px(16), b.Top+px(13)
	title := "本机进程"
	if !t.when.IsZero() {
		title += fmt.Sprintf("  %d / %d", len(t.filtered), len(t.rows))
	}
	left := max(l+px(160), r-px(388))
	f.Text(rect(l, top, left-px(12), top+px(32)), gfx.FontModalTitle, c.Text, title, gfx.AlignLeft)
	t.query.Placeholder = "搜索进程名称或 PID"
	editField(f, 90, &t.query, rect(left, top, r-px(66), top+px(32)))
	button(f, rect(r-px(58), top, r, top+px(32)), clearSearch, "清空")

	top += px(45)
	header := px(31)
	f.Fill(rect(b.Left+1, top, b.Right-1, top+header), c.Bar)
	cols := [...]struct {
		left, right int32
		caption     string
		cmd         host.CommandID
		align       gfx.Alignment
	}{
		{l, r - px(354), "进程名称", byName, gfx.AlignLeft},
		{r - px(340), r - px(250), "PID", byPID, gfx.AlignRight},
		{r - px(238), r - px(146), "线程数", byThreads, gfx.AlignRight},
		{r - px(132), r, "工作集 (MiB)", byMemory, gfx.AlignRight},
	}
	for _, col := range cols {
		area := rect(col.left, top, col.right, top+header)
		state := f.Hit(f.ID(uint64(col.cmd)), col.cmd, area)
		ink := c.Muted
		text := col.caption
		if t.sorted == col.cmd {
			ink = c.AccentText
			if t.descending {
				text += " ↓"
			} else {
				text += " ↑"
			}
		}
		if state.Hovered || state.Focused {
			f.Fill(area, c.AccentSoft)
		}
		f.Text(area, gfx.FontBodyBold, ink, text, col.align)
	}
	top += header
	foot := b.Bottom - px(50)
	body := rect(b.Left+1, top, b.Right-1, foot)
	t.body = body
	line := px(28)
	t.capacity = max(0, int((foot-top)/line))
	t.scroll(0)
	end := min(len(t.filtered), t.offset+t.capacity)
	for i, row := range t.filtered[t.offset:end] {
		y := top + int32(i)*line
		bg := rect(body.Left, y, body.Right, y+line)
		if f.Inside && f.Pointer.Y >= y && f.Pointer.Y < y+line && f.Pointer.X >= body.Left && f.Pointer.X < body.Right {
			f.Fill(bg, c.Hover)
		} else if i%2 == 1 {
			f.Fill(bg, c.Stripe)
		}
		amount := "—"
		if row.known {
			amount = strconv.FormatFloat(float64(row.workingSet)/(1<<20), 'f', 1, 64)
		}
		cells := [...]string{row.name, row.pidText, strconv.FormatUint(uint64(row.threads), 10), amount}
		for j, col := range cols {
			ink := c.Text
			if j == 1 || j == 2 {
				ink = c.Muted
			}
			f.Text(rect(col.left, y, col.right, y+line), gfx.FontTable, ink, cells[j], col.align)
		}
	}
	if len(t.filtered) == 0 {
		empty := "没有匹配的进程"
		if t.when.IsZero() {
			empty = "正在读取本机进程…"
		}
		if t.failed {
			empty = "无法读取进程列表"
		}
		f.Text(body, gfx.FontBody, c.Muted, empty, gfx.AlignCenter)
	}
	f.Fill(rect(b.Left+1, foot, b.Right-1, foot+1), c.SoftBorder)
	first := min(len(t.filtered), t.offset+1)
	label := fmt.Sprintf("%d–%d / %d", first, end, len(t.filtered))
	if !t.when.IsZero() {
		label += "    ·    更新于 " + t.when.Format("15:04:05")
	}
	ink := c.Muted
	if t.failed {
		label = "进程读取失败，保留上次结果"
		ink = c.Danger
	}
	f.Text(rect(l, foot, r-px(170), b.Bottom), gfx.FontSub, ink, label, gfx.AlignLeft)
	for i, nav := range [...]struct {
		text    string
		cmd     host.CommandID
		enabled bool
	}{
		{"上一页", previous, t.offset > 0}, {"下一页", nextPage, end < len(t.filtered)},
	} {
		right := r - int32(1-i)*px(82)
		area := rect(right-px(74), foot+px(10), right, b.Bottom-px(10))
		if nav.enabled {
			button(f, area, nav.cmd, nav.text)
		} else {
			f.Text(area, gfx.FontBody, c.DisabledText, nav.text, gfx.AlignCenter)
		}
	}
}
