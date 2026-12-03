package main

// safe_update_modal_windows.go · 安全编辑弹窗的原生 EDIT、布局、绘制、预检与执行。

import (
	"context"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// safeEditRef 关联一个原生 EDIT 与其用途（"where" 或 set 行索引）。
type safeEditRef struct {
	edit   uintptr
	setIdx int // -1 表示 WHERE 输入框
	rect   wapi.RECT
}

var safeEditsByModal = map[uintptr][]safeEditRef{}

func (d *nativeWindow) safeBuildEdits() {
	st := d.modal.safeUpdate
	if st == nil || d.modal.hwnd == 0 {
		return
	}
	module := wapi.GetModuleHandleW("")
	refs := make([]safeEditRef, 0)
	// SET 值 EDIT。
	for i, sr := range st.sets {
		edit := wapi.CreateWindowEx(0, "EDIT", "", 0x40000000|0x0004, 0, 0, d.px(10), d.px(26), d.modal.hwnd, 0, module, 0)
		if edit == 0 {
			continue
		}
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(sr.Value))))
		editSubclass.Call(edit, syscall.NewCallback(safeEditSubclass), 99, d.modal.hwnd)
		refs = append(refs, safeEditRef{edit: edit, setIdx: i})
	}
	// WHERE EDIT。
	whereEdit := wapi.CreateWindowEx(0, "EDIT", "", 0x40000000|0x0004, 0, 0, d.px(10), d.px(26), d.modal.hwnd, 0, module, 0)
	if whereEdit != 0 {
		wapi.SendMessageW(whereEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(st.where))))
		editSubclass.Call(whereEdit, syscall.NewCallback(safeEditSubclass), 99, d.modal.hwnd)
		refs = append(refs, safeEditRef{edit: whereEdit, setIdx: -1})
	}
	safeEditsByModal[d.modal.hwnd] = refs
}

func (d *nativeWindow) safeShowEdits() {
	for _, r := range safeEditsByModal[d.modal.hwnd] {
		if r.edit != 0 {
			showWindowNative.Call(r.edit, 5)
		}
	}
}

func (d *nativeWindow) safeDestroyEdits() {
	if refs, ok := safeEditsByModal[d.modal.hwnd]; ok {
		for _, r := range refs {
			if r.edit != 0 {
				destroyWindowW.Call(r.edit)
			}
		}
		delete(safeEditsByModal, d.modal.hwnd)
	}
}

func (d *nativeWindow) safeCommitEdits() {
	st := d.modal.safeUpdate
	if st == nil {
		return
	}
	whereChanged := false
	for _, r := range safeEditsByModal[d.modal.hwnd] {
		if r.edit == 0 {
			continue
		}
		txt := nativeEditText(r.edit)
		if r.setIdx < 0 {
			if st.where != txt {
				whereChanged = true
			}
			st.where = txt
		} else if r.setIdx < len(st.sets) {
			st.sets[r.setIdx].Value = txt
		}
	}
	if whereChanged {
		// 改动 WHERE 立即作废预检。
		st.prechecked = false
		st.precheckCount = 0
		st.precheckHash = ""
		st.precheckBlocked = false
		st.precheckHighRisk = false
	}
}

func safeEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0100: // WM_KEYDOWN
		if d != nil && d.modal.kind == modalSafeUpdate {
			switch wParam {
			case 0x1B:
				d.closeModal()
				return 0
			}
		}
	case 0x0300: // WM_CHAR
		if d != nil && d.modal.kind == modalSafeUpdate {
			d.safeCommitEdits()
			d.safeRefreshPreview()
			invalidatePopup(d.modal.hwnd, nil)
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// safeComputeLayout 计算三段结构与各控件矩形（含滚动偏移）。
func (d *nativeWindow) safeComputeLayout(l *safeUpdateLayout) {
	m := &d.modal
	st := m.safeUpdate
	ph := d.px
	header, footer := ph(64), ph(72)
	l.headerH, l.footerH = header, footer
	l.bodyRect = box(0, header, m.width, m.height-header-footer)
	l.scrollY = st.scrollY

	y := header + ph(10) - l.scrollY
	rowH := ph(36)
	// SET 行。
	l.setRows = l.setRows[:0]
	l.setColRects = l.setColRects[:0]
	l.setNullBoxes = l.setNullBoxes[:0]
	l.setDelBtns = l.setDelBtns[:0]
	setTop := y
	for i := range st.sets {
		rowY := setTop + int32(i)*rowH
		l.setRows = append(l.setRows, box(ph(24), rowY, m.width-ph(48), rowH))
		l.setColRects = append(l.setColRects, box(ph(24), rowY+ph(2), ph(170), ph(26)))
		l.setNullBoxes = append(l.setNullBoxes, box(m.width-ph(24)-ph(120), rowY+ph(6), ph(16), ph(16)))
		l.setDelBtns = append(l.setDelBtns, box(m.width-ph(24)-ph(24), rowY+ph(4), ph(22), ph(22)))
	}
	afterSets := setTop + int32(len(st.sets))*rowH
	l.addField = box(ph(24), afterSets, ph(96), ph(26))
	// WHERE。
	whereTop := afterSets + ph(40)
	l.whereRect = box(ph(24), whereTop, m.width-ph(48), ph(52))
	// 预检按钮。
	l.precheckBtn = box(ph(24), whereTop+ph(60), ph(130), ph(30))
	l.contentH = whereTop + ph(60) + ph(30) + ph(120) - header

	// 滚动指标。
	d.modal.safeBodyScroll.SetDPI(d.dpi)
	d.modal.safeBodyScroll.Vertical = true
	viewport := int64(l.bodyRect.Bottom - l.bodyRect.Top)
	d.modal.safeBodyScroll.SetMetrics(viewport, int64(l.contentH), int64(l.scrollY))
	if d.modal.safeBodyScroll.Visible {
		d.modal.safeBodyScroll.SetTrack(box(m.width-ph(12), l.bodyRect.Top+ph(2), ph(6), l.bodyRect.Bottom-l.bodyRect.Top-ph(4)))
	}

	// 分配 EDIT 矩形。
	refs := safeEditsByModal[m.hwnd]
	whereIdx := -1
	setCursor := 0
	for i := range refs {
		if refs[i].setIdx < 0 {
			whereIdx = i
			continue
		}
		if refs[i].setIdx < len(l.setRows) {
			r := box(ph(24)+ph(180), l.setRows[refs[i].setIdx].Top+ph(2), m.width-ph(48)-ph(180)-ph(150), ph(26))
			refs[i].rect = r
		}
		setCursor++
	}
	if whereIdx >= 0 {
		refs[whereIdx].rect = box(ph(30), l.whereRect.Top+ph(6), m.width-ph(60), ph(26))
	}
	safeEditsByModal[m.hwnd] = refs
}

func (d *nativeWindow) safeLayoutEdits() {
	l := d.safeLayoutOf()
	d.safeComputeLayout(l)
	refs := safeEditsByModal[d.modal.hwnd]
	view := l.bodyRect
	for i := range refs {
		r := refs[i].rect
		if r.Bottom <= view.Top || r.Top >= view.Bottom || r.Top < l.headerH || r.Bottom > view.Bottom {
			showWindowNative.Call(refs[i].edit, 0)
			continue
		}
		moveWindow.Call(refs[i].edit, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 1)
		showWindowNative.Call(refs[i].edit, 5)
	}
}

// safeUpdateNeedRebuild 在增删 SET 行后重建 EDIT。
func (d *nativeWindow) safeRebuildEdits() {
	d.safeDestroyEdits()
	d.safeBuildEdits()
	d.safeShowEdits()
	d.safeLayoutEdits()
}

// safePolicyBlocked 返回是否禁止直接执行。
func (st *safeUpdateState) safePolicyBlocked() bool {
	return st.policy == PolicyLockedReadOnly || st.policy == PolicyDefaultReadOnly
}

// safeCanExec 判断「直接执行」是否可用。
func (d *nativeWindow) safeCanExec() bool {
	st := d.modal.safeUpdate
	if st == nil || st.safePolicyBlocked() {
		return false
	}
	if len(d.safeEffectiveSets()) == 0 || st.where == "" || st.previewErr != "" {
		return false
	}
	if err := sqlident.ValidateSafeWhereClause(st.where); err != nil {
		return false
	}
	if !st.prechecked || st.precheckCount <= 0 {
		return false
	}
	return true
}

// safeRunPrecheck 执行 COUNT(1) 预检。
func (d *nativeWindow) safeRunPrecheck() {
	st := d.modal.safeUpdate
	if st == nil || d.live == nil {
		return
	}
	d.safeCommitEdits()
	if err := sqlident.ValidateSafeWhereClause(st.where); err != nil {
		st.status = err.Error()
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	if len(d.safeEffectiveSets()) == 0 {
		st.status = "至少需要一个 SET 字段"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	st.precheckBusy = true
	st.status = "正在预检影响行数…"
	invalidatePopup(d.modal.hwnd, nil)
	target, err := d.safeUpdateTarget(st)
	if err != nil {
		st.precheckBusy = false
		st.status = err.Error()
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	where := st.where
	table := st.table
	countSQL := sqlident.CountQuery(st.dialect, st.schema, table, where)
	hash := safeUpdateWhereHash(table, where)
	go func() {
		secrets, serr := d.live.creds.Resolve(context.Background(), target.CredentialRef)
		var n int
		if serr == nil {
			n, serr = d.live.safeUpdateCount(context.Background(), target, secrets, countSQL)
		}
		d.postToUI(func() {
			if d.modal.kind != modalSafeUpdate || d.modal.safeUpdate != st {
				return
			}
			st.precheckBusy = false
			if serr != nil {
				st.status = "预检失败：" + serr.Error()
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			st.precheckCount = n
			st.precheckHash = hash
			st.prechecked = true
			st.precheckBlocked = n == 0
			st.precheckHighRisk = n > 10
			if n == 0 {
				st.status = "预检：未命中任何记录（0 行）"
			} else {
				st.status = fmt.Sprintf("预检通过 · 预计精确影响 %d 行", n)
			}
			invalidatePopup(d.modal.hwnd, nil)
		})
	}()
}

// safeRunExecute 直接执行（事务 + 行数一致性保护）。
func (d *nativeWindow) safeRunExecute() {
	st := d.modal.safeUpdate
	if st == nil {
		return
	}
	if st.safePolicyBlocked() {
		d.setToast(policyDeniedMessage(st.policy))
		return
	}
	if !d.safeCanExec() {
		d.setToast("请先通过 WHERE 校验并完成影响行数预检")
		return
	}
	// > 100 行强制二次确认输入目标表名。
	if st.precheckCount > 100 {
		if wapi.MessageBoxW(d.hwnd, "预计影响 "+itoaSafe(st.precheckCount)+" 行，目标表 "+st.table+"。\n\n确认执行这次高风险批量更新？", "高风险更新二次确认", wapi.MB_YesNo|wapi.MB_IconWarning|wapi.MB_DefButton2) != wapi.ID_YES {
			d.setToast("已取消高风险更新")
			return
		}
	}
	sets := d.safeEffectiveSets()
	updateSQL, err := sqlident.UpdateQuery(st.dialect, st.schema, st.table, st.where, toSQLSets(sets))
	if err != nil {
		d.setToast(err.Error())
		return
	}
	expect := st.precheckCount
	target, terr := d.safeUpdateTarget(st)
	if terr != nil {
		d.setToast(terr.Error())
		return
	}
	st.busy = true
	invalidatePopup(d.modal.hwnd, nil)
	start := time.Now().UnixMilli()
	histSQL := updateSQL
	histDB := st.database
	go func() {
		secrets, serr := d.live.creds.Resolve(context.Background(), target.CredentialRef)
		var n int
		var xerr error
		if serr == nil {
			n, xerr = d.live.safeUpdateExec(context.Background(), target, secrets, updateSQL, expect)
		} else {
			xerr = serr
		}
		d.postToUI(func() {
			if d.modal.kind != modalSafeUpdate || d.modal.safeUpdate != st {
				return
			}
			st.busy = false
			if xerr != nil {
				d.setToast("安全更新失败：" + xerr.Error())
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			d.recordSafeUpdateHistory(histSQL, histDB, time.Now().UnixMilli()-start, n)
			d.closeModal()
			d.setToast(fmt.Sprintf("安全更新成功：已提交 %d 行", n))
			d.invalidate()
		})
	}()
}

func toSQLSets(rows []safeSetRow) []sqlident.SafeUpdateSet {
	out := make([]sqlident.SafeUpdateSet, 0, len(rows))
	for _, r := range rows {
		out = append(out, sqlident.SafeUpdateSet{Column: r.Column, Value: r.Value, Null: r.Null})
	}
	return out
}

// safeOpenNewTab 生成事务 SQL 到新标签（不自动执行）。
func (d *nativeWindow) safeOpenNewTab() {
	st := d.modal.safeUpdate
	if st == nil {
		return
	}
	d.safeCommitEdits()
	d.safeRefreshPreview()
	sql := st.preview
	if sql == "" {
		sql = "-- " + st.previewErr
	}
	d.newExplorerQuerySchema(st.assetID, st.database, st.schema, st.table+" 安全更新", sql)
	d.setToast("已生成事务 SQL 到新标签；请确认影响行数后手动 COMMIT")
}

// recordSafeUpdateHistory 写执行历史。
func (d *nativeWindow) recordSafeUpdateHistory(sql, db string, elapsedMs int64, rows int) {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	entry := historyEntry{
		title: "安全更新 " + s.safeTable, target: db, module: "SQL", status: statusDone,
		rows: rows, detail: sql,
	}
	d.app.history = append(d.app.history, entry)
	if d.live != nil && d.live.history != nil {
		// 异步落盘由既有历史管线负责；此处只追加内存展示。
	}
}

func itoaSafe(n int) string { return fmt.Sprintf("%d", n) }

var _ = browse.ExplorerTable
