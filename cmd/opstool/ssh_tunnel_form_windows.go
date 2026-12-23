package main

// ssh_tunnel_form_windows.go · SSH 隧道表单模态（仅表单与字段映射）。
//
// 复用 ModalDialogFrame 遮罩/卡片底座、FlatRoundedEdit 单行 EDIT 与语义令牌。
// initial.ID 为空表示新建，ID 由 save 回调生成；取消、Esc 或点遮罩不调用 save。

import (
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
)

const (
	tunnelFormHeader   = 56
	tunnelFormFooter   = 60
	tunnelFormRowStep  = 36
	tunnelFormLabelW   = 96
	tunnelFormCardW    = 560
	tunnelFormButtonW  = 104
	tunnelFormCancelW  = 80
	tunnelFormButtonH  = 32
	tunnelFormSubclass = 80
	tunnelFormEditID   = 79
)

var (
	tunnelFormStates     = sync.Map{} // hwnd -> *tunnelFormState
	tunnelFormEditKeys   = []string{"name", "bindAddr", "localPort", "remoteHost", "remotePort"}
	tunnelFormModeLabels = []string{"本地 (-L)", "远程 (-R)", "动态 (-D)"}
)

type tunnelFormState struct {
	d       *nativeWindow
	hwnd    uintptr
	initial ssh.TunnelSpec
	save    func(ssh.TunnelSpec) error

	name       string
	mode       ssh.TunnelMode
	hostID     string
	bindAddr   string
	localPort  string
	remoteHost string
	remotePort string
	autoStart  bool
	err        string

	edits     map[string]uintptr
	editOrder []string
	focused   string

	hoverTarget   string
	pressed       bool
	pressedTarget string
	trackingLeave bool
	disposed      bool
}

type tunnelFormLayout struct {
	headerH    int32
	footerH    int32
	footerTop  int32
	body       wapi.RECT
	rowTops    map[string]int32
	shells     map[string]wapi.RECT
	closeRect  wapi.RECT
	feedback   wapi.RECT
	cancelRect wapi.RECT
	saveRect   wapi.RECT
}

// editTunnelForm 打开 SSH 隧道表单。initial.ID 为空时按新建处理，ID 由 save 回调生成。
func (d *nativeWindow) editTunnelForm(initial ssh.TunnelSpec, save func(ssh.TunnelSpec) error) {
	if d == nil || d.hwnd == 0 || !ensureModalClass(d.instance) {
		return
	}
	d.ensureMainWindowVisibleForModal()
	d.hideSidebarFilterEdits()
	d.closeModal()
	if d.settingsDlg.open {
		d.closeSettings()
	}
	d.clearToast()

	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	cw, ch := client.Right, client.Bottom
	if cw <= 0 || ch <= 0 {
		return
	}
	width := d.px(tunnelFormCardW)
	rows := tunnelFormRowsForMode(ssh.TunnelLocal)
	height := d.px(tunnelFormHeader) + int32(len(rows))*d.px(tunnelFormRowStep) +
		d.px(16) + d.px(tunnelFormFooter)
	if maxH := int32(float64(ch) * 0.85); height > maxH && maxH > 0 {
		height = maxH
	}
	cardLocal := box((cw-width)/2, (ch-height)/2, width, height)
	x, y := origin.X+cardLocal.Left, origin.Y+cardLocal.Top
	x, y = clampRectToMonitorWork(d.hwnd, x, y, width, height)
	cardLocal = box(x-origin.X, y-origin.Y, width, height)

	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "", 0x80000000,
		origin.X, origin.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if backdrop != 0 {
		disableWindowTransitions(backdrop)
		modalOwners.Store(backdrop, d)
		d.paintModalBackdrop(backdrop, cardLocal, cw, ch, false)
	}
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), modalClass, "", modalWindowStyle(),
		x, y, width, height, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			releasePopupBuffer(backdrop)
			modalOwners.Delete(backdrop)
			procDestroyWindow.Call(backdrop)
		}
		return
	}
	disableWindowTransitions(hwnd)

	title := "新建隧道"
	if strings.TrimSpace(initial.ID) != "" {
		title = "编辑隧道"
	}
	d.modal = modalDialog{
		hwnd: hwnd, backdrop: backdrop, width: width, height: height, open: true,
		kind: modalInput, title: title, pressed: -1, hover: -1,
		connSegRects: map[string][]wapi.RECT{}, sshFooterBtns: map[string]wapi.RECT{},
	}
	s := newTunnelFormState(d, hwnd, initial, save)
	tunnelFormStates.Store(hwnd, s)
	modalOwners.Store(hwnd, d)
	d.tunnelFormBuildEdits(s)
	d.tunnelFormRelayoutEdits(s)
	editSubclass.Call(hwnd, syscall.NewCallback(tunnelFormCardSubclass), tunnelFormSubclass, hwnd)
	applyPopupRegion(hwnd, width, height, d.px(RadiusModal))
	procEnableWindow.Call(d.hwnd, 0)
	d.showModalPairFirstFrame(hwnd, backdrop, x, y, width, height, true, func(dc uintptr) {
		d.paintTunnelFormModal(s, dc)
	})
	if edit := s.edits["name"]; edit != 0 {
		wapi.SetFocus(edit)
	} else {
		wapi.SetFocus(hwnd)
	}
	wapi.SetForegroundWindow(hwnd)
}

