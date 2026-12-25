package main

// proc_debug_modal_windows.go · 过程调试弹窗的编辑控件、布局、绘制与交互。

import (
	"context"
	"strings"
	"sync"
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

type procParamLayout struct {
	name, direction, dataType, value, nullBox wapi.RECT
}

// procHitLayout 供绘制、命中与原生输入控件共用。
type procHitLayout struct {
	search, matchCount, refresh                wapi.RECT
	selection, bodyRect, fields, banner, retry wapi.RECT
	items                                      []wapi.RECT
	rows                                       []procParamLayout
	previewTitle, preview                      wapi.RECT
	btnCopy, btnCancel, btnNewTab, btnExec     wapi.RECT
	headerH, footerH, scrollY                  int32
	paramScroll                                SlimScrollBarCore
}

func (d *nativeWindow) procLayout() *procHitLayout {
	if d.modal.procLayout == nil {
		d.modal.procLayout = &procHitLayout{}
	}
	return d.modal.procLayout
}

func (d *nativeWindow) procBuildSearch() {
	m := &d.modal
	m.edit = d.createFlatEditID(m.hwnd, xcc.WS_(0x0080), flatEditUI, 1) // ES_AUTOHSCROLL
	if m.edit == 0 {
		return
	}
	setEditCue(m.edit, "搜索或选择存储过程…")
	wapi.SendMessageW(m.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(m.proc.filter))))
	editSubclass.Call(m.edit, procEditSubclassPtr(), 88, m.hwnd)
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
		edit := d.createFlatEditID(d.modal.hwnd, xcc.WS_(0x0080), flatEditUI, uintptr(len(refs)+2)) // ES_AUTOHSCROLL
		if edit == 0 {
			continue
		}
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(st.values[p.Name]))))
		editSubclass.Call(edit, procEditSubclassPtr(), 88, d.modal.hwnd)
		refs = append(refs, procEditRef{edit: edit, name: p.Name})
	}
	procEditsByModal[d.modal.hwnd] = refs
}

