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

	d.paintModalFieldShell(dc, l.search, m.editFocused, px)
	chevronY := (l.search.Top + l.search.Bottom) / 2
	chevronX := l.search.Right - px(15)
	aaLine(dc, chevronX-px(4), chevronY-px(2), chevronX, chevronY+px(2), pal.Text3, 1.2)
	aaLine(dc, chevronX, chevronY+px(2), chevronX+px(4), chevronY-px(2), pal.Text3, 1.2)
	badge := fmt.Sprintf("%d 个匹配", len(st.filtered))
	switch {
	case st.listLoading:
		badge = "加载中…"
	case st.listErr != "":
		badge = "加载失败"
	}
	p.textRight(dc, l.matchCount, p.status, pal.Text3, badge)
	d.paintProcOutline(dc, l.refresh, "刷新", pal)

	if st.listOpen {
		d.paintProcList(dc, l, pal)
	} else {
		cur, selected := d.procDebugCurrent(st)
		if selected {
			p.textLeft(dc, l.selection, p.bodyStrong, pal.Text, "已选  "+procQualifiedLabel(cur))
		} else {
			message := "点击搜索框查看存储过程"
			if st.listErr != "" {
				message = st.listErr
			}
			p.textLeft(dc, l.selection, p.body, pal.Text3, message)
		}
		if selected || len(st.params) > 0 {
			d.paintProcParams(dc, l, pal)
		}
	}

	footerTop := m.height - l.footerH
	if st.execErr != "" {
		aaFillRoundRect(dc, p, l.banner, px(6), blendColor(pal.Surface, pal.RedHard, 0.12))
		p.textLeft(dc, inset(l.banner, px(8), 0), p.status, pal.RedHard, st.execErr)
	} else if st.policy == PolicyLockedReadOnly {
		aaFillRoundRect(dc, p, l.banner, px(6), blendColor(pal.Surface, pal.RedHard, 0.12))
		p.textLeft(dc, inset(l.banner, px(8), 0), p.status, pal.RedHard, "当前连接被强制锁定只读，已禁用立即执行")
	} else if st.policy == PolicyDefaultReadOnly {
		aaFillRoundRect(dc, p, l.banner, px(6), blendColor(pal.Surface, pal.Accent, 0.10))
		p.textLeft(dc, inset(l.banner, px(8), 0), p.status, pal.Accent, "默认只读保护已开启，请解锁当前标签或点击「打开到新标签」")
	}
	drawCrispHLine(p, dc, 0, footerTop, r.Right, pal.Border)
	btnY := footerTop + (l.footerH-px(32))/2
	// 统一规范：左侧「复制 SQL」；右侧依次 描边「取消」→ 描边「打开到新标签」→ 实心「立即执行」（最右）。
	l.btnCopy = box(px(24), btnY, px(88), px(32))
	l.btnExec = box(r.Right-px(24)-px(96), btnY, px(96), px(32))
	l.btnNewTab = box(l.btnExec.Left-px(8)-px(104), btnY, px(104), px(32))
	l.btnCancel = box(l.btnNewTab.Left-px(8)-px(88), btnY, px(88), px(32))
	hasPreview := !st.listOpen && st.preview != ""
	if hasPreview {
		d.paintProcOutline(dc, l.btnCopy, "复制 SQL", pal)
		d.paintProcOutline(dc, l.btnNewTab, "打开到新标签", pal)
	} else {
		p.textCenter(dc, l.btnCopy, p.bodyStrong, pal.Disabled, "复制 SQL")
		p.textCenter(dc, l.btnNewTab, p.bodyStrong, pal.Disabled, "打开到新标签")
	}
	d.paintProcOutline(dc, l.btnCancel, "取消", pal)
	if st.policy == PolicyWritable && hasPreview {
		aaFillRoundRect(dc, p, l.btnExec, px(7), pal.Accent)
		p.textCenter(dc, l.btnExec, p.bodyStrong, themeWhite, "立即执行")
	} else {
		aaFillRoundRect(dc, p, l.btnExec, px(7), pal.Surface3)
		p.textCenter(dc, l.btnExec, p.bodyStrong, pal.Disabled, "立即执行")
	}
	if st.status != "" {
		p.textLeft(dc, box(px(24), btnY-px(20), r.Right-px(48), px(18)), p.status, pal.Text3, st.status)
	}

}

