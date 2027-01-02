package main

import (
	"fmt"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"

	"example.org/loganalyzer/internal/logdata"
)

func rct(l, t, r, b int32) gfx.Rect {
	return gfx.Rect{Left: l, Top: t, Right: r, Bottom: b}
}

func insetRect(r gfx.Rect, n int32) gfx.Rect {
	r.Left += n
	r.Top += n
	r.Right -= n
	r.Bottom -= n
	if r.Right < r.Left {
		r.Right = r.Left
	}
	if r.Bottom < r.Top {
		r.Bottom = r.Top
	}
	return r
}

func (a *app) Draw(f *host.Frame) {
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.WorkspaceSurface)
	pad := px(12)
	outer := rct(b.Left+pad, b.Top+pad, b.Right-pad, b.Bottom-pad)
	if outer.Right <= outer.Left || outer.Bottom <= outer.Top {
		return
	}
	if a.settingsOpen {
		a.drawSettings(f, outer)
		a.feedback.Draw(f)
		return
	}

	// Header row: product title/current file on the left, toolbar on the right.
	headerH := px(40)
	header := rct(outer.Left, outer.Top, outer.Right, outer.Top+headerH)
	boxes := widget.Layout(a.boxes, f, header, widget.Horizontal, 10,
		widget.Track{Min: 180}, widget.Track{Min: 120, Grow: 1})
	a.boxes = boxes
	titleRect := boxes[0]
	f.Text(rct(titleRect.Left, titleRect.Top, titleRect.Right, titleRect.Top+px(21)), gfx.FontModalTitle, c.Text, "日志分析器", gfx.AlignLeft)
	sub := "未打开文件"
	if a.fileName != "" {
		sub = a.fileName
		if a.indexLoading {
			sub += " · 索引中…"
		} else if a.indexDone {
			sub += fmt.Sprintf(" · %d 行", a.indexLines)
		}
	}
	f.WithClip(rct(titleRect.Left, titleRect.Top+px(20), titleRect.Right, titleRect.Bottom), func() {
		f.Text(rct(titleRect.Left, titleRect.Top+px(20), titleRect.Right, titleRect.Bottom), gfx.FontSub, c.Muted, sub, gfx.AlignLeft)
	})
	a.lastToolbarRect = boxes[1]
	a.drawTools(f, boxes[1])

	// Search bar: compact single row, or two rows on a narrow window.
	y := outer.Top + headerH + px(8)
	narrow := outer.Right-outer.Left < px(700)
	field := rct(outer.Left, y, outer.Right, y+px(34))
	if narrow {
		a.drawSearchField(f, field)
		y += px(38)
		controls := rct(outer.Left, y, outer.Right, y+px(32))
		a.drawSearchControls(f, controls, true)
		y += px(38)
	} else {
		row := rct(outer.Left, y, outer.Right, y+px(34))
		boxes = widget.Layout(a.boxes, f, row, widget.Horizontal, 8,
			widget.Track{Min: 180, Grow: 1},
			widget.Track{Min: 108},
			widget.Track{Min: 112},
			widget.Track{Min: 66},
			widget.Track{Min: 66})
		a.boxes = boxes
		a.drawSearchField(f, boxes[0])
		a.drawSearchCase(f, boxes[1])
		a.drawSearchLevel(f, boxes[2])
		a.drawSearchButtons(f, boxes[3], boxes[4], false)
		y += px(42)
	}

	// Bottom status bar and pager.
	statusH := px(28)
	pagerH := px(38)
	statusRect := rct(b.Left, b.Bottom-statusH, b.Right, b.Bottom)
	pagerRect := rct(outer.Left, outer.Bottom-statusH-pagerH, outer.Right, outer.Bottom-statusH)
	a.lastPagerRect = pagerRect
	content := rct(outer.Left, y, outer.Right, pagerRect.Top-px(8))
	a.lastContentRect = content

	if a.startupNotice != "" && content.Bottom-content.Top > px(110) {
		bannerH := px(52)
		banner := rct(content.Left, content.Top, content.Right, content.Top+bannerH)
		widget.Alert(f, f.ID(71), cmdDismissNotice, banner, "提示", a.startupNotice, widget.ToneWarning)
		content.Top += bannerH + px(8)
	}
	a.drawContent(f, content)

	a.syncPager()
	a.pager.Draw(f, f.ID(idPager), cmdPrevPage, cmdNextPage, pagerRect)
	a.drawStatusBar(f, statusRect)
	a.feedback.Draw(f)
}

