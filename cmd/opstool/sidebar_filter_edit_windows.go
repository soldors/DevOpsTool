package main

// API、SSH 与资产侧栏共用原生 EDIT。父窗口绘制外壳，子窗口负责输入和占位文字。

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

// Each EDIT owns its callback association until WM_NCDESTROY.
var sidebarFilterOwners sync.Map
var sidebarFilterCallback = syscall.NewCallback(sidebarFilterEditSubclass)

// 侧栏筛选框种类。
const (
	sidebarFilterAPI    = "api"
	sidebarFilterSSH    = "ssh"
	sidebarFilterAssets = "assets"
	auditTargetEdit     = "audit-target"
	auditSearchEdit     = "audit-search"
	traceTargetEdit     = "tracer-search"
	traceQuickEdit      = "tracer-quick-search"
)

type tracerEdit struct {
	hwnd         uintptr
	field, inner wapi.RECT
	cue          string
}

func (f *sidebarFilterState) traceEdit(kind string) *tracerEdit {
	switch kind {
	case auditTargetEdit:
		return &f.auditTarget
	case auditSearchEdit:
		return &f.auditSearch
	case traceTargetEdit:
		return &f.target
	case traceQuickEdit:
		return &f.quick
	}
	return nil
}

type sidebarFilterState struct {
	target, quick, auditTarget, auditSearch tracerEdit
	assetHwnd                               uintptr
	assetField, assetRect                   wapi.RECT
	apiHwnd                                 uintptr
	sshHwnd                                 uintptr
	// 上一帧的宿主矩形（物理像素），用于避免重复 MoveWindow。
	apiRect wapi.RECT
	sshRect wapi.RECT
	// 当前占位提示（页签切换后需要更新 cue banner）。
	apiCue        string
	sshCue        string
	apiShown      bool
	sshShown      bool
	sshBrush      uintptr
	sshBrushColor uint32
}

// sidebarFilterEdit 返回某侧栏对应的原生 EDIT 句柄（可能为 0）。
func (d *nativeWindow) sidebarFilterEdit(kind string) uintptr {
	if e := d.sidebarFilter.traceEdit(kind); e != nil {
		return e.hwnd
	}
	if kind == sidebarFilterAssets {
		return d.sidebarFilter.assetHwnd
	}
	if kind == sidebarFilterAPI {
		return d.sidebarFilter.apiHwnd
	}
	return d.sidebarFilter.sshHwnd
}

// sidebarFilterEditActive 报告原生 EDIT 是否已就绪（绘制时用于避免与自绘文字重影）。
func (d *nativeWindow) sidebarFilterEditActive(kind string) bool {
	return d.sidebarFilterEdit(kind) != 0
}

// ensureSidebarFilterEdit 惰性创建某侧栏的原生 EDIT（父窗口为主窗口）。
func (d *nativeWindow) ensureSidebarFilterEdit(kind string) uintptr {
	if d.hwnd == 0 {
		return 0
	}
	if h := d.sidebarFilterEdit(kind); h != 0 && wapi.IsWindow(h) {
		return h
	}
	edit := d.createFlatEdit(d.hwnd, editAutoHScroll, flatEditUI)
	if edit == 0 {
		return 0
	}
	tag := 79
	if kind == sidebarFilterSSH {
		tag = 80
	} else if kind == sidebarFilterAssets {
		tag = 81
	} else if kind == traceTargetEdit {
		tag = 82
	} else if kind == traceQuickEdit {
		tag = 83
	} else if kind == auditTargetEdit {
		tag = 84
	} else if kind == auditSearchEdit {
		tag = 85
	}
	sidebarFilterOwners.Store(edit, d)
	if ok, _, _ := editSubclass.Call(edit, sidebarFilterCallback, uintptr(tag), 0); ok == 0 {
		sidebarFilterOwners.Delete(edit)
		procDestroyWindow.Call(edit)
		return 0
	}
	if kind == sidebarFilterAPI {
		d.sidebarFilter.apiHwnd = edit
	} else if e := d.sidebarFilter.traceEdit(kind); e != nil {
		e.hwnd = edit
	} else if kind == sidebarFilterAssets {
		d.sidebarFilter.assetHwnd = edit
	} else {
		d.sidebarFilter.sshHwnd = edit
	}
	return edit
}

