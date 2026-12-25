package main

// settings_modal_paint_windows.go · 设置卡片 GDI+ 绘制与控件命中登记。

import (
	"fmt"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
)

type settingsOption struct {
	label string
	value string
}

type settingsPal struct {
	surface, nav, border, divider          uint32
	text, text2, muted, text3              uint32
	accent, accentSoft, accentText, onFill uint32
	warning                                uint32
}

func (d *nativeWindow) settingsPalette() settingsPal {
	c := d.activeTheme()
	return settingsPal{
		surface: c.CardSurface, nav: c.SidebarSurface,
		border: c.CardBorder, divider: c.Border,
		text: c.Text, text2: c.Muted, muted: c.Muted, text3: c.Text3,
		accent: c.Accent, accentSoft: c.AccentSoft, accentText: c.AccentText,
		onFill: c.AccentOnFill, warning: c.Warning,
	}
}

func (d *nativeWindow) settingsModalPaint(dc uintptr, w, h int32) {
	s := &d.settingsDlg
	p, px, pal := d.painter, d.px, d.settingsPalette()
	s.hits = s.hits[:0]
	// 四周强制预留阴影衰减留白（远景影 24 + offset 10），避免阴影被窗口边缘硬切。
	shadowMargin := px(86)
	cw := min(px(760), w-2*shadowMargin)
	ch := min(px(560), h-2*shadowMargin)
	if cw < px(360) {
		cw = max(px(320), w-px(12))
	}
	if ch < px(380) {
		ch = max(px(340), h-px(12))
	}
	card := box((w-cw)/2, (h-ch)/2, cw, ch)
	s.card = card
	radius := px(10)

	// 卡片本体：阴影由 UpdateLayeredWindow 的逐像素 alpha 生成。
	aaFillRoundRect(dc, p, card, radius, pal.surface)
	aaStrokeRoundRect(dc, p, card, radius, pal.border, 1)
	if d.app != nil && d.app.theme.dark {
		p.hLine(dc, card.Left+radius, card.Top+1, max(0, card.Right-card.Left-2*radius), d.painter.col().CardTopHighlight)
	}

	headerH, footerH := px(58), px(60)
	navW := min(px(188), cw/3)
	if navW < px(148) {
		navW = px(148)
	}
	nav := box(card.Left, card.Top+headerH, navW, card.Bottom-card.Top-headerH-footerH)
	navClip := clipRoundRect(dc, card, radius)
	p.fillRect(dc, nav, pal.nav)
	navClip()
	drawCrispVLine(p, dc, nav.Right, nav.Top, nav.Bottom-nav.Top, pal.divider)
	drawCrispHLine(p, dc, card.Left, card.Top+headerH, card.Right-card.Left, pal.border)

	// 标题区
	titleX := card.Left + px(24)
	p.textLeft(dc, box(titleX, card.Top+px(13), card.Right-titleX-px(48), px(24)), p.panelTitle, pal.text, "设置")
	p.textLeft(dc, box(titleX, card.Top+px(34), card.Right-titleX-px(48), px(16)), p.status, pal.text3,
		"外观、编辑器与本地存储")
	closeR := box(card.Right-px(38), card.Top+px(14), px(28), px(28))
	s.hits = append(s.hits, settingsHit{id: "close", kind: "close", rect: closeR})
	if s.hoverID == "close" {
		aaFillRoundRect(dc, p, closeR, px(7), blendColor(pal.surface, pal.text, 0.08))
	}
	xr := box(closeR.Left+px(9), closeR.Top+px(9), px(10), px(10))
	ink := pal.muted
	if s.hoverID == "close" {
		ink = pal.text
	}
	lineW := max(float32(1.3), 1.3*float32(d.dpi)/96)
	aaLine(dc, xr.Left, xr.Top, xr.Right, xr.Bottom, ink, lineW)
	aaLine(dc, xr.Right, xr.Top, xr.Left, xr.Bottom, ink, lineW)

	// 左侧 5 项导航
	navKeys := []string{"appearance", "editor", "query", "ssh", "general", "oracle"}
	navLabels := []string{"外观", "编辑器", "查询与结果", "SSH 与 SFTP", "常规与存储", "本机 Oracle"}
	navTop := nav.Top + px(12)
	itemH := min(px(38), (nav.Bottom-navTop)/int32(len(navKeys)))
	for i := range navKeys {
		ir := box(nav.Left+px(10), navTop+int32(i)*itemH, navW-px(20), itemH-px(4))
		active := s.page == i
		hover := s.hoverID == "nav:"+navKeys[i]
		if active {
			aaFillRoundRect(dc, p, ir, px(7), pal.accentSoft)
			aaFillRoundRect(dc, p, box(ir.Left, ir.Top+px(8), px(3), ir.Bottom-ir.Top-px(16)), px(2), pal.accent)
		} else if hover {
			aaFillRoundRect(dc, p, ir, px(7), blendColor(pal.nav, pal.text, 0.06))
		}
		iconR := box(ir.Left+px(14), ir.Top+(ir.Bottom-ir.Top-px(14))/2, px(14), px(14))
		iconColor := pal.muted
		textColor := pal.text
		if active {
			iconColor, textColor = pal.accent, pal.accentText
		}
		d.settingsNavIcon(dc, iconR, i, iconColor)
		p.textLeft(dc, box(iconR.Right+px(9), ir.Top, ir.Right-iconR.Right-px(9), ir.Bottom-ir.Top), p.body, textColor, navLabels[i])
		s.hits = append(s.hits, settingsHit{id: "nav:" + navKeys[i], kind: "nav", rect: ir})
	}

	footerTop := card.Bottom - footerH
	content := box(card.Left+navW+px(24), card.Top+headerH+px(14),
		card.Right-(card.Left+navW+px(24))-px(24), footerTop-(card.Top+headerH+px(14))-px(10))
	s.content = content
	natural := d.settingsPageHeight(dc, s.page, content.Right-content.Left-px(settingsGutter))
	viewport := content.Bottom - content.Top
	maxScroll := max(0, natural-viewport)
	s.scroll = max(0, min(s.scroll, maxScroll))
	page := content
	page.Right -= px(settingsGutter)
	page.Top -= s.scroll
	page.Bottom = page.Top + natural
	savedDC, _, _ := gdiSaveDC.Call(dc)
	gdiIntersectClipRect.Call(dc, uintptr(content.Left), uintptr(content.Top), uintptr(content.Right), uintptr(content.Bottom))
	switch s.page {
	case 0:
		d.settingsPaintAppearance(dc, page, pal)
	case 1:
		d.settingsPaintEditor(dc, page, pal)
	case 2:
		d.settingsPaintQuery(dc, page, pal)
	case 3:
		d.settingsPaintSSH(dc, page, pal)
	case 5:
		d.settingsOracleLayout(dc, page, pal, true)
	default:
		d.settingsPaintGeneral(dc, page, pal)
	}
	gdiRestoreDC.Call(dc, savedDC)
	s.scrollbar.SetDPI(d.dpi)
	s.scrollbar.Vertical = true
	s.scrollbar.SetMetrics(int64(viewport), int64(natural), int64(s.scroll))
	if s.scrollbar.Visible {
		track := box(content.Right-px(8), content.Top, px(6), viewport-px(4))
		s.scrollbar.SetTrack(track)
		s.scrollbar.Draw(p, dc, pal.surface, d.app.theme.dark)
	}

	drawCrispHLine(p, dc, card.Left, footerTop, card.Right-card.Left, pal.border)
	resetR := box(card.Left+px(20), footerTop+px(15), px(150), px(30))
	resetText := "恢复本页默认"
	if s.resetArmed {
		resetText = "再次点击确认恢复"
	}
	p.textLeft(dc, resetR, p.status, condU32(s.resetArmed, pal.warning, pal.muted), resetText)
	s.hits = append(s.hits, settingsHit{id: "footer:reset", kind: "footer", value: "reset", rect: resetR})

	btnW := px(78)
	btnH := px(34)
	btnY := footerTop + (footerH-btnH)/2
	okR := box(card.Right-px(20)-btnW, btnY, btnW, btnH)
	d.settingsFooterButton(dc, okR, "关闭", "ok", "primary", false, pal)
	s.hits = append(s.hits, settingsHit{id: "footer:ok", kind: "footer", value: "ok", rect: okR})

	if s.toast != "" && time.Since(s.toastAt) < 1800*time.Millisecond {
		d.settingsPaintToast(dc, card, footerTop, pal)
	}

	// ---- Deferred Overlay Pass ----
	// 整帧常规控件（含 Footer 按钮）绘制完成后，最后绘制展开的下拉浮层，
	// 保证它永远位于最上层，且不会被任何后续绘制覆盖。
	d.settingsDropdownPaint(dc, card, footerTop, pal)
}

