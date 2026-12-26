package main

// api_network_modal_windows.go · API 请求级网络设置弹窗（ModalDialogFrame）。
//
// 直连 / HTTP·SOCKS5 代理 / SSH 隧道三选一；TLS 校验默认严格，
// 跳过校验仅作为按次请求选项，以琥珀警示明确风险，绝不污染共享 Transport。

import (
	"strings"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"

	"opstool/internal/core/apicfg"
)

const (
	apiNetModalWidth  = 560
	apiNetModalHeight = 690
	apiNetHeaderH     = 60
	apiNetFooterH     = 68
	apiNetPadX        = 24
	apiNetFieldH      = 36
)

var apiNetModeOrder = []string{"direct", "proxy", "ssh"}
var apiNetModeLabels = []string{"直连", "HTTP / SOCKS5 代理", "SSH 隧道"}

// apiNetworkForm 是弹窗内的可回滚草稿。
type apiNetworkForm struct {
	mode              string
	proxyURL          string
	insecureTLS       bool
	sshRoute          string
	noFollowRedirects bool
	clientCertPath    string
	clientKeyPath     string
	clientKeyPassRef  string
	err               string
}

// apiNetworkModalState 仅保存原生 EDIT 句柄与自绘命中区。
type apiNetworkModalState struct {
	proxyEdit     uintptr
	certEdit      uintptr
	keyEdit       uintptr
	passEdit      uintptr
	seg           wapi.RECT
	proxyLabel    wapi.RECT
	proxyShell    wapi.RECT
	proxyInner    wapi.RECT
	directCard    wapi.RECT
	sshCard       wapi.RECT
	sshPickRect   wapi.RECT
	insecureRect  wapi.RECT
	noFollowRect  wapi.RECT
	certLabel     wapi.RECT
	certShell     wapi.RECT
	certInner     wapi.RECT
	certBrowse    wapi.RECT
	keyLabel      wapi.RECT
	keyShell      wapi.RECT
	keyInner      wapi.RECT
	keyBrowse     wapi.RECT
	passLabel     wapi.RECT
	passShell     wapi.RECT
	passInner     wapi.RECT
	clearCertRect wapi.RECT
	mtlsTitle     wapi.RECT
	mtlsHint      wapi.RECT
	errRect       wapi.RECT
	cancelRect    wapi.RECT
	saveRect      wapi.RECT
}

func apiNetModeIndex(mode string) int {
	for i, m := range apiNetModeOrder {
		if m == mode {
			return i
		}
	}
	return 0
}

// apiNetworkExportLabel 生成请求详情里的出口摘要。
func apiNetworkExportLabel(a *apiState) string {
	if a == nil {
		return "直连"
	}
	if strings.TrimSpace(a.proxyURL) != "" {
		return "代理 · " + truncateStr(strings.TrimSpace(a.proxyURL), 42)
	}
	if strings.TrimSpace(a.sshRoute) != "" {
		return "SSH 隧道 · " + strings.TrimSpace(a.sshRoute)
	}
	return "直连"
}

func (d *nativeWindow) apiNetworkDraftFromState() apiNetworkForm {
	a := &d.app.api
	f := apiNetworkForm{
		mode:              "direct",
		proxyURL:          a.proxyURL,
		insecureTLS:       a.insecureTLS,
		sshRoute:          a.sshRoute,
		noFollowRedirects: a.noFollowRedirects,
		clientCertPath:    a.clientCertPath,
		clientKeyPath:     a.clientKeyPath,
		clientKeyPassRef:  a.clientKeyPassRef,
	}
	switch {
	case strings.TrimSpace(a.proxyURL) != "":
		f.mode = "proxy"
	case strings.TrimSpace(a.sshRoute) != "":
		f.mode = "ssh"
	}
	return f
}