// sidebarFilterCue 返回当前页签对应的占位提示。
func (d *nativeWindow) sidebarFilterCue(kind string) string {
	switch kind {
	case auditTargetEdit:
		return "筛选资产/目标"
	case auditSearchEdit:
		return "搜索 SQL、URL、目标、错误信息或追踪 ID…"
	case traceTargetEdit:
		return d.tracerSearchPlaceholder()
	case traceQuickEdit:
		return "筛选 SQL / 库 / 会话"
	}
	if kind == sidebarFilterAssets {
		return "搜索名称、地址或驱动…"
	}
	if kind == sidebarFilterSSH {
		switch d.app.ssh.sidebar.tab {
		case sshSidebarSnippets:
			return "筛选命令片段..."
		case sshSidebarHistory:
			return "筛选连接历史..."
		default:
			return "筛选主机名 / 地址 / 端口"
		}
	}
	switch d.app.api.sidebarTab {
	case 1:
		return "筛选历史记录..."
	case 2:
		return "筛选环境变量..."
	}
	return "筛选集合 / 请求..."
}

// sidebarFilterKeyword 返回当前生效的过滤词。
func (d *nativeWindow) sidebarFilterKeyword(kind string) string {
	switch kind {
	case auditTargetEdit:
		return d.app.audit.targetFilter
	case auditSearchEdit:
		return d.app.audit.search
	case traceTargetEdit:
		return d.app.tracer.search
	case traceQuickEdit:
		return d.app.tracer.filter.Keyword
	}
	if kind == sidebarFilterAssets {
		return d.app.inventory.search
	}
	if kind == sidebarFilterSSH {
		s := &d.app.ssh
		if s.sidebar.tab == sshSidebarHosts {
			return s.hostFilter
		}
		return s.sidebar.filters[s.sidebar.tab]
	}
	return d.app.api.sidebarSearch
}

// applySidebarFilter 由原生 EDIT 内容驱动过滤（实时）。
func (d *nativeWindow) applySidebarFilter(kind, text string) {
	if kind == auditTargetEdit || kind == auditSearchEdit {
		if text != d.sidebarFilterKeyword(kind) {
			if kind == auditTargetEdit {
				d.app.audit.targetFilter = text
			} else {
				d.app.audit.search = text
			}
			d.app.audit.page = 0
			d.invalidate()
		}
		return
	}
	if kind == traceTargetEdit || kind == traceQuickEdit {
		if text == d.sidebarFilterKeyword(kind) {
			return
		}
		if kind == traceTargetEdit {
			d.app.tracer.search = text
			d.app.tracer.resetTargetSelection()
			d.invalidate()
		} else {
			d.app.tracer.filter.Keyword = text
			d.tracerFilterChanged()
		}
		return
	}
	if kind == sidebarFilterAssets {
		if d.app.inventory.search != text {
			d.app.inventory.search = text
			d.app.inventory.cardRow = 0
			d.invalidate()
		}
		return
	}
	if kind == sidebarFilterSSH {
		s := &d.app.ssh
		if d.sidebarFilterKeyword(kind) == text {
			return
		}
		if s.sidebar.tab == sshSidebarHosts {
			s.hostFilter = text
		} else {
			s.sidebar.filters[s.sidebar.tab] = text
		}
		s.hostScroll = 0
		d.invalidate()
		return
	}
	if d.app.api.sidebarSearch == text {
		return
	}
	// 复用 setAPISearch：首次输入时快照展开态，清空时恢复。
	d.setAPISearch(text)
	d.app.api.sidebarScroll = 0
	d.invalidate()
}

// clearSidebarFilter 清空筛选词并同步原生 EDIT 文本。
func (d *nativeWindow) clearSidebarFilter(kind string) {
	if h := d.sidebarFilterEdit(kind); h != 0 {
		wapi.SendMessageW(h, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(""))))
	}
	d.applySidebarFilter(kind, "")
	// 焦点留在输入框，便于继续输入。
	if h := d.sidebarFilterEdit(kind); h != 0 {
		wapi.SetFocus(h)
	}
	d.invalidate()
}