func newTunnelFormState(d *nativeWindow, hwnd uintptr, initial ssh.TunnelSpec, save func(ssh.TunnelSpec) error) *tunnelFormState {
	mode := initial.Mode
	switch mode {
	case ssh.TunnelLocal, ssh.TunnelRemote, ssh.TunnelDynamic:
	default:
		mode = ssh.TunnelLocal
	}
	bind := strings.TrimSpace(initial.BindAddr)
	if bind == "" {
		bind = "127.0.0.1"
	}
	s := &tunnelFormState{
		d: d, hwnd: hwnd, initial: initial, save: save,
		name: strings.TrimSpace(initial.Name), mode: mode,
		hostID: strings.TrimSpace(initial.HostID), bindAddr: bind,
		autoStart: initial.AutoStart, edits: map[string]uintptr{},
	}
	if initial.LocalPort > 0 {
		s.localPort = strconv.Itoa(initial.LocalPort)
	}
	if initial.RemotePort > 0 {
		s.remotePort = strconv.Itoa(initial.RemotePort)
	}
	s.remoteHost = strings.TrimSpace(initial.RemoteHost)
	if mode == ssh.TunnelRemote {
		s.bindAddr = firstNonEmptyString(initial.LocalHost, "127.0.0.1")
	}
	return s
}

func tunnelFormRowsForMode(mode ssh.TunnelMode) []string {
	rows := []string{"name", "mode", "host", "bindAddr", "localPort"}
	if mode != ssh.TunnelDynamic {
		rows = append(rows, "remoteHost", "remotePort")
	}
	return append(rows, "autoStart")
}

func tunnelFormRows(s *tunnelFormState) []string {
	if s == nil {
		return tunnelFormRowsForMode(ssh.TunnelLocal)
	}
	return tunnelFormRowsForMode(s.mode)
}

func tunnelFormRowLabel(key string) string {
	switch key {
	case "name":
		return "名称"
	case "mode":
		return "模式"
	case "host":
		return "SSH 主机"
	case "bindAddr":
		return "监听地址"
	case "localPort":
		return "本地端口"
	case "remoteHost":
		return "远端主机"
	case "remotePort":
		return "远端端口"
	case "autoStart":
		return "自动启动"
	}
	return ""
}

func tunnelFormFieldValue(s *tunnelFormState, key string) string {
	if s == nil {
		return ""
	}
	switch key {
	case "name":
		return s.name
	case "bindAddr":
		return s.bindAddr
	case "localPort":
		return s.localPort
	case "remoteHost":
		return s.remoteHost
	case "remotePort":
		return s.remotePort
	}
	return ""
}

func tunnelFormSetFieldValue(s *tunnelFormState, key, value string) {
	if s == nil {
		return
	}
	switch key {
	case "name":
		s.name = value
	case "bindAddr":
		s.bindAddr = value
	case "localPort":
		s.localPort = value
	case "remoteHost":
		s.remoteHost = value
	case "remotePort":
		s.remotePort = value
	}
}

