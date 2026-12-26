package main

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/adapters/tracer"
	"opstool/internal/adapters/tracer/tnsnet"
)

const (
	tracerNetConfigClass = "OpsToolTracerNetConfigV1"
	tracerNetSniffSearch = "oracle 网络 嗅探 网络嗅探 代理 网卡抓包 tns 代理 tns代理 tns sniff proxy 1521 11521 管理员 转发 127.0.0.1"
	tracerNetProxySearch = "oracle 网络 嗅探 网络嗅探 代理 网卡抓包 tns 代理 tns代理 tns sniff proxy 1521 11521 管理员 转发 127.0.0.1"
)

func isTracerNetMode(m tracer.Mode) bool {
	return m == tracer.ModeOracleSniff || m == tracer.ModeOracleProxy
}

var (
	tracerNetClassOnce sync.Once
	tracerNetClassOK   bool
	tracerNetOwners    sync.Map
)

type tracerNetConfigState struct {
	open            bool
	kind            string // "sniff" / "proxy"
	assetID         string
	hwnd            uintptr
	backdrop        uintptr
	width           int32
	height          int32
	openedAt        time.Time
	hover           int
	err             string
	labels          []string
	labelRects      []wapi.RECT
	edits           []wapi.RECT
	editHwnds       []uintptr
	values          []string
	addresses       []string
	nicLabels       []string
	nicRects        []wapi.RECT
	nicIndex        int
	assets          []tracerTarget
	assetRects      []wapi.RECT
	assetTop        int32
	assetLabelRect  wapi.RECT
	nicLabelRect    wapi.RECT
	noteTop         int32
	noteText        string
	buttonsTop      int32
	okLabel         string
	closeRect       wapi.RECT
	okRect          wapi.RECT
	noRect          wapi.RECT
	switchProxyRect wapi.RECT
}

func ensureTracerNetConfigClass(instance uintptr) bool {
	tracerNetClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(tracerNetConfigClass)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{CbSize: uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})), Style: 0x0008,
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(tracerNetConfigProc), HInstance: instance,
			LpszClassName: uintptr(unsafe.Pointer(name))}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			tracerNetClassOK = true
		}
	})
	return tracerNetClassOK
}