// sidebarFilterFieldRect 返回某侧栏筛选框的外壳矩形（物理像素）。
func (d *nativeWindow) sidebarFilterFieldRect(kind string) wapi.RECT {
	if e := d.sidebarFilter.traceEdit(kind); e != nil {
		return e.field
	}
	if kind == sidebarFilterAssets {
		return d.sidebarFilter.assetField
	}
	if kind == sidebarFilterSSH {
		return d.app.ssh.filterRect
	}
	return d.app.api.sidebarSearchRect
}

// syncSidebarFilterEdits 每帧按当前模块/页签同步原生 EDIT 的位置与显隐。
func (d *nativeWindow) syncSidebarFilterEdits() {
	if d.hwnd == 0 {
		return
	}
	// 模态弹窗/认证弹窗打开时隐藏，避免穿透叠字。
	blocked := d.modal.open || d.confirm.open || d.app.api.authModal
	auditVisible := !blocked && !d.settingsDlg.open && d.app.module == moduleAudit
	d.syncSidebarFilterEdit(auditTargetEdit, auditVisible && !d.explorerCollapsed)
	d.syncSidebarFilterEdit(auditSearchEdit, auditVisible)
	trace := !blocked && d.app.module == moduleTrace && d.app.tracer.enabled
	d.syncSidebarFilterEdit(traceTargetEdit, trace && !d.explorerCollapsed)
	d.syncSidebarFilterEdit(traceQuickEdit, trace && d.app.tracer.activeSession() != nil)
	apiShow := !blocked && d.app.module == moduleAPI && !d.explorerCollapsed
	sshShow := !blocked && !d.explorerCollapsed && d.app.module == moduleSSH
	d.syncSidebarFilterEdit(sidebarFilterAPI, apiShow)
	d.syncSidebarFilterEdit(sidebarFilterSSH, sshShow)
	d.syncSidebarFilterEdit(sidebarFilterAssets, !blocked && !d.explorerCollapsed && d.app.module == moduleAssets)
	// SSH 终端查找条与 SFTP 路径编辑框：按模块/弹窗/会话状态同步显隐。
	sshOverlayOK := !blocked && d.app.module == moduleSSH && !d.settingsDlg.open &&
		!d.app.ssh.downloadsOpen && !d.app.ssh.prompt.open && !d.app.ssh.hostForm.open
	d.syncSSHTermFindOverlay(sshOverlayOK)
	d.syncSSHSFTPPathEdit(sshOverlayOK && !d.explorerCollapsed)
}

// syncSidebarFilterEdit 同步单个筛选框。
func (d *nativeWindow) syncSidebarFilterEdit(kind string, show bool) {
	h := d.sidebarFilterEdit(kind)
	if !show || blockedRect(d.sidebarFilterFieldRect(kind)) {
		if h != 0 {
			showWindowNative.Call(h, 0) // SW_HIDE
		}
		return
	}
	if h == 0 {
		h = d.ensureSidebarFilterEdit(kind)
		if h == 0 {
			return
		}
	}
	field := d.sidebarFilterFieldRect(kind)
	// 内缩到圆角外壳内，并为左侧放大镜、右侧清空 × 预留空间。
	padL, padR := d.px(25), d.px(5)
	if d.sidebarFilterKeyword(kind) != "" {
		padR = d.px(28)
	}
	inner := d.flatSingleLineRect(
		box(field.Left+padL, field.Top, max(0, field.Right-field.Left-padL-padR), field.Bottom-field.Top),
		flatEditUI, 0)
	// 搜索图标已提供水平留白，不能再叠加表单内边距。
	inner.Left, inner.Right = field.Left+padL, field.Right-padR
	if inner.Right <= inner.Left || inner.Bottom <= inner.Top {
		showWindowNative.Call(h, 0)
		return
	}
	// 页签切换后重绘子控件的占位词。
	cue := d.sidebarFilterCue(kind)
	if e := d.sidebarFilter.traceEdit(kind); e != nil && e.cue != cue {
		e.cue = cue
		procInvalidateRect.Call(h, 0, 1)
	}
	if kind == sidebarFilterAPI && d.sidebarFilter.apiCue != cue {
		d.sidebarFilter.apiCue = cue
		procInvalidateRect.Call(h, 0, 1)
	}
	if kind == sidebarFilterSSH && d.sidebarFilter.sshCue != cue {
		d.sidebarFilter.sshCue = cue
		procInvalidateRect.Call(h, 0, 1)
	}
	// 文本与过滤词不一致时以过滤词为准（外部清空/历史载入等）。
	if got := nativeEditText(h); got != d.sidebarFilterKeyword(kind) {
		wapi.SendMessageW(h, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(d.sidebarFilterKeyword(kind)))))
	}
	prev := &d.sidebarFilter.apiRect
	if e := d.sidebarFilter.traceEdit(kind); e != nil {
		prev = &e.inner
	}
	switch kind {
	case sidebarFilterAssets:
		prev = &d.sidebarFilter.assetRect
	case sidebarFilterSSH:
		prev = &d.sidebarFilter.sshRect
	}
	if *prev != inner {
		*prev = inner
		wapi.MoveWindow(h, inner.Left, inner.Top, inner.Right-inner.Left, inner.Bottom-inner.Top, true)
	}
	showWindowNative.Call(h, 5) // SW_SHOW
}