// settingsDropdownRect 计算下拉面板矩形（几何唯一真源）。
//
// 规则：
//   - 横向与触发框完全对齐，纵向下距触发框底边 scale(4)；
//   - 面板与触发框交集必须为 0（不允许压住触发框/标签/右侧提示）；
//   - 高度封顶 min(内容高, scale(220), 可用空间)，底边绝不越过 Footer 顶边 scale(8)；
//   - 下方空间不足最小高度时向上翻折；两侧都不足时取较大一侧并严格钳位。
func (d *nativeWindow) settingsDropdownRect(anchor, content wapi.RECT, footerTop int32, items int) wapi.RECT {
	if items <= 0 || anchor.Right <= anchor.Left {
		return wapi.RECT{}
	}
	px := d.px
	rowH := px(28)
	padY := px(4)
	fullH := int32(items)*rowH + 2*padY
	maxH := px(220)
	minH := px(120)
	gap := px(4)
	below := footerTop - px(8) - (anchor.Bottom + gap)
	above := (anchor.Top - gap) - (content.Top + px(4))
	width := anchor.Right - anchor.Left
	// 优先向下；下方放不下最小高度且上方更宽裕时向上翻折。
	// 高度量化为"整行"：可视行数 × 行高 + 上下内边距，避免出现半截被裁的行。
	quantize := func(h int32) int32 {
		if h <= 2*padY {
			return 0
		}
		rows := (h - 2*padY) / rowH
		if rows < 1 {
			rows = 1
		}
		if maxRows := int32(items); rows > maxRows {
			rows = maxRows
		}
		return rows*rowH + 2*padY
	}
	if below < min(fullH, minH) && above > below {
		h := quantize(min(fullH, min(maxH, above)))
		if h < px(48) {
			// 上方也不够：退化为向下小面板（仍不与触发框重叠）。
			h = quantize(min(fullH, max(0, below)))
			if h <= 0 {
				return wapi.RECT{}
			}
			return box(anchor.Left, anchor.Bottom+gap, width, h)
		}
		return box(anchor.Left, anchor.Top-gap-h, width, h)
	}
	h := quantize(min(fullH, min(maxH, below)))
	if h <= 0 {
		// 下方完全没有空间：尝试向上。
		h = quantize(min(fullH, min(maxH, above)))
		if h <= 0 {
			return wapi.RECT{}
		}
		return box(anchor.Left, anchor.Top-gap-h, width, h)
	}
	return box(anchor.Left, anchor.Bottom+gap, width, h)
}

// settingsDropdownPaint 绘制当前展开的下拉浮层（帧末 Pass）。
func (d *nativeWindow) settingsDropdownPaint(dc uintptr, card wapi.RECT, footerTop int32, pal settingsPal) {
	s := &d.settingsDlg
	dd := &s.dropdown
	if !dd.open {
		return
	}
	rect := d.settingsDropdownRect(dd.anchor, s.content, footerTop, len(s.fontMenuItems))
	if rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		dd.rect = wapi.RECT{}
		dd.maxScroll = 0
		return
	}
	p, px := d.painter, d.px
	rowH := px(28)
	padY := px(4)
	dd.rect, dd.rowH, dd.padY = rect, rowH, padY
	viewH := rect.Bottom - rect.Top - 2*padY
	contentH := int32(len(s.fontMenuItems)) * rowH
	dd.maxScroll = max(0, contentH-viewH)
	dd.scroll = max(0, min(dd.maxScroll, dd.scroll))
	// 轻柔阴影（向下偏移 2px，浅色/深色通用）。
	aaFillRoundRect(dc, p, box(rect.Left+px(1), rect.Top+px(2), rect.Right-rect.Left, rect.Bottom-rect.Top),
		px(7), blendColor(pal.nav, themeShadow, 0.18))
	// 面板背景：不透明纯色（Alpha 由 applySettingsAlpha 统一置 0xFF），
	// 保证底层强调色/开关/文字绝不可能透出。
	p.fillRect(dc, rect, pal.surface)
	aaStrokeRoundRect(dc, p, rect, px(7), pal.divider, 1)

	saved, _, _ := gdiSaveDC.Call(dc)
	gdiIntersectClipRect.Call(dc, uintptr(rect.Left+px(2)), uintptr(rect.Top+padY),
		uintptr(rect.Right-px(2)), uintptr(rect.Bottom-padY))
	y := rect.Top + padY - dd.scroll
	for i, name := range s.fontMenuItems {
		row := box(rect.Left+px(4), y, rect.Right-rect.Left-px(8), rowH)
		y += rowH
		if row.Bottom <= rect.Top+padY || row.Top >= rect.Bottom-padY {
			continue
		}
		selected := s.dropdownSelected(i)
		hovered := dd.hover == i || s.hoverID == "font:"+name
		switch {
		case selected:
			aaFillRoundRect(dc, p, row, px(5), pal.accentSoft)
		case hovered:
			aaFillRoundRect(dc, p, row, px(5), blendColor(pal.nav, pal.text, 0.06))
		}
		ink := pal.text
		if selected {
			ink = pal.accentText
		}
		p.textLeft(dc, box(row.Left+px(10), row.Top, row.Right-row.Left-px(34), rowH), p.code, ink, name)
		if selected {
			cx := row.Right - px(14)
			cy := (row.Top + row.Bottom) / 2
			aaLine(dc, cx-px(5), cy, cx-px(1), cy+px(4), pal.accent, 1.6)
			aaLine(dc, cx-px(1), cy+px(4), cx+px(5), cy-px(4), pal.accent, 1.6)
		}
	}
	gdiRestoreDC.Call(dc, saved)

	// 面板内紧凑细滚动条（与 SlimScrollBarCore 视觉一致）。
	if dd.maxScroll > 0 {
		dd.scrollbar.SetDPI(d.dpi)
		dd.scrollbar.Vertical = true
		dd.scrollbar.SetMetrics(int64(viewH), int64(contentH), int64(dd.scroll))
		track := box(rect.Right-px(10), rect.Top+padY, px(6), viewH)
		dd.scrollbar.SetTrack(track)
		dd.scrollbar.Draw(p, dc, pal.surface, d.app.theme.dark)
	}
	s.fontMenuRect = rect
	// 供命中/可访问性使用：面板整体 + 每个可见项。
	s.hits = append(s.hits, settingsHit{id: "font-menu", kind: "font-menu", rect: rect})
	inner := box(rect.Left+px(4), rect.Top+padY, rect.Right-rect.Left-px(8), rect.Bottom-rect.Top-2*padY)
	for i, name := range s.fontMenuItems {
		top := rect.Top + padY - dd.scroll + int32(i)*rowH
		itemR := box(rect.Left+px(4), top, rect.Right-rect.Left-px(8), rowH)
		// 命中区严格裁剪在面板内边距内（部分可见项只登记可见部分）。
		itemR = intersectRect(itemRect(itemR, inner), inner)
		if itemR.Right <= itemR.Left || itemR.Bottom <= itemR.Top {
			continue
		}
		s.hits = append(s.hits, settingsHit{id: "font:" + name, kind: "font-item", value: name, rect: itemR})
	}
}