func (a *app) tools() []widget.Tool {
	// Reuse the backing slice across frames.
	t := a.toolBuf[:0]
	exportDisabled := a.source == nil || a.exportBusy ||
		(!a.appliedQuery.IsEmpty() && (a.filter == nil || !a.filter.Done || a.filterScanning))
	exportStyle := widget.Style(0)
	if exportDisabled {
		exportStyle = widget.Disabled
	}
	cancelStyle := widget.Style(0)
	if !a.exportBusy || a.exportCanceling {
		cancelStyle = widget.Disabled
	}
	themeLabel := "深色主题"
	if a.settings.Theme == "dark" {
		themeLabel = "浅色主题"
	}
	t = append(t,
		widget.Tool{Command: cmdOpen, Label: "打开日志", Width: 88, Style: widget.Primary},
		widget.Tool{Command: cmdExportRaw, Label: "导出原文", Width: 86, Style: exportStyle},
		widget.Tool{Command: cmdExportCSV, Label: "导出 CSV", Width: 86, Style: exportStyle},
		widget.Tool{Command: cmdCancelExport, Label: "取消导出", Width: 86, Style: cancelStyle},
		widget.Tool{Command: cmdTheme, Label: themeLabel, Width: 92},
		widget.Tool{Command: cmdSettings, Label: "设置", Width: 64},
	)
	a.toolBuf = t
	return t
}

func (a *app) drawTools(f *host.Frame, r gfx.Rect) {
	a.toolbar.Draw(f, f.ID(idToolbar), r, cmdMore, a.tools())
}

func (a *app) drawSearchField(f *host.Frame, r gfx.Rect) {
	a.lastSearchRect = r
	_, _ = widget.TextField(f, f.ID(idSearch), &a.searchEdit, r)
	a.feedback.Tooltip(f, f.ID(201), r, "在完整文件中搜索全部行；Enter 应用搜索")
}

func (a *app) drawSearchCase(f *host.Frame, r gfx.Rect) {
	widget.CheckBox(f, f.ID(idCase), cmdToggleCase, r, "区分大小写", a.matchCase, false)
}

func (a *app) drawSearchLevel(f *host.Frame, r gfx.Rect) {
	widget.Select(f, f.ID(idLevel), cmdLevel, r, a.levelMenuItems(), a.levelLabel(), false)
}

func (a *app) drawSearchButtons(f *host.Frame, searchR, clearR gfx.Rect, primary bool) {
	style := widget.Style(0)
	if primary {
		style = widget.Primary
	}
	widget.Button(f, f.ID(idSearchBtn), cmdSearch, searchR, "搜索", style)
	widget.Button(f, f.ID(idClear), cmdClearFilter, clearR, "清空", widget.Style(0))
}

func (a *app) drawSearchControls(f *host.Frame, r gfx.Rect, includeSearchBtn bool) {
	boxes := widget.Layout(a.boxes, f, r, widget.Horizontal, 8,
		widget.Track{Min: 108},
		widget.Track{Min: 112},
		widget.Track{Min: 66},
		widget.Track{Min: 66})
	a.boxes = boxes
	a.drawSearchCase(f, boxes[0])
	a.drawSearchLevel(f, boxes[1])
	a.drawSearchButtons(f, boxes[2], boxes[3], includeSearchBtn)
}