// openAPINetworkModal 创建 ModalDialogFrame 并挂载代理地址 FlatRoundedEdit。
func (d *nativeWindow) openAPINetworkModal() {
	if d == nil || d.hwnd == 0 || !ensureModalClass(d.instance) {
		return
	}
	d.ensureMainWindowVisibleForModal()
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
	width, desired := d.px(apiNetModalWidth), d.px(apiNetModalHeight)
	maxH := int32(float64(ch) * 0.85)
	height := desired
	if height > maxH && maxH > 0 {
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
		d.paintModalBackdrop(backdrop, cardLocal, cw, ch, true)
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
	draft := d.apiNetworkDraftFromState()
	ui := &apiNetworkModalState{}
	d.modal = modalDialog{
		hwnd: hwnd, backdrop: backdrop, width: width, height: height, open: true,
		kind: modalAPINetwork, title: "网络与 TLS", pressed: -1, hover: -1,
		network: &draft, networkUI: ui,
		connSegRects: map[string][]wapi.RECT{},
	}
	l := d.apiNetworkModalLayout()
	ui.seg, ui.proxyLabel, ui.proxyShell = l.seg, l.proxyLabel, l.proxyShell
	ui.directCard, ui.sshCard, ui.insecureRect = l.directCard, l.sshCard, l.insecureRect
	ui.noFollowRect = l.noFollowRect
	ui.certLabel, ui.certShell, ui.certBrowse = l.certLabel, l.certShell, l.certBrowse
	ui.keyLabel, ui.keyShell, ui.keyBrowse = l.keyLabel, l.keyShell, l.keyBrowse
	ui.passLabel, ui.passShell, ui.clearCertRect = l.passLabel, l.passShell, l.clearCertRect
	ui.mtlsTitle, ui.mtlsHint = l.mtlsTitle, l.mtlsHint
	ui.errRect, ui.cancelRect, ui.saveRect = l.errRect, l.cancelRect, l.saveRect
	ui.proxyInner = d.flatSingleLineRect(l.proxyShell, flatEditUI, 0)
	ui.proxyEdit = d.createFlatEdit(hwnd, editAutoHScroll, flatEditUI)
	if ui.proxyEdit != 0 {
		d.layoutFlatSingleLineEdit(ui.proxyEdit, l.proxyShell, flatEditUI, 0)
		wapi.SendMessageW(ui.proxyEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(draft.proxyURL))))
		setEditCue(ui.proxyEdit, "http://127.0.0.1:7890 或 socks5://127.0.0.1:1080（支持 {{变量}}）")
		editSubclass.Call(ui.proxyEdit, apiNetworkEditCallback, 92, hwnd)
		if draft.mode != "proxy" {
			// createFlatEdit 默认 WS_VISIBLE；直连/SSH 态首帧前必须先隐藏，避免浮盖卡片。
			wapi.ShowWindow(ui.proxyEdit, xcc.SW_HIDE)
		}
	}
	ui.certEdit = d.createFlatEdit(hwnd, editAutoHScroll, flatEditUI)
	if ui.certEdit != 0 {
		d.layoutFlatSingleLineEdit(ui.certEdit, l.certShell, flatEditUI, 0)
		wapi.SendMessageW(ui.certEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(draft.clientCertPath))))
		setEditCue(ui.certEdit, "客户端证书 PEM/CRT 路径")
		editSubclass.Call(ui.certEdit, apiNetworkEditCallback, 93, hwnd)
	}
	ui.keyEdit = d.createFlatEdit(hwnd, editAutoHScroll, flatEditUI)
	if ui.keyEdit != 0 {
		d.layoutFlatSingleLineEdit(ui.keyEdit, l.keyShell, flatEditUI, 0)
		wapi.SendMessageW(ui.keyEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(draft.clientKeyPath))))
		setEditCue(ui.keyEdit, "客户端私钥 PEM/KEY 路径")
		editSubclass.Call(ui.keyEdit, apiNetworkEditCallback, 94, hwnd)
	}
	ui.passEdit = d.createFlatEdit(hwnd, editAutoHScroll, flatEditUI)
	if ui.passEdit != 0 {
		d.layoutFlatSingleLineEdit(ui.passEdit, l.passShell, flatEditUI, 0)
		wapi.SendMessageW(ui.passEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(draft.clientKeyPassRef))))
		setEditCue(ui.passEdit, "私钥口令的凭据引用（可选，不填明文）")
		editSubclass.Call(ui.passEdit, apiNetworkEditCallback, 95, hwnd)
	}
	// 按首帧实际高度/视口一次性定位并精裁全部 EDIT（越界隐藏，绝不穿透底栏）。
	d.apiNetworkRelayoutEdits(0)
	modalOwners.Store(hwnd, d)
	procEnableWindow.Call(d.hwnd, 0)
	d.showAssetFormFirstFrame(hwnd, backdrop, x, y)
	if draft.mode == "proxy" && ui.proxyEdit != 0 {
		wapi.SetFocus(ui.proxyEdit)
	}
}

type apiNetworkModalLayout struct {
	seg, hint                           wapi.RECT
	proxyLabel, proxyShell              wapi.RECT
	directCard, sshCard                 wapi.RECT
	insecureRect                        wapi.RECT
	warningRect                         wapi.RECT
	noFollowRect                        wapi.RECT
	mtlsTitle, mtlsHint                 wapi.RECT
	certLabel, certShell, certBrowse    wapi.RECT
	keyLabel, keyShell, keyBrowse       wapi.RECT
	passLabel, passShell, clearCertRect wapi.RECT
	bodyViewport                        wapi.RECT
	contentH, scrollY                   int32
	footerTop                           int32
	errRect, cancelRect, saveRect       wapi.RECT
}

