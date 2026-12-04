package main

// proc_debug_modal_windows.go · 过程调试弹窗的编辑控件、布局、绘制与交互。

import (
	"context"
	"strings"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// procEditRef 记录一个参数值 EDIT 的句柄与所属参数名。
type procEditRef struct {
	edit uintptr
	name string
	rect wapi.RECT
}

// procDebugEdits 与 procDebugState 关联的原生子控件集合。
var procEditsByModal = map[uintptr][]procEditRef{}

// procHitRects 记录本次绘制的命中矩形（分段、列表项、按钮）。
type procHitLayout struct {
	search     wapi.RECT
	refresh    wapi.RECT
	list       wapi.RECT
	items      []wapi.RECT // 可见列表项
	itemIdx    []int       // 对应 filtered 下标
	listScroll SlimScrollBarCore
	paramRows  []int32 // 每个参数的 y
	nullBoxes  map[string]wapi.RECT
	btnCopy    wapi.RECT
	btnCancel  wapi.RECT
	btnNewTab  wapi.RECT
	btnExec    wapi.RECT
	bodyRect   wapi.RECT
	headerH    int32
	footerH    int32
	contentH   int32
	scrollY    int32
}

func (d *nativeWindow) procLayout() *procHitLayout {
	if d.modal.procLayout == nil {
		d.modal.procLayout = &procHitLayout{}
	}
	return d.modal.procLayout
}

// procBuildEdits 为有值的 IN/INOUT 参数创建原生 EDIT。
func (d *nativeWindow) procBuildEdits() {
	st := d.modal.proc
	if st == nil || d.modal.hwnd == 0 {
		return
	}
	refs := make([]procEditRef, 0)
	for _, p := range st.params {
		if procParamIsOutput(p) {
			continue
		}
		edit := d.createFlatEdit(d.modal.hwnd, xcc.WS_(0x0044), flatEditUI)
		if edit == 0 {
			continue
		}
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(st.values[p.Name]))))
		editSubclass.Call(edit, syscall.NewCallback(procEditSubclass), 88, d.modal.hwnd)
		refs = append(refs, procEditRef{edit: edit, name: p.Name})
	}
	procEditsByModal[d.modal.hwnd] = refs
}

func (d *nativeWindow) procShowEdits() {
	for _, r := range procEditsByModal[d.modal.hwnd] {
		if r.edit != 0 {
			showWindowNative.Call(r.edit, 5)
		}
	}
}

func (d *nativeWindow) procDestroyEdits() {
	if refs, ok := procEditsByModal[d.modal.hwnd]; ok {
		for _, r := range refs {
			if r.edit != 0 {
				destroyWindowW.Call(r.edit)
			}
		}
		delete(procEditsByModal, d.modal.hwnd)
	}
}

func (d *nativeWindow) procCommitEdits() {
	refs := procEditsByModal[d.modal.hwnd]
	for _, r := range refs {
		if r.edit != 0 {
			d.modal.proc.values[r.name] = nativeEditText(r.edit)
		}
	}
}

func procParamIsOutput(p browse.ProcParam) bool {
	return strings.EqualFold(string(p.Direction), "OUT")
}

