package main

// winui_api_network_windows.go · API 请求网络设置 WinUI 视图。
// 三模式、TLS 警示、重定向、mTLS 与 SSH 路由均只在独立草稿中修改；
// 保存时先校验、再定位打开时固定的目标请求、先持久化后原子更新目标与
// 运行态网络字段，失败保留输入/错误/焦点且不覆盖其他字段。

import (
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"
)

const (
	apiNetModeDirectCmd host.CommandID = iota + 1
	apiNetModeProxyCmd
	apiNetModeSSHCmd
	apiNetToggleTLSCmd
	apiNetToggleNoFollowCmd
	apiNetBrowseCertCmd
	apiNetBrowseKeyCmd
	apiNetClearCertCmd
	apiNetSSHPickCmd
	apiNetCancelCmd
	apiNetSaveCmd
	apiNetScrollCmd
)

const (
	apiNetProxyEditID uint64 = 101
	apiNetCertEditID  uint64 = 102
	apiNetKeyEditID   uint64 = 103
	apiNetPassEditID  uint64 = 104
)

type apiNetworkModalState struct {
	d            *nativeWindow
	win          *host.Window
	draft        apiNetworkForm
	targetCollID string
	targetReqID  string

	proxy, cert, key, pass host.Edit
	scroll                 widget.ScrollView
	wheelStep              int32
	lastDPI                int32
	lastFocus              int
	view                   gfx.Rect
	content                gfx.Rect

	headerH                          int32
	body                             gfx.Rect
	footerTop                        int32
	seg, hint                        gfx.Rect
	proxyLabel, proxyShell           gfx.Rect
	directCard, sshCard, sshPickRect gfx.Rect
	insecureRect, warningRect        gfx.Rect
	noFollowRect                     gfx.Rect
	mtlsTitle, mtlsHint              gfx.Rect
	certLabel, certShell, certBrowse gfx.Rect
	keyLabel, keyShell, keyBrowse    gfx.Rect
	passLabel, passShell             gfx.Rect
	clearCertRect                    gfx.Rect
	errRect, cancelRect, saveRect    gfx.Rect
	fieldContentY                    [4]int32
	fieldHeight                      [4]int32
}

func apiNetworkOwnedHWND(d *nativeWindow) uintptr {
	if d == nil || d.hwnd == 0 {
		return 0
	}
	if h, _, _ := getWindow.Call(d.hwnd, 6); h != 0 {
		return h
	}
	return 0
}

func apiNetworkModalLocalToScreen(d *nativeWindow, r gfx.Rect) wapi.RECT {
	h := apiNetworkOwnedHWND(d)
	if h == 0 {
		return wapi.RECT{}
	}
	var origin wapi.POINT
	if !wapi.ClientToScreen(h, &origin) {
		return wapi.RECT{}
	}
	return wapi.RECT{Left: origin.X + r.Left, Top: origin.Y + r.Top, Right: origin.X + r.Right, Bottom: origin.Y + r.Bottom}
}

func (st *apiNetworkModalState) refresh() {
	if st != nil && st.win != nil {
		st.win.Invalidate()
	}
}

func (st *apiNetworkModalState) configureEdits() {
	submit := apiNetSaveCmd
	st.proxy = host.Edit{
		Value: st.draft.proxyURL, Submit: submit,
		Placeholder: "http://127.0.0.1:7890 或 socks5://127.0.0.1:1080（支持 {{变量}}）",
	}
	st.cert = host.Edit{Value: st.draft.clientCertPath, Submit: submit, Placeholder: "客户端证书 PEM/CRT 路径"}
	st.key = host.Edit{Value: st.draft.clientKeyPath, Submit: submit, Placeholder: "客户端私钥 PEM/KEY 路径"}
	st.pass = host.Edit{Value: st.draft.clientKeyPassRef, Submit: submit, Placeholder: "私钥口令的凭据引用（可选，不填明文）"}
	st.lastFocus = -1
}

func (st *apiNetworkModalState) syncDraftFromEdits() {
	if st == nil {
		return
	}
	st.draft.proxyURL = st.proxy.Value
	st.draft.clientCertPath = st.cert.Value
	st.draft.clientKeyPath = st.key.Value
	st.draft.clientKeyPassRef = st.pass.Value
}

func (st *apiNetworkModalState) fieldEdit(idx int) *host.Edit {
	switch idx {
	case 0:
		if st.draft.mode == "proxy" {
			return &st.proxy
		}
	case 1:
		return &st.cert
	case 2:
		return &st.key
	case 3:
		return &st.pass
	}
	return nil
}

