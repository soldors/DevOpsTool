package main

// ssh_host_modal_windows.go · 「新建 / 编辑 SSH 主机」模态弹窗。
//
// 完全复用「新建数据库连接」的模态底座：半透明暗色遮罩 + 居中圆角卡片 +
// 抗锯齿原生 EDIT 输入框（真实 Caret/选区/IME/剪贴板）+ 分段胶囊 + 底部
// 测试连接 / 取消 / 保存连接。底层 SSH 工作区保持可见（不清空、不整页重绘）。
//
// 字段（顺序即渲染顺序）：
//  1) 认证方式（密码 | 私钥，默认密码）
//  2) 名称
//  3) 主机
//  4) 端口（默认 22）
//  5) 用户名
//  6) 密码（含眼睛图标） —— 私钥方式下替换为 私钥路径 + 私钥口令（含眼睛图标）
//
// 注意：底层 SSH 适配器当前仅实现密码认证；私钥方式按「既有凭据引用」兼容
// 回填，保存时若既无私钥凭据引用则给出明确内联提示，不伪造成功。

import (
	"context"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

// ---------- 表单模型 ----------

const (
	sshAuthPassword = "password"
	sshAuthKey      = "key"
	sshAuthAgent    = "agent"
)

// sshHostModalRows 返回当前认证方式下的渲染行键（顺序即视觉顺序）。
func sshHostModalRows(f *sshHostForm) []string {
	rows := []string{"auth", "jump", "name", "host", "port", "user"}
	if f != nil && f.authMode == sshAuthKey {
		return append(rows, "keyPath", "keyPass")
	}
	if f != nil && f.authMode == sshAuthAgent {
		return rows
	}
	return append(rows, "password")
}

// sshHostModalFieldIsEdit 报告该行是否有原生 EDIT。
func sshHostModalFieldIsEdit(key string) bool {
	switch key {
	case "name", "host", "port", "user", "password", "keyPath", "keyPass":
		return true
	}
	return false
}

// sshHostRowLabel 返回行标签（空串表示无独立标签）。
func sshHostRowLabel(key string) string {
	switch key {
	case "auth":
		return "认证方式"
	case "name":
		return "名称"
	case "host":
		return "主机"
	case "port":
		return "端口"
	case "user":
		return "用户名"
	case "password":
		return "密码"
	case "keyPath":
		return "私钥路径"
	case "keyPass":
		return "私钥口令"
	case "jump":
		return "跳板机（可选）"
	}
	return ""
}

// sshHostModalLabelW 返回标签列宽（逻辑 px）。
func sshHostModalLabelW(px func(int32) int32) int32 { return px(96) }

// sshHostModalWidth 返回卡片宽度（与新建数据库连接同宽）。
func (d *nativeWindow) sshHostModalWidth() int32 { return d.px(560) }

// 三种认证方式共用私钥表单的高度，切换时只替换凭据控件。
const (
	sshHostHeader  = 56
	sshHostFooter  = 60
	sshHostRowStep = 36
)

func (d *nativeWindow) sshHostModalDesiredHeight() int32 {
	rows := len(sshHostModalRows(&sshHostForm{authMode: sshAuthKey}))
	rows++ // 分组
	if d.app.ssh.hostForm.editingHostID != "" {
		rows++ // 编辑时保留运行环境
	}
	return d.px(sshHostHeader) + int32(rows)*d.px(sshHostRowStep) + d.px(16) + d.px(sshHostFooter)
}

// sshHostModalLayout 返回卡片内布局（绘制与 EDIT 定位的唯一真源）。
type sshHostModalLayout struct {
	headerH int32
	footerH int32
	body    wapi.RECT

	rowTops  map[string]int32
	metaTops map[string]int32
	segRects map[string]wapi.RECT
}

func (d *nativeWindow) sshHostModalLayout() sshHostModalLayout {
	m := &d.modal
	ph := d.px
	l := sshHostModalLayout{headerH: ph(sshHostHeader), footerH: ph(sshHostFooter),
		rowTops: map[string]int32{}, metaTops: map[string]int32{}, segRects: map[string]wapi.RECT{}}
	m.sshHeaderH, m.sshFooterH = l.headerH, l.footerH
	bodyTop := l.headerH
	bodyBottom := max(bodyTop, m.height-l.footerH)
	l.body = box(0, bodyTop, m.width, bodyBottom-bodyTop)
	m.sshBodyRect = l.body

	f := &d.app.ssh.hostForm
	rows := sshHostModalRows(f)
	rowH := ph(sshHostRowStep)
	contentTop := l.body.Top + ph(8)
	labelW := sshHostModalLabelW(ph)
	for i, key := range rows {
		top := contentTop + int32(i)*rowH
		l.rowTops[key] = top
		if key == "auth" {
			l.segRects[key] = box(ph(24)+labelW, top+ph(4), m.width-ph(24)-labelW-ph(24), ph(30))
		}
	}
	metaTop := contentTop + int32(len(rows))*rowH
	l.metaTops["group"] = metaTop
	if f.editingHostID != "" {
		l.metaTops["env"] = metaTop + rowH
		l.segRects["sshEnv"] = box(ph(24)+labelW, metaTop+rowH+ph(4), m.width-ph(24)-labelW-ph(24), ph(30))
	}
	return l
}

// sshHostFieldShell 返回某行输入框的圆角外壳矩形（卡片本地坐标）。
func (d *nativeWindow) sshHostFieldShell(key string) wapi.RECT {
	l := d.sshHostModalLayout()
	top, ok := l.rowTops[key]
	if !ok {
		top, ok = l.metaTops[key]
		if !ok {
			return wapi.RECT{}
		}
	}
	ph := d.px
	labelW := sshHostModalLabelW(ph)
	w := max(0, d.modal.width-ph(24)-labelW-ph(24))
	// 密码/口令行的眼睛图标放在输入框右边框之外（与「新建数据库连接」一致），
	// 因此外壳右侧让出图标位，避免图标压在输入区内。
	if key == "password" || key == "keyPass" || key == "group" {
		w -= ph(34)
	}
	return box(ph(24)+labelW, top+ph(4), w, ph(30))
}

// sshHostGroupPickRect 返回分组输入框右侧「选择已有分组」按钮矩形。
func (d *nativeWindow) sshHostGroupPickRect() wapi.RECT {
	shell := d.sshHostFieldShell("group")
	if shell.Right <= shell.Left {
		return wapi.RECT{}
	}
	px := d.px
	return box(shell.Right+px(2), shell.Top, px(30), shell.Bottom-shell.Top)
}

// sshHostFieldTrailing 返回字段右侧图标预留宽度（密码/口令留眼睛图标位，私钥路径留「浏览…」位）。
func (d *nativeWindow) sshHostFieldTrailing(key string) int32 {
	switch key {
	case "password", "keyPass":
		return d.px(34)
	case "keyPath":
		return d.px(72)
	}
	return 0
}

// sshHostBrowseRect 返回「浏览…」按钮矩形（仅私钥路径行）。
func (d *nativeWindow) sshHostBrowseRect() wapi.RECT {
	if d.app.ssh.hostForm.authMode != sshAuthKey {
		return wapi.RECT{}
	}
	shell := d.sshHostFieldShell("keyPath")
	if shell.Right <= shell.Left {
		return wapi.RECT{}
	}
	px := d.px
	w := px(58)
	return box(shell.Right-w-px(6), shell.Top+(shell.Bottom-shell.Top-px(24))/2, w, px(24))
}

// ---------- 原生 EDIT 生命周期 ----------

// 复用两种认证方式共有的输入框，仅替换不同的凭据字段。
func (d *nativeWindow) sshHostBuildEdits() int {
	m := &d.modal
	f := &d.app.ssh.hostForm
	var fields []string
	for _, key := range sshHostModalRows(f) {
		if sshHostModalFieldIsEdit(key) {
			fields = append(fields, key)
		}
	}
	common := 0
	for common < len(fields) && common < len(m.sshFieldKeys) && fields[common] == m.sshFieldKeys[common] {
		common++
	}
	removed := m.sshEdits[common:]
	m.sshEdits = m.sshEdits[:common]
	m.sshFieldKeys = m.sshFieldKeys[:common]
	m.sshEditRects = m.sshEditRects[:common]
	for _, edit := range removed {
		if edit != 0 {
			procDestroyWindow.Call(edit)
		}
	}
	for _, key := range fields[common:] {
		password := key == "password" || key == "keyPass"
		edit := d.sshHostCreateEdit(key, sshHostFieldValue(f, key), password)
		m.sshEdits = append(m.sshEdits, edit)
		m.sshEditRects = append(m.sshEditRects, wapi.RECT{})
		m.sshFieldKeys = append(m.sshFieldKeys, key)
		d.sshHostSetCue(edit, key)
	}
	return common
}

// sshHostFieldValue 读取字段初始文本。
func sshHostFieldValue(f *sshHostForm, key string) string {
	if f == nil {
		return ""
	}
	switch key {
	case "name":
		return f.name
	case "host":
		return f.host
	case "port":
		return f.port
	case "user":
		return f.user
	case "password":
		return f.password
	case "keyPath":
		return f.keyPath
	case "keyPass":
		return f.keyPass
	case "group":
		return f.group
	case "jump":
		return f.jumpHostID
	}
	return ""
}

// sshHostSetFieldValue 写入字段文本。
func sshHostSetFieldValue(f *sshHostForm, key, v string) {
	switch key {
	case "name":
		f.name = v
	case "host":
		f.host = v
	case "port":
		f.port = v
	case "user":
		f.user = v
	case "password":
		f.password = v
	case "keyPath":
		f.keyPath = v
	case "keyPass":
		f.keyPass = v
	case "group":
		f.group = v
	case "jump":
		f.jumpHostID = v
	}
}

// sshHostCreateEdit 创建单个抗锯齿原生 EDIT（与新建数据库连接同款字体/风格）。
func (d *nativeWindow) sshHostCreateEdit(key, initial string, password bool) uintptr {
	style := editAutoHScroll
	if password {
		style |= editPassword
	}
	edit := d.createFlatEdit(d.modal.hwnd, style, flatEditUI)
	if edit == 0 {
		return 0
	}
	wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(initial))))
	editSubclass.Call(edit, syscall.NewCallback(sshHostEditSubclass), 78, d.modal.hwnd)
	return edit
}

