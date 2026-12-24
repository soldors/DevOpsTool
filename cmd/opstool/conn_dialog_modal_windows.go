package main

// conn_dialog_modal_windows.go · 连接配置弹窗（托管于 ModalDialogFrame）。
//
// 复用 connDialogState 数据模型与 connectionInput/testLiveConnection/saveLiveConnection，
// 但容器改为 ModalDialogFrame：统一 owned 层级 + 遮罩投影 + 28×28 关闭 +
// Esc 关闭 + 原生 EDIT 失焦吞点击防护（WM_LBUTTONDOWN 捕获 / WM_LBUTTONUP 提交）。
// 输入框为无边框 FlatRoundedEdit（EDIT 去掉 WS_EX_CLIENTEDGE/WS_BORDER），
// 原生 EDIT 严格放入 bodyViewport 裁剪区，滚动越界及时隐藏，绝不穿透顶/底栏。

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/core"
)

// connSegOption 描述分段控件的一个选项。
type connSegOption struct {
	key   string
	label string
}

const connEditClass = "EDIT"

// connModalOpen 打开连接弹窗（新底座）。等价于旧的 showConnDialog。
func (d *nativeWindow) showConnDialog(cd *connDialogState) {
	if d == nil || cd == nil {
		return
	}
	d.hideSidebarFilterEdits()
	d.conn = cd
	if d.hwnd == 0 {
		// 无窗口（纯逻辑测试）：仅保留状态，不创建原生控件。
		return
	}
	if d.popup != 0 {
		return
	}
	d.openConnModalFrame(cd)
}

const (
	connModalDefaultWidth = 580
	formModalHeaderH      = 64
	formModalFooterH      = 96
	connFieldRowH         = 38
	connFieldShellH       = 28
	connSectionHeaderH    = 24
	connSectionGap        = 6
	connFieldPad          = 8
	connPortInlineLabelW  = 36
	connEyeTrailing       = 30
)

func (d *nativeWindow) connModalWidth() int32 { return d.px(connModalDefaultWidth) }

// connModalDesiredHeight 让默认弹窗刚好容纳完整表单，减少无谓滚动。
func (d *nativeWindow) connModalDesiredHeight() int32 {
	return d.connModalDesiredHeightFor(d.conn)
}

func (d *nativeWindow) connModalDesiredHeightFor(cd *connDialogState) int32 {
	if cd == nil {
		cd = d.modal.conn
	}
	if cd == nil {
		cd = newConnDialog()
	}
	plan := connLayoutPlanFor(cd, d.px)
	return d.px(formModalHeaderH) + plan.contentH + d.px(formModalFooterH)
}

// connModalRows 返回渲染行（含驱动分段、只读段、TLS段、Oracle 两段）。
// 基础连接字段固定在分段头部，其余高级项保持稳定顺序。
func connModalRows(cd *connDialogState) []string {
	rows := []string{"driver", "name", "host", "port", "db", "username", "password"}
	if connDriverOptionFor(cd.driver).Driver == core.DriverOracle {
		// Oracle 的 Prefer 实际发送 TCPS，协议首屏可见，切换驱动时保持密码框位置不变。
		return append(rows, "tls", "oracleMode", "oracleRole", "readonly", "sshRoute")
	}
	rows = append(rows, "readonly", "tls", "sshRoute")
	return rows
}

// openConnModalFrame 创建 ModalDialogFrame 并挂载连接表单控件。
func (d *nativeWindow) openConnModalFrame(cd *connDialogState) {
	if !ensureModalClass(d.instance) {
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
	width := d.connModalWidth()
	desired := d.connModalDesiredHeightFor(cd)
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
		// 保持 d.conn 供无窗口测试/后续逻辑读取，不置空。
		return
	}
	disableWindowTransitions(hwnd)
	d.modal = modalDialog{
		hwnd: hwnd, backdrop: backdrop, width: width, height: height, open: true,
		kind: modalConn, title: cd.title, pressed: -1, hover: -1,
		conn: cd, connSegRects: map[string][]wapi.RECT{}, connFooterBtns: map[string]wapi.RECT{},
	}
	d.connBuildModalControls()
	// 首帧前必须先算出布局并把原生 EDIT 摆到正确位置，否则 6 个输入框会
	// 全部堆在卡片左上角 (0,0) 的 10×26 像素里，看起来像"隐形输入框"。
	d.connRelayoutModalEdits()
	// 子 EDIT 在隐藏父窗内先完成布局并置 SW_SHOW，随父窗同帧显现，
	// 避免卡片亮出后再逐个定位输入框造成首帧空白。
	d.connShowModalEdits()
	d.connApplyPasswordMask()
	modalOwners.Store(hwnd, d)
	procEnableWindow.Call(d.hwnd, 0)
	d.showAssetFormFirstFrame(hwnd, backdrop, x, y)
	if len(d.modal.connEdits) > 0 {
		wapi.SetFocus(d.modal.connEdits[0])
	}
	wapi.SetForegroundWindow(hwnd)
}

// paintModalBackdrop 复用统一遮罩 + 3-Pass 投影缓存；供打开与高度重排共享。
func (d *nativeWindow) paintModalBackdrop(backdrop uintptr, cardLocal wapi.RECT, cw, ch int32, keepCorners bool) {
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	d.submitModalBackdrop(backdrop, cardLocal, cw, ch, origin.X, origin.Y, keepCorners)
}

// ---------- 原生 EDIT 生命周期 ----------

func (d *nativeWindow) connEditCreate(module uintptr, key, initial string, password bool) uintptr {
	style := editAutoHScroll
	if password {
		style |= editPassword
	}
	edit := d.createFlatEdit(d.modal.hwnd, style, flatEditUI)
	if edit == 0 {
		return 0
	}
	wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(initial))))
	if password {
		setEditPasswordVisible(edit, d.modal.connPwVisible)
	}
	editSubclass.Call(edit, syscall.NewCallback(connEditSubclass), 77, d.modal.hwnd)
	return edit
}