// procEditSubclass 处理参数 EDIT 的焦点/Esc/Enter。
func procEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0100: // WM_KEYDOWN
		if d != nil && d.modal.kind == modalProcDebug {
			switch wParam {
			case 0x1B:
				d.closeModal()
				return 0
			}
		}
	case 0x0300: // WM_CHAR
		if d != nil && d.modal.kind == modalProcDebug {
			d.procCommitEdits()
			d.procRefreshPreview()
			invalidatePopup(d.modal.hwnd, nil)
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// procRefreshPreview 依据当前参数值重新生成预览 SQL。
func (d *nativeWindow) procRefreshPreview() {
	st := d.modal.proc
	if st == nil {
		return
	}
	proc, ok := d.procDebugCurrent(st)
	if !ok {
		st.preview, st.previewErr = "", ""
		return
	}
	sql, err := buildProcPreviewSQL(st, proc)
	if err != nil {
		st.preview, st.previewErr = "", err.Error()
	} else {
		st.preview, st.previewErr = sql, ""
	}
}

// buildProcPreviewSQL 用 procDebugState + 过程生成脚本。
func buildProcPreviewSQL(st *procDebugState, proc browse.ProcSummary) (string, error) {
	spec := sqlident.ProcCallSpec{
		Dialect: st.dialect,
		Schema:  firstNonEmpty(proc.Schema, st.schema),
		Package: proc.Package,
		Name:    proc.Name,
		Values:  map[string]sqlident.ProcArgValue{},
	}
	for _, p := range st.params {
		spec.Params = append(spec.Params, sqlident.ProcParamSpec{
			Name: p.Name, Direction: string(p.Direction), DataType: p.DataType,
		})
		spec.Values[p.Name] = sqlident.ProcArgValue{Name: p.Name, Value: st.values[p.Name], Null: st.nulls[p.Name]}
	}
	return sqlident.BuildProcExecSQL(spec)
}

// procDebugSelectProc 选中过程并异步拉取参数。
func (d *nativeWindow) procDebugSelectProc(proc *browse.ProcSummary) {
	st := d.modal.proc
	if st == nil || proc == nil {
		return
	}
	st.loading = true
	invalidatePopup(d.modal.hwnd, nil)
	// 记忆当前过程的填值（切换前保存）。
	d.procCommitEdits()
	if st.curKey != "" && st.values != nil {
		mem := map[string]string{}
		for k, v := range st.values {
			mem[k] = v
		}
		st.remembered[st.curKey] = mem
	}
	target, secrets, err := d.procDebugTargetSecrets(st)
	if err != nil {
		st.loading = false
		st.loadErr = err.Error()
		return
	}
	req := browse.ProcRequest{Database: st.database, Schema: proc.Schema, Package: proc.Package, Name: proc.Name}
	key := procRememberKey(st, *proc)
	st.curKey = key
	go func() {
		params, perr := d.live.ProcedureParams(context.Background(), target, secrets, req)
		d.postToUI(func() {
			if d.modal.kind != modalProcDebug || d.modal.proc != st {
				return
			}
			st.loading = false
			if perr != nil {
				st.loadErr = perr.Error()
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			st.params = params
			// 恢复记忆值。
			if mem, ok := st.remembered[key]; ok {
				for _, p := range params {
					if v, ok := mem[p.Name]; ok {
						st.values[p.Name] = v
					}
				}
			}
			d.procRebuildEdits()
			d.procRefreshPreview()
			invalidatePopup(d.modal.hwnd, nil)
		})
	}()
}

func procRememberKey(st *procDebugState, proc browse.ProcSummary) string {
	return strings.Join([]string{st.connID, st.database, st.schema, proc.Package, proc.Name}, "\x1f")
}

func (d *nativeWindow) procRebuildEdits() {
	d.procDestroyEdits()
	d.procBuildEdits()
	d.procShowEdits()
	d.procLayoutEdits()
}

// procLayoutEdits 依据布局把 EDIT 放到参数行并按视口裁剪。
func (d *nativeWindow) procLayoutEdits() {
	l := d.procLayout()
	d.procComputeLayout(l)
	refs := procEditsByModal[d.modal.hwnd]
	view := l.bodyRect
	places := make([]editPlacement, 0, len(refs))
	for i := range refs {
		// EDIT 矩形只由外壳矩形推导（居中），不在此叠加 scrollY。
		r := d.flatSingleLineRect(refs[i].rect, flatEditUI, 0)
		visible := r.Right > r.Left && r.Bottom > r.Top &&
			intersectRect(r, view) != (wapi.RECT{})
		places = append(places, editPlacement{hwnd: refs[i].edit, rect: r, visible: visible})
	}
	// 原子提交 + 视口精裁 + 同步重绘。
	d.deferRelayoutEdits(view, places, d.modal.hwnd)
}

// procComputeLayout 计算三段结构与参数行、EDIT 矩形。
func (d *nativeWindow) procComputeLayout(l *procHitLayout) {
	m := &d.modal
	st := m.proc
	ph := d.px
	header := ph(64)
	footer := ph(72)
	l.headerH, l.footerH = header, footer
	l.bodyRect = box(0, header, m.width, m.height-header-footer)

	// 顶部选择器 + 搜索框 + 刷新高度
	selH := ph(34)
	searchH := ph(30)
	previewH := ph(150)
	contentTop := header + ph(10)
	y := contentTop
	l.search = box(ph(24), y, m.width-ph(24)-ph(90), searchH)
	l.refresh = box(m.width-ph(24)-ph(78), y, ph(78), searchH)
	y += searchH + ph(8)
	l.list = box(ph(24), y, m.width-ph(48), selH)
	y += selH + ph(10)

	// 参数区：先用"未滚动"的流式坐标算出内容高度并钳位 scrollY，
	// 再用同一个（已钳位的）scrollY 生成参数行与 EDIT 外壳——避免
	// "绘制用钳位后的值、定位用钳位前的值"造成整行错位。
	paramTop := y
	rowH := ph(36)
	paramCount := 0
	if st != nil {
		paramCount = len(st.params)
	}
	paramsBottom := paramTop + int32(paramCount)*rowH
	previewTop := paramsBottom + ph(10)
	l.contentH = previewTop + previewH + ph(8) - header
	_ = previewH // 预览为只读绘制，不影响滚动主区

	viewport := int64(l.bodyRect.Bottom - l.bodyRect.Top)
	maxScroll := int64(0)
	if int64(l.contentH) > viewport {
		maxScroll = int64(l.contentH) - viewport
	}
	if int64(l.scrollY) > maxScroll {
		l.scrollY = int32(maxScroll)
	}
	if l.scrollY < 0 {
		l.scrollY = 0
	}

	nullBoxes := map[string]wapi.RECT{}
	l.paramRows = l.paramRows[:0]
	if st != nil {
		for i, p := range st.params {
			rowY := paramTop + int32(i)*rowH - l.scrollY
			l.paramRows = append(l.paramRows, rowY)
			if !procParamIsOutput(p) {
				// 值输入框：参数名标签后。
				nameW := ph(150)
				fieldX := ph(24) + nameW
				fieldW := m.width - fieldX - ph(24) - ph(70)
				r := box(fieldX, rowY-ph(2), fieldW, ph(28))
				if refs := procEditsByModal[m.hwnd]; i < len(refs) {
					refs[i].rect = r
				}
				nullBoxes[p.Name] = box(m.width-ph(24)-ph(58), rowY-ph(2), ph(16), ph(16))
			}
		}
	}

	// 滚动指标（参数多时）。
	l.listScroll.SetDPI(d.dpi)
	l.listScroll.Vertical = true
	l.listScroll.SetMetrics(viewport, int64(l.contentH), int64(l.scrollY))
	d.modal.bodyVScroll.Visible = l.listScroll.Visible
	d.modal.bodyVScroll.Viewport, d.modal.bodyVScroll.Content, d.modal.bodyVScroll.Pos = l.listScroll.Viewport, l.listScroll.Content, l.listScroll.Pos
	d.modal.bodyVScroll.MaxPos = l.listScroll.MaxPos
	if l.listScroll.Visible {
		d.modal.bodyVScroll.SetTrack(box(m.width-ph(12), l.bodyRect.Top+ph(2), ph(6), l.bodyRect.Bottom-l.bodyRect.Top-ph(4)))
	}
}