func (st *apiNetworkModalState) ensureFieldVisible(idx int) {
	if idx < 0 || idx >= 4 || st.view.Bottom <= st.view.Top {
		return
	}
	top := st.fieldContentY[idx]
	bottom := top + max(int32(1), st.fieldHeight[idx])
	st.scroll.EnsureVisible(top, bottom)
}

// focusField restores focus after validation/persistence errors or a file
// dialog. Hidden proxy fields fall back to the modal window, never a hidden
// control.
func (st *apiNetworkModalState) focusField(idx int) {
	var e *host.Edit
	if idx >= 0 && idx < 4 {
		e = st.fieldEdit(idx)
		if e != nil {
			st.ensureFieldVisible(idx)
			e.RequestFocus()
		}
	}
	if e == nil {
		if h := apiNetworkOwnedHWND(st.d); h != 0 {
			wapi.SetFocus(h)
		}
	}
	st.refresh()
}

func (st *apiNetworkModalState) fail(field int, msg string, toast bool) {
	if field < 0 {
		field = st.lastFocus
	}
	st.draft.err = msg
	if toast && st.d != nil {
		st.d.setToast(msg)
	}
	st.focusField(field)
}

func (st *apiNetworkModalState) setMode(mode string) {
	d := st.d
	if d == nil || d.modal.networkUI != st || mode != "direct" && mode != "proxy" && mode != "ssh" {
		return
	}
	st.syncDraftFromEdits()
	st.draft.mode = mode
	st.draft.err = ""
	if mode == "ssh" && strings.TrimSpace(st.draft.sshRoute) == "" && len(d.app.ssh.hosts) > 0 {
		st.draft.sshRoute = d.app.ssh.hosts[0].id
	}
	st.refresh()
}

func (st *apiNetworkModalState) toggleTLS() {
	if st == nil {
		return
	}
	st.syncDraftFromEdits()
	st.draft.insecureTLS = !st.draft.insecureTLS
	st.draft.err = ""
	st.refresh()
}

func (st *apiNetworkModalState) toggleNoFollow() {
	if st == nil {
		return
	}
	st.syncDraftFromEdits()
	st.draft.noFollowRedirects = !st.draft.noFollowRedirects
	st.draft.err = ""
	st.refresh()
}

func (st *apiNetworkModalState) clearCert() {
	if st == nil {
		return
	}
	st.draft.clientCertPath, st.draft.clientKeyPath, st.draft.clientKeyPassRef = "", "", ""
	st.cert.Value, st.key.Value, st.pass.Value = "", "", ""
	st.draft.err = ""
	st.refresh()
}

func (st *apiNetworkModalState) browse(isCert bool) {
	d := st.d
	if d == nil || d.modal.networkUI != st {
		return
	}
	owner := apiNetworkOwnedHWND(d)
	if owner == 0 {
		st.fail(1, "无法打开文件选择器，请重试", true)
		return
	}
	st.syncDraftFromEdits()
	title := "选择客户端私钥文件"
	field := 2
	if isCert {
		title = "选择客户端证书文件"
		field = 1
	}
	path, ok := apiNetworkPickFile(owner, title)
	if !ok {
		// Cancel keeps the existing path and returns focus to the previous
		// editing field (or the modal window when no field had focus).
		st.focusField(st.lastFocus)
		return
	}
	if isCert {
		st.draft.clientCertPath = path
		st.cert.Value = path
	} else {
		st.draft.clientKeyPath = path
		st.key.Value = path
	}
	st.draft.err = ""
	st.focusField(field)
}

func (st *apiNetworkModalState) pickSSH() {
	d := st.d
	if d == nil || d.modal.networkUI != st || len(d.app.ssh.hosts) == 0 {
		return
	}
	st.syncDraftFromEdits()
	anchor := apiNetworkModalLocalToScreen(d, st.sshPickRect)
	if anchor.Right <= anchor.Left || anchor.Bottom <= anchor.Top {
		return
	}
	d.chooseSSHRoute(&anchor, func(id string) {
		if d.modal.networkUI != st || !d.modal.open {
			return
		}
		st.draft.sshRoute = id
		st.draft.err = ""
		st.refresh()
	})
}