// connBuildModalControls 一次性创建全部原生 EDIT，按行布局排布。
func (d *nativeWindow) connBuildModalControls() {
	cd := d.modal.conn
	module := wapi.GetModuleHandleW("")
	d.modal.connEdits = d.modal.connEdits[:0]
	d.modal.connEditRects = d.modal.connEditRects[:0]
	d.modal.connFieldKeys = d.modal.connFieldKeys[:0]
	for _, key := range connModalRows(cd) {
		if !connFieldIsEdit(key) {
			continue
		}
		edit := d.connEditCreate(module, key, cd.getField(key), key == "password")
		d.modal.connEdits = append(d.modal.connEdits, edit)
		d.modal.connEditRects = append(d.modal.connEditRects, wapi.RECT{})
		d.modal.connFieldKeys = append(d.modal.connFieldKeys, key)
		d.setConnEditCue(edit, key)
	}
}

func connFieldIsEdit(key string) bool {
	switch key {
	case "name", "host", "port", "db", "username", "password":
		return true
	}
	return false
}

func (d *nativeWindow) setConnEditCue(edit uintptr, key string) {
	if edit == 0 {
		return
	}
	switch key {
	case "db":
		switch connDriverOptionFor(d.modal.conn.driver).Driver {
		case core.DriverMySQL:
			setEditCue(edit, "默认数据库（可选）")
		case core.DriverOracle:
			setEditCue(edit, connDatabasePlaceholder(d.modal.conn))
		default:
			setEditCue(edit, "默认库（可选）")
		}
	case "host":
		setEditCue(edit, "主机地址")
	case "port":
		setEditCue(edit, "端口")
	case "username":
		setEditCue(edit, "用户名")
	case "password":
		setEditCue(edit, "密码")
	}
}

// connShowModalEdits 首帧后显示所有 EDIT。
// connShowModalEdits 首帧后同步 EDIT 可见性。
// 注意：绝不能再无条件 SW_SHOW 全部 EDIT——那会把 relayout 判定为
// "滚出视口"而隐藏的输入框重新显示在创建坐标 (0,0)，表现为"隐形输入框"。
func (d *nativeWindow) connShowModalEdits() {
	d.connRelayoutModalEdits()
}

// connDestroyModalEdits 销毁全部原生 EDIT（关闭时）。
func (d *nativeWindow) connDestroyModalEdits() {
	for _, e := range d.modal.connEdits {
		if e != 0 {
			procDestroyWindow.Call(e)
		}
	}
	d.modal.connEdits = nil
	d.modal.connEditRects = nil
	d.modal.connFieldKeys = nil
}

// connRelayoutModalEdits 依据当前卡片尺寸与滚动偏移重新摆放原生 EDIT。
func (d *nativeWindow) connRelayoutModalEdits() {
	if d.modal.kind != modalConn {
		return
	}
	l := d.connLayout()
	view := l.bodyViewport
	places := make([]editPlacement, 0, len(d.modal.connEdits))
	for i, e := range d.modal.connEdits {
		if e == 0 || i >= len(l.fields) {
			continue
		}
		key := l.fields[i].key
		shell := l.fields[i].shell
		trailing := int32(0)
		switch key {
		case "password":
			trailing = d.px(connEyeTrailing) // 眼睛内嵌在输入框右侧，仅扣一次
		case "port":
			// 端口外壳内左侧有紧凑内联标签，文字从标签右侧开始。
			inset := d.px(connPortInlineLabelW)
			shell = box(shell.Left+inset, shell.Top, max(0, shell.Right-shell.Left-inset), shell.Bottom-shell.Top)
		}
		// EDIT 矩形只由外壳矩形推导，绝不在这里再叠加 scrollY/Header 偏移。
		inner := d.flatSingleLineRect(shell, flatEditUI, trailing)
		visible := inner.Right > inner.Left && inner.Bottom > inner.Top &&
			inner.Top >= view.Top && inner.Bottom <= view.Bottom
		places = append(places, editPlacement{hwnd: e, rect: inner, visible: visible})
	}
	// 原子提交 + 按视口精裁 + 同步重绘（杜绝拖动过程中的白块穿行/闪烁）。
	d.deferRelayoutEdits(view, places, d.modal.hwnd)
}

const pxHalf = 1