func (d *nativeWindow) procDestroyEdits() {
	if refs, ok := procEditsByModal[d.modal.hwnd]; ok {
		for _, r := range refs {
			if r.edit != 0 {
				procDestroyWindow.Call(r.edit)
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

var procEditCallback uintptr
var procEditCallbackOnce sync.Once

func procEditSubclassPtr() uintptr {
	procEditCallbackOnce.Do(func() {
		procEditCallback = syscall.NewCallback(procEditSubclass)
	})
	return procEditCallback
}

// procEditSubclass 保留原生 EDIT 的文本输入，只接管搜索列表的导航键。
func procEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	if owner, ok := modalOwners.Load(ref); ok {
		d := owner.(*nativeWindow)
		if d.modal.kind == modalProcDebug {
			st := d.modal.proc
			if hwnd == d.modal.edit {
				switch msg {
				case 0x010D: // WM_IME_STARTCOMPOSITION
					st.searchIME = true
				case 0x010E: // WM_IME_ENDCOMPOSITION
					st.searchIME = false
				case 0x0007, 0x0008: // WM_SETFOCUS / WM_KILLFOCUS
					d.modal.editFocused = msg == 0x0007
					if msg == 0x0008 {
						st.searchIME = false
					}
					invalidatePopup(ref, nil)
				case 0x0201: // WM_LBUTTONDOWN
					d.procShowList(true)
				case 0x0100: // WM_KEYDOWN
					if !st.searchIME && d.procModalKey(wParam) {
						return 0
					}
				case 0x0102: // WM_CHAR still arrives after a handled WM_KEYDOWN.
					if !st.searchIME && (wParam == vkReturn || wParam == vkEscape) {
						return 0
					}
				}
			} else if msg == 0x0100 && wParam == vkEscape {
				d.closeModal()
				return 0
			}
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
	if !ok || !st.paramsReady {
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
	return sqlident.BuildProcExecSQL(procInvocationSpec(st, proc))
}

func procInvocationSpec(st *procDebugState, proc browse.ProcSummary) sqlident.ProcCallSpec {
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
	return spec
}

// procDebugSelectProc 选中过程并异步拉取参数。
func (d *nativeWindow) procDebugSelectProc(proc *browse.ProcSummary) {
	st := d.modal.proc
	if st == nil || proc == nil {
		return
	}
	d.procCommitEdits()
	if st.curKey != "" && st.paramsReady {
		if st.remembered == nil {
			st.remembered = make(map[string]map[string]string)
		}
		st.remembered[st.curKey] = st.values
	}

	retry := st.paramsErr != "" && st.selected == *proc
	st.selected = *proc
	st.execErr = ""
	st.listOpen = false
	key := procRememberKey(st, *proc)
	st.curKey = key
	if st.paramCancel != nil {
		st.paramCancel()
		st.paramCancel = nil
	}
	st.paramRequest++
	request := st.paramRequest
	st.paramsReady = false
	st.paramsErr = ""
	st.params = nil
	st.values = make(map[string]string)
	st.nulls = make(map[string]bool)
	st.preview, st.previewErr = "", ""
	d.procLayout().scrollY = 0
	d.procDestroyEdits()
	invalidatePopup(d.modal.hwnd, nil)

	live := d.live
	if live == nil {
		st.paramsErr = "连接服务未就绪"
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	assetID, schema := st.assetID, st.schema
	req := browse.ProcRequest{OID: proc.OID, Database: st.database, Schema: proc.Schema, Package: proc.Package, Name: proc.Name}
	ctx, cancel := context.WithTimeout(live.ctx, st.metadataTimeout())
	st.paramCancel = cancel
	go func() {
		defer cancel()
		params, err := awaitProcMetadata(ctx, func() ([]browse.ProcParam, error) {
			target, secrets, err := live.procDebugTarget(ctx, assetID, req.Database, schema)
			if err != nil {
				return nil, err
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if retry {
				live.procCache.forgetParams(procMetadataKey(target, secrets, req))
			}
			return live.ProcedureParams(ctx, target, secrets, req)
		})
		timedOut := procReadTimedOut(err)
		d.postToUI(func() {
			if d.modal.kind != modalProcDebug || d.modal.proc != st || st.paramRequest != request {
				return
			}
			st.paramCancel = nil
			if err != nil {
				st.paramsErr = err.Error()
				if timedOut {
					st.paramsErr = "读取参数超时，请点击「重试」或检查数据库锁和连接状态"
				}
				invalidatePopup(d.modal.hwnd, nil)
				return
			}
			st.params = params
			st.paramsReady = true
			for _, p := range params {
				st.values[p.Name] = st.remembered[key][p.Name]
			}
			d.procRefreshPreview()
			d.procRebuildEdits()
		})
	}()
}

func procRememberKey(st *procDebugState, proc browse.ProcSummary) string {
	return strings.Join([]string{st.connID, st.database, firstNonEmpty(proc.Schema, st.schema), proc.Package, proc.Name, proc.Signature}, "\x1f")
}

func (d *nativeWindow) procRebuildEdits() {
	d.procDestroyEdits()
	d.procBuildEdits()
	d.procLayoutEdits()
}

// procLayoutEdits 按视口裁剪参数 EDIT，避免浮在搜索结果上方。
func (d *nativeWindow) procLayoutEdits() {
	m := &d.modal
	l := d.procLayout()
	d.procComputeLayout(l)
	search := d.flatSingleLineRect(l.search, flatEditUI, d.px(20))
	if m.edit != 0 {
		moveWindow.Call(m.edit, uintptr(search.Left), uintptr(search.Top), uintptr(search.Right-search.Left), uintptr(search.Bottom-search.Top), 1)
	}
	refs := procEditsByModal[m.hwnd]
	places := make([]editPlacement, 0, len(refs))
	for _, ref := range refs {
		r := d.flatSingleLineRect(ref.rect, flatEditUI, 0)
		visible := !m.proc.listOpen && intersectRect(r, l.fields) != (wapi.RECT{})
		if !visible {
			showWindowNative.Call(ref.edit, 0)
			continue
		}
		places = append(places, editPlacement{hwnd: ref.edit, rect: r, visible: true})
	}
	d.deferRelayoutEdits(l.fields, places, m.hwnd)
}

// procComputeLayout 计算固定搜索区、可滚动参数区与各列的独立矩形。
func (d *nativeWindow) procComputeLayout(l *procHitLayout) {
	m := &d.modal
	st := m.proc
	ph := d.px
	header := ph(64)
	footer := ph(72)
	l.headerH, l.footerH = header, footer
	l.bodyRect = box(0, header, m.width, m.height-header-footer)

	left, right := ph(24), m.width-ph(24)
	y := header + ph(10)
	l.refresh = box(right-ph(68), y, ph(68), ph(30))
	l.matchCount = box(l.refresh.Left-ph(80), y, ph(72), ph(30))
	l.search = box(left, y, l.matchCount.Left-ph(8)-left, ph(30))
	y = l.search.Bottom + ph(8)
	l.selection = box(left, y, right-left, ph(26))
	fieldsTop := l.selection.Bottom + ph(4)
	fieldsBottom := l.bodyRect.Bottom
	if st.policy != PolicyWritable || st.execErr != "" {
		fieldsBottom -= ph(34)
	}
	l.banner = box(left, fieldsBottom+ph(4), right-left, ph(24))
	l.fields = box(0, fieldsTop, m.width, max(0, fieldsBottom-fieldsTop))

	l.items = l.items[:0]
	if st.listOpen {
		itemH := ph(28)
		visible := min(8, int(max(0, fieldsBottom-y-ph(8))/itemH), len(st.filtered))
		st.listStart = max(0, min(st.listStart, len(st.filtered)-visible))
		for i := 0; i < visible; i++ {
			l.items = append(l.items, box(left+ph(4), y+ph(4)+int32(i)*itemH, right-left-ph(8), itemH))
		}
	}
	rowH := ph(36)
	rowsH := int32(len(st.params)) * rowH
	if len(st.params) == 0 {
		rowsH = ph(28)
	}
	previewH := ph(120)
	contentH := rowsH + ph(30) + previewH + ph(8)
	viewport := fieldsBottom - fieldsTop
	l.scrollY = max(0, min(l.scrollY, contentH-viewport))
	top := fieldsTop - l.scrollY
	l.retry = box(l.selection.Right-ph(64), top, ph(64), ph(28))
	l.previewTitle = box(left, top+rowsH+ph(8), right-left, ph(20))
	l.preview = box(left, l.previewTitle.Bottom+ph(2), right-left, previewH)

	refs := procEditsByModal[m.hwnd]
	l.rows = l.rows[:0]
	for i, param := range st.params {
		y := top + int32(i)*rowH
		row := procParamLayout{
			name:      box(left, y, ph(113), ph(28)),
			direction: box(left+ph(121), y+ph(3), ph(48), ph(22)),
			dataType:  box(left+ph(179), y, ph(122), ph(28)),
			value:     box(left+ph(311), y, right-left-ph(311)-ph(62), ph(28)),
		}
		if !procParamIsOutput(param) {
			row.nullBox = box(right-ph(52), y+ph(6), ph(16), ph(16))
			for j := range refs {
				if refs[j].name == param.Name {
					refs[j].rect = row.value
					break
				}
			}
		}
		l.rows = append(l.rows, row)
	}

	l.paramScroll.SetDPI(d.dpi)
	l.paramScroll.Vertical = true
	l.paramScroll.SetMetrics(int64(viewport), int64(contentH), int64(l.scrollY))
	l.paramScroll.SetTrack(box(m.width-ph(12), fieldsTop, ph(8), max(0, viewport)))
}