func (d *nativeWindow) tunnelFormLayout(s *tunnelFormState) tunnelFormLayout {
	m := &d.modal
	px := d.px
	l := tunnelFormLayout{
		headerH: px(tunnelFormHeader), footerH: px(tunnelFormFooter),
		rowTops: map[string]int32{}, shells: map[string]wapi.RECT{},
	}
	l.footerTop = m.height - l.footerH
	bodyTop := l.headerH
	bodyBottom := max(bodyTop, l.footerTop)
	l.body = box(0, bodyTop, m.width, bodyBottom-bodyTop)
	contentTop := l.body.Top + px(8)
	rowH := px(tunnelFormRowStep)
	labelW := px(tunnelFormLabelW)
	fieldX := px(24) + labelW
	fieldW := max(0, m.width-px(24)-labelW-px(24))
	for i, key := range tunnelFormRows(s) {
		top := contentTop + int32(i)*rowH
		l.rowTops[key] = top
		l.shells[key] = box(fieldX, top+px(4), fieldW, px(30))
	}
	l.closeRect = box(m.width-px(38), px(14), px(28), px(28))
	btnY := l.footerTop + (l.footerH-px(tunnelFormButtonH))/2
	l.saveRect = box(m.width-px(24)-px(tunnelFormButtonW), btnY, px(tunnelFormButtonW), px(tunnelFormButtonH))
	l.cancelRect = box(l.saveRect.Left-px(8)-px(tunnelFormCancelW), btnY, px(tunnelFormCancelW), px(tunnelFormButtonH))
	l.feedback = box(px(24), l.footerTop+px(10), max(0, l.cancelRect.Left-px(12)-px(24)), l.footerH-px(20))
	return l
}

func (d *nativeWindow) tunnelFormBuildEdits(s *tunnelFormState) {
	cues := map[string]string{
		"name": "隧道名称", "bindAddr": "127.0.0.1", "localPort": "端口（1-65535）",
		"remoteHost": "目标主机或 IP", "remotePort": "端口（1-65535）",
	}
	for _, key := range tunnelFormEditKeys {
		edit := d.createFlatEdit(d.modal.hwnd, editAutoHScroll, flatEditUI)
		if edit == 0 {
			continue
		}
		setEditCue(edit, cues[key])
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(tunnelFormFieldValue(s, key)))))
		editSubclass.Call(edit, syscall.NewCallback(tunnelFormEditSubclass), tunnelFormEditID, d.modal.hwnd)
		showWindowNative.Call(edit, 0)
		s.edits[key] = edit
		s.editOrder = append(s.editOrder, key)
	}
}

func (d *nativeWindow) tunnelFormRelayoutEdits(s *tunnelFormState) {
	if s == nil || d == nil || d.modal.hwnd == 0 {
		return
	}
	l := d.tunnelFormLayout(s)
	places := make([]editPlacement, 0, len(s.editOrder))
	for _, key := range s.editOrder {
		edit := s.edits[key]
		if edit == 0 {
			continue
		}
		shell, ok := l.shells[key]
		inner := d.flatSingleLineRect(shell, flatEditUI, 0)
		visible := ok && inner.Right > inner.Left && inner.Bottom > inner.Top &&
			intersectRect(inner, l.body) != (wapi.RECT{})
		places = append(places, editPlacement{hwnd: edit, rect: inner, visible: visible})
	}
	d.deferRelayoutEdits(l.body, places, d.modal.hwnd)
}

func (d *nativeWindow) tunnelFormCommitEdits(s *tunnelFormState) {
	if s == nil {
		return
	}
	for _, key := range s.editOrder {
		edit := s.edits[key]
		if edit == 0 {
			continue
		}
		tunnelFormSetFieldValue(s, key, nativeEditText(edit))
	}
}

func (d *nativeWindow) tunnelFormInvalidate(s *tunnelFormState) {
	if d == nil || s == nil || s.disposed || s.hwnd == 0 {
		return
	}
	invalidatePopup(s.hwnd, nil)
}