func (d *nativeWindow) settingsFooterButton(dc uintptr, r wapi.RECT, label, id, variant string, disabled bool, pal settingsPal) {
	p, px := d.painter, d.px
	fill, border, ink := pal.surface, pal.border, pal.text
	switch variant {
	case "primary":
		fill, border, ink = pal.accent, pal.accent, pal.onFill
	case "outline":
		if !disabled {
			border, ink = pal.accent, pal.accentText
		}
	}
	if disabled {
		fill, border, ink = pal.nav, pal.divider, pal.text3
	} else if d.settingsDlg.hoverID == "footer:"+id {
		switch variant {
		case "primary":
			fill = pal.accent
			if d.app.theme.dark {
				fill = blendColor(pal.accent, themeWhite, 0.10)
			} else {
				fill = blendColor(pal.accent, themeShadow, 0.12)
			}
		case "outline":
			fill = pal.accentSoft
		default:
			fill = blendColor(pal.surface, pal.text, 0.05)
		}
	}
	aaFillRoundRect(dc, p, r, px(7), fill)
	aaStrokeRoundRect(dc, p, r, px(7), border, 1)
	p.textCenter(dc, r, p.bodyStrong, ink, label)
}

func (d *nativeWindow) settingsPaintToast(dc uintptr, card wapi.RECT, footerTop int32, pal settingsPal) {
	p, px := d.painter, d.px
	text := d.settingsDlg.toast
	tw, _ := textSize(dc, p.table, text)
	w := min(card.Right-card.Left-px(48), tw+px(58))
	r := box(card.Left+(card.Right-card.Left-w)/2, footerTop-px(46), w, px(34))
	aaFillRoundRect(dc, p, box(r.Left+px(2), r.Top+px(3), r.Right-r.Left, r.Bottom-r.Top), px(8), blendColor(pal.surface, themeShadow, 0.16))
	aaFillRoundRect(dc, p, r, px(8), pal.surface)
	aaStrokeRoundRect(dc, p, r, px(8), pal.border, 1)
	dot := d.activeTheme().Success
	aaCircleFill(dc, r.Left+px(17), (r.Top+r.Bottom)/2, px(4), dot)
	p.textLeft(dc, box(r.Left+px(28), r.Top, r.Right-r.Left-px(36), r.Bottom-r.Top), p.table, pal.text, text)
}

func (d *nativeWindow) settingsPageHeading(dc uintptr, content wapi.RECT, title, sub string, pal settingsPal) int32 {
	p, px := d.painter, d.px
	p.textLeft(dc, box(content.Left, content.Top, content.Right-content.Left, px(24)), p.panelTitle, pal.text, title)
	p.textLeft(dc, box(content.Left, content.Top+px(24), content.Right-content.Left, px(18)), p.status, pal.text3, sub)
	return content.Top + px(settingsHeadingH)
}

func (d *nativeWindow) settingsLabel(dc uintptr, x, y, w int32, label string, pal settingsPal) {
	d.painter.textLeft(dc, box(x, y, w, d.px(18)), d.painter.status, pal.muted, label)
}

func (d *nativeWindow) settingsSegment(dc uintptr, r wapi.RECT, group string, opts []settingsOption, selected string, pal settingsPal) {
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, r, px(7), blendColor(pal.nav, pal.text, 0.04))
	n := len(opts)
	if n == 0 {
		return
	}
	gap := px(3)
	w := (r.Right - r.Left - gap*int32(n-1)) / int32(n)
	for i, opt := range opts {
		ir := box(r.Left+int32(i)*(w+gap), r.Top, w, r.Bottom-r.Top)
		active := opt.value == selected
		if active {
			aaFillRoundRect(dc, p, ir, px(6), pal.accentSoft)
			aaStrokeRoundRect(dc, p, ir, px(6), pal.accent, 1)
		} else if d.settingsDlg.hoverID == "seg:"+group+":"+opt.value {
			aaFillRoundRect(dc, p, ir, px(6), blendColor(pal.nav, pal.text, 0.06))
		}
		ink := pal.muted
		if active {
			ink = pal.accentText
		}
		p.textCenter(dc, ir, p.status, ink, opt.label)
		d.settingsDlg.hits = append(d.settingsDlg.hits, settingsHit{
			id: "seg:" + group + ":" + opt.value, kind: "seg", value: opt.value, rect: ir})
	}
}

func (d *nativeWindow) settingsToggle(dc uintptr, r wapi.RECT, id, label string, on bool, pal settingsPal) {
	d.settingsToggleTone(dc, r, id, label, on, pal, pal.text)
}