func (a *app) drawStatusBar(f *host.Frame, r gfx.Rect) {
	state := "未打开文件"
	tone := widget.ToneNeutral
	detail := "只读 · 本地处理"
	switch {
	case a.source == nil && a.fileErr != "":
		state, tone, detail = "打开失败", widget.ToneDanger, a.fileErr
	case a.source == nil:
		state = "未打开文件"
	case a.pageErr != "":
		state, tone, detail = "读取失败", widget.ToneDanger, a.pageErr
	case a.fileChanged:
		state, tone, detail = "文件已变化", widget.ToneWarning, "请重试重新打开"
	case a.filterScanning:
		state, tone = "扫描中", widget.ToneWarning
		detail = fmt.Sprintf("已扫描 %d 行 · 匹配 %d 条 · 未扫描完", a.scanScanned, a.scanMatches)
	case !a.appliedQuery.IsEmpty() && a.filter != nil:
		state, tone = "筛选完成", widget.ToneAccent
		detail = fmt.Sprintf("已扫描 %d 行 · 匹配 %d 条", a.filter.ScannedLines, a.filter.Matches)
	case a.appliedQuery.IsEmpty():
		if a.indexDone {
			state, tone = "只读就绪", widget.ToneSuccess
			detail = fmt.Sprintf("共 %d 行 · 每页 %d 条", a.indexLines, a.pageSize)
		} else if a.indexLoading {
			state, tone = "索引中", widget.ToneAccent
			detail = fmt.Sprintf("已扫描 %d 行", a.indexLines)
		}
	}
	if a.exportBusy {
		detail = fmt.Sprintf("导出中：已扫描 %d 行，匹配 %d 条", a.exportProgress.ScannedLines, a.exportProgress.Matches)
		tone = widget.ToneAccent
	} else if a.exportMsg != "" {
		detail = a.exportMsg
		if a.exportDanger {
			tone = widget.ToneDanger
		}
	}
	items := []widget.StatusItem{
		{Text: state, Tone: tone, Dot: true},
		{Text: detail, Tone: widget.ToneNeutral},
	}
	if a.fileName != "" && a.source != nil {
		items = append(items, widget.StatusItem{Text: a.fileName, Tone: widget.ToneNeutral, Right: true})
	}
	widget.StatusBar(f, r, items)
}

