package main

// safe_update_paint_windows.go · 安全编辑弹窗的绘制与命中交互。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/sqlident"
)

func (d *nativeWindow) paintSafeUpdate(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	m := &d.modal
	st := m.safeUpdate
	if st == nil {
		return
	}
	l := d.safeLayoutOf()
	d.safeComputeLayout(l)

	// Header。
	p.textLeft(dc, box(px(24), px(16), r.Right-px(220), px(30)), p.panelTitle, pal.Text, "安全编辑数据 (UPDATE)")
	env := fmt.Sprintf("%s · %s/%s.%s (%s)", st.connName, st.database, st.schema, st.table, st.dialect)
	p.textLeft(dc, box(px(24), px(42), r.Right-px(60), px(18)), p.status, pal.Text3, env)
	drawCrispHLine(p, dc, px(20), l.headerH, r.Right-px(20), pal.Border)

	saved := clipToRect(dc, l.bodyRect)

	// 只读策略横幅。
	if st.safePolicyBlocked() {
		banner := box(px(24), l.bodyRect.Top+px(6), m.width-px(48), px(26))
		ink := pal.Accent
		msg := "默认只读保护已开启，需 Ctrl+Shift+W 解锁或「生成事务 SQL 到新标签」"
		if st.policy == PolicyLockedReadOnly {
			ink = pal.RedHard
			msg = "当前连接被强制锁定只读，仅可「生成事务 SQL 到新标签」"
		}
		aaFillRoundRect(dc, p, banner, px(6), blendColor(pal.Surface, ink, 0.12))
		p.textLeft(dc, inset(banner, px(8), 0), p.status, ink, msg)
	}

	// SET 行。
	for i := range st.sets {
		rowY := l.setRows[i].Top
		p.textLeft(dc, box(px(24), rowY+px(6), px(40), px(24)), p.body, pal.Text3, "SET")
		// 列名下拉框。
		colR := l.setColRects[i]
		aaFillRoundRect(dc, p, colR, px(6), pal.Surface2)
		aaStrokeRoundRect(dc, p, colR, px(6), pal.BorderStrong, 1)
		colName := st.sets[i].Column
		if colName == "" {
			colName = "选择列"
		}
		if idx := d.safeColumnIndex(st, st.sets[i].Column); idx >= 0 {
			colName = st.columns[idx].Name + " · " + st.columns[idx].TypeName
		}
		p.textLeft(dc, inset(colR, px(8), 0), p.body, pal.Text, colName)
		// NULL 复选框。
		nb := l.setNullBoxes[i]
		d.paintProcCheckbox(dc, nb, st.sets[i].Null, pal)
		p.textLeft(dc, box(nb.Right+px(4), rowY+px(4), px(44), px(20)), p.status, pal.Text2, "NULL")
		// 删除按钮。
		delR := l.setDelBtns[i]
		p.textCenter(dc, delR, p.bodyStrong, pal.RedHard, "×")
	}
	// + 添加字段。
	aaStrokeRoundRect(dc, p, l.addField, px(6), pal.BorderStrong, 1)
	p.textCenter(dc, l.addField, p.body, pal.Accent, "+ 添加字段")

	// WHERE 永久必填。
	p.textLeft(dc, box(px(24), l.whereRect.Top-px(2), px(300), px(18)), p.status, pal.Text3, "筛选条件 (WHERE · 强制必填)")
	aaFillRoundRect(dc, p, l.whereRect, px(6), pal.Surface)
	aaStrokeRoundRect(dc, p, l.whereRect, px(6), pal.BorderStrong, 1)

	// 预检按钮 + 状态。
	d.paintProcOutline(dc, l.precheckBtn, "预检影响行数", pal)
	if st.precheckBusy {
		p.textLeft(dc, box(l.precheckBtn.Right+px(12), l.precheckBtn.Top+px(6), px(300), px(20)), p.status, pal.Text3, "正在预检…")
	} else if st.prechecked {
		ink := pal.Green
		txt := fmt.Sprintf("预检通过 · 预计精确影响 %d 行", st.precheckCount)
		if st.precheckBlocked {
			ink, txt = pal.RedHard, "未命中任何记录，直接执行已禁用"
		} else if st.precheckHighRisk {
			ink = pal.RedHard
			txt = fmt.Sprintf("高风险：预计影响 %d 行", st.precheckCount)
		}
		p.textLeft(dc, box(l.precheckBtn.Right+px(12), l.precheckBtn.Top+px(6), px(420), px(20)), p.status, ink, txt)
	}
	if st.previewErr != "" {
		p.textLeft(dc, box(px(24), l.precheckBtn.Bottom+px(8), r.Right-px(48), px(18)), p.status, pal.RedHard, st.previewErr)
	} else if strings.Contains(st.status, "失败") || strings.Contains(st.status, "永真") {
		p.textLeft(dc, box(px(24), l.precheckBtn.Bottom+px(8), r.Right-px(48), px(18)), p.status, pal.RedHard, st.status)
	}

	restoreClip(dc, saved)

	// Footer。
	footerTop := m.height - l.footerH
	drawCrispHLine(p, dc, 0, footerTop, r.Right, pal.Border)
	btnY := footerTop + (l.footerH-px(32))/2
	l.btnCancel = box(r.Right-px(24)-px(84), btnY, px(84), px(32))
	l.btnNewTab = box(l.btnCancel.Left-px(8)-px(140), btnY, px(140), px(32))
	l.btnExec = box(l.btnNewTab.Left-px(8)-px(96), btnY, px(96), px(32))
	d.paintProcOutline(dc, l.btnCancel, "取消", pal)
	d.paintProcOutline(dc, l.btnNewTab, "生成事务 SQL 到新标签", pal)
	if d.safeCanExec() && !st.busy {
		aaFillRoundRect(dc, p, l.btnExec, px(7), pal.Accent)
		p.textCenter(dc, l.btnExec, p.bodyStrong, rgb(0xFF, 0xFF, 0xFF), "直接执行")
	} else {
		aaFillRoundRect(dc, p, l.btnExec, px(7), pal.Surface3)
		label := "直接执行"
		if st.busy {
			label = "执行中…"
		}
		p.textCenter(dc, l.btnExec, p.bodyStrong, pal.Disabled, label)
	}
	if d.modal.safeBodyScroll.Visible {
		d.modal.safeBodyScroll.Draw(p, dc, pal.Surface2, d.app.theme.dark)
	}
}