// apiNetworkModalLayout 是弹窗唯一布局真源：先钳位 scrollY 再算全部正文矩形，
// 正文矩形已含 -scrollY 偏移；footer 固定不动，bodyViewport 为正文滚动裁剪区。
func (d *nativeWindow) apiNetworkModalLayout() apiNetworkModalLayout {
	w, h := d.modal.width, d.modal.height
	if w == 0 || h == 0 {
		w, h = d.px(apiNetModalWidth), d.px(apiNetModalHeight)
	}
	px := d.px
	l := apiNetworkModalLayout{}
	bodyTop := px(apiNetHeaderH)
	bodyBottom := h - px(apiNetFooterH)
	if bodyBottom < bodyTop {
		bodyBottom = bodyTop
	}
	l.bodyViewport = box(0, bodyTop, w, bodyBottom-bodyTop)
	// 内容总高度自 bodyTop 起算（未滚动底边 px(590) + 底部留白 px(16)），与 scrollY 无关。
	l.contentH = px(606) - bodyTop
	viewH := bodyBottom - bodyTop
	maxScroll := max(int32(0), l.contentH-viewH)
	if d.modal.networkScrollY > maxScroll {
		d.modal.networkScrollY = maxScroll
	}
	if d.modal.networkScrollY < 0 {
		d.modal.networkScrollY = 0
	}
	l.scrollY = d.modal.networkScrollY
	shift := func(r wapi.RECT) wapi.RECT { return box(r.Left, r.Top-l.scrollY, r.Right-r.Left, r.Bottom-r.Top) }

	l.seg = shift(box(px(apiNetPadX), px(70), w-px(2*apiNetPadX), px(32)))
	l.hint = shift(box(px(apiNetPadX), px(110), w-px(2*apiNetPadX), px(28)))
	l.proxyLabel = shift(box(px(apiNetPadX), px(150), w-px(2*apiNetPadX), px(20)))
	l.proxyShell = shift(box(px(apiNetPadX), px(174), w-px(2*apiNetPadX), px(apiNetFieldH)))
	l.directCard = shift(box(px(apiNetPadX), px(150), w-px(2*apiNetPadX), px(76)))
	l.sshCard = shift(box(px(apiNetPadX), px(150), w-px(2*apiNetPadX), px(76)))
	l.insecureRect = shift(box(px(apiNetPadX), px(228), w-px(2*apiNetPadX), px(54)))
	l.warningRect = shift(box(px(apiNetPadX), px(288), w-px(2*apiNetPadX), px(42)))
	l.noFollowRect = shift(box(px(apiNetPadX), px(338), w-px(2*apiNetPadX), px(40)))
	l.mtlsTitle = shift(box(px(apiNetPadX), px(386), w-px(2*apiNetPadX), px(20)))
	l.mtlsHint = shift(box(px(apiNetPadX), px(406), w-px(2*apiNetPadX), px(18)))
	l.certLabel = shift(box(px(apiNetPadX), px(428), w-px(2*apiNetPadX), px(18)))
	l.certShell = shift(box(px(apiNetPadX), px(448), w-px(2*apiNetPadX)-px(80), px(30)))
	l.certBrowse = box(l.certShell.Right+px(6), l.certShell.Top, px(74), px(30))
	l.keyLabel = shift(box(px(apiNetPadX), px(484), w-px(2*apiNetPadX), px(18)))
	l.keyShell = shift(box(px(apiNetPadX), px(504), w-px(2*apiNetPadX)-px(80), px(30)))
	l.keyBrowse = box(l.keyShell.Right+px(6), l.keyShell.Top, px(74), px(30))
	l.passLabel = shift(box(px(apiNetPadX), px(540), w-px(2*apiNetPadX), px(18)))
	l.passShell = shift(box(px(apiNetPadX), px(560), w-px(2*apiNetPadX)-px(100), px(30)))
	l.clearCertRect = box(l.passShell.Right+px(8), l.passShell.Top, px(92), px(30))
	l.footerTop = h - px(apiNetFooterH)
	l.errRect = box(px(apiNetPadX), l.footerTop+px(4), w-px(2*apiNetPadX), px(26))
	l.saveRect = box(w-px(apiNetPadX)-px(104), l.footerTop+px(34), px(104), px(30))
	l.cancelRect = box(l.saveRect.Left-px(8)-px(76), l.footerTop+px(34), px(76), px(30))
	return l
}

// apiNetworkRelayoutEdits 原子同步 4 个原生 EDIT 的位置/显隐并按 bodyViewport 精裁。
// repaintParent 传 0 时只移动/裁剪子窗（可在 paint 内安全调用，避免 WM_PAINT 递归）。
func (d *nativeWindow) apiNetworkRelayoutEdits(repaintParent uintptr) {
	if d.modal.kind != modalAPINetwork || d.modal.networkUI == nil {
		return
	}
	l := d.apiNetworkModalLayout()
	ui := d.modal.networkUI
	view := l.bodyViewport
	proxyOK := d.modal.network == nil || d.modal.network.mode == "proxy"
	places := make([]editPlacement, 0, 4)
	add := func(h uintptr, shell wapi.RECT, modeOK bool) {
		if h == 0 {
			return
		}
		inner := d.flatSingleLineRect(shell, flatEditUI, 0)
		visible := modeOK && inner.Right > inner.Left && inner.Bottom > inner.Top &&
			rectIntersectionArea(inner, view) > 0
		places = append(places, editPlacement{hwnd: h, rect: inner, visible: visible})
	}
	proxyInner := d.flatSingleLineRect(l.proxyShell, flatEditUI, 0)
	certInner := d.flatSingleLineRect(l.certShell, flatEditUI, 0)
	keyInner := d.flatSingleLineRect(l.keyShell, flatEditUI, 0)
	passInner := d.flatSingleLineRect(l.passShell, flatEditUI, 0)
	add(ui.proxyEdit, l.proxyShell, proxyOK)
	add(ui.certEdit, l.certShell, true)
	add(ui.keyEdit, l.keyShell, true)
	add(ui.passEdit, l.passShell, true)
	ui.proxyInner, ui.certInner, ui.keyInner, ui.passInner = proxyInner, certInner, keyInner, passInner
	d.deferRelayoutEdits(view, places, repaintParent)
}