func (a *app) drawContent(f *host.Frame, r gfx.Rect) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	if a.source == nil {
		if a.fileErr != "" {
			detail := a.fileErr
			if a.filePath != "" {
				detail += "。请重试，或选择其他日志文件。"
			}
			widget.EmptyState(f, f.ID(idContent), cmdRetry, r, "无法打开日志", detail, "重试")
		} else {
			widget.EmptyState(f, f.ID(idContent), cmdOpen, r, "尚未打开日志",
				"选择本地日志文件，只读打开并按需分页；不修改源文件，不上传任何内容。", "打开日志…")
		}
		return
	}
	if a.pageErr != "" || (a.fileChanged && !a.pageLoading) {
		title := "读取中断"
		detail := a.pageErr
		if a.fileChanged {
			title = "文件已发生变化"
			if detail == "" {
				detail = "文件在读取期间发生变化，请重试以刷新索引和结果。"
			}
		}
		if detail == "" {
			detail = "读取失败，请重试。"
		}
		widget.EmptyState(f, f.ID(idContent), cmdRetry, r, title, detail, "重试")
		return
	}
	if a.pageLoading || a.filterScanning || (a.appliedQuery.IsEmpty() && a.indexLoading && len(a.lines) == 0) {
		title := "正在读取…"
		detail := "按需读取当前页…"
		if a.filterScanning {
			title = "正在搜索整个文件…"
			detail = fmt.Sprintf("已扫描 %d 行，匹配 %d 条（尚未扫描完）", a.scanScanned, a.scanMatches)
		} else if a.appliedQuery.IsEmpty() && a.indexLoading {
			detail = fmt.Sprintf("当前页读取中；后台索引已扫描 %d 行", a.indexLines)
		}
		if len(a.lines) == 0 {
			widget.EmptyState(f, f.ID(idContent), 0, r, title, detail, "")
			bar := rct(r.Left+(r.Right-r.Left)/4, r.Top+(r.Bottom-r.Top)/2+f.Px(54), r.Right-(r.Right-r.Left)/4, r.Top+(r.Bottom-r.Top)/2+f.Px(60))
			if bar.Bottom > r.Bottom {
				bar = rct(r.Left, r.Bottom-f.Px(8), r.Right, r.Bottom-f.Px(4))
			}
			widget.Progress(f, bar, 0.35)
			return
		}
	}
	if !a.appliedQuery.IsEmpty() && a.filter != nil && a.filter.Matches == 0 {
		widget.EmptyState(f, f.ID(idContent), cmdClearFilter, r, "没有匹配的记录",
			fmt.Sprintf("已扫描 %d 行，当前关键词与等级条件下没有结果。", a.filter.ScannedLines), "清空条件")
		return
	}
	if a.appliedQuery.IsEmpty() && a.indexDone && a.indexLines == 0 {
		widget.EmptyState(f, f.ID(idContent), cmdOpen, r, "文件为空",
			"该文件没有可显示的记录（0 字节）。", "打开其他日志…")
		return
	}
	if len(a.lines) == 0 {
		if a.totalKnown && a.totalItems == 0 {
			widget.EmptyState(f, f.ID(idContent), cmdClearFilter, r, "没有可显示的记录", "当前条件下没有结果。", "清空条件")
		} else {
			widget.EmptyState(f, f.ID(idContent), cmdRetry, r, "没有可显示的记录", "请重试或重新打开文件。", "重试")
		}
		return
	}
	boxes := widget.Layout(a.boxes, f, r, widget.Horizontal, 10,
		widget.Track{Min: 250, Grow: 2},
		widget.Track{Min: 160, Grow: 1})
	a.boxes = boxes
	tableR, detailR := boxes[0], boxes[1]
	a.lastTableRect = tableR
	a.lastDetailRect = detailR
	// Table paints only visible rows; its hit registry holds only current visible cells.
	a.table.PaintCell = a.paintCellFn
	a.table.Draw(f, f.ID(idTable), cmdTable, tableR, logColumns, len(a.lines), lineRows{lines: a.lines, page: a.page})
	a.drawDetail(f, detailR)
}

func (a *app) paintCell(f *host.Frame, cell widget.TableCell) bool {
	if cell.Column != 2 {
		return false
	}
	var level logdata.Level
	found := false
	for i := range a.lines {
		if uint64(a.lines[i].Number) == cell.Row {
			level = a.lines[i].Level
			found = true
			break
		}
	}
	if !found {
		return false
	}
	color := f.Theme.Muted
	switch level {
	case logdata.LevelDebug:
		color = f.Theme.Muted
	case logdata.LevelInfo:
		color = f.Theme.AccentText
	case logdata.LevelWarn:
		color = f.Theme.Warning
	case logdata.LevelError, logdata.LevelFatal:
		color = f.Theme.Danger
	case logdata.LevelUnknown:
		color = f.Theme.Muted
	}
	r := cell.Rect
	r.Left += f.Px(6)
	r.Right -= f.Px(4)
	f.Text(r, gfx.FontBody, color, level.String(), gfx.AlignLeft)
	return true
}