// settingsToggleTone 同 settingsToggle，但可指定标签文字颜色：供受总开关约束、
// 当前不生效的从属开关呈现弱化提示状态（开关本身仍可预设）。
func (d *nativeWindow) settingsToggleTone(dc uintptr, r wapi.RECT, id, label string, on bool, pal settingsPal, labelColor uint32) {
	p, px := d.painter, d.px
	p.textLeft(dc, box(r.Left, r.Top, r.Right-r.Left-px(128), r.Bottom-r.Top), p.body, labelColor, label)
	trackW, trackH := px(36), px(20)
	track := box(r.Right-trackW-px(56), r.Top+(r.Bottom-r.Top-trackH)/2, trackW, trackH)
	if on {
		aaFillRoundRect(dc, p, track, trackH/2, pal.accent)
	} else {
		off := themeSlate300
		if d.app.theme.dark {
			off = themeDarkControlOutline
		}
		aaFillRoundRect(dc, p, track, trackH/2, off)
	}
	knobD := px(16)
	kx := track.Left + px(2)
	if on {
		kx = track.Right - px(2) - knobD
	}
	knob := box(kx, track.Top+(trackH-knobD)/2, knobD, knobD)
	aaCircleFill(dc, knob.Left+knobD/2, knob.Top+knobD/2, knobD/2, themeWhite)
	aaCircleStroke(dc, knob.Left+knobD/2, knob.Top+knobD/2, knobD/2, blendColor(themeWhite, themeShadow, 0.22), 1)
	status := "已关闭"
	if on {
		status = "已开启"
	}
	p.textLeft(dc, box(track.Right+px(8), r.Top, px(48), r.Bottom-r.Top), p.status, pal.text3, status)
	d.settingsDlg.hits = append(d.settingsDlg.hits, settingsHit{id: "toggle:" + id, kind: "toggle", value: id,
		rect: box(r.Right-px(116), r.Top, px(116), r.Bottom-r.Top)})
}

func (d *nativeWindow) settingsPreview(dc uintptr, r wapi.RECT, pal settingsPal, sample string) {
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, r, px(7), pal.nav)
	aaStrokeRoundRect(dc, p, r, px(7), pal.divider, 1)
	p.textLeft(dc, box(r.Left+px(12), r.Top+px(6), r.Right-r.Left-px(24), px(18)), p.status, pal.text3, "实时预览")
	// Show the real UI stack for mixed CJK/Latin copy and the real mono stack
	// for SQL; both fonts were rebuilt with the effective FontRendering quality.
	line1, line2 := "OpsTool 界面清晰度预览", "SELECT biz_visit_info · 127.0.0.1:1433"
	if i := strings.Index(sample, " · "); i >= 0 {
		line1, line2 = sample[:i], sample[i+3:]
	}
	p.textLeft(dc, box(r.Left+px(12), r.Top+px(23), r.Right-r.Left-px(24), px(18)), p.body, pal.text, line1)
	p.textLeft(dc, box(r.Left+px(12), r.Top+px(41), r.Right-r.Left-px(24), px(18)), p.code, pal.text2, line2)
}

func (d *nativeWindow) settingsPathRow(dc uintptr, r wapi.RECT, kind, label, path string, pal settingsPal) {
	p, px := d.painter, d.px
	p.textLeft(dc, box(r.Left, r.Top, r.Right-r.Left, px(18)), p.tableHead, pal.muted, label)
	btnW, gap := px(48), px(6)
	pathBox := box(r.Left, r.Top+px(settingsLabelStep), r.Right-r.Left-btnW*2-gap-px(4), px(25))
	aaFillRoundRect(dc, p, pathBox, px(5), pal.nav)
	aaStrokeRoundRect(dc, p, pathBox, px(5), pal.divider, 1)
	pathR := box(pathBox.Left+px(8), pathBox.Top, pathBox.Right-pathBox.Left-px(16), pathBox.Bottom-pathBox.Top)
	p.textLeft(dc, pathR, p.status, pal.text2, path)
	leftLabel, rightLabel := "打开", "复制"
	leftAction, rightAction := "open", "copy"
	if kind == "download" {
		leftLabel, rightLabel = "选择", "重置"
		leftAction, rightAction = "select", "reset"
	}
	rightR := box(r.Right-btnW, r.Top+px(settingsLabelStep), btnW, px(25))
	leftR := box(rightR.Left-btnW-gap, r.Top+px(settingsLabelStep), btnW, px(25))
	d.settingsPathTextButton(dc, leftR, leftLabel, "path:"+kind+":"+leftAction, pal)
	d.settingsPathTextButton(dc, rightR, rightLabel, "path:"+kind+":"+rightAction, pal)
}

func (d *nativeWindow) settingsPathTextButton(dc uintptr, r wapi.RECT, label, id string, pal settingsPal) {
	p, px := d.painter, d.px
	fill, border, ink := pal.surface, pal.divider, pal.text2
	if d.settingsDlg.hoverID == id {
		fill, border, ink = pal.accentSoft, pal.accent, pal.accentText
	}
	aaFillRoundRect(dc, p, r, px(5), fill)
	aaStrokeRoundRect(dc, p, r, px(5), border, 1)
	p.textCenter(dc, r, p.status, ink, label)
	d.settingsDlg.hits = append(d.settingsDlg.hits, settingsHit{id: id, kind: "path", value: id, rect: r})
}

// Keep the component rounding identical when measuring and painting at fractional DPI.
func (d *nativeWindow) settingsFieldHeight() int32 {
	return d.px(settingsLabelStep) + d.px(settingsControlH)
}

func (d *nativeWindow) settingsFieldStep() int32 {
	return d.settingsFieldHeight() + d.px(settingsItemGap)
}

func (d *nativeWindow) settingsPageHeight(dc uintptr, page int, width int32) int32 {
	px := d.px
	heading, field, gap := px(settingsHeadingH), d.settingsFieldStep(), px(settingsItemGap)
	toggle := px(settingsSwitchH) + gap
	switch page {
	case 0:
		return heading + field*4 + px(62) + px(12)
	case 1:
		h := heading + px(settingsControlH) + gap + 2*field + 4*toggle + px(80) + px(12)
		if fontFallbackLabel(d.settingsDlg.working) != "" {
			h += px(6) + px(16)
		}
		return h
	case 2:
		return heading + 3*field - gap + 2*px(6) + 3*px(18) + px(12)
	case 3:
		return d.settingsSSHLayout(0, box(0, 0, width, 0), settingsPal{}, false)
	case 5:
		return d.settingsOracleLayout(0, box(0, 0, width, 0), settingsPal{}, false)
	default:
		return heading + 2*toggle + px(settingsLabelStep) + 3*field + d.settingsNoteHeight(dc, width) +
			d.settingsWorkspaceBackupHeight(dc, width) + px(12)
	}
}

