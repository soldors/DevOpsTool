package main

// D02/D03/D20 · 外壳绘制：顶栏（产品名、模块导航、主题、设置）、底部状态栏、
// 以及非 SQL 模块的外框。全部尺寸来自 theme_windows.go 的布局常量。

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

var topBarLabels = [...]string{"SQL", "API", "SSH", "追踪", "审计", "资产", "首页"}

const (
	topBarTabInset    = 11
	topBarTabIcon     = IconGridSize
	topBarTabLabelGap = 6
	topBarTabMinRight = 2

	captionInkLight = themeCaptionLight
	captionInkDark  = themeSlate300
)

// Measure both weights when the fonts are built, so selection keeps the same layout.
func measureTopBarLabels(regular, selected uintptr) [len(moduleOrder)]int32 {
	var widths [len(moduleOrder)]int32
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc != 0 {
		defer procDeleteDC.Call(dc)
		for _, m := range moduleOrder {
			label := topBarLabels[m]
			widths[m] = max(textWidth(dc, regular, label), textWidth(dc, selected, label))
		}
	}
	return widths
}

// paintTopBar 绘制顶栏（52 高、27 品牌标、33 高胶囊页签、32 图标、46×51 贴边窗控）。
func (d *nativeWindow) paintTopBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	bar := l.topBar
	p.fillRect(dc, bar, c.Rail)
	p.hLine(dc, bar.Left, bar.Bottom-1, bar.Right-bar.Left, c.Border)

	// 品牌：27×27 圆角标 + 13px 半粗名称（原型 .brand / .logo / .brand-name）。
	iconR := box(bar.Left+px(16), bar.Top+(bar.Bottom-bar.Top-px(27))/2, px(27), px(27))
	drawBrandGlyph(dc, p, iconR, c.Primary, c.PrimaryText)
	themeArea, _, _ := d.topBarControls(bar)
	if d.topBarModules(bar, themeArea.Left)[0].Left >= iconR.Right+px(73) {
		p.textLeft(dc, box(iconR.Right+px(9), bar.Top, px(64), bar.Bottom-bar.Top), p.bodyStrong, c.Text, "OpsTool")
	}

	themeButton, settingsButton, captions := d.topBarControls(bar)
	// 全局左侧栏开关：位于设置按钮右侧，单个开关即可。
	toggleSize := px(28)
	toggleY := bar.Top + (bar.Bottom-bar.Top-toggleSize)/2
	toggleR := box(settingsButton.Right+px(6), toggleY, toggleSize, toggleSize)
	drawerAvailable := d.leftSidebarAvailable()
	active := drawerAvailable && !d.explorerCollapsed
	if d.app.module == moduleSQL && len(d.app.sessions) == 0 {
		active = true
	}
	hover := drawerAvailable && d.hoverIn(toggleR)
	if active {
		p.roundRect(dc, toggleR, px(6), c.Selected)
	} else if hover {
		p.roundRect(dc, toggleR, px(6), c.Hover)
	}
	frame := box(toggleR.Left+px(7), toggleR.Top+px(7), px(14), px(14))
	ink := c.Muted
	if !drawerAvailable {
		ink = c.DisabledText
	} else if active {
		ink = c.Accent
	} else if hover {
		ink = c.Text
	}
	p.roundFrame(dc, frame, px(2), ink, 1)
	// 图标表示左侧栏：展开时左侧边条实心，收起时空心细线。
	barX := frame.Left + px(2)
	if active {
		p.roundRect(dc, box(barX, frame.Top+px(2), px(3), frame.Bottom-frame.Top-px(4)), px(1), ink)
	} else {
		p.vLine(dc, barX+px(1), frame.Top+px(2), frame.Bottom-frame.Top-px(4), ink)
	}
	toggleLabel := condStr(active, "收起左侧栏 (Ctrl+B)", "展开左侧栏 (Ctrl+B)")
	if d.app.module == moduleHome {
		toggleLabel = "当前页面无左侧栏"
	} else if d.app.module == moduleSQL && len(d.app.sessions) == 0 {
		toggleLabel = "打开查询标签后可收起对象浏览器"
	}
	d.hits.addFocus(toggleR, act("toggle-sidebar", "", 0), toggleLabel)
	tabs := d.topBarModules(bar, themeButton.Left)
	// 品牌区与模块导航之间的淡色竖分割线（14px 高，不参与命中/几何）。
	brandRight := iconR.Right + px(9) + px(64)
	if tabs[0].Left > brandRight+px(8) {
		p.vLine(dc, tabs[0].Left-px(8), bar.Top+(bar.Bottom-bar.Top-px(14))/2, px(14), c.Border)
	}
	for i, r := range tabs {
		w := r.Right - r.Left
		if w <= 0 {
			break
		}
		m := moduleOrder[i]
		active := m == d.app.module
		switch {
		case active:
			// 原型 .tb-tab.active：surface 胶囊 + 1px 边框（近似 box-shadow 外圈）
			p.roundRect(dc, r, px(radiusPanel), c.Panel)
			p.roundFrame(dc, r, px(radiusPanel), c.Border, 1)
		case d.hoverIn(r):
			p.roundRect(dc, r, px(radiusPanel), c.Hover)
		}
		txtColor, font := c.Muted, p.font(FontNav)
		if active {
			txtColor, font = c.Accent, p.font(FontNavActive)
		}
		iconBox := box(r.Left+px(topBarTabInset), r.Top+(r.Bottom-r.Top-px(topBarTabIcon))/2, px(topBarTabIcon), px(topBarTabIcon))
		if m == moduleHome {
			iconBox = box(r.Left+px(topBarTabInset), r.Top+(r.Bottom-r.Top-px(15))/2, px(15), px(15))
		}
		if w >= px(38) {
			drawModuleGlyph(dc, p, iconBox, m, txtColor)
		}
		textLeft := iconBox.Left + px(topBarTabIcon) + px(topBarTabLabelGap)
		textRight := r.Right - px(topBarTabMinRight)
		if textRight-textLeft >= p.topBarLabelWidths[m]+1 {
			p.textLeft(dc, box(textLeft, r.Top, textRight-textLeft, r.Bottom-r.Top), font, txtColor, topBarLabels[m])
		}
		if active {
			// 圆角胶囊指示条：左右内缩 9、底部留 5、高约 2.5px。
			insetX := min(px(9), w/4)
			pillH := max(1, int32(math.Round(2.5*float64(d.dpi)/96)))
			aaFillRoundRect(dc, p, box(r.Left+insetX, r.Bottom-px(5), max(0, w-2*insetX), pillH), max(1, pillH/2), c.Accent)
		}
		d.hits.addFocus(r, act("module", "", int(m)), m.label())
	}

	// 右侧：32×32 圆角图标按钮（原型 .tb-icon），图标 16px。
	if d.hoverIn(themeButton) {
		p.roundRect(dc, themeButton, px(radiusPanel), c.Hover)
	}
	iconTheme(dc, p, centeredSquare(themeButton, px(IconGridSize)), d.app.theme.dark, c.Muted)
	d.hits.addFocus(themeButton, act("theme", "", 0), "切换主题")
	if d.hoverIn(settingsButton) {
		p.roundRect(dc, settingsButton, px(radiusPanel), c.Hover)
	}
	iconSettings(dc, p, centeredSquare(settingsButton, px(IconGridSize)), c.Muted)
	d.hits.addFocus(settingsButton, act("settings", "", 0), "设置")

	// 单条 | 分隔线：最小化左侧 8px，1×16px 垂直居中。
	sepX := captions[0].Left - px(8)
	p.vLine(dc, sepX, bar.Top+(bar.Bottom-bar.Top-px(16))/2, px(16), c.Border)

	// Windows 标准窗控：46px 宽三连块，0 缝隙，关闭贴死右上角。
	zoomed := d.windowZoomed()
	for i, item := range [...]struct{ kind, label string }{
		{"min", "最小化"}, {"max", "最大化"}, {"close", "关闭"},
	} {
		r := captions[i]
		hovered := d.hoverIn(r)
		pressed := d.captionPressed == item.kind && hovered
		dark := d.app != nil && d.app.theme.dark
		color := uint32(captionInkLight)
		if dark {
			color = captionInkDark
		}
		if pressed || hovered {
			switch {
			case item.kind == "close":
				bg := themeCaptionCloseHover
				if pressed {
					bg = themeCaptionClosePressed
				}
				p.fillRect(dc, r, bg)
				color = themeWhite
			default:
				alpha := 0.06
				if dark {
					alpha = 0.08
				}
				if pressed {
					alpha = 0.10
					if dark {
						alpha = 0.13
					}
				}
				overlay := themeShadow
				if dark {
					overlay = themeWhite
				}
				p.fillRect(dc, r, blendColor(c.Rail, overlay, alpha))
				color = c.Text
			}
		}
		glyph := windowCaptionGlyph(item.kind, zoomed)
		if item.kind == "max" {
			item.label = "最大化"
			if zoomed {
				item.label = "还原"
			}
		}
		drawWindowCaptionIcon(dc, p, centeredSquare(r, px(10)), glyph, color, d.dpi)
		d.hits.add(r, act("caption", item.kind, 0), item.label)
	}
}

