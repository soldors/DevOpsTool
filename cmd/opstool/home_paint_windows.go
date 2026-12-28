package main

import (
	"fmt"
	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
	"math"
	"opstool/internal/homemon"
	"time"
)

func (d *nativeWindow) homeButton(dc uintptr, r wapi.RECT, key, label string, n int, selected bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	ink, bg := c.Text, c.Panel
	if d.hoverIn(r) {
		bg = c.Hover
	}
	if selected {
		ink, bg = c.AccentText, c.AccentSoft
	}
	p.roundRect(dc, r, px(radiusPanel), bg)
	p.roundFrame(dc, r, px(radiusPanel), c.Border, 1)
	p.textCenter(dc, inset(r, px(4), 0), p.font(FontSub), ink, label)
	d.home.anchors[key] = r
	d.hits.addFocus(r, act("home", key, n), label)
}
func (d *nativeWindow) paintHome(dc uintptr, area wapi.RECT) {
	h, p, c, px := &d.home, d.painter, d.painter.col(), d.px
	h.anchors = make(map[string]wapi.RECT)
	h.plotRects = [4]wapi.RECT{}
	p.fillRect(dc, area, c.PageCanvas)
	gap := px(12)
	r := inset(area, gap, gap)
	w, height := r.Right-r.Left, r.Bottom-r.Top
	if w < px(500) || height < px(300) {
		p.textCenter(dc, r, p.font(FontBody), c.Muted, "放大窗口查看工作台")
		return
	}
	panel := func(b wapi.RECT) {
		aaFillRoundRect(dc, p, b, px(radiusPanel), c.CardSurface)
		aaStrokeRoundRect(dc, p, b, px(radiusPanel), c.CardBorder, 1)
		if d.app.theme.dark {
			p.hLine(dc, b.Left+px(radiusPanel), b.Top+1, max(0, b.Right-b.Left-2*px(radiusPanel)), c.CardTopHighlight)
		}
		p.hLine(dc, b.Left+px(radiusPanel), b.Bottom-1, max(0, b.Right-b.Left-2*px(radiusPanel)), c.CardBottomEdge)
	}
	y := r.Top
	if height >= px(445) {
		p.textLeft(dc, box(r.Left, y, px(74), px(30)), p.font(FontEmptyTitle), c.Text, "工作台")
		p.textLeft(dc, box(r.Left+px(76), y, px(150), px(30)), p.font(FontSub), c.Muted, time.Now().Format("1月2日")+" 星期"+string([]rune("日一二三四五六")[time.Now().Weekday()]))
		start, _ := moduleFromKey(firstNonEmpty(d.app.settings.Startup, "home"))
		d.homeButton(dc, box(r.Right-px(126), y, px(126), px(28)), "startup", "启动页 · "+topBarLabels[start]+"  ▾", 0, false)
		y += px(40)
	}
	qw := (w - 3*gap) / 4
	qh := min(px(54), height/10)
	for i, label := range []string{"新建查询", "新建请求", "连接终端", "开始追踪"} {
		b := box(r.Left+int32(i)*(qw+gap), y, qw, qh)
		panel(b)
		if d.hoverIn(b) {
			aaFillRoundRect(dc, p, inset(b, 1, 1), px(radiusPanel), c.Hover)
			aaStrokeRoundRect(dc, p, b, px(radiusPanel), c.CardHoverBorder, 1)
		}
		ink := []uint32{c.Accent, c.Success, c.AccentText, c.Warning}[i]
		drawModuleGlyph(dc, p, box(b.Left+gap, y+(qh-px(20))/2, px(20), px(20)), module(i), ink)
		p.textLeft(dc, box(b.Left+px(40), y, qw-px(50), qh), p.font(FontBodyBold), c.Text, label)
		if qw > px(135) {
			drawChevronIcon(dc, p, box(b.Right-px(24), y+(qh-px(14))/2, px(14), px(14)), false, c.Muted)
		}
		if i == 2 {
			h.anchors["ssh"] = b
		}
		if i == 3 {
			h.anchors["trace"] = b
		}
		d.hits.addFocus(b, act("home", "quick", i), label)
	}
	y += qh + gap
	chart := box(r.Left, y, w, min(px(300), (r.Bottom-y)*46/100))
	panel(chart)
	target := "本机"
	if a := d.app.assetFor(h.target); a != nil {
		target = a.name + " · " + a.driver
	}
	header := inset(box(r.Left, y, w, px(44)), gap, 0)
	p.textLeft(dc, box(header.Left, y, px(72), px(44)), p.font(FontPanelTitle), c.Text, "资源监控")
	tw := min(px(205), w/4)
	d.homeButton(dc, box(header.Left+px(76), y+px(8), tw, px(28)), "target", target+"  ▾", 0, true)
	last := h.latest()
	state := "等待采样"
	ink := c.Muted
	if !last.At.IsZero() {
		state = "更新于 " + last.At.Format("15:04:05")
		ink = c.Success
	}
	if last.Warning != "" {
		state = "采集失败"
		ink = c.Danger
	}
	if h.mon.Refreshing {
		state = "正在刷新"
		if !last.At.IsZero() {
			state += " · " + last.At.Format("15:04:05")
		}
		ink = c.Muted
	}
	if h.mon.Paused && last.Warning == "" {
		state = "已暂停"
		if !last.At.IsZero() {
			state += " · " + last.At.Format("15:04:05")
		}
		ink = c.Warning
	}
	right := header.Right
	for i, key := range []string{"refresh", "pause", "interval"} {
		bw := []int32{px(49), px(49), px(90)}[i]
		label := []string{"刷新", condStr(h.mon.Paused, "恢复", "暂停"), fmt.Sprintf("%d 秒刷新 ▾", max(5, int(h.mon.Interval/time.Second)))}[i]
		right -= bw
		d.homeButton(dc, box(right, y+px(8), bw, px(28)), key, label, 0, key == "pause" && h.mon.Paused)
		right -= px(6)
	}
	x := header.Left + px(86) + tw
	if h.target != "" && right-x > px(100) {
		right -= px(94)
		d.homeButton(dc, box(right, y+px(8), px(88), px(28)), "charts", condStr(h.showLocal, "数据库曲线", "本机曲线"), 0, false)
	}
	hasGap := false
	for i, s := range h.mon.History {
		if i > 0 && s.Break {
			hasGap = true
			break
		}
	}
	if hasGap && right-x > px(92) {
		right -= px(92)
		p.textRight(dc, box(right, y, px(86), px(44)), p.font(FontSub), c.Muted, "虚线为停采段")
	}
	if right-x > px(180) {
		winMin := max(1, int(math.Round(h.homeChartWindow().Minutes())))
		p.textRight(dc, box(right-px(70), y, px(64), px(44)), p.font(FontSub), c.Muted, fmt.Sprintf("近 %d 分钟", winMin))
		right -= px(74)
	}
	if right > x {
		p.textLeft(dc, box(x, y, right-x, px(44)), p.font(FontSub), ink, state)
	}
	p.hLine(dc, header.Left, header.Bottom, w-2*gap, c.Border)
	diskName := "系统盘使用率"
	if last.DiskDrive != "" {
		diskName = fmt.Sprintf("系统盘 (%s) 使用率", last.DiskDrive)
	}
	names := []string{"CPU 使用率", "内存使用率", diskName, "网络 ↑↓ MB/s"}
	remote := h.target != "" && !h.showLocal
	if remote {
		names = []string{"当前连接", "活跃会话", "阻塞会话", "批请求 / 秒"}
		if !d.homeMSSQL() {
			names[3] = "最长执行 / 秒"
		}
	}
	bottom := chart.Bottom
	if h.showLocal && h.target != "" {
		bottom -= px(33)
		p.hLine(dc, header.Left, bottom, w-2*gap, c.Border)
		for i, title := range []string{"连接", "活跃", "阻塞", condStr(d.homeMSSQL(), "批请求/秒", "最长秒")} {
			text := "—"
			if !last.At.IsZero() && last.Warning == "" && last.Database[i] >= 0 {
				text = fmt.Sprintf("%.0f", last.Database[i])
				if i == 3 {
					text = fmt.Sprintf("%.1f", last.Database[i])
				}
			}
			p.textCenter(dc, box(r.Left+int32(i)*w/4, bottom, w/4, px(32)), p.font(FontBodyBold), c.AccentText, title+"   "+text)
		}
		names[0] = "本机 CPU 使用率"
	}
	for i, label := range names {
		b := box(r.Left+int32(i)*w/4, header.Bottom+px(6), w/4, bottom-header.Bottom-px(12))
		if i != 0 {
			p.vLine(dc, b.Left, b.Top, b.Bottom-b.Top, c.Border)
		}
		b = inset(b, gap, 0)
		color := []uint32{c.Accent, c.Success, c.Warning, c.AccentText}[i]
		p.textLeft(dc, box(b.Left, b.Top, b.Right-b.Left, px(20)), p.font(FontSub), c.Muted, label)
		value := "—"
		v := last.Values[i]
		if v >= 0 {
			switch {
			case remote && i < 3:
				value = fmt.Sprintf("%.0f", v)
			case remote:
				value = fmt.Sprintf("%.1f", v)
			case i == 3:
				value = fmt.Sprintf("↑%.2f  ↓%.2f", v, last.Values[4])
			default:
				value = fmt.Sprintf("%.1f%%", v)
			}
			if !remote && (i == 1 || i == 2) {
				switch {
				case v >= 90:
					color = c.Danger
				case v >= 85:
					color = c.Warning
				}
			}
		}
		valueFont := p.brand
		valueTop, valueH := b.Top+px(20), px(24)
		if !remote && i == 3 && v >= 0 {
			// 上传/下载分段分色绘制，箭头后加空格避免 ↑0 读作 10。
			upText := "↑ " + fmt.Sprintf("%.2f", v)
			downText := "↓ —"
			if last.Values[4] >= 0 {
				downText = "↓ " + fmt.Sprintf("%.2f", last.Values[4])
			}
			font := p.bodyStrong
			p.textLeft(dc, box(b.Left, valueTop, b.Right-b.Left, valueH), font, c.AccentText, upText)
			upW := textWidth(dc, font, upText)
			gapX := px(12)
			if b.Left+upW+gapX+px(40) > b.Right {
				gapX = px(6)
			}
			downX := b.Left + upW + gapX
			if downX < b.Right {
				p.textLeft(dc, box(downX, valueTop, b.Right-downX, valueH), font, c.Success, downText)
			}
		} else {
			p.textLeft(dc, box(b.Left, valueTop, b.Right-b.Left, valueH), valueFont, color, value)
		}
		capacity := ""
		if !remote && v >= 0 && last.Warning == "" {
			switch i {
			case 1:
				if last.MemoryTotalGB > 0 {
					capacity = fmt.Sprintf("%.1f / %.0f GB", last.MemoryUsedGB, last.MemoryTotalGB)
				}
			case 2:
				if last.DiskTotalGB > 0 {
					capacity = fmt.Sprintf("余 %.0f GB", last.DiskFreeGB)
				}
			}
		}
		if capacity != "" {
			valueW := textWidth(dc, valueFont, value)
			cx := b.Left + valueW + px(6)
			if b.Right-cx > px(40) {
				p.textLeft(dc, box(cx, b.Top+px(26), b.Right-cx, px(18)), p.status, c.Muted, capacity)
			}
		}
		b.Top += px(50)
		b.Bottom -= px(5)
		if b.Bottom > b.Top+px(10) {
			d.homePlot(dc, b, i, color)
		}
	}
	y = chart.Bottom + gap
	usable := w - 2*gap
	left, right := usable*33/100, usable*28/100
	if h.target != "" {
		left = usable * 40 / 100
		right = usable * 26 / 100
	}
	bh := r.Bottom - y
	oh := min(px(112), bh*40/100)
	h.list = box(r.Left, y, left, bh)
	h.side = box(r.Left+left+gap, y, usable-left-right, bh)
	h.pinList = box(r.Right-right, y, right, bh-oh-gap)
	h.overview = box(r.Right-right, r.Bottom-oh, right, oh)
	panel(h.pinList)
	panel(h.overview)
	panel(h.list)
	panel(h.side)
	d.homePrograms(dc, h.list)
	d.homeRecent(dc, h.side)
	d.homeFavorites(dc, h.pinList)
	d.homeOverview(dc, h.overview)
}
func (d *nativeWindow) homeMSSQL() bool {
	if a := d.app.assetFor(d.home.target); a != nil {
		return a.driver == "SQL Server" || a.driver == "mssql"
	}
	return false
}