func (d *nativeWindow) paintProcPill(dc uintptr, r wapi.RECT, label string, ink uint32, pal wsPalette) {
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, r, px(12), blendColor(pal.Surface, ink, 0.14))
	p.textCenter(dc, r, p.status, ink, label)
}

func procQualifiedLabel(proc browse.ProcSummary) string {
	if proc.Schema != "" {
		return proc.Schema + "." + proc.Display()
	}
	return proc.Display()
}

// paintProcList 在搜索框下方展示结果，取代参数区。
func (d *nativeWindow) paintProcList(dc uintptr, l *procHitLayout, pal wsPalette) {
	st, p, px := d.modal.proc, d.painter, d.px
	if len(l.items) == 0 {
		message := "没有匹配的存储过程"
		switch {
		case st.listLoading:
			message = "正在加载存储过程…"
		case st.listErr != "":
			message = st.listErr
		case st.filter == "":
			message = "当前范围没有存储过程"
		}
		p.textLeft(dc, l.selection, p.body, pal.Text3, message)
		return
	}
	frame := l.selection
	frame.Bottom = l.items[len(l.items)-1].Bottom + px(4)
	aaFillRoundRect(dc, p, frame, px(6), pal.Surface)
	aaStrokeRoundRect(dc, p, frame, px(6), pal.BorderStrong, 1)
	for i, rect := range l.items {
		index := st.listStart + i
		if index == st.listSel {
			aaFillRoundRect(dc, p, rect, px(4), pal.AccentSoft)
		}
		proc := st.procs[st.filtered[index]]
		p.textLeft(dc, inset(rect, px(8), 0), p.body, pal.Text, procQualifiedLabel(proc))
	}
}

func (d *nativeWindow) paintProcParams(dc uintptr, l *procHitLayout, pal wsPalette) {
	st, p, px := d.modal.proc, d.painter, d.px
	saved := clipToRect(dc, l.fields)
	if len(l.rows) == 0 {
		message, ink := "该存储过程没有参数", pal.Text3
		if st.paramsErr != "" {
			message, ink = st.paramsErr, pal.RedHard
		} else if !st.paramsReady {
			message = "正在读取参数…"
		}
		right := l.selection.Right
		if st.paramsErr != "" {
			right = l.retry.Left - px(8)
			d.paintProcOutline(dc, l.retry, "重试", pal)
		}
		p.textLeft(dc, box(l.selection.Left, l.fields.Top-l.scrollY, right-l.selection.Left, px(28)), p.body, ink, message)
	}
	for i, row := range l.rows {
		param := st.params[i]
		p.textLeft(dc, row.name, p.body, pal.Text, param.Name)
		d.paintProcDirPill(dc, row.direction, param.Direction, pal)
		p.textLeft(dc, row.dataType, p.tableMono, pal.Text3, strings.TrimSpace(param.DataType))
		if procParamIsOutput(param) {
			aaFillRoundRect(dc, p, row.value, px(6), pal.Surface2)
			p.textLeft(dc, inset(row.value, px(8), 0), p.table, pal.Text3, "输出参数自动接收")
		} else {
			d.paintModalFieldShell(dc, row.value, false, px)
			d.paintProcCheckbox(dc, row.nullBox, st.nulls[param.Name], pal)
			p.textLeft(dc, box(row.nullBox.Right+px(4), row.value.Top, px(38), row.value.Bottom-row.value.Top), p.status, pal.Text2, "NULL")
		}
	}
	if st.paramsReady {
		p.textLeft(dc, l.previewTitle, p.status, pal.Text3, "SQL 预览")
		aaFillRoundRect(dc, p, l.preview, px(6), pal.Bg)
		aaStrokeRoundRect(dc, p, l.preview, px(6), pal.Border, 1)
		d.paintProcPreviewText(dc, l.preview, st, pal)
	}
	if l.paramScroll.Visible {
		l.paramScroll.Draw(p, dc, pal.Surface2, d.app.theme.dark)
	}
	restoreClip(dc, saved)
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