func (d *nativeWindow) openTracerNetConfig(kind, assetID string) bool {
	if d == nil || d.hwnd == 0 || (kind != "sniff" && kind != "proxy") {
		return false
	}
	if !ensureModalClass(d.instance) || !ensureTracerNetConfigClass(d.instance) {
		return false
	}
	d.ensureMainWindowVisibleForModal()
	d.closeTracerNetConfig()
	if d.settingsDlg.open {
		d.closeSettings()
	}
	if d.modal.open {
		d.closeModal()
	}
	if d.confirm.open {
		d.closeConfirm()
	}
	if d.popup != 0 {
		d.closePopup()
	}
	d.clearToast()
	px := d.px
	st := &d.netCfg
	*st = tracerNetConfigState{open: true, kind: kind, openedAt: time.Now(), nicIndex: 0}
	st.assetID = assetID
	st.addresses = tnsnet.LocalIPv4Addresses()
	for _, t := range d.tracerTargets() {
		if t.engine == tracer.EngineOracle {
			st.assets = append(st.assets, t)
		}
	}
	width := px(560)
	inner := width - px(48)
	y := int32(px(92))
	addField := func(label, initial string) {
		st.labels = append(st.labels, label)
		st.labelRects = append(st.labelRects, box(px(24), y, inner, px(18)))
		er := box(px(24), y+px(20), inner, px(34))
		st.edits = append(st.edits, er)
		st.values = append(st.values, initial)
		y = er.Bottom + px(10)
	}
	st.width = width
	if kind == "sniff" {
		addField("服务端端口（1–65535）", "1521")
		st.nicLabelRect = box(px(24), y, inner, px(18))
		st.nicLabels = append(st.nicLabels, "全部非回环网卡")
		st.nicLabels = append(st.nicLabels, st.addresses...)
		st.nicRects = make([]wapi.RECT, len(st.nicLabels))
		top := y + px(24)
		for i := range st.nicLabels {
			st.nicRects[i] = box(px(24), top+int32(i)*px(30), inner, px(28))
		}
		y = top + int32(len(st.nicLabels))*px(30) + px(8)
		st.noteText = "仅捕获非回环 IPv4 明文 TNS 流量，需要管理员权限；IPv6、TCPS 加密或本机 127.0.0.1 请改用 TNS 代理或本机 OCI。"
		st.okLabel = "开始嗅探"
	} else {
		initHost, initPort, initService := "", "1521", ""
		if t, ok := d.tracerTargetByID(assetID); ok && t.engine == tracer.EngineOracle {
			initHost, initService = t.host, t.database
			if strings.TrimSpace(t.port) != "" {
				initPort = t.port
			}
		}
		addField("目标主机（数据库 IP / 域名）", initHost)
		addField("目标端口（1–65535）", initPort)
		addField("服务名（可选，用于展示）", initService)
		addField("本地监听端口（1024–65535）", "11521")
		st.assetLabelRect = box(px(24), y, inner, px(18))
		top := y + px(24)
		st.assetTop = top
		st.assetRects = make([]wapi.RECT, len(st.assets))
		for i := range st.assets {
			st.assetRects[i] = box(px(24), top+int32(i)*px(30), inner, px(28))
		}
		if len(st.assets) > 0 {
			y = top + int32(len(st.assets))*px(30) + px(8)
		} else {
			y = top + px(24) + px(8)
		}
		st.noteText = "客户端改连监听地址即可抓包；监听端口需为 1024–65535 且未被占用。代理只解析 TNS 明文，不自动落盘原始流量。"
		st.okLabel = "启动代理"
	}
	st.noteTop = y
	st.buttonsTop = y + px(86)
	st.height = st.buttonsTop + px(30) + px(20)
	st.closeRect = box(width-px(38), px(14), px(28), px(28))
	st.okRect = box(width-px(24)-px(120), st.buttonsTop, px(120), px(30))
	st.noRect = box(st.okRect.Left-px(8)-px(80), st.buttonsTop, px(80), px(30))
	if kind == "sniff" {
		st.switchProxyRect = box(px(24), st.buttonsTop, px(126), px(30))
	}

	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	cw, ch := client.Right, client.Bottom
	if cw <= 0 || ch <= 0 {
		st.open = false
		return false
	}
	cardLocal := box((cw-width)/2, (ch-st.height)/2, width, st.height)
	x, y0 := origin.X+cardLocal.Left, origin.Y+cardLocal.Top
	x, y0 = clampRectToMonitorWork(d.hwnd, x, y0, width, st.height)
	cardLocal = box(x-origin.X, y0-origin.Y, width, st.height)
	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "",
		0x80000000, origin.X, origin.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if backdrop != 0 {
		disableWindowTransitions(backdrop)
		modalOwners.Store(backdrop, d)
		d.paintModalBackdrop(backdrop, cardLocal, cw, ch, false)
	}
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), tracerNetConfigClass, "", modalWindowStyle(),
		x, y0, width, st.height, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			modalOwners.Delete(backdrop)
			procDestroyWindow.Call(backdrop)
			releasePopupBuffer(backdrop)
		}
		st.open = false
		return false
	}
	disableWindowTransitions(hwnd)
	st.hwnd = hwnd
	st.backdrop = backdrop
	tracerNetOwners.Store(hwnd, d)
	for i, er := range st.edits {
		edit := d.createFlatEdit(hwnd, editAutoHScroll, flatEditUI)
		if edit == 0 {
			continue
		}
		d.layoutFlatSingleLineEdit(edit, modalFieldInner(er, px), flatEditUI, 0)
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(st.values[i]))))
		showWindowNative.Call(edit, 5)
		st.editHwnds = append(st.editHwnds, edit)
	}
	procEnableWindow.Call(d.hwnd, 0)
	d.showModalPairFirstFrame(hwnd, backdrop, x, y0, width, st.height, true, func(mem uintptr) {
		d.paintTracerNetConfig(mem)
	})
	if len(st.editHwnds) > 0 {
		wapi.SetFocus(st.editHwnds[0])
	} else {
		wapi.SetFocus(hwnd)
	}
	wapi.SetForegroundWindow(hwnd)
	return true
}