// sshHostSetCue 设置空态占位提示（浅灰，不使用 "-" 等假字符）。
func (d *nativeWindow) sshHostSetCue(edit uintptr, key string) {
	if edit == 0 {
		return
	}
	switch key {
	case "name":
		setEditCue(edit, "例如：生产跳板机")
	case "host":
		setEditCue(edit, "主机地址或 IP")
	case "port":
		setEditCue(edit, "22")
	case "user":
		setEditCue(edit, "登录用户名")
	case "password":
		setEditCue(edit, "密码")
	case "keyPath":
		setEditCue(edit, "私钥路径，或 cred://ssh/名称")
	case "keyPass":
		setEditCue(edit, "私钥口令（可选）")
	case "group":
		setEditCue(edit, "未分组（可输入新分组）")
	}
}

// sshHostBuildGroupEdit 创建分组输入框。分组字段独立于 sshHostModalRows，
// 以保持既有主机表单字段契约与 Tab 顺序测试不变。
func (d *nativeWindow) sshHostBuildGroupEdit() {
	m := &d.modal
	if m.sshGroupEdit != 0 {
		return
	}
	f := &d.app.ssh.hostForm
	edit := d.sshHostCreateEdit("group", f.group, false)
	if edit == 0 {
		return
	}
	m.sshGroupEdit = edit
	d.sshHostSetCue(edit, "group")
}