// windowCaptionGlyph 把窗口最大化状态映射到图标：普通态单框，最大化态双叠框。
func windowCaptionGlyph(kind string, zoomed bool) string {
	if kind == "max" && zoomed {
		return "restore"
	}
	return kind
}

// topBarModules 返回七个模块页签的胶囊矩形（原型 .tb-tab：高 33、间隙 2、垂直居中）。
// 宽度按“图标通道 + 实测标签宽 + 右侧余量”计算；窄窗先收紧间距与留白，
// 仍放不下才按比例收缩，保证文字不被意外截断、页签不压住右侧控件。
func (d *nativeWindow) topBarModules(bar wapi.RECT, controlsLeft int32) [len(moduleOrder)]wapi.RECT {
	px := d.px
	count := int32(len(moduleOrder))
	labelOffset := px(topBarTabInset) + px(topBarTabIcon) + px(topBarTabLabelGap)
	// 右侧余量 + 1 物理像素字形外沿，保证文字不被 DT_END_ELLIPSIS 截断。
	rightInset := px(topBarTabMinRight) + 1
	var required [len(moduleOrder)]int32
	var total int32
	for _, m := range moduleOrder {
		labelWidth := d.painter.topBarLabelWidths[m]
		if labelWidth == 0 {
			required[m] = px(moduleNavWidth(m)) - px(topBarTabInset)
		} else {
			required[m] = labelOffset + labelWidth + rightInset
		}
		total += required[m]
	}
	// 两档紧凑度：常规留白优先，其次压缩品牌后间距与页签间隙。
	type metrics struct{ left, gap, end int32 }
	candidates := []metrics{
		{bar.Left + px(16) + px(27) + px(9) + px(64) + px(10), px(2), controlsLeft - px(4)},
		{bar.Left + px(16) + px(27) + px(9) + px(64) + px(8), px(1), controlsLeft - px(2)},
		{bar.Left + px(16) + px(27) + px(9) + px(64) + px(3), 0, controlsLeft - px(1)},
		{bar.Left + px(48), 0, controlsLeft - px(2)},
	}
	chosen := candidates[len(candidates)-1]
	var available int32
	fits := false
	for _, c := range candidates {
		avail := max(0, c.end-c.left-c.gap*(count-1))
		if total <= avail {
			chosen, available, fits = c, avail, true
			break
		}
		chosen, available = c, avail
	}
	// 有富余时平均分配内边距（上限 11），保持原型的宽松胶囊。
	padding := int32(0)
	if fits {
		padding = min(px(topBarTabInset), max(0, (available-total)/count))
	}
	scaled := total+padding*count > available
	var tabs [len(moduleOrder)]wapi.RECT
	tabH := px(33)
	top := bar.Top + (bar.Bottom-bar.Top-tabH)/2
	left := chosen.left
	for index, m := range moduleOrder {
		w := required[m] + padding
		if scaled && total > 0 && available > 0 {
			// 小显示器可能把窗口压到标称最小宽度以下：按标签需要比例收缩，
			// 文字走省略号，但每个页签仍有可点击/可聚焦区域。
			w = max(px(28), available*required[m]/total)
		}
		tabs[index] = box(left, top, w, tabH)
		left = tabs[index].Right + chosen.gap
	}
	return tabs
}