// blockedRect 报告矩形是否退化（不参与布局）。
func blockedRect(r wapi.RECT) bool { return r.Right <= r.Left || r.Bottom <= r.Top }

// hideSidebarFilterEdits 立即隐藏筛选框（模块切换/打开弹窗前调用）。
func (d *nativeWindow) hideSidebarFilterEdits() {
	for _, kind := range []string{sidebarFilterAPI, sidebarFilterSSH, sidebarFilterAssets, traceTargetEdit, traceQuickEdit, auditTargetEdit, auditSearchEdit} {
		if h := d.sidebarFilterEdit(kind); h != 0 {
			showWindowNative.Call(h, 0)
		}
	}
	d.hideSSHBroadcastEdit()
	// 模态弹窗/模块切换/设置打开：隐藏并销毁 SSH 查找与 SFTP 路径输入子窗。
	if sess := d.app.ssh.activeSession(); sess != nil {
		sess.sftpPathEditing = false
	}
	d.destroySSHTermFindEdit()
	d.destroySFTPPathEdit()
}

// focusSidebarFilter 把焦点移到对应原生 EDIT（点击外壳任意位置都生效）。
func (d *nativeWindow) focusSidebarFilter(kind string) bool {
	if d.hwnd == 0 {
		return false
	}
	h := d.ensureSidebarFilterEdit(kind)
	if h == 0 {
		return false
	}
	showWindowNative.Call(h, 5)
	wapi.SetFocus(h)
	d.invalidate()
	return true
}

func (d *nativeWindow) refreshSidebarFilterFonts() {
	for _, kind := range []string{sidebarFilterAPI, sidebarFilterSSH, sidebarFilterAssets, traceTargetEdit, traceQuickEdit, auditTargetEdit, auditSearchEdit} {
		d.applyFlatEditFont(d.sidebarFilterEdit(kind), flatEditUI)
	}
}

func (d *nativeWindow) sidebarFilterEditBrush(dc, edit uintptr) uintptr {
	if edit == 0 {
		return 0
	}
	if brush := d.sshBroadcastEditBrush(dc, edit); brush != 0 {
		return brush
	}
	if edit != d.sidebarFilter.auditTarget.hwnd && edit != d.sidebarFilter.auditSearch.hwnd && edit != d.sidebarFilter.target.hwnd && edit != d.sidebarFilter.quick.hwnd && edit != d.sidebarFilter.assetHwnd && edit != d.sidebarFilter.apiHwnd && edit != d.sidebarFilter.sshHwnd {
		return 0
	}
	pal := d.v4Panel()
	background, foreground := d.ideSearchFill(), pal.Text
	setTextColor.Call(dc, colorRef(foreground))
	gdiSetBkColor.Call(dc, colorRef(background))
	if edit == d.sidebarFilter.sshHwnd {
		f := &d.sidebarFilter
		if f.sshBrush == 0 || f.sshBrushColor != background {
			d.releaseSSHSearchBrush()
			f.sshBrush, _, _ = gdiCreateSolidBr.Call(colorRef(background))
			f.sshBrushColor = background
		}
		if f.sshBrush != 0 {
			return f.sshBrush
		}
	}
	brush, _, _ := getStockObject.Call(18) // DC_BRUSH
	setBrushColor.Call(dc, colorRef(background))
	return brush
}

func (d *nativeWindow) releaseSSHSearchBrush() {
	if brush := d.sidebarFilter.sshBrush; brush != 0 {
		procDeleteObject.Call(brush)
		d.sidebarFilter.sshBrush = 0
	}
}