func (st *apiNetworkModalState) Wheel(p gfx.Point, delta int) {
	if st == nil || st.view.Right <= st.view.Left || st.view.Bottom <= st.view.Top {
		return
	}
	if p.X < st.view.Left || p.X >= st.view.Right || p.Y < st.view.Top || p.Y >= st.view.Bottom {
		// Preserve the old modal-wide wheel behavior (including synthetic tests
		// that send an empty pointer); real pointer positions still scroll only
		// when inside the body viewport.
		p = gfx.Point{X: (st.view.Left + st.view.Right) / 2, Y: (st.view.Top + st.view.Bottom) / 2}
	}
	if st.scroll.Wheel(p, delta, st.wheelStep) {
		st.refresh()
	}
}

func (st *apiNetworkModalState) Drag(_ host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if st == nil || cmd != apiNetScrollCmd {
		return false
	}
	if !st.scroll.Drag(p.Y, start) {
		return true
	}
	st.refresh()
	return true
}

func apiNetModeCommand(mode string) host.CommandID {
	switch mode {
	case "proxy":
		return apiNetModeProxyCmd
	case "ssh":
		return apiNetModeSSHCmd
	default:
		return apiNetModeDirectCmd
	}
}

func (st *apiNetworkModalState) locateTarget(a *apiState) (int, int, bool) {
	if a == nil || st.targetCollID == "" || st.targetReqID == "" {
		return -1, -1, false
	}
	for ci := range a.collections {
		if a.collections[ci].id != st.targetCollID {
			continue
		}
		for ri := range a.collections[ci].reqs {
			if a.collections[ci].reqs[ri].id == st.targetReqID {
				return ci, ri, true
			}
		}
	}
	return -1, -1, false
}

func (st *apiNetworkModalState) save() {
	d := st.d
	if d == nil || d.modal.networkUI != st {
		return
	}
	st.syncDraftFromEdits()
	f := &st.draft
	f.err = ""
	field, ok := apiNetworkValidateDraft(f, d.app.ssh.hosts)
	if !ok {
		st.fail(field, f.err, false)
		return
	}
	a := &d.app.api
	ci, ri, found := st.locateTarget(a)
	if !found {
		st.fail(-1, "原目标请求已不存在，网络设置未保存", true)
		return
	}
	f.mode = func() string {
		if f.mode == "proxy" || f.mode == "ssh" {
			return f.mode
		}
		return "direct"
	}()
	proxy := strings.TrimSpace(f.proxyURL)
	certPath, keyPath := strings.TrimSpace(f.clientCertPath), strings.TrimSpace(f.clientKeyPath)
	passRef := strings.TrimSpace(f.clientKeyPassRef)
	updated := a.collections[ci].reqs[ri]
	switch f.mode {
	case "proxy":
		updated.proxyURL, updated.sshRoute = proxy, ""
	case "ssh":
		updated.proxyURL, updated.sshRoute = "", f.sshRoute
	default:
		updated.proxyURL, updated.sshRoute = "", ""
	}
	updated.insecureTLS = f.insecureTLS
	updated.noFollowRedirects = f.noFollowRedirects
	updated.clientCertPath, updated.clientKeyPath = certPath, keyPath
	updated.clientKeyPassRef = passRef

	// Persist before touching the in-memory target or active runtime fields.
	if d.live != nil && d.live.api != nil && d.live.api.store != nil && a.liveMode {
		if err := d.live.api.store.SaveRequest(apiConfigFromSpec(st.targetCollID, updated)); err != nil {
			msg := "网络设置落盘失败：" + err.Error()
			st.fail(st.lastFocus, msg, true)
			return
		}
	}
	// Only network fields of the fixed target are updated; URL/body/headers,
	// other fields and unsaved editor drafts are left untouched.
	a.collections[ci].reqs[ri].proxyURL = updated.proxyURL
	a.collections[ci].reqs[ri].sshRoute = updated.sshRoute
	a.collections[ci].reqs[ri].insecureTLS = updated.insecureTLS
	a.collections[ci].reqs[ri].noFollowRedirects = updated.noFollowRedirects
	a.collections[ci].reqs[ri].clientCertPath = updated.clientCertPath
	a.collections[ci].reqs[ri].clientKeyPath = updated.clientKeyPath
	a.collections[ci].reqs[ri].clientKeyPassRef = updated.clientKeyPassRef
	if a.activeCollectionID() == st.targetCollID && a.activeRequestID() == st.targetReqID {
		a.proxyURL, a.sshRoute = updated.proxyURL, updated.sshRoute
		a.insecureTLS, a.noFollowRedirects = updated.insecureTLS, updated.noFollowRedirects
		a.clientCertPath, a.clientKeyPath, a.clientKeyPassRef = updated.clientCertPath, updated.clientKeyPath, updated.clientKeyPassRef
	}
	d.closeModal()
	d.setToast("已更新请求网络设置" + condStr(updated.insecureTLS, " · TLS 证书校验已跳过", " · TLS 严格校验"))
	d.invalidate()
}