func (d *nativeWindow) topBarControls(bar wapi.RECT) (theme, settings wapi.RECT, captions [3]wapi.RECT) {
	px := d.px
	buttonW := px(46)
	// Windows 原生贴边：关闭按钮右边缘=客户区右边缘，三键 0 缝隙，
	// 底边留 1px 给标题栏分割线。
	closeR := box(bar.Right-buttonW, bar.Top, buttonW, bar.Bottom-bar.Top-1)
	captions[2] = closeR
	captions[1] = box(closeR.Left-buttonW, closeR.Top, buttonW, closeR.Bottom-closeR.Top)
	captions[0] = box(captions[1].Left-buttonW, closeR.Top, buttonW, closeR.Bottom-closeR.Top)

	option := px(32)
	y := bar.Top + (bar.Bottom-bar.Top-option)/2
	// 单条 | 分隔线在最小化左侧 8px；开关再向左 8px，设置/主题继续左排。
	sepX := captions[0].Left - px(8)
	toggleRight := sepX - px(8)
	toggleLeft := toggleRight - px(28)
	settings = box(toggleLeft-px(6)-option, y, option, option)
	theme = box(settings.Left-px(4)-option, y, option, option)
	return
}
func centeredSquare(r wapi.RECT, edge int32) wapi.RECT {
	return box(r.Left+(r.Right-r.Left-edge)/2, r.Top+(r.Bottom-r.Top-edge)/2, edge, edge)
}