func (d *nativeWindow) paintSidebarFilterCue(dc, edit uintptr, kind string) {
	if dc == 0 || wapi.GetWindowTextLengthW(edit) != 0 {
		return
	}
	var client wapi.RECT
	if !wapi.GetClientRect(edit, &client) {
		return
	}
	d.painter.fillRect(dc, client, d.ideSearchFill())
	ink := d.v4Panel().Text3
	client.Left += d.px(2)
	client.Right -= d.px(2)
	d.painter.textLeft(dc, client, flatEditBoundFont(edit), ink, d.sidebarFilterCue(kind))
}

// sidebarFilterEditSubclass 处理子控件绘制、实时输入、Esc 清空与 Enter 退出。
func sidebarFilterEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := sidebarFilterOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	kind := sidebarFilterAPI
	if id == 82 {
		kind = traceTargetEdit
	} else if id == 83 {
		kind = traceQuickEdit
	} else if id == 84 {
		kind = auditTargetEdit
	} else if id == 85 {
		kind = auditSearchEdit
	} else if id == 81 {
		kind = sidebarFilterAssets
	} else if id == 80 {
		kind = sidebarFilterSSH
	}
	if (kind == auditTargetEdit || kind == auditSearchEdit) && msg == 0x0102 && wParam == '\t' {
		return 0
	}
	if msg == 0x0082 { // WM_NCDESTROY
		sidebarFilterOwners.Delete(hwnd)
		if d != nil {
			if e := d.sidebarFilter.traceEdit(kind); e != nil {
				*e = tracerEdit{}
			}
		}
		if d != nil && kind == sidebarFilterAssets {
			d.sidebarFilter.assetHwnd = 0
			d.sidebarFilter.assetRect = wapi.RECT{}
		}
		if d != nil && kind == sidebarFilterSSH {
			d.releaseSSHSearchBrush()
			d.sidebarFilter.sshHwnd = 0
			d.sidebarFilter.sshRect = wapi.RECT{}
		}
	}
	if d != nil {
		if (kind == sidebarFilterAssets || kind == traceTargetEdit || kind == traceQuickEdit || kind == auditTargetEdit || kind == auditSearchEdit) && (msg == 7 || msg == 8) {
			d.invalidate()
		}
		switch msg {
		case 0x0008: // WM_KILLFOCUS
			if kind == sidebarFilterSSH && d.textTargetKind == "ssh-host-filter" {
				d.textTargetKind = ""
				d.invalidate()
			}
		case 0x0007: // WM_SETFOCUS
			if kind == sidebarFilterSSH {
				d.textTargetKind = "ssh-host-filter"
				d.sshTermBlurViewport()
				d.invalidate()
			}
		case uintptr(wapi.WM_PAINT), 0x0318: // WM_PRINTCLIENT uses the caller's DC.
			if msg == 0x0318 && wParam != 0 {
				if wapi.GetWindowTextLengthW(hwnd) == 0 {
					d.paintSidebarFilterCue(wParam, hwnd, kind)
					return 0
				}
				var client wapi.RECT
				if wapi.GetClientRect(hwnd, &client) {
					d.painter.fillRect(wParam, client, d.ideSearchFill())
				}
				ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
				return ret
			}
			ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
			if wapi.GetWindowTextLengthW(hwnd) == 0 {
				if msg == uintptr(wapi.WM_PAINT) {
					dc := acquireDC(hwnd)
					d.paintSidebarFilterCue(dc, hwnd, kind)
					freeDC(hwnd, dc)
				} else {
					d.paintSidebarFilterCue(wParam, hwnd, kind)
				}
			}
			return ret
		}
	}
	// 输入类消息必须先交给 EDIT 处理（字符插入/粘贴/删除），随后再回读文本，
	// 否则读到的是编辑前的旧文本，表现为「输入不生效」。
	inputMsg := false
	switch msg {
	case 0x0101, 0x0102, 0x0286, 0x0302, 0x0300, 0x0303:
		inputMsg = true
	}
	if d != nil && inputMsg {
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		if d.hwnd != 0 {
			d.applySidebarFilter(kind, nativeEditText(hwnd))
			procInvalidateRect.Call(hwnd, 0, 1)
		}
		return ret
	}
	if d != nil && msg == 0x0100 { // WM_KEYDOWN
		switch wParam {
		case 'B':
			if kind == sidebarFilterSSH && ctrlDown() && !shiftDown() && !keyDownAsync(0x12) {
				d.toggleSSHSidebar()
				return 0
			}
		case vkEscape: // Esc：清空并恢复完整列表
			d.clearSidebarFilter(kind)
			return 0
		case vkReturn: // Enter：回到主工作区继续操作
			if d.hwnd != 0 {
				wapi.SetFocus(d.hwnd)
			}
			return 0
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// ---------- 页签过滤（历史 / 环境） ----------

// apiHistoryFiltered 返回命中关键词的历史条目下标（方法/URL/状态码/标签）。
func (a *apiState) apiHistoryFiltered() []int {
	q := lowerTrim(a.sidebarSearch)
	entries := a.historyEntries()
	if q == "" {
		out := make([]int, len(entries))
		for i := range entries {
			out[i] = i
		}
		return out
	}
	var out []int
	for i, e := range entries {
		hay := lowerTrim(e.method + " " + e.url + " " + e.label + " " + itoa(e.code))
		if sidebarFilterContains(hay, q) {
			out = append(out, i)
		}
	}
	return out
}

// apiEnvFiltered 返回命中关键词的环境下标（名称/变量键）。
func (a *apiState) apiEnvFiltered() []int {
	q := lowerTrim(a.sidebarSearch)
	var out []int
	for i, env := range a.environments {
		if q == "" {
			out = append(out, i)
			continue
		}
		hay := lowerTrim(env.name)
		for _, v := range env.vars {
			hay += " " + lowerTrim(v.key)
		}
		if sidebarFilterContains(hay, q) {
			out = append(out, i)
		}
	}
	return out
}

// lowerTrim 归一化关键词（小写去首尾空白）。
func lowerTrim(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// sidebarFilterContains 报告已小写的 haystack 是否包含已小写的 needle。
func sidebarFilterContains(hay, needle string) bool {
	if needle == "" {
		return true
	}
	return strings.Contains(hay, needle)
}

func (d *nativeWindow) paintExplorerSearch(dc uintptr, r wapi.RECT, pal v4Palette, kind, clearAction string) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	p, px := d.painter, d.px
	// 聚焦时使用主题强调色描边（与原生 EDIT 焦点一致）。
	focused := false
	if h := d.sidebarFilterEdit(kind); h != 0 {
		if f, _, _ := uiaNativeFocus.Call(); f == h {
			focused = true
		}
	}
	border := pal.BorderStrong
	if focused {
		border = pal.Accent
	}
	aaFillRoundRect(dc, p, r, px(7), d.ideSearchFill())
	aaStrokeRoundRect(dc, p, r, px(7), border, condI32(focused, 2, 1))
	iconR := box(r.Left+px(9), r.Top+(r.Bottom-r.Top-px(13))/2, px(13), px(13))
	v4SearchIcon(dc, iconR, pal.Text3)
	text := d.sidebarFilterKeyword(kind)
	clear := box(r.Right-px(26), r.Top+(r.Bottom-r.Top-px(18))/2, px(18), px(18))
	if d.sidebarFilterEditActive(kind) {
		// 文字与占位词由原生 EDIT 绘制，避免与自绘文字重影。
		if text != "" {
			if d.hoverIn(clear) {
				aaFillRoundRect(dc, p, clear, px(4), pal.Surface4)
			}
			aaLine(dc, clear.Left+px(5), clear.Top+px(5), clear.Right-px(5), clear.Bottom-px(5), pal.Text3, 1.3)
			aaLine(dc, clear.Left+px(5), clear.Bottom-px(5), clear.Right-px(5), clear.Top+px(5), pal.Text3, 1.3)
			d.hits.addFocus(clear, act(clearAction, "", 0), "清空筛选")
		}
		return
	}
	// 无原生控件（离屏/测试）时退化为自绘文字与占位词。
	textR := box(iconR.Right+px(6), r.Top, r.Right-iconR.Right-px(14), r.Bottom-r.Top)
	if text == "" {
		p.textLeft(dc, textR, p.status, pal.Text3, d.sidebarFilterCue(kind))
	} else {
		p.textLeft(dc, textR, p.status, pal.Text, objectSearchVisibleTail(dc, p.status, text, textR.Right-textR.Left))
	}
}