func (d *nativeWindow) closeTracerNetConfig() {
	if d == nil {
		return
	}
	st := &d.netCfg
	if !st.open {
		return
	}
	hwnd, backdrop := st.hwnd, st.backdrop
	st.open = false
	st.hwnd = 0
	st.backdrop = 0
	if hwnd != 0 {
		tracerNetOwners.Delete(hwnd)
	}
	if d.hwnd != 0 {
		procEnableWindow.Call(d.hwnd, 1)
		d.restoreMainWindowBeforeDestroy()
	}
	hideModalPairAtomically(hwnd, backdrop)
	if hwnd != 0 {
		procDestroyWindow.Call(hwnd)
		releasePopupBuffer(hwnd)
	}
	if backdrop != 0 {
		modalOwners.Delete(backdrop)
		procDestroyWindow.Call(backdrop)
		releasePopupBuffer(backdrop)
	}
	if d.hwnd != 0 {
		d.restoreFocus()
		d.reassertMainWindowAfterDestroy()
	}
	*st = tracerNetConfigState{}
	if d.app != nil {
		d.invalidate()
	}
}

func (d *nativeWindow) tracerNetHit(x, y int32) int {
	st := &d.netCfg
	if inside(st.okRect, x, y) {
		return 1
	}
	if inside(st.noRect, x, y) {
		return 2
	}
	if st.kind == "sniff" && inside(st.switchProxyRect, x, y) {
		return 4
	}
	if inside(st.closeRect, x, y) {
		return 3
	}
	for i, r := range st.nicRects {
		if inside(r, x, y) {
			return 100 + i
		}
	}
	for i, r := range st.assetRects {
		if inside(r, x, y) {
			return 200 + i
		}
	}
	return 0
}

func tracerNetConfigProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := tracerNetOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	if d == nil {
		ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
		return ret
	}
	st := &d.netCfg
	switch msg {
	case 0x0014:
		return 1
	case 0x0133, 0x0138:
		pal := d.ws()
		setTextColor.Call(wParam, colorRef(pal.Text))
		gdiSetBkColor.Call(wParam, colorRef(d.modalFieldFill()))
		return d.modalFieldBrush()
	case 0x000F:
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 {
			popupPaintBuffered(hwnd, dc, st.width, st.height, func(mem uintptr) { d.paintTracerNetConfig(mem) })
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmMouseLeave:
		if st.hover != 0 {
			st.hover = 0
			invalidatePopup(hwnd, nil)
		}
		return 0
	case 0x0200:
		x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
		h := d.tracerNetHit(x, y)
		if h != st.hover {
			st.hover = h
			invalidatePopup(hwnd, nil)
		}
		if h != 0 {
			trackPopupLeave(hwnd)
		}
		return 0
	case 0x0202:
		x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
		switch h := d.tracerNetHit(x, y); {
		case h == 1:
			d.tracerNetConfigSave()
		case h == 2 || h == 3:
			d.closeTracerNetConfig()
		case h == 4:
			assetID := st.assetID
			d.closeTracerNetConfig()
			d.openTracerNetConfig("proxy", assetID)
		case h >= 100 && h-100 < len(st.nicRects):
			st.nicIndex = h - 100
			invalidatePopup(hwnd, nil)
		case h >= 200 && h-200 < len(st.assets):
			a := st.assets[h-200]
			if len(st.editHwnds) >= 3 {
				d.setEditText(st.editHwnds[0], a.host)
				port := a.port
				if strings.TrimSpace(port) == "" {
					port = "1521"
				}
				d.setEditText(st.editHwnds[1], port)
				d.setEditText(st.editHwnds[2], a.database)
				st.err = ""
				invalidatePopup(hwnd, nil)
			}
		}
		return 0
	case 0x0100:
		switch wParam {
		case vkEscape:
			d.closeTracerNetConfig()
		case vkReturn:
			d.tracerNetConfigSave()
		}
		return 0
	case 0x0010:
		d.closeTracerNetConfig()
		return 0
	case 0x0002:
		releasePopupBuffer(hwnd)
		tracerNetOwners.Delete(hwnd)
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func (d *nativeWindow) setEditText(hwnd uintptr, text string) {
	if hwnd != 0 {
		wapi.SendMessageW(hwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
	}
}

func (d *nativeWindow) paintTracerNetConfig(dc uintptr) {
	st := &d.netCfg
	if !st.open {
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	r := box(0, 0, st.width, st.height)
	p.fillRect(dc, r, pal.Surface)
	aaFillRoundRect(dc, p, r, px(RadiusModal), pal.Surface)
	aaStrokeRoundRect(dc, p, r, px(RadiusModal), pal.Border, 1)
	title := "Oracle 网络嗅探"
	subtitle := "仅捕获非回环 IPv4 明文 TNS 流量；需要管理员权限。IPv6、TCPS 加密或本机 127.0.0.1 请改用 TNS 代理或本机 OCI。"
	if st.kind == "proxy" {
		title = "Oracle TNS 代理"
		subtitle = "将本机监听端口转发到真实数据库；客户端改连监听地址即可抓包。免管理员权限，无需注入或修改 HIS6。"
	}
	p.textLeft(dc, box(px(24), px(14), r.Right-px(64), px(24)), p.panelTitle, pal.Text, title)
	if st.hover == 3 {
		aaFillRoundRect(dc, p, st.closeRect, px(7), blendColor(pal.Surface, pal.Text, 0.08))
	}
	xr := insetRect(st.closeRect, px(9), px(9))
	aaLine(dc, xr.Left, xr.Top, xr.Right, xr.Bottom, pal.Text2, 1.3)
	aaLine(dc, xr.Right, xr.Top, xr.Left, xr.Bottom, pal.Text2, 1.3)
	for i, line := range wrapTracerText(dc, p.status, subtitle, st.width-px(48)) {
		if i >= 2 {
			break
		}
		p.textLeft(dc, box(px(24), px(46)+int32(i)*px(18), st.width-px(48), px(18)), p.status, pal.Text3, line)
	}
	for i, label := range st.labels {
		p.textLeft(dc, st.labelRects[i], p.status, pal.Text2, label)
		d.paintModalFieldShell(dc, st.edits[i], false, px)
	}
	if st.kind == "sniff" {
		p.textLeft(dc, st.nicLabelRect, p.status, pal.Text2, "本机网卡 IPv4（点击选择）")
		for i, label := range st.nicLabels {
			row := st.nicRects[i]
			if i == st.nicIndex {
				aaFillRoundRect(dc, p, row, px(6), pal.AccentSoft)
			} else if st.hover == 100+i {
				aaFillRoundRect(dc, p, row, px(6), p.col().Hover)
			}
			ink := pal.Text2
			mark := "○ "
			if i == st.nicIndex {
				ink, mark = pal.Accent, "● "
			}
			p.textLeft(dc, box(row.Left+px(8), row.Top, row.Right-row.Left-px(16), row.Bottom-row.Top), p.status, ink, mark+label)
		}
	} else {
		p.textLeft(dc, st.assetLabelRect, p.status, pal.Text2, "从已保存 Oracle 资产回填目标")
		if len(st.assets) == 0 {
			p.textLeft(dc, box(px(24), st.assetTop, st.width-px(48), px(24)), p.status, pal.Text3, "未找到已保存的 Oracle 资产，可手动填写目标主机 / 端口 / 服务名")
		}
		for i, a := range st.assets {
			row := st.assetRects[i]
			if st.hover == 200+i {
				aaFillRoundRect(dc, p, row, px(6), p.col().Hover)
			}
			text := "填入 " + a.name + " · " + a.host + ":" + firstNonEmpty(a.port, "1521")
			if a.database != "" {
				text += " · " + a.database
			}
			p.textLeft(dc, box(row.Left+px(8), row.Top, row.Right-row.Left-px(16), row.Bottom-row.Top), p.status, pal.Accent, text)
		}
	}
	for i, line := range wrapTracerText(dc, p.status, st.noteText, st.width-px(48)) {
		if i >= 3 {
			break
		}
		p.textLeft(dc, box(px(24), st.noteTop+int32(i)*px(18), st.width-px(48), px(18)), p.status, pal.Text3, line)
	}
	if st.err != "" {
		p.textLeft(dc, box(px(24), st.noteTop+px(56), st.width-px(48), px(22)), p.status, p.col().Danger, st.err)
	}
	if st.kind == "sniff" {
		if st.hover == 4 {
			aaFillRoundRect(dc, p, st.switchProxyRect, px(7), p.col().Hover)
		}
		aaStrokeRoundRect(dc, p, st.switchProxyRect, px(7), pal.Border, 1)
		p.textCenter(dc, st.switchProxyRect, p.body, pal.Text2, "改用 TNS 代理")
	}
	if st.hover == 2 {
		aaFillRoundRect(dc, p, st.noRect, px(7), p.col().Hover)
	}
	aaStrokeRoundRect(dc, p, st.noRect, px(7), pal.Border, 1)
	p.textCenter(dc, st.noRect, p.body, pal.Text, "取消")
	okFill := pal.Accent
	if st.hover == 1 {
		okFill = blendColor(pal.Accent, pal.Text, 0.12)
	}
	aaFillRoundRect(dc, p, st.okRect, px(7), okFill)
	p.textCenter(dc, st.okRect, p.bodyStrong, p.col().PrimaryText, st.okLabel)
}

func (d *nativeWindow) tracerNetConfigSave() {
	st := &d.netCfg
	if !st.open {
		return
	}
	fail := func(msg string) {
		st.err = msg
		if st.hwnd != 0 {
			invalidatePopup(st.hwnd, nil)
		}
	}
	if st.kind == "sniff" {
		if len(st.editHwnds) < 1 {
			return
		}
		port, err := strconv.Atoi(strings.TrimSpace(nativeEditText(st.editHwnds[0])))
		if err != nil || port < 1 || port > 65535 {
			fail("服务端端口需为 1–65535 的整数")
			return
		}
		cfg := tnsnet.Config{ServerPort: port}
		if st.nicIndex > 0 && st.nicIndex-1 < len(st.addresses) {
			cfg.Addresses = []string{st.addresses[st.nicIndex-1]}
		}
		d.closeTracerNetConfig()
		d.launchTracerNet("sniff", cfg)
		return
	}
	if len(st.editHwnds) < 4 {
		return
	}
	host := strings.TrimSpace(nativeEditText(st.editHwnds[0]))
	if host == "" {
		fail("请填写目标数据库主机（IP 或域名）")
		return
	}
	targetPort, err := strconv.Atoi(strings.TrimSpace(nativeEditText(st.editHwnds[1])))
	if err != nil || targetPort < 1 || targetPort > 65535 {
		fail("目标端口需为 1–65535 的整数")
		return
	}
	service := strings.TrimSpace(nativeEditText(st.editHwnds[2]))
	listenPort, err := strconv.Atoi(strings.TrimSpace(nativeEditText(st.editHwnds[3])))
	if err != nil || listenPort < 1024 || listenPort > 65535 {
		fail("本地监听端口需为 1024–65535 的整数")
		return
	}
	probe, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", listenPort))
	if err != nil {
		fail(fmt.Sprintf("本地监听端口 127.0.0.1:%d 已被占用或不可用", listenPort))
		return
	}
	probe.Close()
	cfg := tnsnet.Config{ListenPort: listenPort, TargetHost: host, TargetPort: targetPort, Service: service}
	d.closeTracerNetConfig()
	d.launchTracerNet("proxy", cfg)
}

func (d *nativeWindow) launchTracerNet(kind string, cfg tnsnet.Config) {
	s := &d.app.tracer
	s.enabled = true
	mode := tracer.ModeOracleProxy
	name := "Oracle TNS 代理"
	if kind == "sniff" {
		mode = tracer.ModeOracleSniff
		name = "Oracle 网络嗅探"
	}
	sess := &tracerSession{
		id: s.nextID, engine: tracer.EngineOracle, mode: mode, status: tracerIdle,
		filter: s.filter, ring: tracer.NewRing(tracer.DefaultRingCapacity), netCfg: &cfg,
	}
	if mode == tracer.ModeOracleSniff {
		sess.host = "本机网卡"
		sess.port = strconv.Itoa(cfg.ServerPort)
		name = "Oracle 网络嗅探 · :" + sess.port
	} else {
		sess.host = cfg.TargetHost
		sess.port = strconv.Itoa(cfg.TargetPort)
		sess.database = cfg.Service
		name = "TNS 代理 → " + net.JoinHostPort(cfg.TargetHost, strconv.Itoa(cfg.TargetPort))
	}
	sess.connName = tracerTabTitle(s.sessions, name)
	s.nextID++
	s.sessions = append(s.sessions, sess)
	d.tracerActivateSession(len(s.sessions) - 1)
	d.tracerStart(sess)
	d.invalidate()
}

func (d *nativeWindow) startTracerNetSession(sess *tracerSession) {
	if sess == nil || sess.netCfg == nil {
		return
	}
	var impl tracerSessionEngine
	switch sess.mode {
	case tracer.ModeOracleSniff:
		impl = tnsnet.NewSnifferEngine(*sess.netCfg)
	case tracer.ModeOracleProxy:
		impl = tnsnet.NewProxyEngine(*sess.netCfg)
	default:
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	sess.impl, sess.cancel, sess.runCtx = impl, cancel, ctx
	sess.paused.Store(false)
	sess.started = time.Now()
	sess.notice, sess.lastErr = "", ""
	sess.status = tracerStarting
	d.invalidate()
	go func() {
		probe, done := context.WithTimeout(ctx, 15*time.Second)
		defer done()
		err := impl.Start(probe)
		d.postToUI(func() { d.tracerStarted(sess, ctx, impl, err) })
	}()
}

func (d *nativeWindow) tracerNetListenAddr(sess *tracerSession) string {
	if sess == nil {
		return ""
	}
	if a, ok := sess.impl.(interface{ ListenAddr() string }); ok {
		if v := strings.TrimSpace(a.ListenAddr()); v != "" {
			return v
		}
	}
	if sess.netCfg != nil && sess.netCfg.ListenPort > 0 {
		return fmt.Sprintf("127.0.0.1:%d", sess.netCfg.ListenPort)
	}
	return ""
}

func (d *nativeWindow) copyTracerNetListenAddr() {
	sess := d.app.tracer.activeSession()
	if sess == nil || sess.mode != tracer.ModeOracleProxy {
		d.setToast("当前没有 TNS 代理会话")
		return
	}
	addr := d.tracerNetListenAddr(sess)
	if addr == "" {
		d.setToast("代理尚未监听")
		return
	}
	if setClipboardText(d.hwnd, addr) {
		d.setToast("已复制 TNS 代理监听地址 " + addr)
	}
}

// tracerNetTNSNamesSnippet 按当前代理监听端口与服务名生成 tnsnames.ora 片段。
func tracerNetTNSNamesSnippet(sess *tracerSession) string {
	if sess == nil || sess.netCfg == nil {
		return ""
	}
	port := sess.netCfg.ListenPort
	svc := strings.TrimSpace(sess.netCfg.Service)
	if svc == "" {
		svc = strings.TrimSpace(sess.database)
	}
	if svc == "" {
		svc = "ORCL"
	}
	alias := svc
	if len(alias) > 32 {
		alias = alias[:32]
	}
	return fmt.Sprintf("%s =\n  (DESCRIPTION =\n    (ADDRESS = (PROTOCOL = TCP)(HOST = 127.0.0.1)(PORT = %d))\n    (CONNECT_DATA =\n      (SERVICE_NAME = %s)\n    )\n  )", alias, port, svc)
}

func (d *nativeWindow) copyTracerNetTNSNames() {
	sess := d.app.tracer.activeSession()
	if sess == nil || sess.mode != tracer.ModeOracleProxy || sess.netCfg == nil {
		d.setToast("当前没有 TNS 代理会话")
		return
	}
	snippet := tracerNetTNSNamesSnippet(sess)
	if snippet == "" {
		d.setToast("代理尚未监听")
		return
	}
	if setClipboardText(d.hwnd, snippet) {
		d.setToast("已复制 tnsnames 片段")
	} else {
		d.setToast("复制 tnsnames 片段失败，请检查剪贴板后重试")
	}
}

func (d *nativeWindow) tracerNetProxyConnCount(sess *tracerSession) int {
	if sess == nil || sess.impl == nil {
		return 0
	}
	if st, ok := sess.impl.(interface{ ConnStats() (int, int64) }); ok {
		active, _ := st.ConnStats()
		return active
	}
	return 0
}

func (d *nativeWindow) paintTracerNetEntry(dc uintptr, row wapi.RECT, i int) {
	p, pal, px := d.painter, d.ws(), d.px
	name, sub, badgeText := "Oracle 网络嗅探", "仅 IPv4 网卡抓包 · 默认 1521 · 需管理员", "SN"
	kind := "sniff"
	if i == 1 {
		name, sub, badgeText, kind = "Oracle TNS 代理", "127.0.0.1 转发 · 免管理员免注入", "PX", "proxy"
	}
	if d.hoverIn(row) {
		aaFillRoundRect(dc, p, row, px(8), p.col().Hover)
	}
	ink := p.col().Warning
	if i == 1 {
		ink = p.col().Success
	}
	badge := d.paintSidebarBadgeOnly(dc, row, row.Left+px(8), badgeText, ink)
	x := badge.Right + px(10)
	w := row.Right - px(4) - x
	p.textLeft(dc, box(x, row.Top+px(9), w, px(18)), p.bodyStrong, pal.Text, name)
	p.textLeft(dc, box(x, row.Top+px(27), w, px(16)), p.status, p.col().Muted, sub)
	if recording, paused := d.tracerNetEntryState(kind); recording || paused {
		dotColor := d.painter.col().Success
		if paused && !recording {
			dotColor = d.painter.col().Warning
		}
		p.dot(dc, row.Right-px(10), row.Top+px(18), px(3), dotColor)
	}
	d.hits.addFocus(row, act("tracer-net-entry", kind, i), name+" · "+sub)
}

func (d *nativeWindow) openTracerNetContextMenu(a action, x, y int32) {
	kind := "sniff"
	header := "Oracle 网络嗅探"
	if a.a == "proxy" {
		kind, header = "proxy", "Oracle TNS 代理"
	}
	items := []explorerMenuEntry{
		sshMenuSection("网络追踪"),
		{label: "⚙ 配置并启动…", kind: "config", icon: menuIconEdit},
		{label: "▶ 立即启动", kind: "start", icon: menuIconPlay},
	}
	pt := wapi.POINT{X: x, Y: y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	d.openTitledContextMenu(header, items, pt.X, pt.Y, func(choice string) {
		if choice == "config" || choice == "start" {
			d.openTracerNetConfig(kind, "")
		}
	})
}