// sshHostRelayoutEdits 依据当前布局重新摆放原生 EDIT（原子提交 + 视口裁剪）。
func (d *nativeWindow) sshHostRelayoutEdits() {
	if d.modal.kind != modalSSHHost {
		return
	}
	m := &d.modal
	view := m.sshBodyRect
	places := make([]editPlacement, 0, len(m.sshEdits))
	for i, e := range m.sshEdits {
		if e == 0 || i >= len(m.sshFieldKeys) {
			continue
		}
		key := m.sshFieldKeys[i]
		inner := d.flatSingleLineRect(d.sshHostFieldShell(key), flatEditUI, d.sshHostFieldTrailing(key))
		visible := inner.Right > inner.Left && inner.Bottom > inner.Top &&
			intersectRect(inner, view) != (wapi.RECT{})
		places = append(places, editPlacement{hwnd: e, rect: inner, visible: visible})
	}
	if m.sshGroupEdit != 0 {
		inner := d.flatSingleLineRect(d.sshHostFieldShell("group"), flatEditUI, 0)
		visible := inner.Right > inner.Left && inner.Bottom > inner.Top &&
			intersectRect(inner, view) != (wapi.RECT{})
		places = append(places, editPlacement{hwnd: m.sshGroupEdit, rect: inner, visible: visible})
	}
	d.deferRelayoutEdits(view, places, m.hwnd)
}

// sshHostDestroyEdits 销毁全部原生 EDIT（关闭弹窗时）。
func (d *nativeWindow) sshHostDestroyEdits() {
	for _, e := range d.modal.sshEdits {
		if e != 0 {
			procDestroyWindow.Call(e)
		}
	}
	if d.modal.sshGroupEdit != 0 {
		procDestroyWindow.Call(d.modal.sshGroupEdit)
	}
	d.modal.sshEdits = nil
	d.modal.sshEditRects = nil
	d.modal.sshFieldKeys = nil
	d.modal.sshGroupEdit = 0
	d.modal.sshGroupPickerOpen = false
	d.modal.sshGroupChoices = nil
	d.modal.sshGroupChoiceNames = nil
	d.modal.sshFocusedKey = ""
}

// sshHostCommitEdits 把原生 EDIT 文本同步回表单模型。
func (d *nativeWindow) sshHostCommitEdits() bool {
	if d.modal.kind != modalSSHHost {
		return false
	}
	f := &d.app.ssh.hostForm
	for i, e := range d.modal.sshEdits {
		if i >= len(d.modal.sshFieldKeys) {
			break
		}
		sshHostSetFieldValue(f, d.modal.sshFieldKeys[i], nativeEditText(e))
	}
	if d.modal.sshGroupEdit != 0 {
		f.group = nativeEditText(d.modal.sshGroupEdit)
	}
	return true
}

// sshHostApplyPasswordMask 切换密码/口令的明文与掩码。
func (d *nativeWindow) sshHostApplyPasswordMask() {
	for i, key := range d.modal.sshFieldKeys {
		if key != "password" && key != "keyPass" {
			continue
		}
		if i >= len(d.modal.sshEdits) || d.modal.sshEdits[i] == 0 {
			continue
		}
		setEditPasswordVisible(d.modal.sshEdits[i], d.modal.sshPwVisible)
	}
}

// sshHostCycleFocus 在字段间移动焦点（Tab / Shift+Tab）。
func (d *nativeWindow) sshHostCycleFocus(back bool) {
	handles := append([]uintptr(nil), d.modal.sshEdits...)
	if d.modal.sshGroupEdit != 0 {
		handles = append(handles, d.modal.sshGroupEdit)
	}
	n := len(handles)
	if n == 0 {
		return
	}
	idx := -1
	for i, e := range handles {
		if e == d.sshHostFocusedEdit() {
			idx = i
			break
		}
	}
	switch {
	case idx < 0:
		idx = 0
	case back:
		idx = (idx - 1 + n) % n
	default:
		idx = (idx + 1) % n
	}
	if idx >= 0 && idx < n && handles[idx] != 0 {
		wapi.SetFocus(handles[idx])
	}
}

// sshHostFocusedEdit 返回当前聚焦的 EDIT 句柄。
func (d *nativeWindow) sshHostFocusedEdit() uintptr {
	for i, key := range d.modal.sshFieldKeys {
		if key == d.modal.sshFocusedKey && i < len(d.modal.sshEdits) {
			return d.modal.sshEdits[i]
		}
	}
	if d.modal.sshFocusedKey == "group" {
		return d.modal.sshGroupEdit
	}
	return 0
}