// homeChartWindow adapts the chart time window to the amount of history collected
// so the first minute of samples stretches across the card instead of hugging the right edge.
func (h *homePage) homeChartWindow() time.Duration {
	win := homemon.Window
	hist := h.mon.History
	end := h.latest().At
	if end.IsZero() || len(hist) < 2 {
		return win
	}
	var firstValidAt time.Time
	sampleCount := 0
	for _, s := range hist {
		hasValue := false
		for _, v := range s.Values {
			if v >= 0 {
				hasValue = true
				break
			}
		}
		if !hasValue || s.At.IsZero() {
			continue
		}
		sampleCount++
		if firstValidAt.IsZero() {
			firstValidAt = s.At
		}
	}
	if sampleCount < 2 {
		return win
	}
	if span := end.Sub(firstValidAt); span > 0 && span < win {
		return max(time.Minute, span)
	}
	return win
}

func (d *nativeWindow) homePlot(dc uintptr, bounds wapi.RECT, index int, ink uint32) {
	h, p, c := &d.home, d.painter, d.painter.col()
	if index >= 0 && index < len(h.plotRects) {
		h.plotRects[index] = wapi.RECT{}
	}
	w := bounds.Right - bounds.Left
	if w <= 0 || bounds.Bottom <= bounds.Top {
		return
	}
	if index >= 0 && index < len(h.plotRects) {
		h.plotRects[index] = bounds
	}
	// 刻度独占上下两行，曲线和悬停点共用中间的全宽绘图区。
	b := bounds
	showAxis := bounds.Bottom-bounds.Top >= d.px(55) && w >= d.px(90)
	axisH := d.px(uiFontSpec(FontGroup).line)
	pointRadius := d.px(3)
	if showAxis {
		b = inset(bounds, 0, axisH+pointRadius)
	}
	height := b.Bottom - b.Top
	for j := int32(0); j <= 3; j++ {
		p.hLine(dc, b.Left, b.Top+j*height/3, w, c.SoftBorder)
	}
	remote := h.target != "" && !h.showLocal
	series := []int{index}
	if index == 3 && !remote {
		series = append(series, 4)
	}
	peak := 1.0
	percentAxis := index < 3 && !remote
	if percentAxis {
		peak = 100
	} else if index == 3 && !remote {
		peak = 0
		for _, s := range h.mon.History {
			for _, k := range series {
				if s.Values[k] >= 0 {
					peak = max(peak, s.Values[k]*1.1)
				}
			}
		}
		peak = max(0.1, peak)
	} else {
		for _, s := range h.mon.History {
			for _, k := range series {
				if s.Values[k] >= 0 {
					peak = max(peak, s.Values[k]*1.1)
				}
			}
		}
	}
	if showAxis {
		var topAxis, botAxis string
		switch {
		case percentAxis:
			topAxis, botAxis = "100%", "0%"
		case index == 3 && !remote:
			topAxis, botAxis = fmt.Sprintf("%.1f", peak), "0"
		default:
			topAxis, botAxis = fmt.Sprintf("%.0f", peak), "0"
		}
		font := p.font(FontGroup)
		p.textLeft(dc, box(bounds.Left, bounds.Top, w, axisH), font, c.Muted, topAxis)
		p.textLeft(dc, box(bounds.Left, bounds.Bottom-axisH, w, axisH), font, c.Muted, botAxis)
	}
	end := h.latest().At
	win := h.homeChartWindow()
	plotX := func(at time.Time) int32 {
		return b.Right - int32(float64(w)*float64(end.Sub(at))/float64(win))
	}
	lineWidth := float32(1.8 * float64(d.dpi) / 96)
	for si, k := range series {
		seriesInk := ink
		if k == 4 {
			seriesInk = c.Success
		}
		type plotPoint struct {
			x, y int32
			brk  bool
		}
		points := make([]plotPoint, 0, len(h.mon.History))
		for _, s := range h.mon.History {
			v := s.Values[k]
			if v < 0 {
				continue
			}
			nx := plotX(s.At)
			ny := b.Bottom - int32(float64(height)*v/peak)
			points = append(points, plotPoint{nx, ny, s.Break})
		}
		if len(points) == 0 {
			continue
		}
		// Build per-column curve tops for continuous runs, then composite one
		// vertical gradient (16% at curve -> 0% at bottom) through the shared
		// SDF scratch DIB. Paused breaks remain dashed guides with no area fill.
		columns := int(w)
		tops := make([]float32, columns)
		for i := range tops {
			tops[i] = -1
		}
		fillTops := func(x1, y1, x2, y2 int32) {
			if x2 <= x1 {
				return
			}
			for col := x1; col < x2; col++ {
				local := col - b.Left
				if local < 0 || local >= int32(columns) {
					continue
				}
				t := float64(col-x1) / float64(x2-x1)
				rel := float32(float64(y1) + float64(y2-y1)*t - float64(b.Top))
				if tops[local] < 0 || rel < tops[local] {
					tops[local] = rel
				}
			}
		}
		for i := 1; i < len(points); i++ {
			if points[i].brk {
				continue
			}
			fillTops(points[i-1].x, points[i-1].y, points[i].x, points[i].y)
		}
		alpha := 0.16
		if si > 0 {
			alpha = 0.10
		}
		if p.plotRaster != nil {
			p.plotRaster.FillArea(dc, gfx.Rect(b), gfx.Color(seriesInk), alpha, tops)
		}
		for i := 1; i < len(points); i++ {
			prev, cur := points[i-1], points[i]
			if cur.brk {
				d.homeGap(dc, prev.x, prev.y, cur.x, cur.y, seriesInk)
				continue
			}
			p.plotLine(dc, prev.x, prev.y, cur.x, cur.y, seriesInk, lineWidth)
		}
		last := points[len(points)-1]
		p.plotDot(dc, last.x, last.y, d.px(6), blendColor(seriesInk, c.CardSurface, 0.80))
		p.plotDot(dc, last.x, last.y, pointRadius, seriesInk)
	}
	// 悬停准星与时刻读数：仅在指针位于绘图区内且有有效样本时绘制。
	if d.hoverIn(bounds) {
		hx := d.paintHover.x
		bestIdx := -1
		bestDist := int64(1) << 62
		bestX := int32(0)
		for i, s := range h.mon.History {
			if s.Values[index] < 0 {
				continue
			}
			nx := plotX(s.At)
			dist := int64(nx - hx)
			if dist < 0 {
				dist = -dist
			}
			if dist < bestDist {
				bestDist, bestIdx, bestX = dist, i, nx
			}
		}
		if bestIdx >= 0 {
			sample := h.mon.History[bestIdx]
			primary := sample.Values[index]
			py := b.Bottom - int32(float64(height)*primary/peak)
			p.vLine(dc, bestX, b.Top, height, blendColor(ink, c.CardSurface, 0.35))
			p.plotDot(dc, bestX, py, d.px(5), c.CardSurface)
			p.plotDot(dc, bestX, py, pointRadius, ink)
			if index == 3 && !remote && sample.Values[4] >= 0 {
				ny2 := b.Bottom - int32(float64(height)*sample.Values[4]/peak)
				p.plotDot(dc, bestX, ny2, d.px(4), c.CardSurface)
				p.plotDot(dc, bestX, ny2, d.px(2), c.Success)
			}
			reading := ""
			switch {
			case percentAxis:
				reading = fmt.Sprintf("%.1f%%", primary)
			case index == 3 && !remote:
				reading = fmt.Sprintf("↑ %.2f", primary)
				if sample.Values[4] >= 0 {
					reading += fmt.Sprintf(" ↓ %.2f", sample.Values[4])
				}
				reading += " MB/s"
			default:
				reading = fmt.Sprintf("%.1f", primary)
			}
			label := sample.At.Format("15:04:05") + " · " + reading
			font := p.font(FontSub)
			bw := min(b.Right-b.Left, textWidth(dc, font, label)+d.px(16))
			bh := min(d.px(22), height)
			bx := bestX + d.px(10)
			if bx+bw > b.Right {
				bx = bestX - d.px(10) - bw
			}
			bx = max(b.Left, min(max(b.Left, b.Right-bw), bx))
			// 高占用时将读数移到下方，避免挡住采样点附近的曲线。
			pad := min(d.px(2), (height-bh)/2)
			by := b.Top + pad
			if py < by+bh+d.px(5) && py < b.Top+height/2 {
				by = b.Bottom - pad - bh
			}
			if by+bh <= b.Bottom && bw >= d.px(30) {
				bubble := box(bx, by, bw, bh)
				p.roundRect(dc, bubble, d.px(4), c.Raised)
				p.roundFrame(dc, bubble, d.px(4), c.Border, 1)
				p.textLeft(dc, inset(bubble, d.px(8), 0), font, c.Text, label)
			}
		}
	}
}