func (st *apiNetworkModalState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d := st.d
	if d == nil || d.modal.networkUI != st {
		return
	}
	switch cmd {
	case apiNetSaveCmd:
		st.save()
	case apiNetCancelCmd:
		d.closeModal()
	case apiNetModeDirectCmd:
		st.setMode("direct")
	case apiNetModeProxyCmd:
		st.setMode("proxy")
	case apiNetModeSSHCmd:
		st.setMode("ssh")
	case apiNetToggleTLSCmd:
		st.toggleTLS()
	case apiNetToggleNoFollowCmd:
		st.toggleNoFollow()
	case apiNetBrowseCertCmd:
		st.browse(true)
	case apiNetBrowseKeyCmd:
		st.browse(false)
	case apiNetClearCertCmd:
		st.clearCert()
	case apiNetSSHPickCmd:
		st.pickSSH()
	}
}

const apiNetTLSWarning = "安全提示：跳过校验将失去证书身份与链验证，仅建议在内网自签名场景临时开启。"

// The redirect row and certificate fields move together. Reserve scrollbar
// width when measuring so showing the bar cannot add an unaccounted line.
func (st *apiNetworkModalState) redirectTop(f *host.Frame, width int32) int32 {
	px := f.Px
	if !st.draft.insecureTLS {
		return px(222) + px(8)
	}
	textW := max(1, width-2*px(24)-px(12)-2*px(10))
	h := f.Fonts.Font(gfx.FontSub).WrappedHeight(f.DC, apiNetTLSWarning, textW)
	return px(228) + max(px(42), h+2*px(2)) + px(8)
}

