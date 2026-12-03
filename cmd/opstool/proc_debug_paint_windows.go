package main

// proc_debug_paint_windows.go · 过程调试弹窗绘制与命中交互。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

// paintProcDebug 把过程调试弹窗绘制到卡片 DC。
func (d *nativeWindow) paintProcDebug(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	m := &d.modal
	st := m.proc
	if st == nil {
		return
	}
	l := d.procLayout()
	d.procComputeLayout(l)

	// Header：主标题独占左侧，环境胶囊紧随其后（留 10px 间距），策略胶囊右对齐。
	// 三者按实测宽度水平排布，严禁同坐标重叠。
	titleRect := box(px(24), px(16), px(140), px(30))
	p.textLeft(dc, titleRect, p.panelTitle, pal.Text, "执行存储过程")
	titleRight := titleRect.Left + textWidth(dc, p.panelTitle, "执行存储过程")

	env := st.connName
	if st.database != "" || st.schema != "" {
		env += " · " + st.database
		if st.schema != "" {
			env += "/" + st.schema
		}
	}
	if env != "" {
		envW := min(textWidth(dc, p.status, env)+px(20), r.Right-px(200)-px(10)-titleRight)
		if envW > px(60) {
			d.paintProcPill(dc, box(titleRight+px(10), px(20), envW, px(24)), env, pal.Text2, pal)
		}
	}
	policyLabel := ""
	policyInk := pal.Accent
	switch st.policy {
	case PolicyLockedReadOnly:
		policyLabel, policyInk = "只读锁定", pal.RedHard
	case PolicyDefaultReadOnly:
		policyLabel, policyInk = "默认只读", pal.Accent
	}
	if policyLabel != "" {
		d.paintProcPill(dc, box(r.Right-px(80)-px(120), px(20), px(120), px(24)), policyLabel, policyInk, pal)
	}
	drawCrispHLine(p, dc, px(20), l.headerH, r.Right-px(20), pal.Border)

	// Body 视口裁剪。
	saved := clipToRect(dc, l.bodyRect)

	// 搜索框（绘制，输入由 key 事件维护）。
	d.paintProcField(dc, l.search, st.filter, "搜索存储过程…")
	total := len(st.filtered)
	badge := fmt.Sprintf("%d 个", total)
	if st.loading {
		badge = "加载中…"
	}
	p.textRight(dc, box(l.search.Right-px(90), l.search.Top, px(84), l.search.Bottom-l.search.Top), p.status, pal.Text3, badge)
	// 刷新按钮。
	d.paintProcOutline(dc, l.refresh, "刷新", pal)

	// 过程选择下拉（当前选中项）。
	cur, haveCur := d.procDebugCurrent(st)
	selText := "选择存储过程"
	if haveCur {
		selText = cur.Display()
	}
	d.paintProcSelector(dc, l.list, selText, pal)
	// 展开列表（内嵌虚拟下拉）。
	if st.listOpen {
		d.paintProcList(dc, l, pal, px)
	}

	// 参数区。
	rowH := px(36)
	if st.params == nil && !st.loading {
		p.textLeft(dc, box(px(24), l.list.Bottom+px(12), r.Right-px(48), px(24)), p.body, pal.Text3, "该存储过程无需输入参数，可直接执行")
	} else {
		for i, param := range st.params {
			rowY := l.paramRows[i]
			// 参数名。
			p.textLeft(dc, box(px(24), rowY, px(140), px(28)), p.body, pal.Text, param.Name)
			// 方向胶囊。
			d.paintProcDirPill(dc, box(px(24)+px(140)-px(46), rowY+px(3), px(44), px(22)), param.Direction, pal)
			// 类型。
			p.textLeft(dc, box(px(24)+px(96), rowY, px(60), px(28)), p.tableMono, pal.Text3, shortenProcType(param.DataType))
			// 值输入框背景（EDIT 覆盖其上；纯 OUT 置灰）。
			if procParamIsOutput(param) {
				fld := box(px(24)+px(150), rowY-px(2), r.Right-px(24+150+24+70), px(28))
				aaFillRoundRect(dc, p, fld, px(6), pal.Surface2)
				p.textLeft(dc, inset(fld, px(8), 0), p.table, pal.Text3, "输出参数自动接收")
			} else {
				fld := box(px(24)+px(150), rowY-px(2), r.Right-px(24+150+24+70), px(28))
				d.paintProcEditFrame(dc, fld, pal)
			}
			// NULL 复选框。
			if nb, ok := l.nullBoxes[param.Name]; ok {
				checked := st.nulls[param.Name]
				d.paintProcCheckbox(dc, nb, checked, pal)
				p.textLeft(dc, box(nb.Right+px(4), rowY, px(30), px(28)), p.status, pal.Text2, "NULL")
			}
		}
	}

	// 预览区标题 + 只读多行。
	paramsBottom := l.list.Bottom + px(12)
	if st.params != nil {
		paramsBottom = l.paramRows[len(l.paramRows)-1] + rowH
	}
	previewTop := paramsBottom + px(10)
	p.textLeft(dc, box(px(24), previewTop, px(200), px(20)), p.status, pal.Text3, "SQL 预览")
	previewBox := box(px(24), previewTop+px(22), r.Right-px(48), px(120))
	aaFillRoundRect(dc, p, previewBox, px(6), pal.Bg)
	aaStrokeRoundRect(dc, p, previewBox, px(6), pal.Border, 1)
	d.paintProcPreviewText(dc, previewBox, st, pal)

	restoreClip(dc, saved)

	// Footer。
	footerTop := m.height - l.footerH
	// 只读横幅。
	if st.policy == PolicyLockedReadOnly {
		banner := box(px(24), footerTop-px(30), r.Right-px(48), px(24))
		aaFillRoundRect(dc, p, banner, px(6), blendColor(pal.Surface, pal.RedHard, 0.12))
		p.textLeft(dc, inset(banner, px(8), 0), p.status, pal.RedHard, "当前连接被强制锁定只读，已禁用立即执行")
	} else if st.policy == PolicyDefaultReadOnly {
		banner := box(px(24), footerTop-px(30), r.Right-px(48), px(24))
		aaFillRoundRect(dc, p, banner, px(6), blendColor(pal.Surface, pal.Accent, 0.10))
		p.textLeft(dc, inset(banner, px(8), 0), p.status, pal.Accent, "默认只读保护已开启，请解锁当前标签或点击「打开到新标签」")
	}
	drawCrispHLine(p, dc, 0, footerTop, r.Right, pal.Border)
	btnY := footerTop + (l.footerH-px(32))/2
	// 统一规范：左侧「复制 SQL」；右侧依次 描边「取消」→ 描边「打开到新标签」→ 实心「立即执行」（最右）。
	l.btnCopy = box(px(24), btnY, px(88), px(32))
	l.btnExec = box(r.Right-px(24)-px(96), btnY, px(96), px(32))
	l.btnNewTab = box(l.btnExec.Left-px(8)-px(104), btnY, px(104), px(32))
	l.btnCancel = box(l.btnNewTab.Left-px(8)-px(88), btnY, px(88), px(32))
	d.paintProcOutline(dc, l.btnCopy, "复制 SQL", pal)
	d.paintProcOutline(dc, l.btnCancel, "取消", pal)
	d.paintProcOutline(dc, l.btnNewTab, "打开到新标签", pal)
	execEnabled := st.policy == PolicyWritable
	if execEnabled {
		aaFillRoundRect(dc, p, l.btnExec, px(7), pal.Accent)
		p.textCenter(dc, l.btnExec, p.bodyStrong, rgb(0xFF, 0xFF, 0xFF), "立即执行")
	} else {
		aaFillRoundRect(dc, p, l.btnExec, px(7), pal.Surface3)
		p.textCenter(dc, l.btnExec, p.bodyStrong, pal.Disabled, "立即执行")
	}
	if st.status != "" {
		p.textLeft(dc, box(px(24), btnY-px(20), r.Right-px(48), px(18)), p.status, pal.Text3, st.status)
	}

	// 滚动条。
	if l.listScroll.Visible {
		l.listScroll.Draw(p, dc, pal.Surface2, d.app.theme.dark)
	}
}

