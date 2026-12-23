package main

// safe_update_modal_windows.go · 安全编辑弹窗的原生 EDIT、布局、绘制、预检与执行。

import (
	"context"
	"fmt"
	"opstool/internal/core"
	"opstool/internal/core/audit"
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
	refs := make([]safeEditRef, 0)
	// SET 值 EDIT。
	for i, sr := range st.sets {
		edit := d.createFlatEdit(d.modal.hwnd, editAutoHScroll, flatEditUI)
		if edit == 0 {
			continue
		}
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(sr.Value))))
		editSubclass.Call(edit, syscall.NewCallback(safeEditSubclass), 99, d.modal.hwnd)
		refs = append(refs, safeEditRef{edit: edit, setIdx: i})
	}
	// WHERE EDIT。
	// WHERE 是 SQL 片段：绑定等宽 codeFont，但仍按单行垂直居中。
	whereEdit := d.createFlatEdit(d.modal.hwnd, editAutoHScroll, flatEditCode)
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
				procDestroyWindow.Call(r.edit)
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
	}
	// 先让 EDIT 自己处理消息（真正改写文本），再同步状态。
	// 注意：0x0300 是 WM_CUT（剪切），不是 WM_CHAR；WM_CHAR 是 0x0102。
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	if d != nil && d.modal.kind == modalSafeUpdate && safeEditMessageChangesText(msg) {
		d.safeCommitEdits()
		d.safeRefreshPreview()
		invalidatePopup(d.modal.hwnd, nil)
	}
	return ret
}

// safeEditMessageChangesText 判定该消息是否可能改写 EDIT 文本。
// 覆盖键入、粘贴、剪切、清除、撤销与按键抬起（退格/删除在 KEYDOWN 内改文本，
// 由随后的 KEYUP 兜底刷新）。
func safeEditMessageChangesText(msg uintptr) bool {
	switch msg {
	case 0x0102, // WM_CHAR
		0x0101, // WM_KEYUP
		0x0302, // WM_PASTE
		0x0300, // WM_CUT
		0x0303, // WM_CLEAR
		0x0304: // WM_UNDO
		return true
	}
	return false
}