func moduleNavWidth(m module) int32 {
	switch m {
	case moduleSQL:
		return 70
	case moduleAPI:
		return 66
	case moduleSSH:
		return 67
	case moduleTrace:
		return 73
	case moduleAudit:
		return 73
	case moduleAssets:
		return 73
	}
	return 70
}

func (d *nativeWindow) hoverIn(r wapi.RECT) bool {
	hover := d.paintHover
	// 子窗/独立弹窗在自己的 WM_PAINT 里也可能调用绘制例程；
	// 此时主窗 hover 状态未安装（nil），必须安全降级为"未悬停"。
	if hover == nil {
		return false
	}
	hover.regions = append(hover.regions, r)
	return hover.active && inside(r, hover.x, hover.y)
}

// paintStatusBar 绘制底部状态栏：只显示有来源的当前工作状态与必要错误。
func (d *nativeWindow) paintStatusBar(dc uintptr, l layout) {
	p, c, px := d.painter, d.painter.col(), d.px
	bar := l.statusBar
	p.fillRect(dc, bar, c.Rail)
	p.hLine(dc, bar.Left, bar.Top, bar.Right-bar.Left, c.Border)
	mid := (bar.Top + bar.Bottom) / 2
	x := bar.Left + px(14)

	// 连接 / 目标：唯一读取 resolveStatusBarConnState() 的派生结果。
	// 对象树浏览、详情栏查看其他连接都不会改写这里。
	connText := ""
	if d.app.module == moduleHome {
		text, dot := d.homeStatusBarSummary()
		p.dot(dc, x+px(3), mid, px(3), dot)
		connText = text
	}
	if d.app.module == moduleSQL {
		st := d.statusBarConnState()
		dot := c.Muted
		if st.Online {
			dot = c.Success
		}
		p.dot(dc, x+px(3), mid, px(3), dot)
		connText = st.Text
	} else if d.app.module == moduleAPI {
		text, busy := d.apiStatusSummary()
		dot := c.Success
		if busy {
			dot = c.Accent
		}
		p.dot(dc, x+px(3), mid, px(3), dot)
		connText = text
	} else if d.app.module == moduleSSH {
		text, status := d.sshStatusBarSummary()
		dot := c.Muted
		switch status {
		case sshConnected:
			dot = c.Success
		case sshConnecting, sshAwaitTrust:
			dot = c.Accent
		case sshFailed:
			dot = c.Danger
		}
		p.dot(dc, x+px(3), mid, px(3), dot)
		connText = text
	} else if d.app.module == moduleTrace {
		text, live := d.traceStatusBarSummary()
		dot := c.Muted
		if live {
			dot = c.Success
		}
		p.dot(dc, x+px(3), mid, px(3), dot)
		connText = text
	} else if d.app.module == moduleAudit {
		text, ok := d.auditStatusBarSummary()
		dot := c.Muted
		if ok {
			dot = c.Success
		}
		p.dot(dc, x+px(3), mid, px(3), dot)
		connText = text
	} else if d.app.module == moduleAssets {
		text, ok := d.assetStatusBarSummary()
		dot := c.Muted
		if ok {
			dot = c.Success
		}
		p.dot(dc, x+px(3), mid, px(3), dot)
		connText = text
	}
	if connText != "" {
		textW := textWidth(dc, p.status, connText)
		w := min(px(360), max(px(140), textW+px(8)))
		txt := box(x+px(12), bar.Top, w, bar.Bottom-bar.Top)
		p.textLeft(dc, txt, p.status, c.Muted, connText)
		x = txt.Left + min(textW, w-px(4)) + px(10)
		p.vLine(dc, x, mid-px(6), px(12), c.SoftBorder)
		x += px(22)
	}
	if d.app.module == moduleSSH {
		if marker, ink, ok := d.sshStatusEnvMarker(); ok {
			mw := textWidth(dc, p.status, marker) + px(8)
			p.textLeft(dc, box(x, bar.Top, mw, bar.Bottom-bar.Top), p.status, ink, marker)
			x += mw
		}
	}
	d.statusBarDirty = false

	// 任务/错误：SQL 用真实任务状态；其余显示 statusMsg（仅在有错误时）。
	if d.app.module == moduleSQL {
		taskText := "空闲"
		if s := d.app.currentSession(); s != nil {
			taskText = statusBarTask(s.status)
		}
		taskW := textWidth(dc, p.status, taskText) + px(8)
		p.textLeft(dc, box(x, bar.Top, taskW, bar.Bottom-bar.Top), p.status, c.Muted, taskText)
		x += taskW + px(12)
		if d.exportUI.busy() {
			if text := exportProgressLabel(d.exportUI); text != "" {
				w := min(px(160), max(0, bar.Right-x-px(12)))
				if w > 0 {
					p.textLeft(dc, box(x, bar.Top, w, bar.Bottom-bar.Top), p.status, c.Muted, text)
					x += w
				}
			}
		}
	}
	if d.app.statusMsg != "" && d.started.IsZero() {
		msgW := min(px(320), textWidth(dc, p.status, d.app.statusMsg)+px(8))
		p.textLeft(dc, box(x, bar.Top, msgW, bar.Bottom-bar.Top), p.status, c.Muted, d.app.statusMsg)
		x += msgW
	}
	// 右侧：内存占用 + 版本号。
	memLabel, memValue := "内存 ", "—"
	if mb, ok := processMemoryMB(); ok {
		memValue = fmt.Sprintf("%d MB", mb)
	}
	vw := textWidth(dc, p.tableMono, appVersionLabel)
	labelW := textWidth(dc, p.status, memLabel)
	valueW := textWidth(dc, p.tableMono, memValue)
	mw := labelW + valueW
	p.textRight(dc, box(bar.Right-px(16)-vw, bar.Top, vw, bar.Bottom-bar.Top), p.tableMono, c.Muted, appVersionLabel)
	vx := bar.Right - px(16) - vw - px(14)
	p.vLine(dc, vx, mid-px(6), px(12), c.SoftBorder)
	memR := box(vx-px(14)-mw-px(6), bar.Top+px(3), mw+px(12), bar.Bottom-bar.Top-px(6))
	if d.app.module == moduleSQL && d.panes[d.sessionID()] != nil && !d.ctActive() {
		right := memR.Left - px(14)
		label := fitSQLEditorStatus(d.wsToolbarStatus(), right-x-px(4), func(value string) int32 { return textWidth(dc, p.status, value) })
		if label != "" {
			p.textRight(dc, box(x, bar.Top, right-x, bar.Bottom-bar.Top), p.status, c.Muted, label)
			p.vLine(dc, memR.Left-px(7), mid-px(6), px(12), c.SoftBorder)
		}
	}
	ink := c.Muted
	if d.hoverIn(memR) {
		aaFillRoundRect(dc, p, memR, px(4), c.Hover)
		ink = c.Text
	}
	d.hits.addFocus(memR, act("status-reclaim-memory", "", 0), "点击整理空闲内存")
	memX := vx - px(14) - mw
	p.textLeft(dc, box(memX, bar.Top, labelW, bar.Bottom-bar.Top), p.status, ink, memLabel)
	p.textRight(dc, box(memX+labelW, bar.Top, valueW, bar.Bottom-bar.Top), p.tableMono, ink, memValue)
}