func (d *nativeWindow) settingsPaintAppearance(dc uintptr, content wapi.RECT, pal settingsPal) {
	px := d.px
	y := d.settingsPageHeading(dc, content, "外观", "实时预览，无需保存后重开", pal)
	w := content.Right - content.Left
	d.settingsLabel(dc, content.Left, y, w, "主题模式", pal)
	d.settingsSegment(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), "theme", []settingsOption{{"浅色", "light"}, {"深色", "dark"}}, d.settingsDlg.working.Theme, pal)
	y += d.settingsFieldStep()
	d.settingsLabel(dc, content.Left, y, w, "强调色", pal)
	d.settingsAccentPicker(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), pal)
	y += d.settingsFieldStep()
	d.settingsLabel(dc, content.Left, y, w, "界面缩放", pal)
	d.settingsSegment(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), "scale",
		[]settingsOption{{"100%", "100"}, {"125%", "125"}, {"150%", "150"}, {"200%", "200"}}, itoaSmall(d.settingsDlg.working.UIScale), pal)
	y += d.settingsFieldStep()
	d.settingsLabel(dc, content.Left, y, w, "字体渲染", pal)
	d.settingsSegment(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), "render",
		[]settingsOption{{"柔和", "soft"}, {"标准", "standard"}, {"锐利", "sharp"}}, string(d.settingsDlg.working.FontRendering), pal)
	y += d.settingsFieldStep()
	if y+px(62) < content.Bottom {
		d.settingsPreview(dc, box(content.Left, y, w, px(62)), pal,
			"OpsTool 界面清晰度预览 · SELECT biz_visit_info · 127.0.0.1:1433")
	}
}

func (d *nativeWindow) settingsAccentPicker(dc uintptr, r wapi.RECT, pal settingsPal) {
	p, px := d.painter, d.px
	opts := []struct {
		label string
		value AccentMode
		col   uint32
	}{{"靛紫", AccentIndigo, accentScaleFor(d.app.theme.dark, AccentIndigo).accent},
		{"蓝色", AccentBlue, accentScaleFor(d.app.theme.dark, AccentBlue).accent},
		{"翠绿", AccentGreen, accentScaleFor(d.app.theme.dark, AccentGreen).accent}}
	// Match the full-width segmented controls above/below: one unified track and
	// three equal-width options spanning the whole container without gaps left over.
	aaFillRoundRect(dc, p, r, px(7), blendColor(pal.nav, pal.text, 0.04))
	gap := px(3)
	inner := r.Right - r.Left - gap*2
	base := inner / 3
	rem := inner - base*3
	x := r.Left
	for i, opt := range opts {
		w := base
		if int32(i) < rem {
			w++
		}
		ir := box(x, r.Top, w, r.Bottom-r.Top)
		active := d.settingsDlg.working.Accent == opt.value
		if active {
			aaFillRoundRect(dc, p, ir, px(6), pal.accentSoft)
			aaStrokeRoundRect(dc, p, ir, px(6), pal.accent, 1)
		} else if d.settingsDlg.hoverID == "seg:accent:"+string(opt.value) {
			aaFillRoundRect(dc, p, ir, px(6), blendColor(pal.nav, pal.text, 0.06))
		}
		dotX := ir.Left + px(12)
		aaCircleFill(dc, dotX, (ir.Top+ir.Bottom)/2, px(5), opt.col)
		p.textLeft(dc, box(dotX+px(10), ir.Top, max(0, ir.Right-dotX-px(14)), ir.Bottom-ir.Top), p.status,
			condU32(active, pal.accentText, pal.text), opt.label)
		d.settingsDlg.hits = append(d.settingsDlg.hits, settingsHit{id: "seg:accent:" + string(opt.value),
			kind: "seg", value: string(opt.value), rect: ir})
		x += w + gap
	}
}

func (d *nativeWindow) settingsPaintEditor(dc uintptr, content wapi.RECT, pal settingsPal) {
	p, px := d.painter, d.px
	y := d.settingsPageHeading(dc, content, "编辑器", "字体、缩进与行号实时应用到所有 SQL 标签", pal)
	w := content.Right - content.Left
	fontR := box(content.Left, y, w-px(112), px(settingsControlH))
	active := d.settingsDlg.hoverID == "font" || d.settingsDlg.fontMenuOpen
	fill, border := pal.nav, pal.divider
	if active {
		fill, border = pal.accentSoft, pal.accent
	}
	aaFillRoundRect(dc, p, fontR, px(6), fill)
	aaStrokeRoundRect(dc, p, fontR, px(6), border, 1)
	p.textLeft(dc, box(fontR.Left+px(10), fontR.Top, fontR.Right-fontR.Left-px(34), fontR.Bottom-fontR.Top),
		p.code, pal.text, d.settingsDlg.working.EditorFont)
	// 右侧下拉箭头：明确这是"可选择"，而不是点一下就换。
	v4Chevron(dc, box(fontR.Right-px(26), fontR.Top+(fontR.Bottom-fontR.Top-px(12))/2, px(12), px(12)),
		d.settingsDlg.fontMenuOpen, pal.text3)
	d.settingsDlg.hits = append(d.settingsDlg.hits, settingsHit{id: "font", kind: "font", rect: fontR})
	d.settingsLabel(dc, fontR.Right+px(10), y+px(6), px(100), "点击选择字体", pal)
	// 下拉面板不在表单层绘制：只记录锚点，由整帧末尾的 Overlay Pass 统一绘制，
	// 否则会被随后的字号/Tab/开关/预览卡片反向压盖（层级倒置）。
	d.settingsDlg.fontTriggerRect = fontR
	if d.settingsDlg.fontMenuOpen {
		s := &d.settingsDlg
		s.dropdown.open = true
		s.dropdown.kind = "font"
		s.dropdown.anchor = fontR
	}
	y += px(settingsControlH)
	if fb := fontFallbackLabel(d.settingsDlg.working); fb != "" {
		y += px(6)
		p.textLeft(dc, box(content.Left, y, w, px(16)), p.status, pal.warning,
			"当前系统未安装 "+d.settingsDlg.working.EditorFont+"，实际回退至 "+fb)
		y += px(16)
	}
	y += px(settingsItemGap)
	d.settingsLabel(dc, content.Left, y, w, "字号", pal)
	d.settingsSegment(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), "fontsize",
		[]settingsOption{{"12", "12"}, {"13", "13"}, {"14", "14"}, {"16", "16"}}, itoaSmall(d.settingsDlg.working.EditorFontSize), pal)
	y += d.settingsFieldStep()
	d.settingsLabel(dc, content.Left, y, w, "Tab 缩进", pal)
	d.settingsSegment(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), "tab",
		[]settingsOption{{"2 空格", "2"}, {"4 空格", "4"}}, itoaSmall(d.settingsDlg.working.TabWidth), pal)
	y += d.settingsFieldStep()
	rowH := px(settingsSwitchH)
	d.settingsToggle(dc, box(content.Left, y, w, rowH), "linenumbers", "显示行号", d.settingsDlg.working.ShowLineNumbers, pal)
	y += rowH + px(settingsItemGap)
	d.settingsToggle(dc, box(content.Left, y, w, rowH), "autocomplete", "自动补全", d.settingsDlg.working.AutoComplete, pal)
	y += rowH + px(settingsItemGap)
	d.settingsToggle(dc, box(content.Left, y, w, rowH), "wordwrap", "自动换行", d.settingsDlg.working.WordWrap, pal)
	y += rowH + px(settingsItemGap)
	d.settingsToggle(dc, box(content.Left, y, w, rowH), "directwrite", "DirectWrite 字体渲染（高清晰，占较多内存）", d.settingsDlg.working.EditorDirectWrite, pal)
	y += rowH + px(settingsItemGap)
	if content.Bottom-y >= px(20) {
		d.settingsCodePreview(dc, box(content.Left, y, w, min(px(80), content.Bottom-y)), pal)
	}
}