// sshHostEditSubclass 处理编辑框焦点/回车/Esc/Tab。
func sshHostEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0007: // WM_SETFOCUS
		if d != nil && d.modal.kind == modalSSHHost {
			d.sshHostFocusEdit(hwnd)
			invalidatePopup(d.modal.hwnd, nil)
		}
	case 0x0008: // WM_KILLFOCUS
		if d != nil && d.modal.kind == modalSSHHost {
			d.sshHostCommitEdits()
			invalidatePopup(d.modal.hwnd, nil)
		}
	case 0x0100: // WM_KEYDOWN
		if d != nil && d.modal.kind == modalSSHHost {
			switch wParam {
			case 0x0D: // Enter → 保存连接
				d.sshHostModalSave()
				return 0
			case 0x1B: // Esc → 关闭
				d.closeModal()
				return 0
			case 0x09: // Tab
				d.sshHostCommitEdits()
				d.sshHostCycleFocus(shiftDown())
				return 0
			}
		}
	case 0x0300: // WM_CHAR
		if d != nil && d.modal.kind == modalSSHHost {
			d.sshHostCommitEdits()
			invalidatePopup(d.modal.hwnd, nil)
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// sshHostFocusEdit 记录当前聚焦字段并刷新聚焦环。
func (d *nativeWindow) sshHostFocusEdit(edit uintptr) {
	for i, e := range d.modal.sshEdits {
		if e == edit && i < len(d.modal.sshFieldKeys) {
			d.modal.sshFocusedKey = d.modal.sshFieldKeys[i]
			return
		}
	}
	if edit != 0 && edit == d.modal.sshGroupEdit {
		d.modal.sshFocusedKey = "group"
	}
}

// ---------- 打开 / 关闭 ----------

// openSSHHostModal 以「新建数据库连接」同款底座打开 SSH 主机弹窗。
func (d *nativeWindow) openSSHHostModal() {
	if d.hwnd == 0 || !ensureModalClass(d.instance) {
		return // 无窗口（纯逻辑测试）：仅保留表单状态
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
	width := d.sshHostModalWidth()
	desired := d.sshHostModalDesiredHeight()
	maxH := int32(float64(ch) * 0.85)
	height := desired
	if height > maxH && maxH > 0 {
		height = maxH
	}
	cardLocal := box((cw-width)/2, (ch-height)/2, width, height)
	x, y := origin.X+cardLocal.Left, origin.Y+cardLocal.Top
	x, y = clampRectToMonitorWork(d.hwnd, x, y, width, height)
	cardLocal = box(x-origin.X, y-origin.Y, width, height)

	// 半透明暗色遮罩：底层 SSH 工作区保持可见。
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
	d.modal = modalDialog{
		hwnd: hwnd, backdrop: backdrop, width: width, height: height, open: true,
		kind: modalSSHHost, title: "新建 SSH 主机", pressed: -1, hover: -1,
		connSegRects: map[string][]wapi.RECT{}, sshFooterBtns: map[string]wapi.RECT{},
	}
	d.sshHostModalLayout()
	d.sshHostBuildEdits()
	d.sshHostBuildGroupEdit()
	d.sshHostRelayoutEdits()
	modalOwners.Store(hwnd, d)
	procEnableWindow.Call(d.hwnd, 0)
	d.showAssetFormFirstFrame(hwnd, backdrop, x, y)
	if len(d.modal.sshEdits) > 0 && d.modal.sshEdits[0] != 0 {
		wapi.SetFocus(d.modal.sshEdits[0])
	}
	wapi.SetForegroundWindow(hwnd)
}

// ---------- 绘制 ----------

// paintSSHHostModal 绘制 SSH 主机表单卡片。
func (d *nativeWindow) paintSSHHostModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	m := &d.modal
	f := &d.app.ssh.hostForm
	l := d.sshHostModalLayout()

	// 标题栏 + 底部分隔线（× 由 paintModal 统一绘制）
	p.textLeft(dc, box(px(24), px(18), r.Right-px(72), px(30)), p.panelTitle, pal.Text, m.title)
	drawCrispHLine(p, dc, px(20), m.sshHeaderH, r.Right-px(20), pal.Border)

	// 表单体
	save := clipToRect(dc, m.sshBodyRect)
	labelW := sshHostModalLabelW(px)
	editIdx := 0
	for _, key := range sshHostModalRows(f) {
		top, ok := l.rowTops[key]
		if !ok {
			continue
		}
		if label := sshHostRowLabel(key); label != "" {
			p.textLeft(dc, box(px(24), top, labelW-px(14), px(28)), p.table, pal.Text2, label)
		}
		if sshHostModalFieldIsEdit(key) {
			if editIdx < len(m.sshEditRects) {
				d.paintModalFieldShell(dc, d.sshHostFieldShell(key), m.sshFocusedKey == key, px)
			}
			editIdx++
		}
		if key == "auth" {
			sel := 0
			if f.authMode == sshAuthKey {
				sel = 1
			} else if f.authMode == sshAuthAgent {
				sel = 2
			}
			d.paintConnSegmented(dc, "sshAuth", l.segRects[key], []string{"密码", "私钥", "SSH Agent"}, sel, pal)
		}
		if key == "jump" {
			shell := d.sshHostFieldShell(key)
			d.drawAPIGhostButton(dc, shell, d.sshJumpLabel(), apiGhostButtonStyle{hover: d.hoverIn(shell)})
		}
		if key == "keyPath" {
			// 私钥路径右侧「浏览…」：调 comdlg32 原生文件选择框。
			if br := d.sshHostBrowseRect(); br.Right > br.Left {
				d.drawAPIGhostButton(dc, br, "浏览…", apiGhostButtonStyle{hover: d.hoverIn(br)})
				d.hits.addFocus(br, act("ssh-host-browse-key", "", 0), "选择私钥文件")
			}
		}
	}
	// 分组 + 运行环境（独立于 sshHostModalRows 的元数据行）。
	if top, ok := l.metaTops["group"]; ok {
		p.textLeft(dc, box(px(24), top, labelW-px(14), px(28)), p.table, pal.Text2, "分组")
		shell := d.sshHostFieldShell("group")
		d.paintModalFieldShell(dc, shell, m.sshFocusedKey == "group", px)
		pick := d.sshHostGroupPickRect()
		m.sshGroupPickRect = pick
		if pick.Right > pick.Left {
			fill := pal.Surface2
			if m.sshGroupPickerOpen {
				fill = pal.AccentSoft
			}
			aaFillRoundRect(dc, p, pick, px(RadiusControl), fill)
			aaStrokeRoundRect(dc, p, pick, px(RadiusControl), pal.BorderStrong, 1)
			drawChevron(dc, p, (pick.Left+pick.Right)/2, (pick.Top+pick.Bottom)/2, px(4), true, pal.Text2)
		}
	}
	if top, ok := l.metaTops["env"]; ok {
		p.textLeft(dc, box(px(24), top, labelW-px(14), px(28)), p.table, pal.Text2, "运行环境")
		d.paintConnSegmented(dc, "sshEnv", l.segRects["sshEnv"], []string{"生产", "测试", "开发", "自定义"},
			envSegmentIndex(sshFormEnv(f)), pal)
	}
	d.paintSSHHostGroupPicker(dc, pal, px)
	restoreClip(dc, save)

	// 密码/口令显隐眼睛
	d.paintSSHHostEye(dc, pal, px)

	// Footer：测试连接（左） | 取消 + 保存连接（右）
	footerTop := m.height - m.sshFooterH
	drawCrispHLine(p, dc, 0, footerTop, r.Right, pal.Border)
	btnY := footerTop + (m.sshFooterH-px(32))/2
	saveR := box(r.Right-px(24)-px(104), btnY, px(104), px(32))
	cancelR := box(saveR.Left-px(8)-px(80), btnY, px(80), px(32))
	testR := box(px(24), btnY, px(96), px(32))
	m.sshFeedbackRect = d.connectionFeedbackRect(testR, cancelR)
	text, ink := f.tested, pal.Green
	if f.err != "" {
		text, ink = f.err, pal.RedHard
	} else if strings.HasPrefix(text, "正在测试") {
		ink = pal.Text2
	} else if containsFold(text, "失败") || containsFold(text, "错误") || containsFold(text, "不可达") {
		ink = pal.RedHard
	}
	if text != "" {
		p.textLeft(dc, m.sshFeedbackRect, p.status, ink, text)
	}
	m.sshFooterBtns["test"] = testR
	m.sshFooterBtns["cancel"] = cancelR
	m.sshFooterBtns["save"] = saveR
	d.paintConnOutlineBtn(dc, testR, "测试连接", pal)
	d.paintConnOutlineBtn(dc, cancelR, "取消", pal)
	aaFillRoundRect(dc, p, saveR, px(7), pal.Accent)
	p.textCenter(dc, saveR, p.bodyStrong, themeWhite, "保存连接")
}

// paintSSHHostEye 在密码/口令行右侧绘制眼睛图标并登记命中矩形。
func (d *nativeWindow) paintSSHHostEye(dc uintptr, pal wsPalette, px func(int32) int32) {
	m := &d.modal
	f := &d.app.ssh.hostForm
	key := "password"
	if f.authMode == sshAuthKey {
		key = "keyPass"
	}
	shell := d.sshHostFieldShell(key)
	if shell.Right <= shell.Left {
		m.sshEyeRect = wapi.RECT{}
		return
	}
	// 眼睛图标位于输入框右边框之外（与「新建数据库连接」同款布局）。
	eye := box(shell.Right+px(2), shell.Top, px(30), shell.Bottom-shell.Top)
	m.sshEyeRect = eye
	p := d.painter
	ink := pal.Text3
	if m.hover == 5 {
		ink = pal.Text
	}
	cx, cy := (eye.Left+eye.Right)/2, (eye.Top+eye.Bottom)/2
	aaStrokeRoundRect(dc, p, box(cx-px(8), cy-px(5), px(16), px(10)), px(5), ink, 1)
	if m.sshPwVisible {
		aaCircleFill(dc, cx, cy, max(1, px(2)), ink)
	} else {
		aaLine(dc, cx-px(8), cy+px(5), cx+px(8), cy-px(5), ink, 1.2)
	}
}

// sshHostGroupOptions 返回快速选择列表：已存在分组（首次出现顺序）+ 未分组。
func (d *nativeWindow) sshHostGroupOptions() []string {
	out := d.app.ssh.sshGroupNames()
	if len(out) >= 8 {
		out = out[:7]
	}
	return append(out, "")
}

// sshHostGroupPickerLayout 返回分组快速选择面板与各行矩形（卡片本地坐标）。
func (d *nativeWindow) sshHostGroupPickerLayout() (wapi.RECT, []wapi.RECT, []string) {
	names := d.sshHostGroupOptions()
	shell := d.sshHostFieldShell("group")
	if shell.Right <= shell.Left || len(names) == 0 {
		return wapi.RECT{}, nil, nil
	}
	px := d.px
	rowH := px(28)
	pad := px(4)
	h := int32(len(names))*rowH + 2*pad
	body := d.modal.sshBodyRect
	top := shell.Bottom + px(4)
	if top+h > body.Bottom-px(4) {
		top = shell.Top - px(4) - h
	}
	if top < body.Top+px(4) {
		top = body.Top + px(4)
	}
	panel := box(shell.Left, top, shell.Right-shell.Left, h)
	rows := make([]wapi.RECT, len(names))
	for i := range names {
		rows[i] = box(panel.Left+pad, panel.Top+pad+int32(i)*rowH, panel.Right-panel.Left-2*pad, rowH)
	}
	return panel, rows, names
}

// paintSSHHostGroupPicker 绘制分组快速选择面板并记录命中矩形。
func (d *nativeWindow) paintSSHHostGroupPicker(dc uintptr, pal wsPalette, px func(int32) int32) {
	m := &d.modal
	if !m.sshGroupPickerOpen {
		m.sshGroupPickerRect = wapi.RECT{}
		m.sshGroupChoices = nil
		m.sshGroupChoiceNames = nil
		return
	}
	panel, rows, names := d.sshHostGroupPickerLayout()
	m.sshGroupPickerRect = panel
	m.sshGroupChoices = rows
	m.sshGroupChoiceNames = names
	if panel.Right <= panel.Left || len(rows) == 0 {
		return
	}
	p := d.painter
	aaFillRoundRect(dc, p, panel, px(RadiusMenu), pal.Surface)
	aaStrokeRoundRect(dc, p, panel, px(RadiusMenu), pal.BorderStrong, 1)
	cur := strings.TrimSpace(d.app.ssh.hostForm.group)
	for i, row := range rows {
		name, label := names[i], names[i]
		if name == "" {
			label = "未分组"
		}
		if name == cur {
			aaFillRoundRect(dc, p, row, px(RadiusControl), pal.AccentSoft)
		}
		p.textLeft(dc, box(row.Left+px(8), row.Top, row.Right-row.Left-px(16), row.Bottom-row.Top),
			p.body, pal.Text, label)
	}
}

// ---------- 命中与交互 ----------

// sshHostModalClick 处理弹窗内的按钮/分段/眼睛点击。
func (d *nativeWindow) sshHostModalClick(x, y int32) bool {
	m := &d.modal
	if shell := d.sshHostFieldShell("jump"); shell.Right > shell.Left && inside(shell, x, y) {
		d.sshHostCommitEdits()
		d.openSSHJumpMenu()
		return true
	}
	if r, ok := m.sshFooterBtns["test"]; ok && inside(r, x, y) {
		d.sshHostModalTest()
		return true
	}
	if r, ok := m.sshFooterBtns["cancel"]; ok && inside(r, x, y) {
		d.closeModal()
		return true
	}
	if r, ok := m.sshFooterBtns["save"]; ok && inside(r, x, y) {
		d.sshHostModalSave()
		return true
	}
	if br := d.sshHostGroupPickRect(); br.Right > br.Left && inside(br, x, y) {
		d.sshHostCommitEdits()
		m.sshGroupPickerOpen = !m.sshGroupPickerOpen
		invalidatePopup(m.hwnd, nil)
		return true
	}
	if m.sshGroupPickerOpen {
		for i, r := range m.sshGroupChoices {
			if i >= len(m.sshGroupChoiceNames) || !inside(r, x, y) {
				continue
			}
			d.sshHostCommitEdits()
			name := m.sshGroupChoiceNames[i]
			f := &d.app.ssh.hostForm
			f.group = name
			if m.sshGroupEdit != 0 {
				wapi.SendMessageW(m.sshGroupEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(name))))
			}
			m.sshGroupPickerOpen = false
			invalidatePopup(m.hwnd, nil)
			return true
		}
		if inside(m.sshGroupPickerRect, x, y) {
			return true
		}
		m.sshGroupPickerOpen = false
		invalidatePopup(m.hwnd, nil)
	}
	if br := d.sshHostBrowseRect(); br.Right > br.Left && inside(br, x, y) {
		d.sshHostBrowseKey()
		return true
	}
	if inside(m.sshEyeRect, x, y) {
		m.sshPwVisible = !m.sshPwVisible
		d.sshHostApplyPasswordMask()
		invalidatePopup(m.hwnd, nil)
		return true
	}
	// 认证方式分段
	if rects, ok := m.connSegRects["sshAuth"]; ok {
		for i, r := range rects {
			if !inside(r, x, y) {
				continue
			}
			want := sshAuthPassword
			if i == 1 {
				want = sshAuthKey
			} else if i == 2 {
				want = sshAuthAgent
			}
			d.sshHostSwitchAuth(want)
			return true
		}
	}
	// 运行环境分段
	if rects := m.connSegRects["sshEnv"]; d.app.ssh.hostForm.editingHostID != "" {
		for i, r := range rects {
			if !inside(r, x, y) {
				continue
			}
			f := &d.app.ssh.hostForm
			f.env = envSegmentValue(i)
			f.envSet = true
			f.envProd = f.env == envProd
			invalidatePopup(m.hwnd, nil)
			return true
		}
	}
	return false
}