func (st *apiNetworkModalState) Draw(f *host.Frame) {
	if st == nil {
		return
	}
	b, px, c := f.Bounds, f.Px, f.Theme
	if st.lastDPI != 0 && st.lastDPI != f.DPI {
		st.scroll.Offset = int32((int64(st.scroll.Offset)*int64(f.DPI) + int64(st.lastDPI)/2) / int64(st.lastDPI))
	}
	st.lastDPI = f.DPI
	f.Fill(b, c.CardSurface)
	left, right := b.Left+px(24), b.Right-px(24)
	if right < left {
		right = left
	}
	// Header: API badge + painted title (native caption comes from Options.Title).
	badge := gfx.Rect{Left: left, Top: b.Top + px(8), Right: left + px(32), Bottom: b.Top + px(32)}
	if badge.Right <= right {
		widget.Panel(f, badge, px(6), c.Border, c.AccentSoft)
		f.Text(badge, gfx.FontSub, c.AccentText, "API", gfx.AlignCenter)
	}
	f.Text(gfx.Rect{Left: badge.Right + px(10), Top: b.Top, Right: right, Bottom: b.Top + px(40)},
		gfx.FontBodyBold, c.Text, "网络与 TLS 设置", gfx.AlignLeft)
	headerH := px(44)
	st.headerH = headerH
	f.Fill(gfx.Rect{Left: left, Top: b.Top + headerH, Right: right, Bottom: b.Top + headerH + 1}, c.Border)
	footerTop := b.Bottom - px(apiNetFooterH)
	st.footerTop = footerTop
	body := gfx.Rect{Left: b.Left, Top: b.Top + headerH + px(1), Right: b.Right, Bottom: footerTop}
	if body.Bottom < body.Top {
		body.Bottom = body.Top
	}
	st.body = body
	st.footerTop = footerTop
	st.wheelStep = px(28)

	// Focus tracking keeps failure/cancel focus restoration deterministic.
	focused := f.FocusedEditID()
	switch focused {
	case f.ID(apiNetProxyEditID):
		st.lastFocus = 0
	case f.ID(apiNetCertEditID):
		st.lastFocus = 1
	case f.ID(apiNetKeyEditID):
		st.lastFocus = 2
	case f.ID(apiNetPassEditID):
		st.lastFocus = 3
	}
	// Mirror native edit text into the independent draft every frame.
	st.draft.proxyURL = st.proxy.Value
	st.draft.clientCertPath = st.cert.Value
	st.draft.clientKeyPath = st.key.Value
	st.draft.clientKeyPassRef = st.pass.Value

	f.Fill(body, c.CardSurface)
	redirectY := st.redirectTop(f, body.Right-body.Left)
	contentH := redirectY + px(268) // last field ends at 252, plus bottom padding
	st.scroll.Draw(f, f.ID(uint64(apiNetScrollCmd)), apiNetScrollCmd, body, contentH, func(content, viewport gfx.Rect) {
		st.content = content
		st.view = viewport
		st.paintBody(f, content, viewport, redirectY)
	})
	if d := st.d; d != nil {
		d.modal.networkScrollY = st.scroll.Offset
	}

	// Fixed footer: never overlapped by scrolled native edits or content.
	f.Fill(gfx.Rect{Left: b.Left, Top: footerTop, Right: b.Right, Bottom: b.Bottom}, c.CardSurface)
	f.Fill(gfx.Rect{Left: left, Top: footerTop, Right: right, Bottom: footerTop + 1}, c.Border)
	st.errRect = gfx.Rect{Left: left, Top: footerTop + px(4), Right: right, Bottom: footerTop + px(28)}
	if st.draft.err != "" {
		widget.Panel(f, st.errRect, px(6), c.DangerBg, c.DangerBg)
		f.Text(gfx.Rect{Left: st.errRect.Left + px(8), Top: st.errRect.Top, Right: st.errRect.Right - px(8), Bottom: st.errRect.Bottom},
			gfx.FontSub, c.Danger, st.draft.err, gfx.AlignLeft)
	}
	room := right - left
	saveW, cancelW := px(104), px(76)
	gap := px(8)
	if saveW+cancelW+gap > room {
		saveW = max(px(44), room*55/100)
		cancelW = max(px(36), room-saveW-gap)
	}
	btnH := px(30)
	btnY := footerTop + px(34)
	st.saveRect = gfx.Rect{Left: right - saveW, Top: btnY, Right: right, Bottom: btnY + btnH}
	st.cancelRect = gfx.Rect{Left: st.saveRect.Left - gap - cancelW, Top: btnY, Right: st.saveRect.Left - gap, Bottom: btnY + btnH}
	dialogButton(f, apiNetCancelCmd, st.cancelRect, "取消", 0)
	dialogButton(f, apiNetSaveCmd, st.saveRect, "应用", widget.Primary)
}