// Keep complete fields and reserve the memory hit target even on narrow windows.
func fitSQLEditorStatus(label string, available int32, width func(string) int32) string {
	if width(label) <= available {
		return label
	}
	if i := strings.LastIndex(label, " · "); i >= 0 {
		position := label[i+len(" · "):]
		if width(position) <= available {
			return position
		}
	}
	return ""
}

func (d *nativeWindow) traceStatusBarSummary() (string, bool) {
	tr := &d.app.tracer
	if len(tr.sessions) == 0 || tr.active < 0 || tr.active >= len(tr.sessions) || tr.sessions[tr.active] == nil {
		return "追踪 · 未启动", false
	}
	s := tr.sessions[tr.active]
	count := 0
	if s.ring != nil {
		count = s.ring.Len()
	}
	name := strings.TrimSpace(s.connName)
	if name == "" {
		name = "未命名目标"
	}
	live := s.status == tracerStarting || s.status == tracerRecording || s.status == tracerPaused
	return fmt.Sprintf("追踪 · %s · %s · %d 条事件", name, s.status.label(), count), live
}

func (d *nativeWindow) auditStatusBarSummary() (string, bool) {
	total := len(d.app.history)
	if w := d.app.audit.disk; w != nil && w.all != nil {
		total = w.all["all"]
	}
	if total == 0 {
		return "审计 · 暂无记录", false
	}
	shown := d.app.audit.matchedCount(d.auditRows())
	if shown == total {
		return fmt.Sprintf("审计 · 显示 %d 条", total), true
	}
	return fmt.Sprintf("审计 · 命中 %d / 共 %d 条", shown, total), true
}