func (d *nativeWindow) safeColumnIndex(st *safeUpdateState, name string) int {
	if name == "" {
		return -1
	}
	for i := range st.columns {
		if strings.EqualFold(st.columns[i].Name, name) {
			return i
		}
	}
	return -1
}

// safeModalClick 处理安全编辑弹窗点击。
func (d *nativeWindow) safeModalClick(x, y int32) bool {
	l := d.safeLayoutOf()
	d.safeCommitEdits()
	st := d.modal.safeUpdate
	if st == nil {
		return false
	}
	// 增删 SET 行。
	if inside(l.addField, x, y) {
		st.sets = append(st.sets, safeSetRow{})
		d.safeRebuildEdits()
		invalidatePopup(d.modal.hwnd, nil)
		return true
	}
	for i := range st.sets {
		if i < len(l.setDelBtns) && inside(l.setDelBtns[i], x, y) {
			if len(st.sets) <= 1 {
				d.setToast("至少保留一个 SET 字段")
				return true
			}
			st.sets = append(st.sets[:i], st.sets[i+1:]...)
			d.safeRebuildEdits()
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
		if i < len(l.setNullBoxes) && inside(l.setNullBoxes[i], x, y) {
			st.sets[i].Null = !st.sets[i].Null
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
		if i < len(l.setColRects) && inside(l.setColRects[i], x, y) {
			// 轮换到下一列（简单选择；禁止重复列在 set 时校验）。
			d.safeCycleSetColumn(i)
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
	}
	// 预检。
	if inside(l.precheckBtn, x, y) {
		d.safeRunPrecheck()
		return true
	}
	// Footer。
	switch {
	case inside(l.btnExec, x, y):
		d.safeRunExecute()
		return true
	case inside(l.btnNewTab, x, y):
		d.safeOpenNewTab()
		return true
	case inside(l.btnCancel, x, y):
		d.closeModal()
		return true
	}
	return false
}

// safeCycleSetColumn 轮换 SET 行的列（跳过已被其他行使用的列）。
func (d *nativeWindow) safeCycleSetColumn(row int) {
	st := d.modal.safeUpdate
	if st == nil || len(st.columns) == 0 || row >= len(st.sets) {
		return
	}
	used := map[string]bool{}
	for i, sr := range st.sets {
		if i != row && sr.Column != "" {
			used[strings.ToLower(sr.Column)] = true
		}
	}
	cur := -1
	for i := range st.columns {
		if strings.EqualFold(st.columns[i].Name, st.sets[row].Column) {
			cur = i
			break
		}
	}
	for step := 1; step <= len(st.columns); step++ {
		next := (cur + step) % len(st.columns)
		if !used[strings.ToLower(st.columns[next].Name)] {
			st.sets[row].Column = st.columns[next].Name
			d.safeRefreshPreview()
			return
		}
	}
	// 全部占用：停留。
}

// safeApplyColumns 供测试/预填：列就绪后设置首行。
func safeValidatePreview(st *safeUpdateState) error {
	spec := sqlident.SafeUpdateSpec{Dialect: st.dialect, Schema: st.schema, Table: st.table, Where: st.where}
	for _, sr := range st.sets {
		if strings.TrimSpace(sr.Column) == "" {
			continue
		}
		spec.Sets = append(spec.Sets, sqlident.SafeUpdateSet{Column: sr.Column, Value: sr.Value, Null: sr.Null})
	}
	_, err := sqlident.BuildSafeUpdateSQL(spec)
	return err
}