func (d *nativeWindow) settingsCodePreview(dc uintptr, r wapi.RECT, pal settingsPal) {
	p, px := d.painter, d.px
	card := pal.surface
	if d.app.theme.dark {
		card = darkTheme.Canvas
	} else {
		card = themeSlate50
	}
	aaFillRoundRect(dc, p, r, px(7), card)
	aaStrokeRoundRect(dc, p, r, px(7), pal.divider, 1)
	tab := strings.Repeat(" ", max(1, d.settingsDlg.working.TabWidth))
	lines := []string{"-- 预览", "SELECT id, name", tab + "FROM biz_visit_info"}
	colors := []uint32{pal.text3, pal.accent, pal.text}
	font := d.settingsPreviewCodeFont()
	lineH := px(18)
	if size := d.settingsDlg.working.EditorFontSize; size > 13 {
		lineH = px(int32(18 * size / 13))
	}
	y := r.Top + px(7)
	gutter := px(28)
	if !d.settingsDlg.working.ShowLineNumbers {
		gutter = px(10)
	}
	for i, line := range lines {
		if d.settingsDlg.working.ShowLineNumbers {
			p.textRight(dc, box(r.Left+px(4), y, gutter-px(10), lineH), p.status, pal.text3, itoaSmall(i+1))
		}
		p.textLeft(dc, box(r.Left+gutter, y, r.Right-r.Left-gutter-px(10), lineH), font, colors[i], line)
		y += lineH
	}
}

func (d *nativeWindow) settingsPreviewCodeFont() uintptr {
	s := &d.settingsDlg
	face, _ := ResolveEditorPreviewFont(s.working)
	quality := fontRenderingQuality(s.working.FontRendering)
	key := fmt.Sprintf("%s|%d|%d|%d", face, s.working.EditorFontSize, d.dpi, quality)
	if s.previewFont != 0 && s.previewFontKey == key {
		return s.previewFont
	}
	if s.previewFont != 0 {
		procDeleteObject.Call(s.previewFont)
		s.previewFont = 0
	}
	font := makeFaceFontQuality(face, int32(s.working.EditorFontSize), 400, d.dpi, quality)
	s.previewFont, s.previewFontKey = font, key
	if font == 0 {
		return d.painter.code
	}
	return font
}

func (d *nativeWindow) settingsPaintQuery(dc uintptr, content wapi.RECT, pal settingsPal) {
	p, px := d.painter, d.px
	y := d.settingsPageHeading(dc, content, "查询与结果", "超时、返回上限与 SQL 只读保护", pal)
	w := content.Right - content.Left
	d.settingsLabel(dc, content.Left, y, w, "执行超时", pal)
	d.settingsSegment(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), "timeout",
		[]settingsOption{{"30s", "30"}, {"60s", "60"}, {"120s", "120"}, {"300s", "300"}, {"600s", "600"}, {"不限", "-1"}},
		itoaSmall(d.settingsDlg.working.TimeoutSec), pal)
	y += d.settingsFieldStep()
	d.settingsLabel(dc, content.Left, y, w, "单次查询最大返回行数（防大表卡顿截断）", pal)
	d.settingsSegment(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), "maxrows",
		[]settingsOption{{"500", "500"}, {"1,000", "1000"}, {"5,000", "5000"}, {"10,000", "10000"}, {"不限", "0"}},
		itoaSmall(d.settingsDlg.working.MaxRows), pal)
	y += d.settingsFieldHeight() + px(6)
	p.textLeft(dc, box(content.Left, y, w, px(18)), p.status, pal.text3,
		"结果集采用虚拟滚动渲染；超出上限时自动截断并在结果栏标注「已截断」。")
	y += px(18) + px(settingsItemGap)
	d.settingsLabel(dc, content.Left, y, w, "SQL 只读保护", pal)
	policy := d.settingsDlg.working.ReadOnlyPolicy
	d.settingsSegment(dc, box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH)), "readonly",
		[]settingsOption{{"默认可写", "writable"}, {"默认只读", "readonly"}, {"强制锁定", "locked"}, {"关闭保护", "off"}},
		string(policy), pal)
	y += d.settingsFieldHeight() + px(6)
	hint := "默认策略用于新连接，已有连接保留各自的设置。"
	switch policy {
	case ReadOnlyForceLocked:
		hint = "所有 SQL 连接强制只读，无法临时解锁。"
	case ReadOnlyProtectionOff:
		hint = "关闭保护会解除所有 SQL 连接的应用级只读限制。"
	}
	p.textLeft(dc, box(content.Left, y, w, px(18)), p.status, pal.text3, hint)
	p.textLeft(dc, box(content.Left, y+px(18), w, px(18)), p.status, pal.text3,
		"保存后生效。数据库账号权限和驱动限制仍适用。")
}

func (d *nativeWindow) settingsPaintSSH(dc uintptr, content wapi.RECT, pal settingsPal) {
	d.settingsSSHLayout(dc, content, pal, true)
}