// connEditSubclass 处理多 EDIT 的焦点/回车/Esc 与失去焦点吞点击防护。
func connEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0007: // WM_SETFOCUS
		if d != nil && d.modal.kind == modalConn {
			d.connFocusEdit(hwnd)
			invalidatePopup(d.modal.hwnd, nil)
		}
	case 0x0008: // WM_KILLFOCUS
		if d != nil {
			invalidatePopup(d.modal.hwnd, nil)
		}
	case 0x0100: // WM_KEYDOWN
		if d != nil && d.modal.kind == modalConn {
			switch wParam {
			case 0x0D: // Enter -> 保存
				if d.connCommitEditsToState() {
					d.modalButtonActivate(1)
				}
				return 0
			case 0x1B: // Esc -> 关闭
				d.closeModal()
				return 0
			case 0x09: // Tab
				d.connCycleFocus(shiftDown())
				return 0
			}
		}
	case 0x0300: // WM_CHAR 输入后刷新校验/标签
		if d != nil && d.modal.kind == modalConn {
			d.connCommitEditsToState()
			invalidatePopup(d.modal.hwnd, nil)
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// connFocusEdit 记录当前聚焦字段并高亮。
func (d *nativeWindow) connFocusEdit(edit uintptr) {
	for i, e := range d.modal.connEdits {
		if e == edit && i < len(d.modal.connFieldKeys) {
			d.modal.connFocusedKey = d.modal.connFieldKeys[i]
			// 聚焦即把该行滚入可见区（矮窗口下密码/用户名等行也能到达）。
			d.connScrollIntoView(i)
			return
		}
	}
}

// connCycleFocus Tab/Shift+Tab 在可用 EDIT between 依次移动。
func (d *nativeWindow) connCycleFocus(back bool) {
	n := len(d.modal.connEdits)
	if n == 0 {
		return
	}
	idx := -1
	for i, e := range d.modal.connEdits {
		if e == d.connFocusedKeyEdit() {
			idx = i
			break
		}
	}
	if idx < 0 {
		idx = 0
	} else if back {
		idx = (idx - 1 + n) % n
	} else {
		idx = (idx + 1) % n
	}
	if d.modal.connEdits[idx] != 0 {
		wapi.SetFocus(d.modal.connEdits[idx])
	}
}

func (d *nativeWindow) connFocusedKeyEdit() uintptr {
	for i, k := range d.modal.connFieldKeys {
		if k == d.modal.connFocusedKey && i < len(d.modal.connEdits) {
			return d.modal.connEdits[i]
		}
	}
	return 0
}

var (
	moveWindow = user32.NewProc("MoveWindow")
)

// connCommitEditsToState 把全部 EDIT 文本回写到 connDialogState。
func (d *nativeWindow) connCommitEditsToState() bool {
	if d.modal.conn == nil {
		return false
	}
	for i, e := range d.modal.connEdits {
		if i >= len(d.modal.connFieldKeys) {
			break
		}
		d.modal.conn.setField(d.modal.connFieldKeys[i], nativeEditText(e))
	}
	return true
}

// connModalWindowMessages 处理 modalConn 专属鼠标/滚轮事件（由 modalProc 调用）。
func (d *nativeWindow) connModalClick(x, y int32) bool {
	m := &d.modal
	// 关闭按钮由 modalButtonAt 统一处理；此处处理分段、按钮、密码显隐。
	if r, ok := m.connFooterBtns["test"]; ok && inside(r, x, y) {
		d.connModalTest()
		return true
	}
	if r, ok := m.connFooterBtns["cancel"]; ok && inside(r, x, y) {
		d.closeModal()
		return true
	}
	if r, ok := m.connFooterBtns["save"]; ok && inside(r, x, y) {
		d.connModalSave()
		return true
	}
	if inside(m.connEyeRect, x, y) {
		m.connPwVisible = !m.connPwVisible
		d.connApplyPasswordMask()
		invalidatePopup(m.hwnd, nil)
		return true
	}
	cd := m.conn
	if cd == nil {
		return false
	}
	// 驱动分段
	if rects, ok := m.connSegRects["driver"]; ok {
		for i, r := range rects {
			if inside(r, x, y) && i < len(connDriverOptions) {
				d.connCommitEditsToState()
				d.cancelLiveConnTest()
				connSelectDriver(cd, connDriverOptions[i].Label)
				d.connRebuildForDriverChange()
				return true
			}
		}
	}
	if rects, ok := m.connSegRects["oracleMode"]; ok {
		for i, r := range rects {
			if inside(r, x, y) {
				d.cancelLiveConnTest()
				cd.tested = ""
				if i == 0 {
					cd.oracleMode = "service_name"
				} else {
					cd.oracleMode = "sid"
				}
				// 连接方式切换：数据库行标签与 placeholder 同步刷新。
				d.connRefreshDatabaseRow()
				invalidatePopup(m.hwnd, nil)
				return true
			}
		}
	}
	if rects, ok := m.connSegRects["oracleRole"]; ok {
		roles := []string{"normal", "sysdba", "sysoper"}
		for i, r := range rects {
			if inside(r, x, y) && i < len(roles) {
				d.cancelLiveConnTest()
				cd.tested = ""
				cd.oracleRole = roles[i]
				invalidatePopup(m.hwnd, nil)
				return true
			}
		}
	}
	if rects, ok := m.connSegRects["readonly"]; ok {
		policies := []ReadOnlyPolicy{ReadOnlyDefaultWritable, ReadOnlyDefaultReadOnly, ReadOnlyForceLocked}
		for i, r := range rects {
			if inside(r, x, y) && i < len(policies) {
				if d.app.settings.ReadOnlyPolicy == ReadOnlyForceLocked {
					return true // 强制锁定不可改
				}
				cd.readOnlyLocked = policies[i] == ReadOnlyForceLocked
				cd.readOnly = policies[i] != ReadOnlyDefaultWritable || cd.readOnlyLocked
				invalidatePopup(m.hwnd, nil)
				return true
			}
		}
	}
	for _, r := range m.connSegRects["sshRoute"] {
		if inside(r, x, y) {
			anchor := d.modalRectToScreen(r)
			d.chooseSSHRoute(&anchor, func(id string) {
				if d.modal.conn == cd {
					d.cancelLiveConnTest()
					cd.tested = ""
					cd.sshRoute = id
					cd.dirty = true
					invalidatePopup(m.hwnd, nil)
				}
			})
			return true
		}
	}
	if rects, ok := m.connSegRects["tls"]; ok {
		modes := connTLSModes()
		for i, r := range rects {
			if inside(r, x, y) && i < len(modes) {
				if cd.envProd {
					return true // 生产环境固定 verify-full
				}
				d.cancelLiveConnTest()
				cd.tested = ""
				cd.tlsMode = modes[i]
				invalidatePopup(m.hwnd, nil)
				return true
			}
		}
	}
	return false
}

// connTLSModes 返回四方言真实生效的 TLS 模式枚举。
func connTLSModes() []string {
	return []string{core.TLSDisable, core.TLSPrefer, core.TLSRequire, core.TLSVerifyFull}
}

// releaseConnEditBrush 释放连接弹窗自持有（若有）的 EDIT 背景刷。
func (d *nativeWindow) releaseConnEditBrush() {
	if d.modal.connEditBrush != 0 {
		procDeleteObject.Call(d.modal.connEditBrush)
		d.modal.connEditBrush = 0
	}
}

// connSurfaceHWND 返回当前连接弹窗可重绘的 hwnd（模态优先，否则旧 popup）。
func (d *nativeWindow) connSurfaceHWND() uintptr {
	if d.modal.open && d.modal.kind == modalConn && d.modal.hwnd != 0 {
		return d.modal.hwnd
	}
	return d.popup
}

// connSurfaceClose 关闭当前连接弹窗（模态关闭或旧 popup 关闭）。
func (d *nativeWindow) connSurfaceClose() {
	if d.modal.open && d.modal.kind == modalConn {
		d.closeModal()
		return
	}
	d.closePopup()
}

// 四种驱动的原生字段相同，只有分段选项、默认端口和数据库提示发生变化。
func (d *nativeWindow) connRebuildForDriverChange() {
	m := &d.modal
	if m.kind != modalConn || m.conn == nil {
		return
	}
	clear(m.connSegRects)
	if m.connPwVisible {
		m.connPwVisible = false
		d.connApplyPasswordMask()
	}
	d.connSetPortText(m.conn.port)
	d.connRefreshDatabaseRow()
	d.connRelayoutModalEdits()
	if m.hwnd != 0 {
		invalidatePopup(m.hwnd, nil)
	}
}

// connSetPortText 把端口值写入端口 EDIT（驱动切换后同步默认端口）。
func (d *nativeWindow) connSetPortText(port string) {
	for i, e := range d.modal.connEdits {
		if e == 0 || i >= len(d.modal.connFieldKeys) {
			continue
		}
		if d.modal.connFieldKeys[i] != "port" {
			continue
		}
		wapi.SendMessageW(e, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(port))))
		if cd := d.modal.conn; cd != nil {
			cd.port = port
		}
		return
	}
}