// safeFlowLayout 以给定滚动偏移生成全部控件矩形（纯计算，无副作用）。
// 它是安全编辑弹窗的唯一布局公式：绘制与 EDIT 定位都必须经由本函数。
func (d *nativeWindow) safeFlowLayout(l *safeUpdateLayout, scrollY int32) {
	m := &d.modal
	st := m.safeUpdate
	ph := d.px
	header := l.headerH
	if header == 0 {
		header = ph(64)
		l.headerH = header
	}
	// 严格递增 curY 流式布局：每个区块先占位再累加，任何两块渲染矩形都不重叠。
	curY := header + ph(10) - scrollY
	gap := ph(12)

	// 1) 只读警示横幅（完整占位 + 12px 下边距，绝不压第一行 SET）。
	l.bannerRect = wapi.RECT{}
	if st.safePolicyBlocked() {
		l.bannerRect = box(ph(24), curY, m.width-ph(48), ph(28))
		curY = l.bannerRect.Bottom + gap
	}

	// 2) 待修改字段标题。
	l.setsTitle = box(ph(24), curY, m.width-ph(48), ph(20))
	curY = l.setsTitle.Bottom + ph(4)

	// 3) SET 行。
	rowH := ph(36)
	l.setRows = l.setRows[:0]
	l.setColRects = l.setColRects[:0]
	l.setNullBoxes = l.setNullBoxes[:0]
	l.setDelBtns = l.setDelBtns[:0]
	setTop := curY
	for i := range st.sets {
		rowY := setTop + int32(i)*rowH
		l.setRows = append(l.setRows, box(ph(24), rowY, m.width-ph(48), rowH))
		l.setColRects = append(l.setColRects, box(ph(24), rowY+ph(2), ph(170), ph(26)))
		l.setNullBoxes = append(l.setNullBoxes, box(m.width-ph(24)-ph(120), rowY+ph(6), ph(16), ph(16)))
		l.setDelBtns = append(l.setDelBtns, box(m.width-ph(24)-ph(24), rowY+ph(4), ph(22), ph(22)))
	}
	curY = setTop + int32(len(st.sets))*rowH + ph(6)

	// 4) + 添加字段。
	l.addField = box(ph(24), curY, ph(96), ph(26))
	curY = l.addField.Bottom + gap

	// 5) WHERE 标题 + 多行输入框（64~72px 高，清晰边框；原生 EDIT 内缩在壳内）。
	l.whereTitle = box(ph(24), curY, m.width-ph(48), ph(18))
	curY = l.whereTitle.Bottom + ph(2)
	l.whereRect = box(ph(24), curY, m.width-ph(48), ph(68))
	curY = l.whereRect.Bottom + gap

	// 6) 预检按钮 + 状态条（单层，不相压）。
	l.precheckBtn = box(ph(24), curY, ph(130), ph(30))
	l.precheckStatus = box(l.precheckBtn.Right+ph(12), l.precheckBtn.Top, m.width-ph(24)-ph(12)-l.precheckBtn.Right+ph(24), ph(30))
	curY = l.precheckBtn.Bottom + ph(6)

	// 7) 提示/错误行（单层）。
	l.hint = box(ph(24), curY, m.width-ph(48), ph(20))
	curY = l.hint.Bottom + ph(8)

	// 8) 事务 SQL 预览。
	l.previewTitle = box(ph(24), curY, m.width-ph(48), ph(18))
	curY = l.previewTitle.Bottom + ph(2)
	l.previewRect = box(ph(24), curY, m.width-ph(48), ph(96))
	curY = l.previewRect.Bottom + ph(8)

	l.scrollY = scrollY
	l.contentH = curY - header + scrollY
	// 分配 EDIT 矩形：SET 值框与 WHERE 框都落在各自外壳内部。
	refs := safeEditsByModal[m.hwnd]
	whereIdx := -1
	for i := range refs {
		if refs[i].setIdx < 0 {
			whereIdx = i
			continue
		}
		if refs[i].setIdx < len(l.setRows) {
			// 值输入框位于列下拉框右侧，宽度到 NULL 复选框之前。
			x := l.setColRects[refs[i].setIdx].Right + ph(8)
			right := l.setNullBoxes[refs[i].setIdx].Left - ph(8)
			refs[i].rect = box(x, l.setRows[refs[i].setIdx].Top+ph(2), max(pxMinWidth, right-x), ph(26))
		}
	}
	if whereIdx >= 0 {
		refs[whereIdx].rect = box(l.whereRect.Left+ph(6), l.whereRect.Top+ph(6),
			l.whereRect.Right-l.whereRect.Left-ph(12), l.whereRect.Bottom-l.whereRect.Top-ph(12))
	}
	safeEditsByModal[m.hwnd] = refs
}

func (d *nativeWindow) safeLayoutEdits() {
	l := d.safeLayoutOf()
	d.safeComputeLayout(l)
	refs := safeEditsByModal[d.modal.hwnd]
	view := l.bodyRect
	places := make([]editPlacement, 0, len(refs))
	for i := range refs {
		kind := flatEditUI
		if refs[i].setIdx < 0 {
			kind = flatEditCode // WHERE 用等宽
		}
		// EDIT 矩形只由外壳矩形推导，不在此叠加 scrollY。
		r := d.flatSingleLineRect(refs[i].rect, kind, 0)
		visible := r.Right > r.Left && r.Bottom > r.Top &&
			intersectRect(r, view) != (wapi.RECT{})
		places = append(places, editPlacement{hwnd: refs[i].edit, rect: r, visible: visible})
	}
	// 原子提交 + 视口精裁 + 同步重绘（含 WHERE 多行框）。
	d.deferRelayoutEdits(view, places, d.modal.hwnd)
}

// safeUpdateNeedRebuild 在增删 SET 行后重建 EDIT。
func (d *nativeWindow) safeRebuildEdits() {
	d.safeDestroyEdits()
	d.safeBuildEdits()
	d.safeShowEdits()
	d.safeLayoutEdits()
}

