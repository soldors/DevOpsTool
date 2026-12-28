package main

import (
	"fmt"
	"math"
	"path/filepath"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func rect(l, t, r, b int32) gfx.Rect     { return gfx.Rect{Left: l, Top: t, Right: r, Bottom: b} }
func point(x, y int32) gfx.Point         { return gfx.Point{X: x, Y: y} }
func inset(b gfx.Rect, n int32) gfx.Rect { return rect(b.Left+n, b.Top+n, b.Right-n, b.Bottom-n) }

func rounded(f *host.Frame, r gfx.Rect, radius int32, c gfx.Color) {
	l, t, x, y := r.Left+radius, r.Top+radius, r.Right-radius, r.Bottom-radius
	if l > x || t > y {
		return
	}
	for _, p := range [...]gfx.Point{point(l, t), point(x, t), point(l, y), point(x, y)} {
		f.Raster.Circle(f.DC, p, radius, c, 0)
	}
	f.Fill(rect(r.Left, t, r.Right, y), c)
	f.Fill(rect(l, r.Top, x, r.Bottom), c)
}

func button(f *host.Frame, r gfx.Rect, cmd host.CommandID, text string) {
	option(f, r, cmd, text, false)
}
func option(f *host.Frame, r gfx.Rect, cmd host.CommandID, text string, selected bool) {
	st := f.Hit(f.ID(uint64(cmd)), cmd, r)
	c := f.Theme
	fill, border, ink := c.CardSurface, c.Border, c.Text
	if selected {
		fill, border, ink = c.AccentSoft, c.CardHoverBorder, c.AccentText
	}
	if st.Hovered || st.Focused {
		fill, border, ink = c.AccentSoft, c.Accent, c.AccentText
	}
	if st.Pressed {
		fill = c.Pressed
	}
	rounded(f, r, f.Px(7), border)
	rounded(f, inset(r, 1), f.Px(7)-1, fill)
	f.Text(r, gfx.FontBody, ink, text, gfx.AlignCenter)
}

func (d *dashboard) Draw(f *host.Frame) {
	b, c, px := f.Bounds, f.Theme, f.Px
	pad, gap := px(18), px(12)
	b.Left += pad
	b.Right -= pad
	if b.Right-b.Left < px(180) || b.Bottom-b.Top < px(100) {
		return
	}
	top := b.Top + px(16)
	pauseLabel, themeLabel := "暂停", "深色模式"
	state, color := "实时", c.Success
	if d.dark {
		themeLabel = "浅色模式"
	}
	if d.stop == nil {
		pauseLabel, state, color = "继续", "已暂停", c.Warning
	}
	if d.notice != "" {
		state, color = d.notice, c.Danger
	}
	right := b.Right
	for _, item := range [...]struct {
		cmd   host.CommandID
		label string
		width int32
	}{
		{newWindow, "＋ 新建窗口", 100}, {settings, "设置", 60}, {toggleTheme, themeLabel, 84}, {pause, pauseLabel, 60},
	} {
		l := right - px(item.width)
		button(f, rect(l, top, right, top+px(30)), item.cmd, item.label)
		right = l - px(8)
	}
	option(f, rect(b.Left, top, b.Left+px(70), top+px(30)), overview, "概览", !d.processes)
	option(f, rect(b.Left+px(76), top, b.Left+px(146), top+px(30)), processList, "进程", d.processes)
	f.Raster.Circle(f.DC, point(b.Left+px(164), top+px(15)), px(3), color, 0)
	f.Text(rect(b.Left+px(175), top, right, top+px(30)), gfx.FontSub, color, state, gfx.AlignLeft)

	y := b.Bottom - px(36)
	if d.processes {
		b.Top += px(62)
		d.list.draw(f, b)
		return
	}
	label := fmt.Sprintf("最近 60 秒   ·   每 %d 秒采样   ·   悬停查看读数", int(d.rate().Seconds()))
	f.Text(rect(b.Left, y, b.Right, y+px(32)), gfx.FontSub, c.Muted, label, gfx.AlignLeft)
	if len(d.history) > 0 {
		now := d.history[len(d.history)-1].when
		f.Text(rect(b.Left+px(280), y, b.Right, y+px(32)), gfx.FontSub, c.Muted, "最后更新  "+now.Format("15:04:05"), gfx.AlignRight)
	}
	b.Top += px(62)
	b.Bottom = y
	midX := (b.Left + b.Right - gap) / 2
	midY := (b.Top + b.Bottom - gap) / 2
	d.card(f, rect(b.Left, b.Top, midX, midY), cpu, "CPU 使用率", c.Accent)
	d.card(f, rect(midX+gap, b.Top, b.Right, midY), memory, "物理内存", c.Success)
	d.card(f, rect(b.Left, midY+gap, midX, b.Bottom), disk, "系统盘  "+filepath.VolumeName(systemDir()), c.Warning)
	d.card(f, rect(midX+gap, midY+gap, b.Right, b.Bottom), down, "网络吞吐", c.Accent)
}

func (d *dashboard) card(f *host.Frame, b gfx.Rect, k int, title string, ink gfx.Color) {
	px, c := f.Px, f.Theme
	if b.Right-b.Left < px(125) || b.Bottom-b.Top < px(95) {
		return
	}
	rounded(f, b, px(11), c.CardBorder)
	rounded(f, inset(b, 1), px(11)-1, c.CardSurface)
	l, r, t := b.Left+px(16), b.Right-px(16), b.Top+px(12)
	graph := rect(l, t+px(64), r, b.Bottom-px(17))
	f.Text(rect(l, t, r, t+px(20)), gfx.FontBodyBold, c.Text, title, gfx.AlignLeft)
	if len(d.history) == 0 {
		return
	}
	now := d.history[len(d.history)-1].when
	at := len(d.history) - 1
	p := f.Pointer
	hover := f.Inside && p.X >= l && p.X < r && p.Y >= graph.Top && p.Y < graph.Bottom
	if hover {
		best := int32(math.MaxInt32)
		for i, s := range d.history {
			dx := chartX(graph, now, s.when) - p.X
			if dx < 0 {
				dx = -dx
			}
			if dx < best {
				best, at = dx, i
			}
		}
		hover = best <= max(px(6), (r-l)/60)
		if !hover {
			at = len(d.history) - 1
		}
	}
	s := d.history[at]
	unit := "0 – 100%"
	ceiling := 100.0
	if k == down {
		ceiling = 0.1
		for _, a := range d.history {
			ceiling = max(ceiling, a.values[down], a.values[up])
		}
		ceiling = math.Ceil(ceiling*10) / 10
		unit = fmt.Sprintf("0 – %.1f MB/s", ceiling)
	}
	if hover {
		unit = s.when.Format("15:04:05")
	}
	f.Text(rect(l+px(90), t, r, t+px(20)), gfx.FontSub, c.Muted, unit, gfx.AlignRight)
	if k == disk && s.values[k] >= 90 {
		ink = c.Danger
	}
	d.readout(f, rect(l, t+px(22), r, t+px(55)), k, ink, s)
	for i := int32(0); i <= 3; i++ {
		y := graph.Top + (graph.Bottom-graph.Top)*i/3
		f.Fill(rect(l, y, r, y+1), c.SoftBorder)
	}
	if hover {
		x := chartX(graph, now, s.when)
		f.Fill(rect(x, graph.Top, x+1, graph.Bottom), c.BorderStrong)
	}
	d.curve(f, graph, now, k, ceiling, ink, at)
	if k == down {
		d.curve(f, graph, now, up, ceiling, c.Success, at)
	}
}

func (d *dashboard) readout(f *host.Frame, b gfx.Rect, k int, ink gfx.Color, s sample) {
	if !s.valid[k] {
		text := "暂无数据"
		if len(d.history) == 1 {
			text = "正在采样…"
		}
		f.Text(b, gfx.FontBody, f.Theme.Muted, text, gfx.AlignLeft)
		return
	}
	if k == down {
		mid := (b.Left + b.Right) / 2
		f.Text(rect(b.Left, b.Top, mid, b.Bottom), gfx.FontModalTitle, ink, fmt.Sprintf("↓ %.2f", s.values[down]), gfx.AlignLeft)
		f.Text(rect(mid, b.Top, b.Right, b.Bottom), gfx.FontModalTitle, f.Theme.Success, fmt.Sprintf("↑ %.2f", s.values[up]), gfx.AlignLeft)
		return
	}
	font := gfx.Font{Primary: f.Fonts.Face(gfx.PickFamily(gfx.UIStack()), gfx.FontSpec{SizeTenths: 245, LineHeight: 32, Weight: gfx.Bold})}
	value := fmt.Sprintf("%.1f%%", s.values[k])
	font.DrawText(f.DC, b, ink, value, gfx.AlignLeft)
	var info string
	switch k {
	case memory:
		info = fmt.Sprintf("%.1f / %.1f GiB", float64(s.totalMemory)/(1<<30)*s.values[k]/100, float64(s.totalMemory)/(1<<30))
	case disk:
		info = fmt.Sprintf("可用 %.1f GiB", float64(s.freeDisk)/(1<<30))
	case cpu:
		var total, n float64
		for _, v := range d.history {
			if v.valid[cpu] {
				total += v.values[cpu]
				n++
			}
		}
		if n > 0 {
			info = fmt.Sprintf("均值 %.1f%%", total/n)
		}
	}
	width, _ := font.MeasureText(f.DC, value)
	b.Left += width + f.Px(11)
	b.Top += f.Px(7)
	f.Text(b, gfx.FontSub, f.Theme.Muted, info, gfx.AlignLeft)
}

func chartX(b gfx.Rect, now, when time.Time) int32 {
	return b.Right - 1 - int32(math.Round(float64(now.Sub(when))/float64(span)*float64(b.Right-b.Left-1)))
}

func (d *dashboard) curve(f *host.Frame, b gfx.Rect, now time.Time, k int, ceiling float64, color gfx.Color, at int) {
	width := int(b.Right - b.Left)
	if width <= 0 || b.Top >= b.Bottom {
		return
	}
	if cap(d.tops) < width {
		d.tops = make([]float32, width)
	}
	d.tops = d.tops[:width]
	for i := range d.tops {
		d.tops[i] = -1
	}
	var points [61]gfx.Point
	var joins [61]bool
	for i, s := range d.history {
		if !s.valid[k] {
			continue
		}
		x := chartX(b, now, s.when)
		y := b.Bottom - int32(math.Round(float64(b.Bottom-b.Top)*s.values[k]/ceiling))
		points[i] = point(x, y)
		if i == 0 || s.disconnected || !d.history[i-1].valid[k] || s.when.Sub(d.history[i-1].when) > max(time.Second, s.interval)*18/10 {
			continue
		}
		prev := points[i-1]
		joins[i] = true
		for j := prev.X; j <= x; j++ {
			d.tops[j-b.Left] = float32(prev.Y-b.Top) + float32(y-prev.Y)*float32(j-prev.X)/float32(max(1, x-prev.X))
		}
	}
	f.Raster.FillArea(f.DC, b, color, 0.19, d.tops)
	stroke := float32(f.DPI) * 1.7 / 96
	for i := range d.history {
		if joins[i] {
			f.Raster.Line(f.DC, points[i-1], points[i], color, stroke)
		}
	}
	if d.history[at].valid[k] {
		p := points[at]
		f.Raster.Circle(f.DC, p, f.Px(5), gfx.Mix(color, f.Theme.CardSurface, 0.7), 0)
		f.Raster.Circle(f.DC, p, f.Px(3), color, 0)
	}
}