func (d *nativeWindow) tunnelFormVisibleEditKeys(s *tunnelFormState) []string {
	rows := tunnelFormRows(s)
	keys := make([]string, 0, len(s.editOrder))
	for _, key := range s.editOrder {
		if hasTunnelFormRow(rows, key) {
			keys = append(keys, key)
		}
	}
	return keys
}

func hasTunnelFormRow(rows []string, want string) bool {
	for _, row := range rows {
		if row == want {
			return true
		}
	}
	return false
}

func (d *nativeWindow) tunnelFormCycleFocus(s *tunnelFormState, from uintptr, back bool) {
	keys := d.tunnelFormVisibleEditKeys(s)
	if len(keys) == 0 {
		return
	}
	idx := -1
	for i, key := range keys {
		if edit := s.edits[key]; edit != 0 && edit == from {
			idx = i
			break
		}
	}
	switch {
	case idx < 0 && back:
		idx = len(keys) - 1
	case idx < 0:
		idx = 0
	case back:
		idx = (idx - 1 + len(keys)) % len(keys)
	default:
		idx = (idx + 1) % len(keys)
	}
	if edit := s.edits[keys[idx]]; edit != 0 {
		wapi.SetFocus(edit)
	}
}

func (d *nativeWindow) tunnelFormSetMode(s *tunnelFormState, mode ssh.TunnelMode) {
	if s == nil || s.mode == mode {
		return
	}
	d.tunnelFormCommitEdits(s)
	if (mode == ssh.TunnelRemote) != (s.mode == ssh.TunnelRemote) {
		// 切换转发方向时不把原目标误当作监听地址。
		s.bindAddr = "127.0.0.1"
		s.remoteHost = ""
		if mode == ssh.TunnelRemote {
			s.remoteHost = "127.0.0.1"
		}
		for _, k := range []string{"bindAddr", "remoteHost"} {
			if e := s.edits[k]; e != 0 {
				wapi.SendMessageW(e, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(tunnelFormFieldValue(s, k)))))
			}
		}
	}
	s.mode = mode
	s.err = ""
	d.tunnelFormRelayoutEdits(s)
	if mode == ssh.TunnelDynamic {
		if focus, _, _ := settingsGetFocus.Call(); focus != 0 {
			for _, key := range []string{"remoteHost", "remotePort"} {
				if edit := s.edits[key]; edit != 0 && edit == focus {
					if next := s.edits["localPort"]; next != 0 {
						wapi.SetFocus(next)
					}
					break
				}
			}
		}
	}
	d.tunnelFormInvalidate(s)
}

func (d *nativeWindow) tunnelFormHostLabel(hostID string) (string, bool) {
	hostID = strings.TrimSpace(hostID)
	if d != nil && d.app != nil {
		for _, h := range d.app.ssh.hosts {
			if h.id == hostID {
				return h.name + "（" + h.host + "）", true
			}
		}
	}
	if hostID != "" {
		return hostID + "（未找到）", false
	}
	return "请选择已存 SSH 主机", false
}

func (d *nativeWindow) tunnelFormOpenHostMenu(s *tunnelFormState) {
	if s == nil {
		return
	}
	d.tunnelFormCommitEdits(s)
	items := []explorerMenuEntry{{section: true, label: "已存 SSH 主机"}}
	if d.app == nil || len(d.app.ssh.hosts) == 0 {
		items = append(items, explorerMenuEntry{label: "暂无已存 SSH 主机", disabled: true})
	} else {
		for _, h := range d.app.ssh.hosts {
			label := h.name + "（" + h.host + "）"
			if h.id == s.hostID {
				label = "● " + label
			}
			items = append(items, explorerMenuEntry{label: label, kind: "tunnel-host:" + h.id})
		}
	}
	var pt wapi.POINT
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	d.openContextMenu(items, pt.X, pt.Y, func(kind string) {
		if !strings.HasPrefix(kind, "tunnel-host:") || s.disposed {
			return
		}
		s.hostID = strings.TrimPrefix(kind, "tunnel-host:")
		s.err = ""
		d.tunnelFormInvalidate(s)
	})
}

func tunnelFormModeIndex(mode ssh.TunnelMode) int {
	switch mode {
	case ssh.TunnelRemote:
		return 1
	case ssh.TunnelDynamic:
		return 2
	default:
		return 0
	}
}