// sshHostSwitchAuth 切换认证方式并重建输入框（保留已填内容）。
func (d *nativeWindow) sshHostSwitchAuth(mode string) {
	f := &d.app.ssh.hostForm
	if f.authMode == mode {
		return
	}
	d.sshHostCommitEdits()
	f.authMode = mode
	f.err = ""
	f.tested = ""
	m := &d.modal
	m.sshPwVisible = false
	m.sshGroupPickerOpen = false
	common := d.sshHostBuildEdits()
	d.sshHostRelayoutEdits()
	if common < len(m.sshEdits) && m.sshEdits[common] != 0 {
		wapi.SetFocus(m.sshEdits[common])
	}
	invalidatePopup(m.hwnd, nil)
}

// sshHostModalTest 先检查可达性，有凭据时继续验证认证。
func (d *nativeWindow) sshHostModalTest() {
	d.sshHostCommitEdits()
	f := &d.app.ssh.hostForm
	f.err = ""
	f.tested = ""
	if strings.TrimSpace(f.host) == "" {
		f.err = "请先填写主机地址"
		d.invalidateSSHHostModal()
		return
	}
	port := 22
	if p := atoiPos(strings.TrimSpace(f.port)); p > 0 {
		port = p
	}
	if d.sshLive == nil || d.sshLive.client == nil {
		f.tested = "演示模式，仅校验表单"
		d.invalidateSSHHostModal()
		return
	}
	f.tested = "正在测试…"
	d.invalidateSSHHostModal()
	dialog := d.modal.hwnd
	authMode := f.authMode
	client := d.sshLive.client
	host := strings.TrimSpace(f.host)
	// 编辑态留空则沿用已存凭据：测试连接与保存使用同一套有效凭据。
	secrets, _ := d.sshHostEffectiveSecrets()
	user := strings.TrimSpace(f.user)
	jumpHostID := strings.TrimSpace(f.jumpHostID)
	ctx, cancel := context.WithTimeout(d.sshLive.ctx, 8*time.Second)
	go func() {
		defer cancel()
		// 跳板链测试：Ping 会逐跳校验指纹/认证；不跳过任何 Trust.Verify。
		if jumpHostID != "" {
			opts, oerr := d.sshLive.hostDialOptions(ctx, sshHost{id: "ssh-form", JumpHostID: jumpHostID})
			if oerr != nil {
				d.postToUI(func() {
					if d.modal.kind == modalSSHHost && d.modal.hwnd == dialog && d.app.ssh.hostForm.authMode == authMode {
						d.app.ssh.hostForm.tested = "跳板机配置错误：" + sshErrText(oerr)
						d.invalidateSSHHostModal()
					}
				})
				return
			}
			ctx = ssh.WithDialOptions(ctx, opts)
		}
		var err error
		if jumpHostID == "" {
			_, _, err = client.InspectHostKey(ctx, host, port)
		} else if secrets == nil {
			err = core.NewError(core.ErrAuth, "ssh.test", "请先填写认证信息", nil)
		}
		msg := "服务可达"
		if err != nil && !core.IsKind(err, core.ErrHostKey) {
			msg = "服务不可达（" + probeErrSummary(err) + "）"
		} else if secrets != nil {
			// 凭据就绪：进一步验证认证（含沿用已存密码/口令）。
			tgt := core.Target{Host: host, Port: port, ConnectUser: user}
			_, perr := client.Ping(ctx, tgt, secrets)
			switch {
			case perr == nil:
				msg = "服务可达，认证通过"
			case core.IsKind(perr, core.ErrHostKey):
				msg = "服务可达（主机指纹待确认）"
			case core.IsKind(perr, core.ErrAuth):
				msg = "服务可达，认证失败（" + probeErrSummary(perr) + "）"
			default:
				msg = "连接失败：" + sshErrText(perr)
			}
		}
		d.postToUI(func() {
			if d.modal.kind != modalSSHHost || d.modal.hwnd != dialog || d.app.ssh.hostForm.authMode != authMode {
				return
			}
			d.app.ssh.hostForm.tested = msg
			d.invalidateSSHHostModal()
		})
	}()
}