func (d *nativeWindow) paintProcPill(dc uintptr, r wapi.RECT, label string, ink uint32, pal wsPalette) {
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, r, px(12), blendColor(pal.Surface, ink, 0.14))
	p.textCenter(dc, r, p.status, ink, label)
}

func (d *nativeWindow) paintProcField(dc uintptr, r wapi.RECT, text, placeholder string) {
	p, pal, px := d.painter, d.ws(), d.px
	aaFillRoundRect(dc, p, r, px(6), pal.Surface2)
	aaStrokeRoundRect(dc, p, r, px(6), pal.Border, 1)
	shown := text
	ink := pal.Text
	if shown == "" {
		shown, ink = placeholder, pal.Text3
	}
	p.textLeft(dc, inset(r, px(10), 0), p.body, ink, shown)
}

func (d *nativeWindow) paintProcSelector(dc uintptr, r wapi.RECT, text string, pal wsPalette) {
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, r, px(6), pal.Surface2)
	aaStrokeRoundRect(dc, p, r, px(6), pal.BorderStrong, 1)
	p.textLeft(dc, box(r.Left+px(10), r.Top, r.Right-r.Left-px(30), r.Bottom-r.Top), p.body, pal.Text, text)
	aaLine(dc, r.Right-px(16), r.Top+(r.Bottom-r.Top)/2-px(2), r.Right-px(12), r.Top+(r.Bottom-r.Top)/2+px(2), pal.Text3, 1.2)
	aaLine(dc, r.Right-px(12), r.Top+(r.Bottom-r.Top)/2+px(2), r.Right-px(8), r.Top+(r.Bottom-r.Top)/2-px(2), pal.Text3, 1.2)
}