func tunnelFormModeAt(index int) ssh.TunnelMode {
	switch index {
	case 1:
		return ssh.TunnelRemote
	case 2:
		return ssh.TunnelDynamic
	default:
		return ssh.TunnelLocal
	}
}

func tunnelFormModeSegmentRect(r wapi.RECT, index int) wapi.RECT {
	n := len(tunnelFormModeLabels)
	segW := (r.Right - r.Left) / int32(n)
	x := r.Left + int32(index)*segW
	w := segW
	if index == n-1 {
		w = r.Right - x
	}
	return box(x, r.Top, w, r.Bottom-r.Top)
}

func (d *nativeWindow) tunnelFormTargetAt(s *tunnelFormState, x, y int32) string {
	if s == nil || d == nil {
		return ""
	}
	l := d.tunnelFormLayout(s)
	if inside(l.closeRect, x, y) {
		return "close"
	}
	if inside(l.saveRect, x, y) {
		return "save"
	}
	if inside(l.cancelRect, x, y) {
		return "cancel"
	}
	if modeRect, ok := l.shells["mode"]; ok {
		for i := range tunnelFormModeLabels {
			if inside(tunnelFormModeSegmentRect(modeRect, i), x, y) {
				return "mode:" + strconv.Itoa(i)
			}
		}
	}
	if hostRect, ok := l.shells["host"]; ok && inside(hostRect, x, y) {
		return "host"
	}
	if autoRect, ok := l.shells["autoStart"]; ok && inside(autoRect, x, y) {
		return "auto"
	}
	for _, key := range tunnelFormEditKeys {
		shell, ok := l.shells[key]
		if ok && inside(shell, x, y) {
			return "edit:" + key
		}
	}
	return ""
}

func (d *nativeWindow) tunnelFormActivate(s *tunnelFormState, target string) {
	if s == nil || target == "" {
		return
	}
	switch {
	case target == "close" || target == "cancel":
		d.tunnelFormClose(s)
	case target == "save":
		d.tunnelFormSave(s)
	case target == "host":
		d.tunnelFormOpenHostMenu(s)
	case target == "auto":
		s.autoStart = !s.autoStart
		s.err = ""
		d.tunnelFormInvalidate(s)
	case strings.HasPrefix(target, "mode:"):
		index, err := strconv.Atoi(strings.TrimPrefix(target, "mode:"))
		if err == nil {
			d.tunnelFormSetMode(s, tunnelFormModeAt(index))
		}
	case strings.HasPrefix(target, "edit:"):
		key := strings.TrimPrefix(target, "edit:")
		if hasTunnelFormRow(tunnelFormRows(s), key) {
			if edit := s.edits[key]; edit != 0 {
				wapi.SetFocus(edit)
			}
		}
	}
}

func (d *nativeWindow) tunnelFormSyncHover(s *tunnelFormState, target string) {
	if s == nil {
		return
	}
	if s.hoverTarget == target {
		return
	}
	s.hoverTarget = target
	if strings.HasPrefix(target, "mode:") {
		if index, err := strconv.Atoi(strings.TrimPrefix(target, "mode:")); err == nil {
			d.modal.connSegHoverGroup = "tunnelMode"
			d.modal.connSegHoverIndex = index
		}
	} else if d.modal.connSegHoverGroup == "tunnelMode" {
		d.modal.connSegHoverGroup = ""
		d.modal.connSegHoverIndex = -1
	}
	d.tunnelFormInvalidate(s)
}