// invalidateSSHHostModal 仅重绘弹窗（无窗口时忽略）。
func (d *nativeWindow) invalidateSSHHostModal() {
	if d.modal.kind == modalSSHHost && d.modal.hwnd != 0 {
		invalidatePopup(d.modal.hwnd, nil)
	}
}

// sshHostModalSave 保存主机：校验 → 写入凭据 → 落盘 → 建会话（失败保持弹窗）。
func (d *nativeWindow) sshHostModalSave() {
	d.sshHostCommitEdits()
	f := &d.app.ssh.hostForm
	f.err = ""
	f.tested = ""

	if strings.TrimSpace(f.group) == "未分组" {
		f.group = ""
	}
	// 认证字段 → 凭据引用（用户不再手填 cred://ssh/...）。
	// 编辑态下密码/口令留空表示「沿用已存凭据」，绝不用空值覆盖。
	if err := sshJumpChainValid(d.app.ssh.hosts, firstNonEmptyString(f.editingHostID, f.name), strings.TrimSpace(f.jumpHostID)); err != nil {
		f.err = sshErrText(err)
		d.invalidateSSHHostModal()
		return
	}
	effective, reused := d.sshHostEffectiveSecrets()
	if f.authMode == sshAuthKey {
		keyPath := strings.TrimSpace(f.keyPath)
		if keyPath == "" {
			f.err = "请选择私钥文件，或填写已有凭据引用（cred://ssh/…）"
			d.invalidateSSHHostModal()
			return
		}
		if strings.HasPrefix(keyPath, "cred://") {
			// 旧引用保持向后兼容：直接复用既有凭据。
			f.credRef = keyPath
		} else {
			// 真实私钥：路径进主机配置（非秘密），口令进加密凭据存储。
			fields := map[string]string{
				"username": strings.TrimSpace(f.user),
				"keyPath":  keyPath,
			}
			if pass := effective["passphrase"]; pass != "" {
				fields["passphrase"] = pass // 留空沿用：此处已是旧口令
			}
			ref := core.CredentialRef(sshCredRefForHost(f.name))
			if d.authProv != nil {
				if err := d.authProv.Put(ref, credentials.KindSSHKey, fields); err != nil {
					f.err = "保存私钥凭据失败：" + scrubAuthErr(err)
					d.invalidateSSHHostModal()
					return
				}
			}
			f.credRef = string(ref)
		}
	} else if f.authMode == sshAuthAgent {
		// Agent 模式不保存密码/私钥口令；连接时从本机 OpenSSH Agent 取密钥。
		f.credRef = ""
	} else {
		pass := effective["password"]
		if strings.TrimSpace(pass) == "" {
			f.err = "请填写密码"
			d.invalidateSSHHostModal()
			return
		}
		ref := core.CredentialRef(sshCredRefForHost(f.name))
		if d.authProv != nil {
			if err := d.authProv.Put(ref, credentials.KindUserPass, map[string]string{
				"username": strings.TrimSpace(f.user),
				"password": pass, // 留空沿用：此处已是旧密码
			}); err != nil {
				f.err = "保存凭据失败：" + scrubAuthErr(err)
				d.invalidateSSHHostModal()
				return
			}
		}
		f.credRef = string(ref)
	}
	_ = reused

	// 编辑已有主机：原地更新并落盘（不新增主机、不新建会话）；新建走既有连接流程。
	if f.editingHostID != "" {
		if d.sshHostUpdateExisting() {
			d.closeModal()
		} else {
			d.invalidateSSHHostModal()
		}
		return
	}
	d.sshFormConnect()
	if f.err != "" {
		d.invalidateSSHHostModal()
		return
	}
	d.closeModal()
}