func (d *nativeWindow) assetStatusBarSummary() (string, bool) {
	total := len(d.app.assets)
	if total == 0 {
		return "资产 · 暂无资产", false
	}
	connected := 0
	for _, a := range d.app.assets {
		if d.assetConnected(a) {
			connected++
		}
	}
	return fmt.Sprintf("资产 · 共 %d 项 · 已连接 %d", total, connected), connected > 0
}

func statusBarTask(s status) string {
	switch s {
	case statusRunning:
		return "查询执行中"
	case statusCanceling:
		return "正在取消查询"
	case statusConnecting:
		return "连接中"
	case statusDone:
		return "上次执行成功"
	case statusFailed:
		return "上次执行失败"
	case statusCanceled:
		return "上次已取消"
	case statusTimeout:
		return "上次超时"
	}
	return "空闲"
}

// toastWrapLines wraps toast text at Chinese punctuation or space boundaries first,
// avoiding hard mid-word splits (such as breaking a two-character term across lines).
func toastWrapLines(dc uintptr, font uintptr, text string, maxTextW int32, maxLines int) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	isBreak := func(r rune) bool { return strings.ContainsRune("；，。、·，；。,;.· \t", r) }
	isClose := func(r rune) bool { return strings.ContainsRune("，。；、）】》」』,.;:)", r) }
	var out []string
	flushLine := func(line string) {
		if len(out) < maxLines {
			out = append(out, line)
		}
	}
	for _, seg := range strings.Split(text, "\n") {
		s := strings.TrimSpace(seg)
		for s != "" && len(out) < maxLines {
			runes := []rune(s)
			fit := len(runes)
			for i := 1; i <= len(runes); i++ {
				if textWidth(dc, font, string(runes[:i])) > maxTextW {
					fit = max(1, i-1)
					break
				}
			}
			if fit >= len(runes) {
				flushLine(strings.TrimRight(string(runes), " \t"))
				break
			}
			cut := fit
			minBack := max(1, fit*3/5)
			for k := fit; k >= minBack; k-- {
				if isBreak(runes[k-1]) && !isClose(runes[k]) {
					cut = k
					break
				}
			}
			// Avoid leaving a single trailing rune alone on the wrapped remainder.
			if len(runes)-cut == 1 && cut >= 3 && !isBreak(runes[cut-1]) && !isClose(runes[cut]) {
				cut--
			}
			line := strings.TrimRight(string(runes[:cut]), " \t")
			rest := strings.TrimLeft(string(runes[cut:]), " \t")
			if len(out) == maxLines-1 && rest != "" {
				// Last allowed line absorbs remainder (single-line render clips cleanly).
				flushLine(strings.TrimRight(string(runes), " \t"))
				break
			}
			flushLine(line)
			s = rest
		}
	}
	if len(out) == 0 {
		out = []string{text}
	}
	return out
}

func toastMetrics(dc uintptr, font uintptr, text string, clientW int32, scale func(int32) int32) (int32, int32, bool) {
	tw, _ := textSize(dc, font, text)
	padding := scale(14)
	iconW := scale(20)
	bw := tw + padding*2 + iconW + scale(8)
	maxW := min(scale(520), clientW-scale(96))
	if maxW < scale(140) {
		maxW = max(scale(80), clientW-scale(24))
	}
	if bw < scale(140) {
		bw = scale(140)
	}
	multi := bw > maxW || strings.Contains(text, "\n")
	if multi {
		bw = maxW
	}
	h := scale(36)
	if multi {
		maxTextW := max(1, bw-padding*2-iconW-scale(8))
		lines := toastWrapLines(dc, font, text, maxTextW, 3)
		lineH := scale(20)
		h = int32(len(lines))*lineH + scale(16)
		if h < scale(44) {
			h = scale(44)
		}
	}
	return bw, h, multi
}