// connModalTest 触发测试连接（沿用旧异步探活 + 事件回写）。
func (d *nativeWindow) connModalTest() {
	d.connCommitEditsToState()
	cd := d.modal.conn
	if cd == nil {
		return
	}
	if cd.live {
		d.testLiveConnection(cd)
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	// 演示模式：同步给一句反馈。
	if cd.host == "" {
		cd.tested = "连接失败：主机为空"
	} else {
		cd.tested = "连接成功 · 12 ms · 只读权限已确认"
	}
	invalidatePopup(d.modal.hwnd, nil)
}

// connModalSave 保存连接（沿用旧持久化与连接池驱逐）。
func (d *nativeWindow) connModalSave() {
	d.connCommitEditsToState()
	cd := d.modal.conn
	if cd == nil {
		return
	}
	if cd.live {
		d.saveLiveConnection(cd)
		return
	}
	if problem := connDialogValidate(cd); problem != "" {
		cd.tested = problem
		invalidatePopup(d.modal.hwnd, nil)
		return
	}
	d.commitModalConnAsset(cd)
}

// commitModalConnAsset 演示模式落库（与旧 dispatchPopup conn-save 行为一致）。
func (d *nativeWindow) commitModalConnAsset(cd *connDialogState) {
	env := envTest
	if cd.envProd {
		env = envProd
	}
	d.app.assets = append(d.app.assets, asset{
		id: core.NewID("asset"), name: cd.name, env: env, driver: cd.driver,
		host: cd.host, port: cd.port, db: cd.db, kind: moduleSQL, readOnly: cd.readOnly, policy: savedAssetPolicy(cd.readOnly, cd.readOnlyLocked), user: cd.username, tlsMode: cd.tlsMode,
		oracleMode: cd.oracleMode, oracleRole: cd.oracleRole,
	})
	d.setToast("已保存连接 " + cd.name)
	d.closeModal()
}

// connApplyPasswordMask 切换密码显隐。
func (d *nativeWindow) connApplyPasswordMask() {
	for i, k := range d.modal.connFieldKeys {
		if k != "password" || i >= len(d.modal.connEdits) || d.modal.connEdits[i] == 0 {
			continue
		}
		setEditPasswordVisible(d.modal.connEdits[i], d.modal.connPwVisible)
	}
}

// ---------- 布局与绘制 ----------

// connFieldShell 是一个表单字段的圆角外壳矩形（物理像素，已含滚动偏移）。
type connFieldShell struct {
	key   string
	shell wapi.RECT
}

type connSectionTitle struct {
	title string
	top   int32
}

// connLayoutPlan 计算与滚动无关的相对行位置和内容高度。
// 基础连接与安全与高级两组共用同一份行顺序，绘制与 EDIT 定位只消费它。
type connLayoutPlan struct {
	rowTops    map[string]int32
	order      []string
	basicTitle int32
	advDivider int32
	advTitle   int32
	contentH   int32
}

func connLayoutPlanFor(cd *connDialogState, px func(int32) int32) connLayoutPlan {
	plan := connLayoutPlan{rowTops: map[string]int32{}}
	if cd == nil {
		cd = newConnDialog()
	}
	rows := connModalRows(cd)
	basicN := min(7, len(rows)) // 前 7 项固定为基础连接字段
	basic, adv := rows[:basicN], rows[basicN:]
	plan.order = append(plan.order, basic...)
	plan.order = append(plan.order, adv...)
	rowH := px(connFieldRowH)
	y := int32(0)
	plan.basicTitle = y
	y += px(connSectionHeaderH)
	for _, key := range basic {
		if key == "port" {
			continue // 与 host 同行
		}
		plan.rowTops[key] = y
		if key == "host" {
			plan.rowTops["port"] = y
		}
		y += rowH
	}
	y += px(connSectionGap)
	plan.advDivider = y
	y += px(8)
	plan.advTitle = y
	y += px(connSectionHeaderH)
	for _, key := range adv {
		plan.rowTops[key] = y
		y += rowH
	}
	plan.contentH = px(connFieldPad) + y + px(connFieldPad)
	return plan
}

// connModalLayout 是连接弹窗的**唯一布局真源**：
// 绘制圆角外壳、定位原生 EDIT、登记分段按钮命中区全部从它读取，
// 严禁在绘制与 relayout 中各自再算一遍 Y 坐标。
type connModalLayout struct {
	headerH, footerH int32
	bodyViewport     wapi.RECT
	contentH         int32
	scrollY          int32
	fields           []connFieldShell
	fieldMap         map[string]wapi.RECT
	rowTops          map[string]int32
	segRows          map[string]wapi.RECT
	sections         []connSectionTitle
	dividers         []int32
	order            []string
}

// connLayout 一次性计算全部控件的物理像素矩形。
//
// 关键顺序（历史缺陷根因）：**先把 scrollY 钳位到 [0, maxScroll]，再据此计算
// 所有矩形**。旧实现用未钳位的 scrollY 生成 connEditRects，却在钳位后用新
// scrollY 绘制，二者相差一次钳位增量 → 端口值漂到上一行外壳、白块压住上方
// 分段按钮。另外 contentH 必须基于"未滚动"的内容高度，否则滚动越多内容越矮，
// maxScroll 自我收缩导致抖动。
func (d *nativeWindow) connLayout() connModalLayout {
	m := &d.modal
	ph := d.px
	l := connModalLayout{headerH: ph(formModalHeaderH), footerH: ph(formModalFooterH),
		rowTops: map[string]int32{}, segRows: map[string]wapi.RECT{}, fieldMap: map[string]wapi.RECT{}}
	m.connHeaderH, m.connFooterH = l.headerH, l.footerH

	bodyTop := l.headerH
	bodyBottom := m.height - l.footerH
	if bodyBottom < bodyTop {
		bodyBottom = bodyTop
	}
	l.bodyViewport = box(0, bodyTop, m.width, bodyBottom-bodyTop)
	m.connBodyRect = l.bodyViewport

	cd := m.conn
	if cd == nil {
		cd = newConnDialog()
	}
	plan := connLayoutPlanFor(cd, ph)
	// 内容高度：所有行 + 分组标题 + 上下内边距，与滚动偏移无关（SSOT）。
	l.contentH = plan.contentH
	m.connContentH = l.contentH

	viewport := l.bodyViewport.Bottom - l.bodyViewport.Top
	m.connScroll.SetDPI(d.dpi)
	m.connScroll.Vertical = true
	maxScroll := int32(0)
	if l.contentH > viewport {
		maxScroll = l.contentH - viewport
	}
	if m.connScrollY > maxScroll {
		m.connScrollY = maxScroll
	}
	if m.connScrollY < 0 {
		m.connScrollY = 0
	}
	l.scrollY = m.connScrollY
	m.connScroll.SetMetrics(int64(viewport), int64(l.contentH), int64(l.scrollY))
	if m.connScroll.Visible {
		scrollTrackH := max(0, viewport-ph(8))
		m.connScroll.SetTrack(box(m.width-ph(14), l.bodyViewport.Top+ph(4), ph(6), scrollTrackH))
	}

	contentTop := l.bodyViewport.Top + ph(connFieldPad) - l.scrollY
	labelW := connFormLabelColumn(ph)
	contentW := max(0, m.width-labelW-ph(24))
	gap := ph(10)
	hostW := int32(float64(max(0, contentW-gap)) * 0.68)
	portW := max(0, contentW-gap-hostW)
	shellH := ph(connFieldShellH)
	l.order = append(l.order, plan.order...)
	l.sections = []connSectionTitle{
		{title: "基础连接", top: contentTop + plan.basicTitle},
		{title: "安全与高级", top: contentTop + plan.advTitle},
	}
	l.dividers = append(l.dividers, contentTop+plan.advDivider)
	editIdx := 0
	for _, key := range plan.order {
		top := contentTop + plan.rowTops[key]
		l.rowTops[key] = top
		switch key {
		case "driver", "oracleMode", "oracleRole", "readonly", "tls", "sshRoute":
			l.segRows[key] = box(labelW, top, contentW, shellH)
			continue
		}
		if !connFieldIsEdit(key) {
			continue
		}
		var shell wapi.RECT
		switch key {
		case "host":
			shell = box(labelW, top, hostW, shellH)
		case "port":
			shell = box(labelW+hostW+gap, top, portW, shellH)
		default:
			shell = box(labelW, top, contentW, shellH)
		}
		l.fields = append(l.fields, connFieldShell{key: key, shell: shell})
		l.fieldMap[key] = shell
		if editIdx < len(m.connEditRects) {
			m.connEditRects[editIdx] = shell
		}
		editIdx++
	}
	return l
}

// connComputeLayout 兼容入口：保证既有调用点与测试继续可用。
func (d *nativeWindow) connComputeLayout() { d.connLayout() }

// connScrollIntoView 把指定字段行滚到可见区内（Tab/点击聚焦时调用）。
func (d *nativeWindow) connScrollIntoView(editIdx int) {
	m := &d.modal
	if editIdx < 0 || editIdx >= len(m.connEditRects) {
		return
	}
	// connEditRects 已含 -scrollY，这里换回"未滚动"的布局坐标再算需要滚动多少。
	r := m.connEditRects[editIdx]
	r.Top += m.connScrollY
	r.Bottom += m.connScrollY
	view := m.connBodyRect
	if r.Top < view.Top+4 {
		m.connScrollY -= view.Top + 4 - r.Top
	} else if r.Bottom > view.Bottom-4 {
		m.connScrollY += r.Bottom - (view.Bottom - 4)
	}
	d.connRelayoutModalEdits()
}

func rowIndex(rows []string, key string) int {
	for i, r := range rows {
		if r == key {
			return i
		}
	}
	return 0
}

// paintConnModal 把连接表单绘制进 ModalDialogFrame 卡片 DC。
func (d *nativeWindow) paintConnModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	m := &d.modal
	cd := m.conn
	if cd == nil {
		return
	}
	// 唯一布局真源：绘制与 EDIT 定位共用同一份矩形。
	l := d.connLayout()
	c := p.col()

	mark, ink := assetBrand(asset{kind: moduleSQL, driver: cd.driver}, c)
	badge := box(px(24), (m.connHeaderH-px(BadgeSize))/2, px(BadgeSize), px(BadgeSize))
	d.paintModalBrandBadge(dc, badge, mark, ink, c, px)
	p.textLeft(dc, box(badge.Right+px(10), px(14), max(0, r.Right-badge.Right-px(10)-px(72)), px(36)), p.panelTitle, pal.Text, m.title)
	drawCrispHLine(p, dc, px(24), m.connHeaderH, r.Right-px(24), c.SoftBorder)

	// Body 视口裁剪
	save := clipToRect(dc, m.connBodyRect)
	for _, dy := range l.dividers {
		drawCrispHLine(p, dc, px(24), dy, r.Right-px(24), c.SoftBorder)
	}
	for _, sec := range l.sections {
		p.textLeft(dc, box(px(24), sec.top, max(1, r.Right-px(48)), px(connSectionHeaderH)), p.font(FontGroup), pal.Text2, sec.title)
	}
	labelW := connFormLabelColumn(px)
	labelBoxW := max(0, labelW-px(24)-px(8))
	for _, key := range l.order {
		top := l.rowTops[key]
		shell, isField := l.fieldMap[key]
		if isField {
			d.paintModalFieldShell(dc, shell, m.connFocusedKey == key, px)
		}
		if label := connRowLabel(cd, key); label != "" {
			switch {
			case key == "port" && isField:
				p.textLeft(dc, box(shell.Left+px(10), shell.Top, px(connPortInlineLabelW-px(10)), shell.Bottom-shell.Top), p.table, pal.Text2, label)
			case key != "port":
				p.textLeft(dc, box(px(24), top, labelBoxW, px(connFieldShellH)), p.table, pal.Text2, label)
			}
		}
		switch key {
		case "driver":
			d.paintConnSegmented(dc, "driver", l.segRows["driver"],
				connDriverLabels(), connDriverIndexOf(cd.driver), pal)
		case "oracleMode":
			idx := 0
			if strings.EqualFold(cd.oracleMode, "sid") {
				idx = 1
			}
			d.paintConnSegmented(dc, "oracleMode", l.segRows["oracleMode"],
				[]string{"Service Name", "SID"}, idx, pal)
		case "oracleRole":
			idx := 0
			switch strings.ToLower(cd.oracleRole) {
			case "sysdba":
				idx = 1
			case "sysoper":
				idx = 2
			}
			d.paintConnSegmented(dc, "oracleRole", l.segRows["oracleRole"],
				[]string{"普通", "SYSDBA", "SYSOPER"}, idx, pal)
		case "readonly":
			// 单一真源：任何时刻有且仅有一个分段高亮。
			d.paintConnSegmented(dc, "readonly", l.segRows["readonly"],
				[]string{"默认可写", "默认只读", "强制锁定只读"}, connReadOnlySegmentIndex(cd), pal)
		case "tls":
			labels := []string{"Disable", "Prefer", "Require", "Verify-Full"}
			if connDriverOptionFor(cd.driver).Driver == core.DriverOracle {
				labels = []string{"TCP 无 TLS", "TCPS 不校验", "Require", "Verify-Full"}
			}
			d.paintConnSegmented(dc, "tls", l.segRows["tls"], labels, tlsIndex(cd.tlsMode), pal)
		case "sshRoute":
			shell := l.segRows[key]
			m.connSegRects[key] = []wapi.RECT{shell}
			d.paintModalDropdown(dc, shell, d.routeLabel(cd.sshRoute), m.connSegHoverGroup == key, pal)
		}
	}
	// 密码显隐眼睛内嵌在输入框右侧，且与表单体共用视口裁剪。
	d.paintConnEye(dc, pal, px)
	restoreClip(dc, save)

	footerTop := m.height - m.connFooterH
	// Footer 分割线 + 独立反馈条 + 按钮
	drawCrispHLine(p, dc, 0, footerTop, r.Right, pal.Border)
	btnY := footerTop + px(50)
	saveR := box(r.Right-px(24)-px(96), btnY, px(96), px(32))
	cancelR := box(saveR.Left-px(8)-px(80), btnY, px(80), px(32))
	testR := box(px(24), btnY, px(96), px(32))
	m.connFooterBtns["test"] = testR
	m.connFooterBtns["cancel"] = cancelR
	m.connFooterBtns["save"] = saveR
	m.feedbackRect = d.connectionFeedbackRect(testR, cancelR)
	d.paintConnectionFeedback(dc, testR, cancelR, cd.tested)
	d.paintConnOutlineBtn(dc, testR, "测试连接", pal)
	d.paintConnOutlineBtn(dc, cancelR, "取消", pal)
	aaFillRoundRect(dc, p, saveR, px(7), pal.Accent)
	p.textCenter(dc, saveR, p.bodyStrong, themeWhite, "保存连接")
	// 滚动条
	if m.connScroll.Visible {
		m.connScroll.SetTrack(box(r.Right-px(14), m.connBodyRect.Top+px(4), px(6),
			max(0, m.connBodyRect.Bottom-m.connBodyRect.Top-px(8))))
		m.connScroll.Draw(p, dc, pal.Surface2, d.app.theme.dark)
	}
}