// sshCredRefForHost 依据主机名生成稳定的 SSH 凭据引用。
func sshCredRefForHost(name string) string {
	slug := strings.TrimSpace(name)
	var b strings.Builder
	for _, r := range slug {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "default"
	}
	return "cred://ssh/" + s
}

// sshHostBrowseKey 打开文件选择框并把结果写回「私钥路径」字段。
func (d *nativeWindow) sshHostBrowseKey() {
	f := &d.app.ssh.hostForm
	path, ok := pickSSHKeyFile(d.fileDialogOwner(), sshKeyInitialDir())
	if !ok || path == "" {
		return
	}
	f.keyPath = path
	// 回填原生 EDIT 文本，保持焦点与后续提交一致。
	m := &d.modal
	for i, key := range m.sshFieldKeys {
		if key == "keyPath" && i < len(m.sshEdits) && m.sshEdits[i] != 0 {
			wapi.SendMessageW(m.sshEdits[i], 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(path))))
			m.sshFocusedKey = "keyPath"
		}
	}
	d.invalidateSSHHostModal()
}

// openModalFrame 以「新建数据库连接」同款底座创建模态窗（遮罩 + 居中卡片 + 首帧防闪白）。
// beforeFirstFrame 可为 nil；返回 false 表示无法创建（无窗口/无实例/客户区退化）。
func (d *nativeWindow) openModalFrame(kind modalKind, title string, width, height int32, beforeFirstFrame func()) bool {
	if d.hwnd == 0 || !ensureModalClass(d.instance) {
		return false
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
		return false
	}
	maxH := int32(float64(ch) * 0.85)
	h := height
	if h > maxH && maxH > 0 {
		h = maxH
	}
	cardLocal := box((cw-width)/2, (ch-h)/2, width, h)
	x, y := origin.X+cardLocal.Left, origin.Y+cardLocal.Top
	x, y = clampRectToMonitorWork(d.hwnd, x, y, width, h)
	cardLocal = box(x-origin.X, y-origin.Y, width, h)

	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "", 0x80000000,
		origin.X, origin.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if backdrop != 0 {
		disableWindowTransitions(backdrop)
		modalOwners.Store(backdrop, d)
		d.paintModalBackdrop(backdrop, cardLocal, cw, ch, true)
	}
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), modalClass, "", modalWindowStyle(),
		x, y, width, h, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			releasePopupBuffer(backdrop)
			modalOwners.Delete(backdrop)
			procDestroyWindow.Call(backdrop)
		}
		return false
	}
	disableWindowTransitions(hwnd)
	d.modal = modalDialog{
		hwnd: hwnd, backdrop: backdrop, width: width, height: h, open: true,
		kind: kind, title: title, pressed: -1, hover: -1,
		connSegRects: map[string][]wapi.RECT{}, sshFooterBtns: map[string]wapi.RECT{},
	}
	if beforeFirstFrame != nil {
		beforeFirstFrame()
	}
	modalOwners.Store(hwnd, d)
	applyPopupRegion(hwnd, width, h, d.px(10))
	procEnableWindow.Call(d.hwnd, 0)
	d.showModalPairFirstFrame(hwnd, backdrop, x, y, width, h, true, func(dc uintptr) {
		d.paintModal(dc)
	})
	return true
}

// sshHostEyeRect 返回密码/口令行眼睛按钮矩形（由布局真源推导，测试与绘制共用）。
func (d *nativeWindow) sshHostEyeRect() wapi.RECT {
	key := "password"
	if d.app.ssh.hostForm.authMode == sshAuthKey {
		key = "keyPass"
	}
	shell := d.sshHostFieldShell(key)
	if shell.Right <= shell.Left {
		return wapi.RECT{}
	}
	px := d.px
	return box(shell.Right+px(2), shell.Top, px(30), shell.Bottom-shell.Top)
}