func (a *app) prepareDetail(f *host.Frame, width int32) {
	px := f.Px
	empty := false
	meta := "点击表格中的行查看原文详情。"
	var warn1, warn2, body string
	if a.hasSelection {
		l := a.selectedLineData
		term := "文件尾"
		switch l.TermLen {
		case 2:
			term = "CRLF"
		case 1:
			term = "LF"
		}
		utf := "UTF-8"
		if !l.ValidUTF8 {
			utf = "含无效 UTF-8"
		}
		meta = fmt.Sprintf("行 %d · %s · 偏移 %d · %d 字节 · 换行 %s · %s", l.Number, l.Level.String(), l.Offset, l.ContentLen, term, utf)
		if l.Truncated {
			warn1 = "超长行：仅展示前 64 KiB 预览；搜索、CSV 与原文导出始终使用完整行，不会截断。"
		}
		if !l.ValidUTF8 {
			warn2 = "该行含无效 UTF-8 字节，预览中以 � 替代；原文导出保留原始字节。"
		}
		body = l.Text
		if body == "" {
			body = "（空行）"
			empty = true
		}
	}
	fontBody := f.Fonts.Font(gfx.FontBody)
	fontSub := f.Fonts.Font(gfx.FontSub)
	var metaH, w1H, w2H, bodyH int32
	if meta != "" {
		metaH = max(px(18), fontSub.WrappedHeight(f.DC, meta, width))
	}
	if warn1 != "" {
		w1H = max(px(18), fontSub.WrappedHeight(f.DC, warn1, width))
	}
	if warn2 != "" {
		w2H = max(px(18), fontSub.WrappedHeight(f.DC, warn2, width))
	}
	if body != "" {
		bodyH = max(px(20), fontBody.WrappedHeight(f.DC, body, width))
	}
	a.detailKey = a.selectedLine
	a.detailWidth = width
	a.detailDPI = f.DPI
	a.detailTextLen = len(a.selectedLineData.Text)
	a.detailMeta, a.detailWarn1, a.detailWarn2, a.detailBody = meta, warn1, warn2, body
	a.detailMetaH, a.detailWarn1H, a.detailWarn2H, a.detailBodyH = metaH, w1H, w2H, bodyH
	a.detailEmpty = empty
	a.detailValid = true
}

func (a *app) drawDetail(f *host.Frame, r gfx.Rect) {
	px, c := f.Px, f.Theme
	widget.Panel(f, r, px(6), c.Border, c.CardSurface)
	inner := insetRect(r, px(12))
	if inner.Right <= inner.Left || inner.Bottom <= inner.Top {
		return
	}
	title := rct(inner.Left, inner.Top, inner.Right, inner.Top+px(22))
	f.Text(title, gfx.FontPanelTitle, c.Text, "原文详情", gfx.AlignLeft)
	scrollRect := rct(inner.Left, title.Bottom+px(6), inner.Right, inner.Bottom)
	if scrollRect.Bottom <= scrollRect.Top {
		return
	}
	width := max(px(60), scrollRect.Right-scrollRect.Left-px(14))
	if !a.detailValid || a.detailKey != a.selectedLine || a.detailWidth != width ||
		a.detailDPI != f.DPI || a.detailTextLen != len(a.selectedLineData.Text) {
		a.prepareDetail(f, width)
	}
	gap := px(6)
	total := a.detailMetaH
	if a.detailWarn1 != "" {
		total += gap + a.detailWarn1H
	}
	if a.detailWarn2 != "" {
		total += gap + a.detailWarn2H
	}
	if a.detailBody != "" {
		total += gap + a.detailBodyH
	}
	total += px(4)
	a.detailScroll.Draw(f, f.ID(idDetailScroll), cmdDetailScroll, scrollRect, total, func(content, viewport gfx.Rect) {
		y := content.Top
		if a.detailMeta != "" {
			f.TextWrapped(rct(content.Left, y, content.Left+width, y+a.detailMetaH), gfx.FontSub, c.Muted, a.detailMeta)
			y += a.detailMetaH + gap
		}
		if a.detailWarn1 != "" {
			f.TextWrapped(rct(content.Left, y, content.Left+width, y+a.detailWarn1H), gfx.FontSub, c.Warning, a.detailWarn1)
			y += a.detailWarn1H + gap
		}
		if a.detailWarn2 != "" {
			f.TextWrapped(rct(content.Left, y, content.Left+width, y+a.detailWarn2H), gfx.FontSub, c.Warning, a.detailWarn2)
			y += a.detailWarn2H + gap
		}
		if a.detailBody != "" {
			ink := c.Text
			if a.detailEmpty {
				ink = c.Muted
			}
			f.TextWrapped(rct(content.Left, y, content.Left+width, y+a.detailBodyH), gfx.FontBody, ink, a.detailBody)
		}
	})
}