func (d *nativeWindow) tunnelFormBuildSpec(s *tunnelFormState) (ssh.TunnelSpec, string) {
	spec := s.initial
	if strings.TrimSpace(s.name) == "" {
		return spec, "名称不能为空"
	}
	if strings.TrimSpace(s.hostID) == "" {
		return spec, "请选择已存 SSH 主机"
	}
	mode := s.mode
	switch mode {
	case ssh.TunnelLocal, ssh.TunnelRemote, ssh.TunnelDynamic:
	default:
		return spec, "未知隧道模式"
	}
	bind := strings.TrimSpace(s.bindAddr)
	if bind == "" {
		bind = "127.0.0.1"
	}
	localPort, err := strconv.Atoi(strings.TrimSpace(s.localPort))
	if err != nil || localPort < 1 || localPort > 65535 {
		return spec, "本地端口必须是 1-65535 的整数"
	}
	spec.ID = s.initial.ID
	spec.Name = strings.TrimSpace(s.name)
	spec.HostID = strings.TrimSpace(s.hostID)
	spec.Mode = mode
	spec.BindAddr = bind
	spec.LocalPort = localPort
	spec.AutoStart = s.autoStart
	if mode == ssh.TunnelDynamic {
		spec.RemoteHost = ""
		spec.RemotePort = 0
		spec.LocalHost = ""
		return spec, ""
	}
	remoteHost := strings.TrimSpace(s.remoteHost)
	if remoteHost == "" {
		return spec, "远端主机不能为空"
	}
	remotePort, err := strconv.Atoi(strings.TrimSpace(s.remotePort))
	if err != nil || remotePort < 1 || remotePort > 65535 {
		return spec, "远端端口必须是 1-65535 的整数"
	}
	spec.RemoteHost = remoteHost
	spec.RemotePort = remotePort
	spec.LocalHost = ""
	if mode == ssh.TunnelRemote {
		spec.LocalHost = bind
		spec.BindAddr = ""
	}
	return spec, ""
}

func (d *nativeWindow) tunnelFormSave(s *tunnelFormState) {
	if s == nil || s.disposed {
		return
	}
	d.tunnelFormCommitEdits(s)
	s.err = ""
	spec, problem := d.tunnelFormBuildSpec(s)
	if problem != "" {
		s.err = problem
		d.tunnelFormInvalidate(s)
		return
	}
	if s.save == nil {
		s.err = "保存回调未配置"
		d.tunnelFormInvalidate(s)
		return
	}
	if err := s.save(spec); err != nil {
		if !s.disposed {
			msg := strings.TrimSpace(err.Error())
			if msg == "" {
				msg = "保存失败"
			}
			s.err = msg
			d.tunnelFormInvalidate(s)
		}
		return
	}
	if !s.disposed {
		d.tunnelFormClose(s)
	}
}

func (d *nativeWindow) tunnelFormDispose(s *tunnelFormState) {
	if s == nil || s.disposed {
		return
	}
	s.disposed = true
	if s.hwnd != 0 {
		tunnelFormStates.Delete(s.hwnd)
	}
	s.edits = map[string]uintptr{}
	s.editOrder = nil
}

func (d *nativeWindow) tunnelFormClose(s *tunnelFormState) {
	if s == nil {
		return
	}
	hwnd := s.hwnd
	d.tunnelFormDispose(s)
	if d == nil || hwnd == 0 {
		return
	}
	if d.modal.hwnd == hwnd {
		d.closeModal()
	} else {
		procDestroyWindow.Call(hwnd)
	}
}

func tunnelFormCardSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var s *tunnelFormState
	if value, ok := tunnelFormStates.Load(hwnd); ok {
		s, _ = value.(*tunnelFormState)
	}
	var d *nativeWindow
	if s != nil {
		d = s.d
	}
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0133, 0x0138: // WM_CTLCOLOREDIT / WM_CTLCOLORSTATIC
		if d != nil {
			pal := d.ws()
			setTextColor.Call(wParam, colorRef(pal.Text))
			gdiSetBkColor.Call(wParam, colorRef(d.modalFieldFill()))
			return d.modalFieldBrush()
		}
	case 0x000F: // WM_PAINT
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && s != nil && d != nil && !s.disposed {
			popupPaintBuffered(hwnd, dc, d.modal.width, d.modal.height, func(mem uintptr) {
				d.paintTunnelFormModal(s, mem)
			})
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if s != nil && d != nil && !s.disposed {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			d.tunnelFormSyncHover(s, d.tunnelFormTargetAt(s, x, y))
			if !s.trackingLeave {
				s.trackingLeave = true
				trackPopupLeave(hwnd)
			}
		}
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		if s != nil && d != nil && !s.disposed {
			s.trackingLeave = false
			d.tunnelFormSyncHover(s, "")
		}
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		if s != nil && d != nil && !s.disposed {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			target := d.tunnelFormTargetAt(s, x, y)
			if target != "" {
				s.pressed = true
				s.pressedTarget = target
				procSetCapture.Call(hwnd)
				return 0
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if s != nil && d != nil && !s.disposed {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if s.pressed {
				s.pressed = false
				procReleaseCapture.Call()
				target := d.tunnelFormTargetAt(s, x, y)
				if target != "" && target == s.pressedTarget {
					d.tunnelFormActivate(s, target)
				}
				return 0
			}
		}
		return 0
	case 0x0020: // WM_SETCURSOR
		if s != nil && d != nil && !s.disposed {
			var pt wapi.POINT
			if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
				procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
				if d.tunnelFormTargetAt(s, pt.X, pt.Y) != "" {
					procSetCursor.Call(loadCursorID(32649)) // IDC_HAND
				} else {
					procSetCursor.Call(loadCursorID(32512)) // IDC_ARROW
				}
			}
			return 1
		}
	case 0x0100: // WM_KEYDOWN
		if s != nil && d != nil && !s.disposed {
			switch wParam {
			case vkEscape:
				d.tunnelFormClose(s)
				return 0
			case vkReturn:
				d.tunnelFormSave(s)
				return 0
			case 0x09:
				d.tunnelFormCommitEdits(s)
				d.tunnelFormCycleFocus(s, 0, shiftDown())
				return 0
			}
		}
	case 0x0010: // WM_CLOSE
		if s != nil && d != nil && !s.disposed {
			d.tunnelFormClose(s)
			return 0
		}
	case 0x0082: // WM_NCDESTROY
		if value, ok := tunnelFormStates.Load(hwnd); ok {
			if state, _ := value.(*tunnelFormState); state != nil {
				state.disposed = true
				state.edits = map[string]uintptr{}
				state.editOrder = nil
			}
			tunnelFormStates.Delete(hwnd)
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

func tunnelFormEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var s *tunnelFormState
	if value, ok := tunnelFormStates.Load(ref); ok {
		s, _ = value.(*tunnelFormState)
	}
	var d *nativeWindow
	if s != nil {
		d = s.d
	}
	if d != nil && s != nil && !s.disposed {
		switch msg {
		case 0x0007: // WM_SETFOCUS
			for _, key := range s.editOrder {
				if s.edits[key] == hwnd {
					s.focused = key
					break
				}
			}
			d.tunnelFormInvalidate(s)
		case 0x0008: // WM_KILLFOCUS
			for _, key := range s.editOrder {
				if s.edits[key] == hwnd {
					tunnelFormSetFieldValue(s, key, nativeEditText(hwnd))
					if s.focused == key {
						s.focused = ""
					}
					break
				}
			}
			d.tunnelFormInvalidate(s)
		case 0x0100: // WM_KEYDOWN
			switch wParam {
			case 0x0D: // Enter -> 保存
				d.tunnelFormSave(s)
				return 0
			case 0x1B: // Esc -> 取消
				d.tunnelFormClose(s)
				return 0
			case 0x09: // Tab
				d.tunnelFormCommitEdits(s)
				d.tunnelFormCycleFocus(s, hwnd, shiftDown())
				return 0
			}
		case 0x0300: // WM_CHAR
			if s.err != "" {
				s.err = ""
			}
			d.tunnelFormInvalidate(s)
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (d *nativeWindow) paintTunnelFormModal(s *tunnelFormState, dc uintptr) {
	if d == nil || s == nil || s.disposed {
		return
	}
	m := &d.modal
	p, pal, px := d.painter, d.ws(), d.px
	r := box(0, 0, m.width, m.height)
	if m.connSegRects == nil {
		m.connSegRects = map[string][]wapi.RECT{}
	}
	l := d.tunnelFormLayout(s)
	p.fillRect(dc, r, pal.Surface)
	radius := px(RadiusModal)
	d.paintFormCorners(dc, radius)
	aaFillRoundRect(dc, p, r, radius, pal.Surface)
	aaStrokeRoundRect(dc, p, r, radius, pal.Border, 1)

	// 标题与统一 28×28 关闭按钮。
	p.textLeft(dc, box(px(24), px(18), r.Right-px(72), px(30)), p.panelTitle, pal.Text, m.title)
	closeInk := pal.Text3
	if s.hoverTarget == "close" {
		aaFillRoundRect(dc, p, l.closeRect, px(7), blendColor(pal.Surface, pal.Text, 0.08))
		closeInk = pal.Text
	}
	xr := box(l.closeRect.Left+px(9), l.closeRect.Top+px(9), px(10), px(10))
	aaLine(dc, xr.Left, xr.Top, xr.Right, xr.Bottom, closeInk, 1.3)
	aaLine(dc, xr.Right, xr.Top, xr.Left, xr.Bottom, closeInk, 1.3)
	drawCrispHLine(p, dc, px(20), l.headerH, r.Right-px(20), pal.Border)

	// 表单体。
	saved := clipToRect(dc, l.body)
	labelW := px(tunnelFormLabelW)
	for _, key := range tunnelFormRows(s) {
		top, ok := l.rowTops[key]
		if !ok {
			continue
		}
		label := tunnelFormRowLabel(key)
		if s.mode == ssh.TunnelRemote {
			switch key {
			case "bindAddr":
				label = "本地目标主机"
			case "localPort":
				label = "本地目标端口"
			case "remoteHost":
				label = "远端监听地址"
			case "remotePort":
				label = "远端监听端口"
			}
		}
		if label != "" {
			p.textLeft(dc, box(px(24), top, labelW-px(14), px(28)), p.table, pal.Text2, label)
		}
		shell := l.shells[key]
		switch key {
		case "mode":
			d.paintConnSegmented(dc, "tunnelMode", shell, tunnelFormModeLabels,
				tunnelFormModeIndex(s.mode), pal)
		case "host":
			d.paintModalFieldShell(dc, shell, false, px)
			label, found := d.tunnelFormHostLabel(s.hostID)
			ink := pal.Text3
			if found {
				ink = pal.Text
			} else if strings.TrimSpace(s.hostID) != "" {
				ink = pal.RedHard
			}
			textRect := box(shell.Left+px(10), shell.Top, shell.Right-shell.Left-px(42), shell.Bottom-shell.Top)
			p.textLeft(dc, textRect, p.body, ink, label)
			p.textCenter(dc, box(shell.Right-px(30), shell.Top, px(24), shell.Bottom-shell.Top),
				p.body, pal.Text3, "▾")
		case "autoStart":
			boxR := box(shell.Left, top+px(10), px(16), px(16))
			if s.autoStart {
				aaFillRoundRect(dc, p, boxR, px(3), pal.Accent)
				aaLine(dc, boxR.Left+px(4), boxR.Top+px(8),
					boxR.Left+px(7), boxR.Top+px(11), themeWhite, 1.5)
				aaLine(dc, boxR.Left+px(7), boxR.Top+px(11),
					boxR.Left+px(12), boxR.Top+px(5), themeWhite, 1.5)
			} else {
				aaStrokeRoundRect(dc, p, boxR, px(3), pal.BorderStrong, 1)
			}
			p.textLeft(dc, box(shell.Left+px(24), shell.Top, shell.Right-shell.Left-px(24), shell.Bottom-shell.Top),
				p.body, pal.Text2, "启动应用时自动启动该隧道")
		default:
			d.paintModalFieldShell(dc, shell, s.focused == key, px)
		}
	}
	restoreClip(dc, saved)

	// 底栏：错误反馈 + 取消/保存。
	drawCrispHLine(p, dc, 0, l.footerTop, r.Right, pal.Border)
	if s.err != "" {
		p.textWrapped(dc, l.feedback, p.status, pal.RedHard, s.err)
	}
	if s.hoverTarget == "cancel" {
		aaFillRoundRect(dc, p, l.cancelRect, px(RadiusControl), pal.Surface2)
	}
	d.paintConnOutlineBtn(dc, l.cancelRect, "取消", pal)
	okColor := pal.Accent
	if s.hoverTarget == "save" {
		okColor = blendColor(okColor, pal.Surface, 0.12)
	}
	aaFillRoundRect(dc, p, l.saveRect, px(RadiusControl), okColor)
	p.textCenter(dc, l.saveRect, p.bodyStrong, themeWhite, "保存")
}