// paintProcList 绘制虚拟滚动列表（最多显示 8 项）。
func (d *nativeWindow) paintProcList(dc uintptr, l *procHitLayout, pal wsPalette, px func(int32) int32) {
	st := d.modal.proc
	p := d.painter
	itemH := px(29)
	const n = 8
	visible := min(n, len(st.filtered))
	if visible == 0 {
		return
	}
	boxRect := box(l.list.Left, l.list.Bottom, l.list.Right-l.list.Left, int32(visible)*itemH+px(8))
	aaFillRoundRect(dc, p, boxRect, px(6), pal.Surface)
	aaStrokeRoundRect(dc, p, boxRect, px(6), pal.BorderStrong, 1)
	l.items = l.items[:0]
	l.itemIdx = l.itemIdx[:0]
	for i := 0; i < visible; i++ {
		idx := st.listSel - visible/2 + i
		if idx < 0 {
			idx += len(st.filtered)
		}
		idx %= len(st.filtered)
		ir := box(boxRect.Left+px(4), boxRect.Top+px(4)+int32(i)*itemH, boxRect.Right-boxRect.Left-px(8), itemH)
		if idx == st.listSel {
			aaFillRoundRect(dc, p, ir, px(4), pal.AccentSoft)
		}
		name := st.procs[st.filtered[idx]].Display()
		p.textLeft(dc, inset(ir, px(8), 0), p.body, pal.Text, name)
		l.items = append(l.items, ir)
		l.itemIdx = append(l.itemIdx, idx)
	}
}

func (d *nativeWindow) paintProcDirPill(dc uintptr, r wapi.RECT, dir browse.ProcParamDirection, pal wsPalette) {
	p, px := d.painter, d.px
	label := string(dir)
	ink := pal.Accent
	if strings.EqualFold(label, "OUT") {
		ink = pal.Green
	} else if strings.EqualFold(label, "INOUT") {
		ink = pal.RedHard
	}
	aaFillRoundRect(dc, p, r, px(10), blendColor(pal.Surface, ink, 0.14))
	p.textCenter(dc, r, p.status, ink, label)
}

func (d *nativeWindow) paintProcEditFrame(dc uintptr, r wapi.RECT, pal wsPalette) {
	// 统一 FlatRoundedEdit 外壳（底 + 1px 常态边框），与原生 EDIT 内缩对齐。
	d.paintModalFieldShell(dc, r, false, d.px)
}

func (d *nativeWindow) paintProcCheckbox(dc uintptr, r wapi.RECT, checked bool, pal wsPalette) {
	p, px := d.painter, d.px
	aaStrokeRoundRect(dc, p, r, px(3), pal.BorderStrong, 1)
	if checked {
		aaFillRoundRect(dc, p, box(r.Left+px(3), r.Top+px(3), r.Right-r.Left-px(6), r.Bottom-r.Top-px(6)), px(2), pal.Accent)
	}
}

func (d *nativeWindow) paintProcOutline(dc uintptr, r wapi.RECT, label string, pal wsPalette) {
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, r, px(7), pal.Surface)
	aaStrokeRoundRect(dc, p, r, px(7), pal.BorderStrong, 1)
	p.textCenter(dc, r, p.bodyStrong, pal.Text2, label)
}

// paintProcPreviewText 绘制多行只读 SQL 预览（简单按行）。
func (d *nativeWindow) paintProcPreviewText(dc uintptr, boxR wapi.RECT, st *procDebugState, pal wsPalette) {
	p, px := d.painter, d.px
	if st.previewErr != "" {
		p.textLeft(dc, inset(boxR, px(8), px(6)), p.table, pal.RedHard, st.previewErr)
		return
	}
	lines := strings.Split(st.preview, "\n")
	maxLines := int((boxR.Bottom - boxR.Top) / px(16))
	for i, line := range lines {
		if i >= maxLines {
			break
		}
		p.textLeft(dc, box(boxR.Left+px(8), boxR.Top+px(6)+int32(i)*px(16), boxR.Right-boxR.Left-px(16), px(15)),
			p.code, pal.Text, line)
	}
}

func shortenProcType(t string) string {
	t = strings.TrimSpace(t)
	up := strings.ToUpper(t)
	switch {
	case strings.HasPrefix(up, "NVARCHAR"), strings.HasPrefix(up, "VARCHAR"), strings.HasPrefix(up, "CHAR"):
		return t
	}
	return t
}