func (a *app) drawSettings(f *host.Frame, r gfx.Rect) {
	px, c := f.Px, f.Theme
	widget.Panel(f, r, px(8), c.Border, c.CardSurface)
	inner := insetRect(r, px(20))
	if inner.Right <= inner.Left || inner.Bottom <= inner.Top {
		return
	}
	y := inner.Top
	f.Text(rct(inner.Left, y, inner.Right, y+px(26)), gfx.FontModalTitle, c.Text, "设置", gfx.AlignLeft)
	y += px(30)
	f.TextWrapped(rct(inner.Left, y, inner.Right, y+px(40)), gfx.FontSub, c.Muted,
		"偏好保存在本机私有配置目录；不保存日志正文、搜索关键词或文件路径。")
	y += px(40)
	section := func(label string) {
		f.Text(rct(inner.Left, y, inner.Right, y+px(20)), gfx.FontBodyBold, c.Text, label, gfx.AlignLeft)
		y += px(24)
	}
	section("主题")
	themeRow := rct(inner.Left, y, inner.Right, y+px(30))
	boxes := widget.Layout(a.boxes, f, themeRow, widget.Horizontal, 12,
		widget.Track{Min: 120}, widget.Track{Min: 120})
	a.boxes = boxes
	widget.Radio(f, f.ID(301), cmdSettingsLight, boxes[0], "浅色", a.settingsDraft.Theme != "dark", false)
	widget.Radio(f, f.ID(302), cmdSettingsDark, boxes[1], "深色", a.settingsDraft.Theme == "dark", false)
	y += px(38)
	section("每页条数")
	pageRow := rct(inner.Left, y, inner.Right, y+px(30))
	boxes = widget.Layout(a.boxes, f, pageRow, widget.Horizontal, 8,
		widget.Track{Min: 76}, widget.Track{Min: 76}, widget.Track{Min: 76}, widget.Track{Min: 76})
	a.boxes = boxes
	for i, opt := range []struct {
		size int
		cmd  host.CommandID
	}{{50, cmdSettingsPage50}, {100, cmdSettingsPage100}, {200, cmdSettingsPage200}, {500, cmdSettingsPage500}} {
		widget.Radio(f, f.ID(310+uint64(i)), opt.cmd, boxes[i], fmt.Sprintf("%d 条", opt.size), a.settingsDraft.PageSize == opt.size, false)
	}
	y += px(38)
	section("默认搜索选项")
	widget.CheckBox(f, f.ID(320), cmdSettingsCase, rct(inner.Left, y, inner.Right, y+px(30)), "区分大小写", a.settingsDraft.MatchCase, false)
	y += px(42)
	if a.settingsError != "" {
		h := px(44)
		widget.Alert(f, f.ID(330), 0, rct(inner.Left, y, inner.Right, y+h), "保存失败", a.settingsError, widget.ToneDanger)
		y += h + px(8)
	}
	f.Text(rct(inner.Left, y, inner.Right, y+px(20)), gfx.FontSub, c.Muted,
		fmt.Sprintf("当前生效：%s · 每页 %d 条", themeName(a.settings.Theme), a.settings.PageSize), gfx.AlignLeft)
	// Bottom action row; keep it anchored inside the panel.
	btnH := px(34)
	btnY := inner.Bottom - btnH
	if btnY < y+px(28) {
		btnY = y + px(28)
	}
	btnRow := rct(inner.Left, btnY, inner.Right, btnY+btnH)
	boxes = widget.Layout(a.boxes, f, btnRow, widget.Horizontal, 8,
		widget.Track{Min: 100}, widget.Track{Grow: 1}, widget.Track{Min: 80}, widget.Track{Min: 116})
	a.boxes = boxes
	widget.Button(f, f.ID(340), cmdSettingsDefaults, boxes[0], "恢复默认", widget.Style(0))
	widget.Button(f, f.ID(341), cmdSettingsClose, boxes[2], "关闭", widget.Style(0))
	widget.Button(f, f.ID(342), cmdSettingsApply, boxes[3], "应用并保存", widget.Primary)
}

func themeName(theme string) string {
	if theme == "dark" {
		return "深色"
	}
	return "浅色"
}