// Measure and paint with identical wrapping, gaps and scrollbar clearance.
func (d *nativeWindow) settingsSSHLayout(dc uintptr, content wapi.RECT, pal settingsPal, paint bool) int32 {
	p, px := d.painter, d.px
	w := max(1, content.Right-content.Left)
	content.Right = content.Left + w
	working := d.settingsDlg.working
	y := content.Top + px(settingsHeadingH)
	if paint {
		d.settingsPageHeading(dc, content, "SSH 与 SFTP", "终端外观、连接、监控、文件传输与日志", pal)
	}
	gap := px(settingsItemGap)
	toggle := func(id, label string, on bool) {
		if paint {
			d.settingsToggle(dc, box(content.Left, y, w, px(settingsSwitchH)), id, label, on, pal)
		}
		y += px(settingsSwitchH) + gap
	}
	// toggleMuted 与 toggle 占位相同，仅标签使用弱化文字色（测量与绘制保持同一布局）。
	toggleMuted := func(id, label string, on bool) {
		if paint {
			d.settingsToggleTone(dc, box(content.Left, y, w, px(settingsSwitchH)), id, label, on, pal, pal.muted)
		}
		y += px(settingsSwitchH) + gap
	}
	segment := func(label, id string, minWidth int32, opts []settingsOption, selected string) {
		if paint {
			d.settingsLabel(dc, content.Left, y, w, label, pal)
		}
		y += px(settingsLabelStep)
		cols := max(1, int(w/px(minWidth)))
		rows := (len(opts) + cols - 1) / cols
		cols = (len(opts) + rows - 1) / rows
		for start := 0; start < len(opts); start += cols {
			if start > 0 {
				y += px(6)
			}
			if paint {
				d.settingsSegment(dc, box(content.Left, y, w, px(settingsControlH)), id, opts[start:min(start+cols, len(opts))], selected, pal)
			}
			y += px(settingsControlH)
		}
		y += gap
	}
	toggle("sshreconnect", "断线重连", working.SSHAutoReconnect)
	choice := func(label, id string) {
		if paint {
			d.settingsLabel(dc, content.Left, y, w, label, pal)
			opts, value := sshDropdownOptions(id, working)
			title := opts[0].label
			for _, opt := range opts {
				if strings.EqualFold(opt.value, value) {
					title = opt.label
					break
				}
			}
			r := box(content.Left, y+px(settingsLabelStep), w, px(settingsControlH))
			state := &d.settingsDlg
			open := state.dropdown.open && state.dropdown.kind == id
			fill, border := pal.nav, pal.divider
			if open || state.hoverID == id {
				fill, border = pal.accentSoft, pal.accent
			}
			aaFillRoundRect(dc, p, r, px(6), fill)
			aaStrokeRoundRect(dc, p, r, px(6), border, 1)
			p.textLeft(dc, box(r.Left+px(10), r.Top, w-px(36), r.Bottom-r.Top), p.body, pal.text, title)
			v4Chevron(dc, box(r.Right-px(26), r.Top+px(9), px(12), px(12)), open, pal.text3)
			state.hits = append(state.hits, settingsHit{id: id, kind: "choice", rect: r})
		}
		y += d.settingsFieldStep()
	}
	choice("终端配色", "termtheme")
	choice("终端字体", "termfont")
	segment("终端字号", "termsize", 44, []settingsOption{{"11", "11"}, {"13", "13"}, {"15", "15"}, {"17", "17"}, {"20", "20"}}, itoaSmall(working.SSHTermFontSize))
	styles := []settingsOption{{"实心块", "block"}, {"空心框", "outline"}, {"竖线", "bar"}, {"下划线", "underline"}}
	segment("聚焦光标（闪烁）", "cursor", 68, styles, working.SSHCursorStyle)
	segment("失焦光标（常亮）", "blurcursor", 68, styles, working.SSHBlurCursorStyle)
	segment("回滚历史行数（保留 ANSI 颜色）", "scrollback", 68, []settingsOption{{"5,000", "5000"}, {"10,000", "10000"}, {"20,000", "20000"}, {"50,000", "50000"}}, itoaSmall(working.SSHScrollbackLines))
	toggle("sshtermcolor", "启用终端文本色彩（关闭后以纯单色显示）", working.SSHTermColor)
	// 关键词补色依赖终端文本色彩：总开关关闭时该行弱化并提示，运行时不生效
	// （弱化文案保持简短，避免在卡片宽度内被省略）。
	if working.SSHTermColor {
		toggle("sshhighlight", "运维关键词局部高亮（不覆盖远端 ANSI 颜色）", working.SSHKeywordHighlight)
	} else {
		toggleMuted("sshhighlight", "运维关键词局部高亮（需先启用终端文本色彩）", working.SSHKeywordHighlight)
	}
	segment("心跳保活间隔", "keepalive", 64, []settingsOption{{"关闭", "0"}, {"15 秒", "15"}, {"30 秒", "30"}, {"60 秒", "60"}, {"120 秒", "120"}}, itoaSmall(working.SSHKeepaliveSec))
	toggle("sshremotemonitor", "自动开启远程监控", working.SSHRemoteMonitor)
	segment("远程监控刷新间隔", "sshmonitor", 56, []settingsOption{{"3s", "3"}, {"5s", "5"}, {"10s", "10"}}, itoaSmall(working.SSHRemoteMonitorIntervalSec))
	if paint {
		d.settingsPathRow(dc, box(content.Left, y, w, d.settingsFieldHeight()), "download", "SFTP 下载目录", d.settingsDownloadDir(), pal)
	}
	y += d.settingsFieldStep()
	toggle("sshlogauto", "自动录制新会话日志", working.SSHLogAutoRecord)
	format := "clean"
	if working.SSHLogRawANSI {
		format = "raw"
	}
	segment("日志格式", "sshlogformat", 96, []settingsOption{{"纯文本", "clean"}, {"原始 ANSI", "raw"}}, format)
	if paint {
		d.settingsPathRow(dc, box(content.Left, y, w, d.settingsFieldHeight()), "sshlog", "会话日志目录", d.settingsSSHLogDir(), pal)
	}
	y += d.settingsFieldStep()
	if paint {
		aaFillRoundRect(dc, p, box(content.Left, y, w, px(54)), px(7), pal.nav)
		aaStrokeRoundRect(dc, p, box(content.Left, y, w, px(54)), px(7), pal.divider, 1)
		p.textLeft(dc, box(content.Left+px(12), y+px(8), w-px(24), px(18)), p.tableHead, pal.muted, "主机指纹")
		p.textLeft(dc, box(content.Left+px(12), y+px(27), w-px(24), px(18)), p.status, pal.text3,
			"首次连接需人工核对；指纹变更始终阻断连接，不提供自动忽略。")
	}
	return y - content.Top + px(54) + gap
}