// apiNetworkModalWheel 按滚轮方向滚动正文（delta > 0 向上滚，delta < 0 向下滚）。
func (d *nativeWindow) apiNetworkModalWheel(delta int32) {
	if d == nil || !d.modal.open || d.modal.kind != modalAPINetwork {
		return
	}
	l := d.apiNetworkModalLayout()
	viewH := l.bodyViewport.Bottom - l.bodyViewport.Top
	maxScroll := max(int32(0), l.contentH-viewH)
	if maxScroll <= 0 {
		return
	}
	step := d.px(28)
	if delta > 0 {
		step = -step
	}
	next := max(int32(0), min(maxScroll, d.modal.networkScrollY+step))
	if next != d.modal.networkScrollY {
		d.modal.networkScrollY = next
		d.apiNetworkRelayoutEdits(0)
		d.invalidateAPINetworkModal()
	}
}

var apiNetworkEditCallback = syscall.NewCallback(apiNetworkEditSubclass)

func apiNetworkEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	if d != nil && d.modal.kind == modalAPINetwork && d.modal.network != nil {
		switch msg {
		case 0x0007: // WM_SETFOCUS
			d.invalidateAPINetworkModal()
		case 0x0008: // WM_KILLFOCUS
			d.apiNetworkSyncDraftFromEdits()
			d.invalidateAPINetworkModal()
		case 0x0100: // WM_KEYDOWN
			switch wParam {
			case vkReturn:
				d.apiNetworkSyncDraftFromEdits()
				d.apiNetworkModalSave()
				return 0
			case vkEscape:
				d.closeModal()
				return 0
			}
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	if d != nil && d.modal.kind == modalAPINetwork && d.modal.network != nil {
		switch msg {
		case 0x0102, 0x0300, 0x0302, 0x0303, 0x0304:
			d.apiNetworkSyncDraftFromEdits()
			d.invalidateAPINetworkModal()
		}
	}
	return ret
}

func (d *nativeWindow) apiNetworkSyncDraftFromEdits() {
	if d.modal.network == nil || d.modal.networkUI == nil {
		return
	}
	if edit := d.modal.networkUI.proxyEdit; edit != 0 {
		d.modal.network.proxyURL = nativeEditText(edit)
	}
	if edit := d.modal.networkUI.certEdit; edit != 0 {
		d.modal.network.clientCertPath = nativeEditText(edit)
	}
	if edit := d.modal.networkUI.keyEdit; edit != 0 {
		d.modal.network.clientKeyPath = nativeEditText(edit)
	}
	if edit := d.modal.networkUI.passEdit; edit != 0 {
		d.modal.network.clientKeyPassRef = nativeEditText(edit)
	}
}

func (d *nativeWindow) invalidateAPINetworkModal() {
	if d.modal.hwnd != 0 {
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) apiNetworkDestroyEdits() {
	if d.modal.networkUI == nil {
		return
	}
	if d.modal.networkUI.proxyEdit != 0 {
		procDestroyWindow.Call(d.modal.networkUI.proxyEdit)
	}
	if d.modal.networkUI.certEdit != 0 {
		procDestroyWindow.Call(d.modal.networkUI.certEdit)
	}
	if d.modal.networkUI.keyEdit != 0 {
		procDestroyWindow.Call(d.modal.networkUI.keyEdit)
	}
	if d.modal.networkUI.passEdit != 0 {
		procDestroyWindow.Call(d.modal.networkUI.passEdit)
	}
	d.modal.networkUI.proxyEdit = 0
	d.modal.networkUI.certEdit, d.modal.networkUI.keyEdit, d.modal.networkUI.passEdit = 0, 0, 0
}

func (d *nativeWindow) apiNetworkSetMode(mode string) {
	f := d.modal.network
	if f == nil || apiNetModeIndex(mode) < 0 {
		return
	}
	d.apiNetworkSyncDraftFromEdits()
	f.mode = mode
	f.err = ""
	if mode == "ssh" && strings.TrimSpace(f.sshRoute) == "" && len(d.app.ssh.hosts) > 0 {
		f.sshRoute = d.app.ssh.hosts[0].id
	}
	d.apiNetworkRelayoutEdits(0)
	d.invalidateAPINetworkModal()
}

// apiNetworkModalSave 校验草稿并写回当前请求（含活动请求规格以便保存落盘）。
func (d *nativeWindow) apiNetworkModalSave() {
	f := d.modal.network
	if f == nil {
		return
	}
	d.apiNetworkSyncDraftFromEdits()
	proxy := strings.TrimSpace(f.proxyURL)
	switch f.mode {
	case "proxy":
		if proxy == "" {
			f.err = "请填写代理地址，例如 http://127.0.0.1:7890"
			d.invalidateAPINetworkModal()
			return
		}
		if !strings.Contains(proxy, "{{") {
			if msg := apicfg.ValidateProxyAddress(proxy); msg != "" {
				f.err = msg
				d.invalidateAPINetworkModal()
				return
			}
		}
	case "ssh":
		if strings.TrimSpace(f.sshRoute) == "" && len(d.app.ssh.hosts) > 0 {
			f.sshRoute = d.app.ssh.hosts[0].id
		}
		if strings.TrimSpace(f.sshRoute) == "" {
			f.err = "请选择 SSH 隧道主机，或改用直连/代理"
			d.invalidateAPINetworkModal()
			return
		}
	}
	certPath, keyPath := strings.TrimSpace(f.clientCertPath), strings.TrimSpace(f.clientKeyPath)
	if (certPath == "") != (keyPath == "") {
		f.err = "客户端证书与私钥必须成对填写"
		d.invalidateAPINetworkModal()
		return
	}
	for _, p := range []string{certPath, keyPath} {
		for i := 0; i < len(p); i++ {
			if p[i] < 0x20 || p[i] == 0x7f {
				f.err = "客户端证书路径不得包含控制字符"
				d.invalidateAPINetworkModal()
				return
			}
		}
	}
	a := &d.app.api
	switch f.mode {
	case "proxy":
		a.proxyURL, a.sshRoute = proxy, ""
	case "ssh":
		a.proxyURL, a.sshRoute = "", f.sshRoute
	default:
		a.proxyURL, a.sshRoute = "", ""
	}
	a.insecureTLS = f.insecureTLS
	a.noFollowRedirects = f.noFollowRedirects
	a.clientCertPath, a.clientKeyPath = certPath, keyPath
	a.clientKeyPassRef = strings.TrimSpace(f.clientKeyPassRef)
	if spec := a.activeRequestSpec(); spec != nil {
		spec.proxyURL, spec.sshRoute, spec.insecureTLS = a.proxyURL, a.sshRoute, a.insecureTLS
		spec.noFollowRedirects, spec.clientCertPath = a.noFollowRedirects, a.clientCertPath
		spec.clientKeyPath, spec.clientKeyPassRef = a.clientKeyPath, a.clientKeyPassRef
		// 已保存请求且处于 live 存储态：仅按 spec 字段落盘（不覆盖用户未保存的正文/URL 草稿）。
		if d.live != nil && d.live.api != nil && d.live.api.store != nil && a.liveMode {
			if err := d.live.api.store.SaveRequest(apiConfigFromSpec(a.collections[a.activeColl].id, *spec)); err != nil {
				f.err = "网络设置落盘失败：" + err.Error()
				d.setToast(f.err)
				d.invalidateAPINetworkModal()
				return
			}
		}
	}
	d.closeModal()
	d.setToast("已更新请求网络设置" + condStr(a.insecureTLS, " · TLS 证书校验已跳过", " · TLS 严格校验"))
	d.invalidate()
}

var apiNetworkPickFile = pickLocalUploadFile

func (d *nativeWindow) apiNetworkModalClick(x, y int32) bool {
	ui := d.modal.networkUI
	f := d.modal.network
	if ui == nil || f == nil {
		return false
	}
	l := d.apiNetworkModalLayout()
	// 正文命中严格限制在 bodyViewport 内，矩形直接取已含 -scrollY 的布局真源 l。
	if inside(l.bodyViewport, x, y) {
		if len(d.modal.connSegRects["apiNetworkMode"]) > 0 {
			for i, rr := range d.modal.connSegRects["apiNetworkMode"] {
				if inside(rr, x, y) && inside(l.seg, x, y) && i < len(apiNetModeOrder) {
					d.apiNetworkSetMode(apiNetModeOrder[i])
					return true
				}
			}
		} else if inside(l.seg, x, y) {
			segW := max(int32(1), (l.seg.Right-l.seg.Left)/int32(len(apiNetModeOrder)))
			idx := int((x - l.seg.Left) / segW)
			if idx >= 0 && idx < len(apiNetModeOrder) {
				d.apiNetworkSetMode(apiNetModeOrder[idx])
				return true
			}
		}
		if inside(l.insecureRect, x, y) {
			f.insecureTLS = !f.insecureTLS
			f.err = ""
			d.invalidateAPINetworkModal()
			return true
		}
		if inside(l.noFollowRect, x, y) {
			f.noFollowRedirects = !f.noFollowRedirects
			f.err = ""
			d.invalidateAPINetworkModal()
			return true
		}
		if inside(l.certBrowse, x, y) || inside(l.keyBrowse, x, y) {
			d.apiNetworkSyncDraftFromEdits()
			isCert := inside(l.certBrowse, x, y)
			title := "选择客户端私钥文件"
			if isCert {
				title = "选择客户端证书文件"
			}
			if path, ok := apiNetworkPickFile(d.fileDialogOwner(), title); ok {
				if isCert {
					f.clientCertPath = path
					if ui.certEdit != 0 {
						wapi.SendMessageW(ui.certEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(path))))
					}
				} else {
					f.clientKeyPath = path
					if ui.keyEdit != 0 {
						wapi.SendMessageW(ui.keyEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(path))))
					}
				}
				f.err = ""
				d.invalidateAPINetworkModal()
			}
			return true
		}
		if inside(l.clearCertRect, x, y) {
			f.clientCertPath, f.clientKeyPath, f.clientKeyPassRef = "", "", ""
			if ui.certEdit != 0 {
				wapi.SendMessageW(ui.certEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(""))))
			}
			if ui.keyEdit != 0 {
				wapi.SendMessageW(ui.keyEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(""))))
			}
			if ui.passEdit != 0 {
				wapi.SendMessageW(ui.passEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(""))))
			}
			f.err = ""
			d.invalidateAPINetworkModal()
			return true
		}
		if f.mode == "ssh" && inside(l.sshCard, x, y) {
			if len(d.app.ssh.hosts) == 0 {
				return true
			}
			px := d.px
			pickR := box(l.sshCard.Left+px(12), l.sshCard.Top+px(31), l.sshCard.Right-l.sshCard.Left-px(24), px(36))
			if inside(pickR, x, y) {
				screenRect := d.modalRectToScreen(l.sshCard)
				d.chooseSSHRoute(&screenRect, func(id string) {
					if d.modal.network == nil {
						return
					}
					d.modal.network.sshRoute = id
					d.modal.network.err = ""
					d.invalidateAPINetworkModal()
				})
				return true
			}
		}
	}
	if inside(l.saveRect, x, y) {
		d.apiNetworkModalSave()
		return true
	}
	if inside(l.cancelRect, x, y) {
		d.closeModal()
		return true
	}
	return false
}