func (d *nativeWindow) paintToast(dc uintptr, l layout) {
	if !d.app.toastVisible(time.Now()) {
		if d.app.toast != "" {
			d.app.toast = ""
		}
		return
	}
	p, c, px := d.painter, d.activeTheme(), d.px
	text := d.app.toast
	bw, h, multi := toastMetrics(dc, p.body, text, l.client.Right, px)
	padding := px(14)
	r := box((l.client.Right-bw)/2, l.statusBar.Top-h-px(22), bw, h)
	now := time.Now()
	hover := d.hoverIn(r)
	if hover != d.app.toastHover {
		d.app.toastHover = hover
		if !hover {
			d.app.toastAt = now
			d.app.toastTTL = 600 * time.Millisecond
			d.armToastTimer(d.app.toastTTL)
		}
	}
	d.paintFloatingShadow(dc, r, px(RadiusMenu))
	fill, border, ink := c.Canvas, c.BorderStrong, c.Text
	if !d.app.theme.dark {
		fill, border, ink = themeWhite, themeSlate300, lightTheme.Text
	} else {
		fill, border, ink = themeSlate800, themeDarkControlOutline, themeSlate200
	}
	aaFillRoundRect(dc, p, r, px(9), fill)
	aaStrokeRoundRect(dc, p, r, px(9), border, 1)
	dotR := px(7)
	cx := r.Left + padding + dotR
	cy := (r.Top + r.Bottom) / 2
	// 级别化图标：成功=绿勾、警告/拦截=琥珀叹号、错误=红叉、信息=中性 i。
	// 校验/拦截类提示绝不能显示成绿色成功对勾。
	level := toastLevelOf(text)
	inkDot := c.Success
	switch level {
	case "error":
		inkDot = c.Danger
	case "warn":
		inkDot = c.Warning
	case "info":
		inkDot = c.Muted
	}
	aaCircleFill(dc, cx, cy, dotR+px(2), blendColor(fill, inkDot, 0.18))
	aaCircleFill(dc, cx, cy, dotR, inkDot)
	switch level {
	case "success":
		aaLine(dc, cx-px(3), cy, cx-px(1), cy+px(2), themeWhite, 1.4)
		aaLine(dc, cx-px(1), cy+px(2), cx+px(4), cy-px(3), themeWhite, 1.4)
	case "warn", "error":
		// 叹号（warn）/ 竖线加底点（error 用叉更清晰）：统一画竖线+点，避免与勾混淆。
		aaLine(dc, cx, cy-px(4), cx, cy+px(1), themeWhite, 1.6)
		aaCircleFill(dc, cx, cy+px(4), max(1, px(1)), themeWhite)
	default:
		aaCircleFill(dc, cx, cy-px(2), max(1, px(1)), themeWhite)
		aaLine(dc, cx, cy, cx, cy+px(4), themeWhite, 1.4)
	}
	textR := box(cx+dotR+px(9), r.Top, r.Right-(cx+dotR+px(9))-padding, h)
	if multi {
		lines := toastWrapLines(dc, p.body, text, max(1, textR.Right-textR.Left), 3)
		lineH := px(20)
		totalH := int32(len(lines)) * lineH
		topY := r.Top + max(px(4), (h-totalH)/2)
		for i, line := range lines {
			p.textLeft(dc, box(textR.Left, topY+int32(i)*lineH, textR.Right-textR.Left, lineH), p.body, ink, line)
		}
	} else {
		p.textLeft(dc, textR, p.body, ink, text)
	}
}

// drawBrandGlyph uses the same scalable strokes as the module icons.
func drawBrandGlyph(dc uintptr, p nativePainter, r wapi.RECT, fill, fg uint32) {
	p.paintIcon(dc, r, shapeBrandBadge, fill, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		p.roundRect(dc, r, i.size*3/10, ink)
	})
	p.paintIcon(dc, r, shapeBrandPrompt, fg, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.path(dc, p, ink, iconPoint{6, 7}, iconPoint{11, 12}, iconPoint{6, 17})
		i.line(dc, p, 13, 17, 18, 17, ink)
	})
}

func drawWindowCaptionIcon(dc uintptr, p nativePainter, r wapi.RECT, kind string, color uint32, dpi int32) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	thick := max(int32(1), int32(math.Round(float64(dpi)/96.0)))
	lineW := float32(thick)
	w, h := r.Right-r.Left, r.Bottom-r.Top
	drawOutline := func(rect wapi.RECT) {
		p.fillRect(dc, box(rect.Left, rect.Top, rect.Right-rect.Left, thick), color)
		p.fillRect(dc, box(rect.Left, rect.Bottom-thick, rect.Right-rect.Left, thick), color)
		p.fillRect(dc, box(rect.Left, rect.Top+thick, thick, rect.Bottom-rect.Top-2*thick), color)
		p.fillRect(dc, box(rect.Right-thick, rect.Top+thick, thick, rect.Bottom-rect.Top-2*thick), color)
	}
	switch kind {
	case "min":
		cy := (r.Top + r.Bottom) / 2
		p.fillRect(dc, box(r.Left, cy-thick/2, w, thick), color)
	case "max":
		drawOutline(r)
	case "restore":
		off := max(int32(2), w/5)
		front := box(r.Left, r.Top+off, w-off, h-off)
		// 后景只画顶边与右边，底/左边严格隐藏在前景框后。
		p.fillRect(dc, box(r.Left+off, r.Top, w-off, thick), color)
		p.fillRect(dc, box(r.Right-thick, r.Top, thick, h), color)
		drawOutline(front)
	case "close":
		aaLine(dc, r.Left, r.Top, r.Right, r.Bottom, color, lineW)
		aaLine(dc, r.Right, r.Top, r.Left, r.Bottom, color, lineW)
	}
}