func (st *apiNetworkModalState) paintBody(f *host.Frame, content, viewport gfx.Rect, redirectY int32) {
	px, c := f.Px, f.Theme
	left, right := content.Left+px(24), content.Right-px(24)
	if right < left {
		right = left
	}
	top := content.Top
	at := func(off, h int32) gfx.Rect {
		return gfx.Rect{Left: left, Top: top + px(off), Right: right, Bottom: top + px(off+h)}
	}

	st.seg = at(10, 32)
	f.Text(at(50, 22), gfx.FontSub, c.Muted, "出口通道三选一；代理地址支持 {{变量}}，严禁内嵌账密。", gfx.AlignLeft)
	st.hint = at(50, 22)
	group := host.HashID(f.ID(30), 1)
	widget.ButtonGroup(f, group, st.seg, []widget.Tab{
		{Command: apiNetModeDirectCmd, Label: apiNetModeLabels[0]},
		{Command: apiNetModeProxyCmd, Label: apiNetModeLabels[1]},
		{Command: apiNetModeSSHCmd, Label: apiNetModeLabels[2]},
	}, apiNetModeCommand(st.draft.mode))

	// Mode-specific content region.
	st.proxyLabel, st.proxyShell = gfx.Rect{}, gfx.Rect{}
	st.directCard, st.sshCard, st.sshPickRect = gfx.Rect{}, gfx.Rect{}, gfx.Rect{}
	switch st.draft.mode {
	case "proxy":
		st.proxyLabel = at(90, 18)
		st.proxyShell = at(114, apiNetFieldH)
		f.Text(st.proxyLabel, gfx.FontSub, c.Muted, "代理地址（http / https / socks5 / socks5h）", gfx.AlignLeft)
		_, _ = widget.TextFieldIn(f, f.ID(apiNetProxyEditID), &st.proxy, st.proxyShell, viewport)
		st.fieldContentY[0] = px(114)
		st.fieldHeight[0] = px(apiNetFieldH)
	case "ssh":
		st.sshCard = at(90, 76)
		widget.Panel(f, st.sshCard, px(8), c.Border, c.Panel)
		innerLeft, innerRight := st.sshCard.Left+px(12), st.sshCard.Right-px(12)
		if len(st.d.app.ssh.hosts) == 0 {
			f.Text(gfx.Rect{Left: innerLeft, Top: st.sshCard.Top + px(12), Right: innerRight, Bottom: st.sshCard.Top + px(34)},
				gfx.FontBodyBold, c.Text, "选择 SSH 隧道主机", gfx.AlignLeft)
			f.Text(gfx.Rect{Left: innerLeft, Top: st.sshCard.Top + px(40), Right: innerRight, Bottom: st.sshCard.Top + px(62)},
				gfx.FontSub, c.Warning, "暂无已保存的 SSH 主机，请先前往 SSH 模块添加", gfx.AlignLeft)
		} else {
			f.Text(gfx.Rect{Left: innerLeft, Top: st.sshCard.Top + px(7), Right: innerRight, Bottom: st.sshCard.Top + px(27)},
				gfx.FontSub, c.Muted, "选择 SSH 隧道主机（点击右侧选择器更换）", gfx.AlignLeft)
			pick := gfx.Rect{Left: innerLeft, Top: st.sshCard.Top + px(31), Right: innerRight, Bottom: st.sshCard.Top + px(67)}
			st.sshPickRect = pick
			hs := f.Hit(host.HashID(f.ID(30), 2), apiNetSSHPickCmd, pick)
			edge := c.BorderStrong
			if hs.Hovered || hs.Focused {
				edge = c.Accent
			}
			widget.Panel(f, pick, px(6), edge, c.Search)
			f.Cursor(pick, host.CursorHand)
			label := truncateStr(st.d.routeLabel(st.draft.sshRoute), 34)
			f.Text(gfx.Rect{Left: pick.Left + px(10), Top: pick.Top, Right: pick.Right - px(26), Bottom: pick.Bottom},
				gfx.FontBodyBold, c.Text, label, gfx.AlignLeft)
			f.Text(gfx.Rect{Left: pick.Right - px(24), Top: pick.Top, Right: pick.Right - px(8), Bottom: pick.Bottom},
				gfx.FontSub, c.Muted, "▾", gfx.AlignCenter)
		}
	default:
		st.directCard = at(90, 76)
		widget.Panel(f, st.directCard, px(8), c.Border, c.Panel)
		f.Text(gfx.Rect{Left: st.directCard.Left + px(12), Top: st.directCard.Top + px(10), Right: st.directCard.Right - px(12), Bottom: st.directCard.Top + px(32)},
			gfx.FontBodyBold, c.Text, "直连目标地址", gfx.AlignLeft)
		f.Text(gfx.Rect{Left: st.directCard.Left + px(12), Top: st.directCard.Top + px(38), Right: st.directCard.Right - px(12), Bottom: st.directCard.Top + px(60)},
			gfx.FontSub, c.Muted, "不使用代理或 SSH 隧道，遵循系统默认网络路径。", gfx.AlignLeft)
	}

	// TLS skip toggle with warning semantics.
	tlsFill, tlsBorder := c.Panel, c.Border
	if st.draft.insecureTLS {
		tlsFill, tlsBorder = c.WarningBg, c.Warning
	}
	st.insecureRect = at(168, 54)
	widget.Panel(f, st.insecureRect, px(8), tlsBorder, tlsFill)
	hitTLS := f.Hit(host.HashID(f.ID(30), 3), apiNetToggleTLSCmd, st.insecureRect)
	f.Cursor(st.insecureRect, host.CursorHand)
	_ = hitTLS
	boxR := gfx.Rect{Left: st.insecureRect.Left + px(12), Top: st.insecureRect.Top + px(14), Right: st.insecureRect.Left + px(38), Bottom: st.insecureRect.Top + px(40)}
	boxFill := c.Search
	if st.draft.insecureTLS {
		boxFill = c.Warning
	}
	widget.Panel(f, boxR, px(5), tlsBorder, boxFill)
	if st.draft.insecureTLS {
		f.Text(boxR, gfx.FontSub, c.CardSurface, "✓", gfx.AlignCenter)
	}
	tlsTitle := c.Text
	if st.draft.insecureTLS {
		tlsTitle = c.Warning
	}
	f.Text(gfx.Rect{Left: boxR.Right + px(10), Top: st.insecureRect.Top + px(8), Right: st.insecureRect.Right - px(10), Bottom: st.insecureRect.Top + px(30)},
		gfx.FontBodyBold, tlsTitle, "跳过 TLS 证书校验（仅本次请求）", gfx.AlignLeft)
	f.Text(gfx.Rect{Left: boxR.Right + px(10), Top: st.insecureRect.Top + px(30), Right: st.insecureRect.Right - px(10), Bottom: st.insecureRect.Top + px(50)},
		gfx.FontSub, c.Muted, "默认严格校验；仅用于自签名证书或本地测试环境。", gfx.AlignLeft)
	st.warningRect = gfx.Rect{}
	if st.draft.insecureTLS {
		st.warningRect = gfx.Rect{Left: left, Right: right, Top: top + px(228), Bottom: top + redirectY - px(8)}
		widget.Panel(f, st.warningRect, px(6), c.WarningBg, c.WarningBg)
		f.TextWrapped(gfx.Rect{Left: st.warningRect.Left + px(10), Top: st.warningRect.Top + px(2), Right: st.warningRect.Right - px(10), Bottom: st.warningRect.Bottom - px(2)},
			gfx.FontSub, c.Warning, apiNetTLSWarning)
	}

	// Stop-follow-redirects toggle.
	nfFill, nfBorder := c.Panel, c.Border
	if st.draft.noFollowRedirects {
		nfFill, nfBorder = c.AccentSoft, c.Accent
	}
	belowTLS := func(y, height int32) gfx.Rect {
		return gfx.Rect{Left: left, Right: right, Top: top + redirectY + px(y), Bottom: top + redirectY + px(y+height)}
	}
	st.noFollowRect = belowTLS(0, 40)
	widget.Panel(f, st.noFollowRect, px(8), nfBorder, nfFill)
	f.Hit(host.HashID(f.ID(30), 4), apiNetToggleNoFollowCmd, st.noFollowRect)
	f.Cursor(st.noFollowRect, host.CursorHand)
	nfBox := gfx.Rect{Left: st.noFollowRect.Left + px(12), Top: st.noFollowRect.Top + px(9), Right: st.noFollowRect.Left + px(34), Bottom: st.noFollowRect.Top + px(31)}
	nfBoxFill := c.Search
	if st.draft.noFollowRedirects {
		nfBoxFill = c.Accent
	}
	widget.Panel(f, nfBox, px(4), nfBorder, nfBoxFill)
	if st.draft.noFollowRedirects {
		f.Text(nfBox, gfx.FontSub, c.CardSurface, "✓", gfx.AlignCenter)
	}
	f.Text(gfx.Rect{Left: nfBox.Right + px(10), Top: st.noFollowRect.Top, Right: st.noFollowRect.Right - px(10), Bottom: st.noFollowRect.Bottom},
		gfx.FontBody, c.Text, "停止自动跟随 3xx 重定向（停在跳转页查看 Location）", gfx.AlignLeft)

	// mTLS section: only paths and a credential reference, never plaintext.
	st.mtlsTitle = belowTLS(48, 20)
	st.mtlsHint = belowTLS(68, 18)
	f.Text(st.mtlsTitle, gfx.FontBodyBold, c.Text, "客户端证书 (mTLS)（可选）", gfx.AlignLeft)
	f.Text(st.mtlsHint, gfx.FontSub, c.Muted, "仅保存本机文件路径；私钥口令请使用 DPAPI 凭据引用，不在此处填明文。", gfx.AlignLeft)
	browseW := px(74)
	gap := px(6)
	st.certLabel = belowTLS(90, 18)
	f.Text(st.certLabel, gfx.FontSub, c.Muted, "证书文件 (.pem / .crt)", gfx.AlignLeft)
	st.certShell = belowTLS(110, 30)
	st.certShell.Right = max(left, right-(browseW+gap))
	_, _ = widget.TextFieldIn(f, f.ID(apiNetCertEditID), &st.cert, st.certShell, viewport)
	st.certBrowse = gfx.Rect{Left: st.certShell.Right + gap, Top: st.certShell.Top, Right: right, Bottom: st.certShell.Bottom}
	if st.certBrowse.Right > st.certBrowse.Left {
		dialogButton(f, apiNetBrowseCertCmd, st.certBrowse, "浏览…", 0)
	}
	st.fieldContentY[1], st.fieldHeight[1] = st.certShell.Top-top, st.certShell.Bottom-st.certShell.Top

	st.keyLabel = belowTLS(146, 18)
	f.Text(st.keyLabel, gfx.FontSub, c.Muted, "私钥文件 (.pem / .key)", gfx.AlignLeft)
	st.keyShell = belowTLS(166, 30)
	st.keyShell.Right = max(left, right-(browseW+gap))
	_, _ = widget.TextFieldIn(f, f.ID(apiNetKeyEditID), &st.key, st.keyShell, viewport)
	st.keyBrowse = gfx.Rect{Left: st.keyShell.Right + gap, Top: st.keyShell.Top, Right: right, Bottom: st.keyShell.Bottom}
	if st.keyBrowse.Right > st.keyBrowse.Left {
		dialogButton(f, apiNetBrowseKeyCmd, st.keyBrowse, "浏览…", 0)
	}
	st.fieldContentY[2], st.fieldHeight[2] = st.keyShell.Top-top, st.keyShell.Bottom-st.keyShell.Top

	clearW := px(92)
	st.passLabel = belowTLS(202, 18)
	f.Text(st.passLabel, gfx.FontSub, c.Muted, "私钥口令凭据引用（可选）", gfx.AlignLeft)
	st.passShell = belowTLS(222, 30)
	st.passShell.Right = max(left, right-(clearW+px(8)))
	_, _ = widget.TextFieldIn(f, f.ID(apiNetPassEditID), &st.pass, st.passShell, viewport)
	st.clearCertRect = gfx.Rect{Left: st.passShell.Right + px(8), Top: st.passShell.Top, Right: right, Bottom: st.passShell.Bottom}
	if st.clearCertRect.Right > st.clearCertRect.Left {
		dialogButton(f, apiNetClearCertCmd, st.clearCertRect, "清空证书", 0)
	}
	st.fieldContentY[3], st.fieldHeight[3] = st.passShell.Top-top, st.passShell.Bottom-st.passShell.Top
}