// ---------- paint ----------

func (d *nativeWindow) paintAPINetworkModal(dc uintptr, r wapi.RECT) {
	m := &d.modal
	if m.network == nil {
		m.network = &apiNetworkForm{mode: "direct"}
	}
	if m.networkUI == nil {
		m.networkUI = &apiNetworkModalState{}
	}
	f, ui := m.network, m.networkUI
	p, pal, px := d.painter, d.ws(), d.px
	c := p.col()
	l := d.apiNetworkModalLayout()

	// Header 60：品牌徽标 + 标题（统一关闭按钮由 paintModal 绘制，不参与滚动）。
	badge := box(px(apiNetPadX), px(18), px(24), px(24))
	aaFillRoundRect(dc, p, badge, px(6), pal.AccentSoft)
	p.textCenter(dc, badge, p.status, pal.Accent, "API")
	p.textLeft(dc, box(badge.Right+px(10), px(15), r.Right-badge.Right-px(10)-px(140), px(30)), p.panelTitle, pal.Text, "网络与 TLS 设置")
	p.hLine(dc, px(apiNetPadX), px(apiNetHeaderH-1), r.Right-px(2*apiNetPadX), c.SoftBorder)

	// Body 视口滚动裁剪：严格限制在 [bodyViewport.Top, bodyViewport.Bottom] 内。
	saveBody, _, _ := gdiSaveDC.Call(dc)
	gdiIntersectClipRect.Call(dc, uintptr(l.bodyViewport.Left), uintptr(l.bodyViewport.Top), uintptr(l.bodyViewport.Right), uintptr(l.bodyViewport.Bottom))
	p.fillRect(dc, l.bodyViewport, c.CardSurface)

	p.textLeft(dc, box(l.hint.Left, l.hint.Top, l.hint.Right-l.hint.Left, l.hint.Bottom-l.hint.Top), p.status, pal.Text2,
		"出口通道三选一；代理地址支持 {{变量}}，严禁内嵌账密。")
	d.paintConnSegmented(dc, "apiNetworkMode", l.seg, apiNetModeLabels, apiNetModeIndex(f.mode), pal)
	ui.seg = l.seg

	if f.mode != "proxy" && ui.proxyEdit != 0 && wapi.IsWindowVisible(ui.proxyEdit) {
		wapi.ShowWindow(ui.proxyEdit, xcc.SW_HIDE)
	}
	switch f.mode {
	case "proxy":
		p.textLeft(dc, l.proxyLabel, p.body, pal.Text2, "代理地址（http / https / socks5 / socks5h）")
		d.paintModalFieldShell(dc, l.proxyShell, false, px)
		ui.proxyShell, ui.proxyInner = l.proxyShell, d.flatSingleLineRect(l.proxyShell, flatEditUI, 0)
		ui.directCard, ui.sshCard, ui.sshPickRect = wapi.RECT{}, wapi.RECT{}, wapi.RECT{}
	case "ssh":
		aaFillRoundRect(dc, p, l.sshCard, px(8), pal.Surface2)
		aaStrokeRoundRect(dc, p, l.sshCard, px(8), pal.Border, 1)
		ui.proxyShell, ui.proxyInner = wapi.RECT{}, wapi.RECT{}
		ui.directCard = wapi.RECT{}
		ui.sshCard = l.sshCard
		ui.sshPickRect = wapi.RECT{}
		if len(d.app.ssh.hosts) == 0 {
			p.textLeft(dc, box(l.sshCard.Left+px(12), l.sshCard.Top+px(12), l.sshCard.Right-l.sshCard.Left-px(24), px(22)),
				p.bodyStrong, pal.Text, "选择 SSH 隧道主机")
			p.textLeft(dc, box(l.sshCard.Left+px(12), l.sshCard.Top+px(40), l.sshCard.Right-l.sshCard.Left-px(24), px(22)),
				p.status, c.Warning, "暂无已保存的 SSH 主机，请先前往 SSH 模块添加")
		} else {
			p.textLeft(dc, box(l.sshCard.Left+px(12), l.sshCard.Top+px(7), l.sshCard.Right-l.sshCard.Left-px(24), px(20)),
				p.status, pal.Text3, "选择 SSH 隧道主机（点击右侧选择器更换）")
			pickR := box(l.sshCard.Left+px(12), l.sshCard.Top+px(31), l.sshCard.Right-l.sshCard.Left-px(24), px(36))
			p.roundRect(dc, pickR, px(6), pal.Surface)
			p.roundFrame(dc, pickR, px(6), pal.BorderStrong, 1)
			p.textLeft(dc, box(pickR.Left+px(10), pickR.Top, pickR.Right-pickR.Left-px(40), pickR.Bottom-pickR.Top),
				p.bodyStrong, pal.Text, truncateStr(d.routeLabel(f.sshRoute), 34))
			drawChevronIcon(dc, p, box(pickR.Right-px(28), pickR.Top+(pickR.Bottom-pickR.Top-px(14))/2, px(14), px(14)), false, pal.Text3)
			ui.sshPickRect = pickR
		}
	default:
		aaFillRoundRect(dc, p, l.directCard, px(8), pal.Surface2)
		aaStrokeRoundRect(dc, p, l.directCard, px(8), pal.Border, 1)
		p.textLeft(dc, box(l.directCard.Left+px(12), l.directCard.Top+px(10), l.directCard.Right-l.directCard.Left-px(24), px(22)),
			p.bodyStrong, pal.Text, "直连目标地址")
		p.textLeft(dc, box(l.directCard.Left+px(12), l.directCard.Top+px(38), l.directCard.Right-l.directCard.Left-px(24), px(22)),
			p.status, pal.Text3, "不使用代理或 SSH 隧道，遵循系统默认网络路径。")
		ui.proxyShell, ui.proxyInner = wapi.RECT{}, wapi.RECT{}
		ui.sshCard, ui.sshPickRect = wapi.RECT{}, wapi.RECT{}
	}

	// TLS 跳过校验开关：琥珀警示，强调只作用于本次请求。
	tlsBorder := pal.Border
	tlsFill := pal.Surface2
	if f.insecureTLS {
		tlsBorder = blendColor(c.Warning, pal.Border, 0.35)
		tlsFill = c.WarningBg
	}
	aaFillRoundRect(dc, p, l.insecureRect, px(8), tlsFill)
	aaStrokeRoundRect(dc, p, l.insecureRect, px(8), tlsBorder, 1)
	boxR := box(l.insecureRect.Left+px(12), l.insecureRect.Top+px(14), px(26), px(26))
	aaFillRoundRect(dc, p, boxR, px(5), condU32(f.insecureTLS, c.Warning, pal.Surface3))
	if f.insecureTLS {
		p.textCenter(dc, boxR, p.status, c.PrimaryText, "✓")
	}
	p.textLeft(dc, box(boxR.Right+px(10), l.insecureRect.Top+px(8), l.insecureRect.Right-boxR.Right-px(22), px(22)),
		p.bodyStrong, condU32(f.insecureTLS, c.Warning, pal.Text), "跳过 TLS 证书校验（仅本次请求）")
	p.textLeft(dc, box(boxR.Right+px(10), l.insecureRect.Top+px(30), l.insecureRect.Right-boxR.Right-px(22), px(18)),
		p.status, pal.Text3, "默认严格校验；仅用于自签名证书或本地测试环境。")
	ui.insecureRect = l.insecureRect

	if f.insecureTLS {
		aaFillRoundRect(dc, p, l.warningRect, px(6), c.WarningBg)
		p.textLeft(dc, box(l.warningRect.Left+px(10), l.warningRect.Top+px(4), l.warningRect.Right-l.warningRect.Left-px(20), l.warningRect.Bottom-l.warningRect.Top-px(8)),
			p.status, c.Warning, "安全提示：跳过校验将失去证书身份与链验证，仅建议在内网自签名场景临时开启。")
	} else {
		l.warningRect = wapi.RECT{}
	}

	// 单请求重定向开关。默认关闭（跟随即有安全策略）。
	noBorder := pal.Border
	noFill := pal.Surface2
	if f.noFollowRedirects {
		noBorder = blendColor(pal.Accent, pal.Border, 0.35)
		noFill = pal.AccentSoft
	}
	aaFillRoundRect(dc, p, l.noFollowRect, px(8), noFill)
	aaStrokeRoundRect(dc, p, l.noFollowRect, px(8), noBorder, 1)
	noBox := box(l.noFollowRect.Left+px(12), l.noFollowRect.Top+px(9), px(22), px(22))
	aaFillRoundRect(dc, p, noBox, px(4), condU32(f.noFollowRedirects, pal.Accent, pal.Surface3))
	if f.noFollowRedirects {
		p.textCenter(dc, noBox, p.status, c.PrimaryText, "✓")
	}
	p.textLeft(dc, box(noBox.Right+px(10), l.noFollowRect.Top+px(5), l.noFollowRect.Right-noBox.Right-px(20), px(30)),
		p.body, pal.Text, "停止自动跟随 3xx 重定向（停在跳转页查看 Location）")
	ui.noFollowRect = l.noFollowRect

	// 客户端证书 (mTLS) 紧凑区：只保存本地路径与凭据引用，不落任何私钥内容/口令明文。
	p.textLeft(dc, l.mtlsTitle, p.bodyStrong, pal.Text, "客户端证书 (mTLS)（可选）")
	p.textLeft(dc, l.mtlsHint, p.status, pal.Text3, "仅保存本机文件路径；私钥口令请使用 DPAPI 凭据引用，不在此处填明文。")
	p.textLeft(dc, l.certLabel, p.status, pal.Text2, "证书文件 (.pem / .crt)")
	d.paintModalFieldShell(dc, l.certShell, false, px)
	ui.certShell = l.certShell
	ui.certInner = d.flatSingleLineRect(l.certShell, flatEditUI, 0)
	ui.certBrowse = l.certBrowse
	d.drawAPIGhostButton(dc, l.certBrowse, "浏览…", apiGhostButtonStyle{hover: d.hoverIn(l.certBrowse)})
	p.textLeft(dc, l.keyLabel, p.status, pal.Text2, "私钥文件 (.pem / .key)")
	d.paintModalFieldShell(dc, l.keyShell, false, px)
	ui.keyShell = l.keyShell
	ui.keyInner = d.flatSingleLineRect(l.keyShell, flatEditUI, 0)
	ui.keyBrowse = l.keyBrowse
	d.drawAPIGhostButton(dc, l.keyBrowse, "浏览…", apiGhostButtonStyle{hover: d.hoverIn(l.keyBrowse)})
	p.textLeft(dc, l.passLabel, p.status, pal.Text2, "私钥口令凭据引用（可选）")
	d.paintModalFieldShell(dc, l.passShell, false, px)
	ui.passShell = l.passShell
	ui.passInner = d.flatSingleLineRect(l.passShell, flatEditUI, 0)
	ui.clearCertRect = l.clearCertRect
	d.drawAPIGhostButton(dc, l.clearCertRect, "清空证书", apiGhostButtonStyle{hover: d.hoverIn(l.clearCertRect) && inside(l.bodyViewport, (l.clearCertRect.Left+l.clearCertRect.Right)/2, (l.clearCertRect.Top+l.clearCertRect.Bottom)/2)})
	ui.mtlsTitle, ui.mtlsHint = l.mtlsTitle, l.mtlsHint
	gdiRestoreDC.Call(dc, saveBody)
	// 原生 EDIT 与最终滚动态外壳同步定位/显隐/精裁（repaintParent=0，不触发同步 WM_PAINT 递归）。
	d.apiNetworkRelayoutEdits(0)

	// 可滚动时绘制右侧纤细滚动指示条（纯 SDF，零 GDI 句柄增长）。
	if viewH := l.bodyViewport.Bottom - l.bodyViewport.Top; l.contentH > viewH && viewH > 0 {
		maxScroll := max(int32(1), l.contentH-viewH)
		trackH := max(px(1), viewH-px(12))
		thumbH := max(px(24), min(trackH, trackH*viewH/max(l.contentH, 1)))
		thumbY := l.bodyViewport.Top + px(6) + (trackH-thumbH)*l.scrollY/maxScroll
		aaFillRoundRect(dc, p, box(r.Right-px(7), thumbY, px(4), thumbH), px(2), pal.BorderStrong)
	}

	// Footer：先铺底再画分割线与按钮，确保滚动正文绝不渗透底栏。
	p.fillRect(dc, box(0, l.footerTop, r.Right, max(0, r.Bottom-l.footerTop)), c.CardSurface)
	p.hLine(dc, px(apiNetPadX), l.footerTop, r.Right-px(2*apiNetPadX), c.SoftBorder)
	if f.err != "" {
		aaFillRoundRect(dc, p, l.errRect, px(6), c.DangerBg)
		p.textLeft(dc, box(l.errRect.Left+px(10), l.errRect.Top, l.errRect.Right-l.errRect.Left-px(20), l.errRect.Bottom-l.errRect.Top),
			p.status, c.Danger, f.err)
	}
	aaFillRoundRect(dc, p, l.cancelRect, px(6), pal.Surface2)
	aaStrokeRoundRect(dc, p, l.cancelRect, px(6), pal.Border, 1)
	p.textCenter(dc, l.cancelRect, p.bodyStrong, pal.Text, "取消")
	aaFillRoundRect(dc, p, l.saveRect, px(6), c.Primary)
	p.textCenter(dc, l.saveRect, p.bodyStrong, c.PrimaryText, "应用")
	ui.errRect, ui.cancelRect, ui.saveRect = l.errRect, l.cancelRect, l.saveRect
}