func drawCaptionIcon(dc uintptr, p nativePainter, r wapi.RECT, kind string, color uint32, maximized bool) {
	var shape iconShape
	switch kind {
	case "min":
		shape = shapeCaptionMin
	case "max":
		shape = shapeCaptionMax
		if maximized {
			shape = shapeCaptionRestore
		}
	case "close":
		shape = shapeCaptionClose
	default:
		return
	}
	p.paintIcon(dc, r, shape, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		switch shape {
		case shapeCaptionMin:
			p.lineGlyph(dc, r, gfx.GlyphMinimize, ink)
		case shapeCaptionMax:
			i.rect(dc, p, 5, 5, 19, 19, ink)
		case shapeCaptionRestore:
			i.path(dc, p, ink, iconPoint{8, 7}, iconPoint{8, 4}, iconPoint{20, 4}, iconPoint{20, 16}, iconPoint{17, 16})
			i.rect(dc, p, 4, 8, 16, 20, ink)
		case shapeCaptionClose:
			p.lineGlyph(dc, r, gfx.GlyphClose, ink)
		}
	})
}

func drawSearchGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeSearch, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		i := newIcon(p, r)
		i.ellipse(dc, p, 4, 4, 15, 15, ink)
		i.line(dc, p, 14, 14, 20, 20, ink)
	})
}

func drawModuleGlyph(dc uintptr, p nativePainter, r wapi.RECT, m module, color uint32) {
	if m == moduleSQL {
		iconDatabase(dc, p, r, color)
		return
	}
	p.paintIcon(dc, r, shapeModuleBase+iconShape(m), color, func(dc uintptr, r wapi.RECT, ink uint32) {
		paintModuleIcon(dc, p, r, m, ink)
	})
}

func paintModuleIcon(dc uintptr, p nativePainter, r wapi.RECT, m module, color uint32) {
	i := newIcon(p, r)
	switch m {
	case moduleAPI:
		i.path(dc, p, color, iconPoint{8, 6}, iconPoint{3, 12}, iconPoint{8, 18})
		i.path(dc, p, color, iconPoint{16, 6}, iconPoint{21, 12}, iconPoint{16, 18})
		i.line(dc, p, 14, 5, 10, 19, color)
	case moduleSSH:
		i.rect(dc, p, 3, 5, 21, 19, color)
		i.path(dc, p, color, iconPoint{7, 9}, iconPoint{10, 12}, iconPoint{7, 15})
		i.line(dc, p, 13, 15, 17, 15, color)
	case moduleTrace:
		i.ellipse(dc, p, 3, 3, 21, 21, color)
		i.path(dc, p, color, iconPoint{12, 7}, iconPoint{12, 12}, iconPoint{16, 14})
	case moduleAudit:
		i.path(dc, p, color, iconPoint{12, 3}, iconPoint{5, 6}, iconPoint{5, 12}, iconPoint{7, 16}, iconPoint{12, 21}, iconPoint{17, 16}, iconPoint{19, 12}, iconPoint{19, 6}, iconPoint{12, 3})
		i.path(dc, p, color, iconPoint{9, 12}, iconPoint{11, 14}, iconPoint{15, 10})
	case moduleHome:

		i.path(dc, p, color, iconPoint{2, 11}, iconPoint{12, 3}, iconPoint{22, 11}, iconPoint{19, 11}, iconPoint{19, 21}, iconPoint{14, 21}, iconPoint{14, 14}, iconPoint{10, 14}, iconPoint{10, 21}, iconPoint{5, 21}, iconPoint{5, 11}, iconPoint{2, 11})
	case moduleAssets:
		i.path(dc, p, color, iconPoint{3, 19}, iconPoint{3, 6}, iconPoint{10, 6}, iconPoint{12, 8}, iconPoint{21, 8}, iconPoint{21, 19}, iconPoint{3, 19})
	}
}