func (d *nativeWindow) settingsPaintGeneral(dc uintptr, content wapi.RECT, pal settingsPal) {
	p, px := d.painter, d.px
	y := d.settingsPageHeading(dc, content, "常规与存储", "启动、退出与本地文件位置", pal)
	w := content.Right - content.Left
	d.settingsToggle(dc, box(content.Left, y, w, px(settingsSwitchH)), "closeconfirm", "关闭程序前二次确认", d.settingsDlg.working.CloseConfirm, pal)
	y += px(settingsSwitchH) + px(settingsItemGap)
	d.settingsToggle(dc, box(content.Left, y, w, px(settingsSwitchH)), "multiinstance", "允许多开", d.settingsDlg.working.AllowMultipleInstances, pal)
	y += px(settingsSwitchH) + px(settingsItemGap)
	d.settingsLabel(dc, content.Left, y, w, "数据与存储路径", pal)
	y += px(settingsLabelStep)
	d.settingsPathRow(dc, box(content.Left, y, w, d.settingsFieldHeight()), "workspace", "工作区目录", d.workbenchDir(), pal)
	y += d.settingsFieldStep()
	d.settingsPathRow(dc, box(content.Left, y, w, d.settingsFieldHeight()), "settings", "配置文件 (settings.json)", settingsPath(), pal)
	y += d.settingsFieldStep()
	d.settingsPathRow(dc, box(content.Left, y, w, d.settingsFieldHeight()), "audit", "审计日志目录", d.workbenchDir(), pal)
	y += d.settingsFieldStep()
	note := d.settingsWorkspaceNote()
	noteH := d.settingsNoteHeight(dc, w)
	aaFillRoundRect(dc, p, box(content.Left, y, w, noteH), px(7), pal.nav)
	aaStrokeRoundRect(dc, p, box(content.Left, y, w, noteH), px(7), pal.divider, 1)
	p.textLeft(dc, box(content.Left+px(12), y+px(7), w-px(24), px(16)), p.tableHead, pal.muted, "说明")
	p.textWrapped(dc, box(content.Left+px(12), y+px(24), w-px(24), noteH-px(28)), p.status, pal.text3, note)
	y += noteH + px(18)
	d.settingsLabel(dc, content.Left, y, w, "工作区备份与迁移", pal)
	y += px(settingsLabelStep)
	descH := wrappedTextHeight(dc, p.status, settingsWorkspaceBackupDesc, w)
	p.textWrapped(dc, box(content.Left, y, w, descH), p.status, pal.text3, settingsWorkspaceBackupDesc)
	y += descH + px(10)
	btnH := px(32)
	btnGap := px(10)
	btnW := (w - btnGap) / 2
	d.settingsWorkspaceBackupButton(dc, box(content.Left, y, btnW, btnH), "导出工作区备份…", "workspace-export", "export", pal)
	d.settingsWorkspaceBackupButton(dc, box(content.Left+btnW+btnGap, y, btnW, btnH), "导入 / 恢复工作区…", "workspace-import", "import", pal)
}

func (d *nativeWindow) settingsWorkspaceBackupHeight(dc uintptr, w int32) int32 {
	return d.px(18) + d.px(settingsLabelStep) +
		wrappedTextHeight(dc, d.painter.status, settingsWorkspaceBackupDesc, w) + d.px(10) + d.px(32) + d.px(12)
}

func (d *nativeWindow) settingsWorkspaceBackupButton(dc uintptr, r wapi.RECT, label, id, value string, pal settingsPal) {
	p, px := d.painter, d.px
	fill, border, ink := pal.surface, pal.divider, pal.text2
	if d.settingsDlg.hoverID == id {
		fill, border, ink = pal.accentSoft, pal.accent, pal.accentText
	}
	aaFillRoundRect(dc, p, r, px(5), fill)
	aaStrokeRoundRect(dc, p, r, px(5), border, 1)
	p.textCenter(dc, r, p.status, ink, label)
	d.settingsDlg.hits = append(d.settingsDlg.hits, settingsHit{id: id, kind: "workspace-backup", value: value, rect: r})
}

func (d *nativeWindow) settingsNoteHeight(dc uintptr, w int32) int32 {
	return max(d.px(46), d.px(30)+wrappedTextHeight(dc, d.painter.status, d.settingsWorkspaceNote(), w-d.px(24)))
}

func (d *nativeWindow) settingsWorkspaceNote() string {
	if d.workspaceInstance > 1 {
		return fmt.Sprintf("当前为独立工作区 %d。应用设置按 Windows 用户共用。连接、收藏、历史和下载任务分别保存。关闭「允许多开」后，新的重复启动会被拦截。", d.workspaceInstance)
	}
	return "应用设置按 Windows 用户共用。「允许多开」在下次启动时生效，额外实例的连接、收藏、历史和下载任务分别保存。"
}

// ---- 小型矢量图标 ----

func (d *nativeWindow) settingsNavIcon(dc uintptr, r wapi.RECT, page int, color uint32) {
	switch page {
	case 0:
		// 调色板：圆盘 + 三色点。
		settingsCircleStroke(dc, d.painter, (r.Left+r.Right)/2, (r.Top+r.Bottom)/2, (r.Right-r.Left)/2-1, color, 1.4)
		aaCircleFill(dc, r.Left+5, r.Top+6, 2, color)
		aaCircleFill(dc, r.Left+9, r.Top+9, 2, color)
		aaCircleFill(dc, r.Left+5, r.Top+11, 2, color)
	case 1:
		// 代码括号。
		aaLine(dc, r.Left+6, r.Top+3, r.Left+2, (r.Top+r.Bottom)/2, color, 1.4)
		aaLine(dc, r.Left+2, (r.Top+r.Bottom)/2, r.Left+6, r.Bottom-3, color, 1.4)
		aaLine(dc, r.Right-6, r.Top+3, r.Right-2, (r.Top+r.Bottom)/2, color, 1.4)
		aaLine(dc, r.Right-2, (r.Top+r.Bottom)/2, r.Right-6, r.Bottom-3, color, 1.4)
	case 2:
		// 表格 + 闪电。
		aaStrokeRoundRect(dc, d.painter, box(r.Left+1, r.Top+2, r.Right-r.Left-2, r.Bottom-r.Top-4), 2, color, 1)
		aaLine(dc, r.Left+1, r.Top+6, r.Right-1, r.Top+6, color, 1.1)
		aaLine(dc, r.Left+7, r.Top+2, r.Left+7, r.Bottom-2, color, 1.1)
		aaLine(dc, r.Left+8, r.Top+7, r.Left+5, r.Bottom-3, color, 1.2)
	case 3:
		// 终端窗口 + >_。
		aaStrokeRoundRect(dc, d.painter, box(r.Left+1, r.Top+2, r.Right-r.Left-2, r.Bottom-r.Top-4), 2, color, 1)
		aaLine(dc, r.Left+3, r.Top+4, r.Left+5, r.Top+6, color, 1.2)
		aaLine(dc, r.Left+5, r.Top+6, r.Left+3, r.Top+8, color, 1.2)
		aaLine(dc, r.Left+7, r.Top+9, r.Left+10, r.Top+9, color, 1.2)
	case 5:
		d.drawTracerGlyph(dc, r, tracerGlyphRadar, color)
	default:
		iconSettings(dc, d.painter, r, color)
	}
}

func settingsCircleStroke(dc uintptr, p nativePainter, cx, cy, radius int32, color uint32, width float32) {
	StrokeAACircle(dc, cx, cy, radius, color, width)
}

// itemRect 返回行矩形与内边距区的交集（用于裁剪命中/可见区域）。
func itemRect(row, inner wapi.RECT) wapi.RECT { return row }