func (d *nativeWindow) apiNetworkHeightDip() int32 {
	const nominal = int32(apiNetModalHeight)
	if d == nil || d.hwnd == 0 || d.dpi <= 0 {
		return nominal
	}
	var client wapi.RECT
	if !wapi.GetClientRect(d.hwnd, &client) || client.Bottom <= 0 {
		return nominal
	}
	maxH := int32(float64(client.Bottom) * 0.85)
	dip := int32(float64(maxH) * 96 / float64(d.dpi))
	if dip < nominal {
		return max(int32(96), dip)
	}
	return nominal
}

func (d *nativeWindow) openAPINetworkModal() {
	if d == nil || d.hwnd == 0 {
		return
	}
	draft := d.apiNetworkDraftFromState()
	st := &apiNetworkModalState{d: d, draft: draft}
	a := &d.app.api
	if a.activeRequestSpec() != nil {
		st.targetCollID = a.activeCollectionID()
		st.targetReqID = a.activeRequestID()
	}
	st.configureEdits()
	if draft.mode == "proxy" {
		st.lastFocus = 0
		st.proxy.RequestFocus()
	}
	if !d.openWinUIModal(modalAPINetwork, "网络与 TLS", apiNetModalWidth, d.apiNetworkHeightDip(), st, func() {
		st.win = nil
	}) {
		return
	}
	d.modal.networkUI = st
	d.modal.network = &st.draft
	st.win = d.modal.winuiWin
}

func (d *nativeWindow) invalidateAPINetworkModal() {
	if d != nil && d.modal.networkUI != nil {
		d.modal.networkUI.refresh()
	} else if d != nil && d.modal.winuiWin != nil {
		d.modal.winuiWin.Invalidate()
	}
}

// apiNetworkSetMode / apiNetworkModalSave / apiNetworkModalWheel are thin
// adapters for existing callers/tests; all state lives in the WinUI view.
func (d *nativeWindow) apiNetworkSetMode(mode string) {
	if d != nil && d.modal.networkUI != nil && d.modal.network == &d.modal.networkUI.draft {
		d.modal.networkUI.setMode(mode)
	}
}

func (d *nativeWindow) apiNetworkModalSave() {
	if d != nil && d.modal.networkUI != nil {
		d.modal.networkUI.save()
	}
}

func (d *nativeWindow) apiNetworkModalWheel(delta int32) {
	if d == nil || d.modal.networkUI == nil {
		return
	}
	d.modal.networkUI.Wheel(gfx.Point{}, int(delta))
}