// connectionFeedbackRect 返回底栏上方独立反馈条矩形。
// 真实弹窗（有宽度）使用全宽反馈条；无窗口测试的合成 fixture 保留旧窄条语义。
func (d *nativeWindow) connectionFeedbackRect(test, cancel wapi.RECT) wapi.RECT {
	if d.modal.width > d.px(48) {
		barH := d.px(36)
		return box(d.px(24), test.Top-d.px(6)-barH, d.modal.width-d.px(48), barH)
	}
	return wapi.RECT{Left: test.Right + d.px(10), Right: cancel.Left - d.px(10), Top: test.Top, Bottom: test.Bottom}
}

func formFeedbackIsError(s string) bool {
	for _, w := range []string{"失败", "错误", "不可达", "无效", "非法", "不能", "无法", "不存在", "已存在", "超出", "请填写", "请选择", "请先", "未填写"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func formFeedbackIsSuccess(s string) bool {
	for _, w := range []string{"成功", "通过", "可达", "可写", "可读"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// paintFormFeedback 在独立反馈条中完整展示校验/连接结果，不截断文案。
func (d *nativeWindow) paintFormFeedback(dc uintptr, area wapi.RECT, text string, forceDanger bool) {
	if area.Right <= area.Left || area.Bottom <= area.Top || text == "" {
		return
	}
	p, px := d.painter, d.px
	pal, c := d.ws(), d.painter.col()
	bg, ink := pal.Surface2, pal.Text2
	switch {
	case forceDanger || formFeedbackIsError(text):
		bg, ink = c.DangerBg, c.Danger
	case strings.HasPrefix(text, "正在"):
		bg, ink = pal.Surface2, pal.Text2
	case formFeedbackIsSuccess(text):
		bg, ink = c.SuccessBg, c.Success
	}
	aaFillRoundRect(dc, p, area, px(RadiusControl), bg)
	inner := box(area.Left+px(10), area.Top+px(2), max(0, area.Right-area.Left-px(20)), max(0, area.Bottom-area.Top-px(4)))
	if inner.Right <= inner.Left || inner.Bottom <= inner.Top {
		return
	}
	if textWidth(dc, p.status, text) <= inner.Right-inner.Left {
		p.textLeft(dc, inner, p.status, ink, text)
		return
	}
	// 超长错误/反馈换行完整展示，避免窄条省略号截断。
	groupFont := p.font(FontGroup)
	lines := wrapTracerText(dc, groupFont, text, inner.Right-inner.Left)
	if len(lines) == 0 {
		return
	}
	lineH := px(16)
	if int32(len(lines))*lineH > inner.Bottom-inner.Top {
		lineH = max(int32(1), (inner.Bottom-inner.Top)/int32(len(lines)))
	}
	for i, line := range lines {
		p.textLeft(dc, box(inner.Left, inner.Top+int32(i)*lineH, inner.Right-inner.Left, lineH), groupFont, ink, line)
	}
}

func (d *nativeWindow) paintConnectionFeedback(dc uintptr, test, cancel wapi.RECT, text string) {
	area := d.connectionFeedbackRect(test, cancel)
	if d.modal.width > d.px(48) {
		d.modal.feedbackRect = area
		d.paintFormFeedback(dc, area, text, false)
		return
	}
	if text == "" {
		return
	}
	p, pal := d.painter, d.ws()
	ink := pal.RedHard
	if strings.HasPrefix(text, "正在") {
		ink = pal.Text2
	} else if strings.HasPrefix(text, "连接成功") {
		ink = pal.Green
		full := text
		d.modal.feedbackRect = area
		text = connectionSuccessSummary(text, func(v string) bool { return textWidth(dc, p.status, v) <= area.Right-area.Left })
		if d.modal.hover == connFeedbackHover {
			pad := d.px(8)
			tip := box(pad, d.modal.height-d.modal.connFooterH+pad, d.modal.width-2*pad, d.modal.connFooterH-2*pad)
			lines := wrapTracerText(dc, p.status, full, assetRectWidth(tip)-2*pad)
			lineH := d.px(18)
			tip.Top = tip.Bottom - int32(len(lines))*lineH - pad
			aaFillRoundRect(dc, p, tip, d.px(6), pal.Surface)
			aaStrokeRoundRect(dc, p, tip, d.px(6), pal.Border, d.px(1))
			for i, v := range lines {
				p.textLeft(dc, box(tip.Left+pad, tip.Top+pad/2+int32(i)*lineH, assetRectWidth(tip)-2*pad, lineH), p.status, pal.Text, v)
			}
			return
		}
	}
	p.textLeft(dc, area, p.status, ink, text)
}

const connFeedbackHover = 6

var connectionElapsed = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?\s*(?:ms\b|毫秒|秒|s\b)`)

func connectionSuccessSummary(full string, fits func(string) bool) string {
	if fits(full) {
		return full
	}
	elapsed := ""
	if hits := connectionElapsed.FindAllString(full, -1); len(hits) > 0 {
		elapsed = hits[len(hits)-1]
	}
	perm := ""
	for _, v := range []string{"会话只读", "只读权限已确认", "目录可读", "探测通过", "确认可写", "直接可写", "只读", "可写"} {
		if strings.Contains(full, v) {
			perm = v
			break
		}
	}
	parts := []string{"连接成功"}
	if elapsed != "" {
		parts = append(parts, elapsed)
	}
	if perm != "" {
		parts = append(parts, perm)
	}
	for _, sep := range []string{" · ", " "} {
		if v := strings.Join(parts, sep); fits(v) {
			return v
		}
	}
	if v := "成功 " + strings.ReplaceAll(elapsed, " ", "") + " " + perm; fits(v) {
		return v
	}
	if elapsed != "" && fits("成功 "+elapsed) {
		return "成功 " + elapsed
	}
	return "连接成功"
}

func tlsIndex(mode string) int {
	switch core.NormalTLSMode(mode) {
	case core.TLSDisable:
		return 0
	case core.TLSRequire:
		return 2
	case core.TLSVerifyFull:
		return 3
	}
	return 1
}

func connDriverLabels() []string {
	out := make([]string, 0, len(connDriverOptions))
	for _, o := range connDriverOptions {
		out = append(out, o.Label)
	}
	return out
}

// connRowLabel 返回行标签；空串表示该行无独立标签。
func connRowLabel(cd *connDialogState, key string) string {
	switch key {
	case "driver":
		return "数据库类型"
	case "name":
		return "名称"
	case "host":
		return "主机"
	case "port":
		return "端口"
	case "db":
		return connDatabaseLabel(cd)
	case "username":
		return "用户名"
	case "password":
		return "密码"
	case "oracleMode":
		return "连接方式"
	case "oracleRole":
		return "连接角色"
	case "readonly":
		return "只读策略"
	case "sshRoute":
		return "SSH 隧道"
	case "tls":
		if connDriverOptionFor(cd.driver).Driver == core.DriverOracle {
			return "协议 / TLS"
		}
		return "TLS"
	}
	return ""
}

// paintConnSegmented 绘制槽底滑块式分段控件并登记命中矩形。
func (d *nativeWindow) paintConnSegmented(dc uintptr, group string, r wapi.RECT, labels []string, sel int, pal wsPalette) {
	if r.Right <= r.Left || r.Bottom <= r.Top || len(labels) == 0 {
		return
	}
	p, px := d.painter, d.px
	c := p.col()
	slotRadius := px(RadiusControl + 1)
	itemRadius := px(RadiusControl)
	aaFillRoundRect(dc, p, r, slotRadius, pal.Surface2)
	aaStrokeRoundRect(dc, p, r, slotRadius, pal.Border, 1)
	n := len(labels)
	segW := (r.Right - r.Left) / int32(n)
	rects := make([]wapi.RECT, 0, n)
	for i := 0; i < n; i++ {
		x := r.Left + int32(i)*segW
		w := segW
		if i == n-1 {
			w = r.Right - x
		}
		seg := box(x, r.Top, w, r.Bottom-r.Top)
		rects = append(rects, seg)
		inner := insetRect(seg, px(2), px(2))
		if i == sel {
			// 抬升滑块：SegmentActive 底 + 柔和强调描边 + 加粗强调文字。
			aaFillRoundRect(dc, p, inner, itemRadius, c.SegmentActive)
			aaStrokeRoundRect(dc, p, inner, itemRadius, blendColor(pal.Border, pal.Accent, 0.45), 1)
			p.textCenter(dc, seg, p.bodyStrong, pal.AccentText, labels[i])
		} else {
			if d.modal.connSegHoverGroup == group && d.modal.connSegHoverIndex == i {
				aaFillRoundRect(dc, p, inner, itemRadius, c.Hover)
			}
			p.textCenter(dc, seg, p.status, pal.Text2, labels[i])
		}
	}
	if d.modal.connSegRects == nil {
		d.modal.connSegRects = map[string][]wapi.RECT{}
	}
	d.modal.connSegRects[group] = rects
}

// paintModalDropdown 绘制统一标准下拉框：与输入框等高同圆角，底色 Search，
// 常态 BorderStrong、悬停 Accent，文案左对齐，右侧统一线性 chevron。
func (d *nativeWindow) paintModalDropdown(dc uintptr, r wapi.RECT, label string, hover bool, pal wsPalette) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	p, px := d.painter, d.px
	c := p.col()
	border := pal.BorderStrong
	if hover {
		border = pal.Accent
	}
	aaFillRoundRect(dc, p, r, px(RadiusControl), c.Search)
	aaStrokeRoundRect(dc, p, r, px(RadiusControl), border, 1)
	textR := box(r.Left+px(10), r.Top, max(0, r.Right-r.Left-px(38)), r.Bottom-r.Top)
	p.textLeft(dc, textR, p.body, pal.Text, label)
	drawChevron(dc, p, r.Right-px(15), (r.Top+r.Bottom)/2, px(4), true, pal.Text2)
}

func insetRect(r wapi.RECT, dx, dy int32) wapi.RECT {
	return wapi.RECT{Left: r.Left + dx, Top: r.Top + dy, Right: r.Right - dx, Bottom: r.Bottom - dy}
}

func (d *nativeWindow) paintConnOutlineBtn(dc uintptr, r wapi.RECT, label string, pal wsPalette) {
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, r, px(7), pal.Surface)
	aaStrokeRoundRect(dc, p, r, px(7), pal.BorderStrong, 1)
	p.textCenter(dc, r, p.bodyStrong, pal.Text2, label)
}

// paintConnEye 在密码输入框内部右侧绘制显隐眼睛（随 body 视口裁剪）。
func (d *nativeWindow) paintConnEye(dc uintptr, pal wsPalette, px func(int32) int32) {
	m := &d.modal
	var pwRect wapi.RECT
	found := false
	for i, k := range m.connFieldKeys {
		if k == "password" && i < len(m.connEditRects) {
			pwRect = m.connEditRects[i]
			found = true
		}
	}
	if !found || pwRect.Right <= pwRect.Left {
		m.connEyeRect = wapi.RECT{}
		return
	}
	eye := box(pwRect.Right-px(connEyeTrailing), pwRect.Top, px(connEyeTrailing), pwRect.Bottom-pwRect.Top)
	view := m.connBodyRect
	hit := intersectRect(eye, view)
	if hit.Right <= hit.Left || hit.Bottom <= hit.Top {
		m.connEyeRect = wapi.RECT{}
		return
	}
	m.connEyeRect = hit
	p := d.painter
	c := p.col()
	if m.hover == 5 {
		padY := px(3)
		padX := px(2)
		aaFillRoundRect(dc, p, box(eye.Left+padX, eye.Top+padY, eye.Right-eye.Left-2*padX, eye.Bottom-eye.Top-2*padY), px(RadiusControl), c.Hover)
	}
	ink := pal.Text3
	if m.hover == 5 {
		ink = pal.Text
	}
	cx, cy := (eye.Left+eye.Right)/2, (eye.Top+eye.Bottom)/2
	aaStrokeRoundRect(dc, p, box(cx-px(8), cy-px(5), px(16), px(10)), px(5), ink, 1)
	if m.connPwVisible {
		aaCircleFill(dc, cx, cy, max(1, px(2)), ink)
	} else {
		aaLine(dc, cx-px(8), cy+px(5), cx+px(8), cy-px(5), ink, 1.2)
	}
}

// clipToRect / restoreClip 用 SaveDC/RestoreDC + IntersectClipRect 裁剪 body 视口。
func clipToRect(dc uintptr, r wapi.RECT) int32 {
	saved, _, _ := gdiSaveDC.Call(dc)
	gdiIntersectClipRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	return int32(saved)
}

func restoreClip(dc uintptr, saved int32) {
	gdiRestoreDC.Call(dc, uintptr(saved))
}

var _ = fmt.Sprint
var _ = time.Second
var _ sync.Mutex
var _ = windows.UTF16ToString

// connReadOnlySegmentIndex 是"只读策略"三段控件的唯一选中态真源。
// 返回值恒在 [0,2]，保证任何时刻有且仅有一个分段高亮。
func connReadOnlySegmentIndex(cd *connDialogState) int {
	if cd == nil {
		return 1
	}
	if cd.readOnlyLocked {
		return 2
	}
	if cd.readOnly {
		return 1
	}
	return 0
}

// connReadOnlySegmentCount 返回只读策略分段数（供单测断言）。
func connReadOnlySegmentCount() int { return 3 }

// connFormLabelColumn 返回连接表单左侧标签列宽（含内边距）。
// 收紧到 108 逻辑像素后仍能完整容纳“数据库类型 / 协议 / TLS / 只读策略”等最长标签。
func connFormLabelColumn(px func(int32) int32) int32 { return px(108) }

// connRefreshDatabaseRow 刷新"服务名/实例名"行的标签与输入框 placeholder。
func (d *nativeWindow) connRefreshDatabaseRow() {
	for i, key := range d.modal.connFieldKeys {
		if key != "db" || i >= len(d.modal.connEdits) {
			continue
		}
		d.setConnEditCue(d.modal.connEdits[i], "db")
		return
	}
}

// connSegmentRect 返回分段控件某一组的整块矩形（与布局/绘制同源）。
func (d *nativeWindow) connSegmentRect(group string) wapi.RECT {
	if d.modal.conn == nil {
		return wapi.RECT{}
	}
	return d.connLayout().segRows[group]
}

// connPortEditText 返回端口 EDIT 当前文本（测试/同步校验用）。
func (d *nativeWindow) connPortEditText() string {
	for i, e := range d.modal.connEdits {
		if e != 0 && i < len(d.modal.connFieldKeys) && d.modal.connFieldKeys[i] == "port" {
			return nativeEditText(e)
		}
	}
	return ""
}

// connDialogDefaultTitle 返回新建连接弹窗的规范标题。
// 权限由「默认可写 / 默认只读 / 强制锁定只读」分段表达，标题不再写死"只读"。
func connDialogDefaultTitle() string { return "新建数据库连接" }

// connDatabasePlaceholder 返回数据库输入框的 placeholder：
// 完整说法（Service Name / SID）放在这里，左侧标签保持短词不被截断。
func connDatabasePlaceholder(c *connDialogState) string {
	if c == nil {
		return ""
	}
	if connDriverOptionFor(c.driver).Driver != core.DriverOracle {
		return ""
	}
	if strings.EqualFold(c.oracleMode, "sid") {
		return "实例名 (SID)"
	}
	return "服务名 (Service Name)"
}