// safeComputeLayout 计算三段结构与各控件矩形（含滚动偏移）。
//
// 关键顺序（历史缺陷根因）：先用 scrollY=0 量出内容高度并钳位，再用钳位后的
// scrollY 生成矩形；否则滚动到底时"绘制用钳位值、定位用钳位前值"，会出现
// 原生 EDIT 与圆角外壳错一行、白块压住上方控件。
func (d *nativeWindow) safeComputeLayout(l *safeUpdateLayout) {
	m := &d.modal
	st := m.safeUpdate
	ph := d.px
	header, footer := ph(64), ph(72)
	l.headerH, l.footerH = header, footer
	l.bodyRect = box(0, header, m.width, m.height-header-footer)

	measure := safeUpdateLayout{headerH: header, footerH: footer, bodyRect: l.bodyRect}
	d.safeFlowLayout(&measure, 0)
	viewport := int64(l.bodyRect.Bottom - l.bodyRect.Top)
	maxScroll := int64(0)
	if int64(measure.contentH) > viewport {
		maxScroll = int64(measure.contentH) - viewport
	}
	if int64(st.scrollY) > maxScroll {
		st.scrollY = int32(maxScroll)
	}
	if st.scrollY < 0 {
		st.scrollY = 0
	}
	d.safeFlowLayout(l, st.scrollY)

	// 滚动指标。
	d.modal.safeBodyScroll.SetDPI(d.dpi)
	d.modal.safeBodyScroll.Vertical = true
	d.modal.safeBodyScroll.SetMetrics(viewport, int64(l.contentH), int64(l.scrollY))
	if d.modal.safeBodyScroll.Visible {
		d.modal.safeBodyScroll.SetTrack(box(m.width-ph(12), l.bodyRect.Top+ph(2), ph(6), l.bodyRect.Bottom-l.bodyRect.Top-ph(4)))
	}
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
	// 运行中/预检中一律不可再次执行（防重复提交）。
	if st.busy || st.precheckBusy {
		return false
	}
	if !st.prechecked || st.precheckCount <= 0 {
		return false
	}
	// 预检必须仍对应当前 (database, schema, table, where)：防篡改的最后一道闸门。
	if st.precheckHash == "" || st.precheckHash != safeUpdateCurrentHash(st) {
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
	hash := safeUpdateCurrentHash(st)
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
			// 飞行期间 WHERE/库/Schema 可能已改动：陈旧回包一律丢弃。
			if !safePrecheckResponseFresh(st, hash) {
				st.status = "WHERE 已改动，已丢弃本次预检结果，请重新预检"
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
	// 执行前先把原生 EDIT 里的最新内容同步回状态机并刷新预览：
	// safeCanExec 的预检指纹校验才会基于"用户真正看到的 WHERE"。
	d.safeCommitEdits()
	d.safeRefreshPreview()
	if !d.safeCanExec() {
		d.setToast("请先通过 WHERE 校验并完成影响行数预检")
		return
	}
	// > 100 行强制二次确认输入目标表名。
	if st.precheckCount > 100 {
		if !d.confirmAction("高风险更新二次确认", "预计影响 "+itoaSafe(st.precheckCount)+" 行，目标表 "+st.table+"。\n\n确认执行这次高风险批量更新？", "执行更新") {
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
	start := time.Now()
	live := d.live
	go func() {
		secrets, serr := d.live.creds.Resolve(context.Background(), target.CredentialRef)
		var n int
		var xerr error
		if serr == nil {
			n, xerr = d.live.safeUpdateExec(context.Background(), target, secrets, updateSQL, expect)
		} else {
			xerr = serr
		}
		// Never copy UPDATE literals or raw server errors into audit history.
		var rec audit.Record
		var saved bool
		var auditErr error
		if xerr == nil && live.records != nil {
			end := time.Now()
			rec = audit.Record{ID: core.NewID("audit"), Module: audit.ModuleSQL, Action: "safe-update", RefID: core.NewID("update"), AssetID: target.AssetID, Environment: target.Environment, Target: target.AssetName, Source: audit.SourceLocal, State: "succeeded", StartedAt: start, FinishedAt: end, Duration: end.Sub(start), Counts: map[string]int64{"rows": int64(n)}}
			saved, auditErr = live.records.RecordOnce(rec)
		}
		d.postToUI(func() {
			if saved {
				d.onLiveEvent(core.Event{Kind: core.EventAudit, Payload: rec})
			}

			if d.modal.kind != modalSafeUpdate || d.modal.safeUpdate != st {
				return
			}
			st.busy = false
			if xerr != nil {
				d.setToast("安全更新失败：" + xerr.Error())
				invalidatePopup(d.modal.hwnd, nil)
				return
			}

			d.closeModal()
			if auditErr != nil {
				d.setToast("更新已提交，但审计记录写入失败")
			} else {
				d.setToast(fmt.Sprintf("安全更新成功：已提交 %d 行", n))
			}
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

func itoaSafe(n int) string { return fmt.Sprintf("%d", n) }

var _ = browse.ExplorerTable