// Use the window's own scratch buffer for every chart primitive, including
// pause guides and hover markers. Keep the original GDI fallback.
func (p *nativePainter) plotLine(dc uintptr, x1, y1, x2, y2 int32, color uint32, width float32) {
	if p.plotRaster == nil || !sdfBlendAvailable() {
		DrawAALine(dc, x1, y1, x2, y2, color, width)
		return
	}
	p.plotRaster.Line(dc, gfx.Point{X: x1, Y: y1}, gfx.Point{X: x2, Y: y2}, gfx.Color(color), width)
}

func (p *nativePainter) plotDot(dc uintptr, x, y, radius int32, color uint32) {
	if p.plotRaster == nil || !sdfBlendAvailable() {
		FillAACircle(dc, x, y, radius, color)
		return
	}
	p.plotRaster.Circle(dc, gfx.Point{X: x, Y: y}, radius, gfx.Color(color), 0)
}

// A pause has two known endpoints but no samples in between. Keep the
// wall-clock spacing and use a faint dashed guide only between valid values.
func (d *nativeWindow) homeGap(dc uintptr, x, y, nx, ny int32, ink uint32) {
	dx, dy := float64(nx-x), float64(ny-y)
	length := math.Hypot(dx, dy)
	if length == 0 {
		return
	}
	color := blendColor(ink, d.painter.col().Panel, 0.36)
	n := max(1, int(math.Round(length/float64(d.px(9)))))
	point := func(f float64) (int32, int32) { return x + int32(math.Round(dx*f)), y + int32(math.Round(dy*f)) }
	for j := 0; j < n; j++ {
		x1, y1 := point((float64(j) + 0.2) / float64(n))
		x2, y2 := point((float64(j) + 0.8) / float64(n))
		d.painter.plotLine(dc, x1, y1, x2, y2, color, float32(d.px(1)))
	}
}
