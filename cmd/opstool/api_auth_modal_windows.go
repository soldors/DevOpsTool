package main

// api_auth_modal_windows.go：API 认证设置弹窗的 ModalDialogFrame 版本。
// 原生 EDIT 子窗承担输入，父窗只绘制背景/边框/提示与状态；取消/关闭统一
// 回滚草稿，成功提交后再由 applyAuthBinding 关闭模态窗口。

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
)

const (
	apiAuthModalWidth  = 540
	apiAuthModalHeight = 440
	apiAuthHeaderH     = 60
	apiAuthFooterH     = 68
	apiAuthPadX        = 24
	apiAuthLabelCol    = 96
	apiAuthFieldH      = 34
	apiAuthFieldGap    = 4
	apiAuthListRowH    = 24
)

var apiAuthStyleOrder = []string{"none", "bearer", "basic", "apikey"}
var apiAuthStyleLabels = []string{"无认证", "Bearer", "Basic", "API Key"}

// apiAuthModalState 仅存原生 EDIT 句柄与弹窗内的瞬时 UI 状态。
type apiAuthModalState struct {
	refEdit    uintptr
	userEdit   uintptr
	secretEdit uintptr
	focus      string
	pwVisible  bool

	refShell, userShell, secretShell          wapi.RECT
	refEditRect, userEditRect, secretEditRect wapi.RECT
	segRects                                  []wapi.RECT
	pickRects                                 []wapi.RECT
	pickRefs                                  []string
	deleteRects                               []wapi.RECT
	deleteRefs                                []string
	confirmDeleteRef                          string
	eyeRect                                   wapi.RECT
	errorRect, cancelRect, saveRect           wapi.RECT
}

type apiAuthModalLayout struct {
	width, height int32
	seg, hint     wapi.RECT
	body          wapi.RECT

	refLabel, refShell, refEditRect          wapi.RECT
	userLabel, userShell, userEditRect       wapi.RECT
	secretLabel, secretShell, secretEditRect wapi.RECT
	eye                                      wapi.RECT
	emptyCard                                wapi.RECT
	listTitle, listArea                      wapi.RECT
	footerTop                                int32
	errorRect, cancelRect, saveRect          wapi.RECT
}

func apiAuthStyleIndex(style string) int {
	for i, s := range apiAuthStyleOrder {
		if s == style {
			return i
		}
	}
	return 0
}

func apiAuthStyleHint(style string) string {
	switch style {
	case "bearer":
		return "发送时自动注入请求头：Authorization: Bearer <Token>"
	case "basic":
		return "发送时自动注入请求头：Authorization: Basic <Base64(用户名:密码)>"
	case "apikey":
		return "发送时自动注入请求头：X-API-Key: <API Key>"
	default:
		return "当前请求不自动附加认证头；如已在「请求头」手动填写 Authorization，将按原样发送。"
	}
}

// apiAuthModalLayout 是 API 认证弹窗的几何真源（96 DPI 逻辑值 × d.px）。
func (d *nativeWindow) apiAuthModalLayout() apiAuthModalLayout {
	w, h := d.modal.width, d.modal.height
	if w == 0 || h == 0 {
		w, h = d.px(apiAuthModalWidth), d.px(apiAuthModalHeight)
	}
	px := d.px
	l := apiAuthModalLayout{width: w, height: h}
	l.seg = box(px(apiAuthPadX), px(70), w-px(2*apiAuthPadX), px(32))
	l.hint = box(px(apiAuthPadX), px(108), w-px(2*apiAuthPadX), px(32))
	l.footerTop = h - px(apiAuthFooterH)
	l.errorRect = box(px(apiAuthPadX), l.footerTop+px(4), w-px(2*apiAuthPadX), px(26))
	l.saveRect = box(w-px(apiAuthPadX)-px(104), l.footerTop+px(34), px(104), px(30))
	l.cancelRect = box(l.saveRect.Left-px(8)-px(76), l.footerTop+px(34), px(76), px(30))
	l.body = box(px(apiAuthPadX), px(146), w-px(2*apiAuthPadX), l.footerTop-px(6)-px(146))

	style := effectiveAuthDraftStyle(&d.app.api)
	if !isProtectedAuthStyle(style) {
		l.emptyCard = box(px(apiAuthPadX), px(154), w-px(2*apiAuthPadX), px(132))
		return l
	}
	y := px(146)
	l.refLabel = box(px(apiAuthPadX), y, px(apiAuthLabelCol), px(apiAuthFieldH))
	l.refShell = box(px(apiAuthPadX)+px(apiAuthLabelCol), y, w-px(apiAuthPadX*2)-px(apiAuthLabelCol), px(apiAuthFieldH))
	l.refEditRect = d.flatSingleLineRect(l.refShell, flatEditUI, 0)
	y += px(apiAuthFieldH) + px(apiAuthFieldGap)
	if style == "basic" {
		l.userLabel = box(px(apiAuthPadX), y, px(apiAuthLabelCol), px(apiAuthFieldH))
		l.userShell = box(px(apiAuthPadX)+px(apiAuthLabelCol), y, w-px(apiAuthPadX*2)-px(apiAuthLabelCol), px(apiAuthFieldH))
		l.userEditRect = d.flatSingleLineRect(l.userShell, flatEditUI, 0)
		y += px(apiAuthFieldH) + px(apiAuthFieldGap)
	}
	l.secretLabel = box(px(apiAuthPadX), y, px(apiAuthLabelCol), px(apiAuthFieldH))
	l.secretShell = box(px(apiAuthPadX)+px(apiAuthLabelCol), y, w-px(apiAuthPadX*2)-px(apiAuthLabelCol), px(apiAuthFieldH))
	l.secretEditRect = d.flatSingleLineRect(l.secretShell, flatEditUI, px(28))
	l.eye = box(l.secretShell.Right-px(32), l.secretShell.Top+px(2), px(28), px(apiAuthFieldH-4))
	y += px(apiAuthFieldH) + px(apiAuthFieldGap)
	l.listTitle = box(px(apiAuthPadX), y, w-px(2*apiAuthPadX), px(18))
	l.listArea = box(px(apiAuthPadX), l.listTitle.Bottom+px(4), w-px(2*apiAuthPadX), max(0, l.footerTop-px(6)-(l.listTitle.Bottom+px(4))))
	return l
}

func (d *nativeWindow) apiAuthHasDeleter() bool {
	if d == nil || d.authProv == nil {
		return false
	}
	_, ok := d.authProv.(interface {
		Delete(core.CredentialRef) error
	})
	return ok
}

// apiAuthRefUsageCount 统计当前工作区里请求与受保护变量对该凭据的引用数。
func (d *nativeWindow) apiAuthRefUsageCount(ref string) int {
	if d == nil || d.app == nil || strings.TrimSpace(ref) == "" {
		return 0
	}
	n := 0
	for _, c := range d.app.api.collections {
		for _, req := range c.reqs {
			if req.credRef == ref {
				n++
			}
		}
	}
	for _, env := range d.app.api.environments {
		for _, v := range env.vars {
			if v.credRef == ref {
				n++
			}
		}
	}
	return n
}

// apiAuthDeleteConfirmHint 是首次点击删除后底部提示栏的文本。
func (d *nativeWindow) apiAuthDeleteConfirmHint(ref string) string {
	if usage := d.apiAuthRefUsageCount(ref); usage > 0 {
		return fmt.Sprintf("该凭据正被 %d 个请求/变量引用，再次点击「确认删除」将移除", usage)
	}
	return "再次点击「确认删除」移除该凭据，点击其他区域取消"
}

func (d *nativeWindow) apiAuthDraftMatchesSaved() bool {
	a := &d.app.api
	style := effectiveAuthDraftStyle(a)
	if !isProtectedAuthStyle(style) {
		return false
	}
	norm, msg := normalizeAPIAuthRef(a.authDraftRef)
	if msg != "" {
		return false
	}
	kind := string(authKindForStyle(style))
	for _, r := range a.authRefs {
		if r.ref == norm && r.kind == kind {
			return true
		}
	}
	return false
}

func (d *nativeWindow) apiAuthSecretCue(style string) string {
	if d.apiAuthDraftMatchesSaved() {
		return "留空沿用已保存凭据"
	}
	switch style {
	case "bearer":
		return "粘贴 Bearer Token"
	case "basic":
		return "输入登录密码"
	case "apikey":
		return "粘贴 API Key"
	}
	return "秘密值"
}

func (d *nativeWindow) apiAuthCreateEdit(initial string, password bool) uintptr {
	style := editAutoHScroll
	if password {
		style |= editPassword
	}
	edit := d.createFlatEdit(d.modal.hwnd, style, flatEditUI)
	if edit == 0 {
		return 0
	}
	if initial != "" {
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(initial))))
	}
	editSubclass.Call(edit, apiAuthEditCallback, 91, d.modal.hwnd)
	return edit
}

var apiAuthEditCallback = syscall.NewCallback(apiAuthEditSubclass)

// apiAuthBuildEdits（重新）创建当前草稿方式需要的三个原生 EDIT。
func (d *nativeWindow) apiAuthBuildEdits() {
	m := &d.modal
	if m.apiAuth == nil {
		m.apiAuth = &apiAuthModalState{}
	}
	d.apiAuthDestroyEdits()
	a := &d.app.api
	style := effectiveAuthDraftStyle(a)
	if !isProtectedAuthStyle(style) {
		d.apiAuthRelayoutEdits()
		return
	}
	st := m.apiAuth
	st.refEdit = d.apiAuthCreateEdit(a.authDraftRef, false)
	if st.refEdit != 0 {
		setEditCue(st.refEdit, "输入名称（如 his-gateway），自动保存为 cred://api/…")
	}
	if style == "basic" {
		st.userEdit = d.apiAuthCreateEdit(a.authDraftUser, false)
		if st.userEdit != 0 {
			setEditCue(st.userEdit, "Basic 用户名")
		}
	}
	st.secretEdit = d.apiAuthCreateEdit(a.authDraftKey, true)
	if st.secretEdit != 0 {
		setEditCue(st.secretEdit, d.apiAuthSecretCue(style))
		setEditPasswordVisible(st.secretEdit, st.pwVisible)
	}
	d.apiAuthRelayoutEdits()
}

func (d *nativeWindow) apiAuthDestroyEdits() {
	m := &d.modal
	if m.apiAuth == nil {
		return
	}
	for _, e := range []uintptr{m.apiAuth.refEdit, m.apiAuth.userEdit, m.apiAuth.secretEdit} {
		if e != 0 {
			procDestroyWindow.Call(e)
		}
	}
	m.apiAuth.refEdit, m.apiAuth.userEdit, m.apiAuth.secretEdit = 0, 0, 0
	m.apiAuth.focus = ""
	m.apiAuth.refShell, m.apiAuth.userShell, m.apiAuth.secretShell = wapi.RECT{}, wapi.RECT{}, wapi.RECT{}
	m.apiAuth.refEditRect, m.apiAuth.userEditRect, m.apiAuth.secretEditRect = wapi.RECT{}, wapi.RECT{}, wapi.RECT{}
	m.apiAuth.segRects = nil
	m.apiAuth.pickRects, m.apiAuth.pickRefs = nil, nil
	m.apiAuth.deleteRects, m.apiAuth.deleteRefs = nil, nil
	m.apiAuth.confirmDeleteRef = ""
	m.apiAuth.eyeRect = wapi.RECT{}
}

func (d *nativeWindow) apiAuthRelayoutEdits() {
	if d.modal.kind != modalAPIAuth || d.modal.apiAuth == nil {
		return
	}
	l := d.apiAuthModalLayout()
	st := d.modal.apiAuth
	st.refShell, st.userShell, st.secretShell = l.refShell, l.userShell, l.secretShell
	st.refEditRect, st.userEditRect, st.secretEditRect = l.refEditRect, l.userEditRect, l.secretEditRect
	places := make([]editPlacement, 0, 3)
	add := func(h uintptr, r wapi.RECT) {
		if h == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
			return
		}
		inter := intersectRect(r, l.body)
		places = append(places, editPlacement{hwnd: h, rect: r,
			visible: inter.Right > inter.Left && inter.Bottom > inter.Top})
	}
	add(st.refEdit, l.refEditRect)
	add(st.userEdit, l.userEditRect)
	add(st.secretEdit, l.secretEditRect)
	d.deferRelayoutEdits(l.body, places, d.modal.hwnd)
}

// apiAuthSyncDraftFromEdits 读取原生 EDIT 文本并实时写回草稿。
func (d *nativeWindow) apiAuthSyncDraftFromEdits() {
	st := d.modal.apiAuth
	if st == nil {
		return
	}
	a := &d.app.api
	if st.refEdit != 0 {
		a.authDraftRef = nativeEditText(st.refEdit)
	}
	if st.userEdit != 0 {
		a.authDraftUser = nativeEditText(st.userEdit)
	}
	if st.secretEdit != 0 {
		a.authDraftKey = nativeEditText(st.secretEdit)
	}
}

func (d *nativeWindow) apiAuthSetEditText(edit uintptr, text string) {
	if edit != 0 {
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
	}
}

// apiAuthSetDraftStyle 直选分段控制器的一项；旧 cycleAPIAuth 通道仍保留。
func (d *nativeWindow) apiAuthSetDraftStyle(style string) {
	if apiAuthStyleIndex(style) == 0 && style != "none" {
		return
	}
	a := &d.app.api
	if d.modal.apiAuth != nil {
		d.modal.apiAuth.confirmDeleteRef = ""
	}
	if d.modal.kind == modalAPIAuth && d.modal.apiAuth != nil {
		d.apiAuthSyncDraftFromEdits()
	}
	a.authDraftStyle = style
	a.authField = 0
	a.authDraftKey = ""
	a.authDraftUser = ""
	a.authErr = ""
	d.refreshAuthRefs()
	if d.modal.kind == modalAPIAuth && d.modal.apiAuth != nil {
		d.modal.apiAuth.pwVisible = false
		d.apiAuthBuildEdits()
		d.apiAuthFocusFirst()
		d.invalidateAPIAuthModal()
	}
}

func (d *nativeWindow) apiAuthPickRef(ref string) {
	a := &d.app.api
	if d.modal.apiAuth != nil {
		d.modal.apiAuth.confirmDeleteRef = ""
	}
	a.authDraftRef = ref
	a.authDraftKey = ""
	a.authDraftUser = ""
	a.authErr = ""
	a.authField = 0
	if d.modal.kind == modalAPIAuth && d.modal.apiAuth != nil {
		st := d.modal.apiAuth
		d.apiAuthSetEditText(st.refEdit, ref)
		d.apiAuthSetEditText(st.secretEdit, "")
		d.apiAuthSetEditText(st.userEdit, "")
		d.apiAuthSyncDraftFromEdits()
		d.invalidateAPIAuthModal()
		return
	}
	d.invalidate()
}

// apiAuthDeleteRef 可选增强：只有 provider 实现 Delete 时提供右侧删除入口。
func (d *nativeWindow) apiAuthDeleteRef(ref string) {
	if !strings.HasPrefix(ref, "cred://api/") {
		return
	}
	a := &d.app.api
	found := false
	for _, r := range a.authRefs {
		if r.ref == ref {
			found = true
			break
		}
	}
	if !found {
		return
	}
	del, ok := d.authProv.(interface {
		Delete(core.CredentialRef) error
	})
	if !ok {
		return
	}
	if err := del.Delete(core.CredentialRef(ref)); err != nil {
		a.authErr = "删除失败：" + scrubAuthErr(err)
		if d.modal.kind == modalAPIAuth {
			d.invalidateAPIAuthModal()
		} else {
			d.invalidate()
		}
		return
	}
	if a.credRef == ref {
		a.credRef = ""
	}
	if strings.TrimSpace(a.authDraftRef) == ref {
		a.authDraftRef = ""
	}
	d.refreshAuthRefs()
	if d.modal.apiAuth != nil {
		d.modal.apiAuth.confirmDeleteRef = ""
	}
	d.setToast("已删除 API 凭据")
	if d.modal.kind == modalAPIAuth {
		d.apiAuthBuildEdits()
		d.invalidateAPIAuthModal()
	} else {
		d.invalidate()
	}
}

func (d *nativeWindow) invalidateAPIAuthModal() {
	if d.modal.hwnd != 0 {
		invalidatePopup(d.modal.hwnd, nil)
	}
}

// apiAuthEditSubclass 负责焦点、Enter 提交、Esc 取消与 Tab 循环。
func apiAuthEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	if d != nil && d.modal.kind == modalAPIAuth && d.modal.apiAuth != nil {
		st := d.modal.apiAuth
		switch msg {
		case 0x0007: // WM_SETFOCUS
			st.confirmDeleteRef = ""
			switch hwnd {
			case st.refEdit:
				st.focus = "ref"
			case st.userEdit:
				st.focus = "user"
			case st.secretEdit:
				st.focus = "secret"
			}
			d.invalidateAPIAuthModal()
		case 0x0008: // WM_KILLFOCUS
			d.apiAuthSyncDraftFromEdits()
			d.invalidateAPIAuthModal()
		case 0x0100: // WM_KEYDOWN
			switch wParam {
			case vkReturn:
				d.apiAuthSyncDraftFromEdits()
				d.commitAuthDraft()
				return 0
			case vkEscape:
				d.cancelAuthModal()
				return 0
			case 0x09: // Tab
				d.apiAuthCycleFocus(shiftDown())
				return 0
			}
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	if d != nil && d.modal.kind == modalAPIAuth && d.modal.apiAuth != nil {
		switch msg {
		case 0x0102, 0x0300, 0x0302, 0x0303, 0x0304: // WM_CHAR/WM_CUT/WM_PASTE/WM_CLEAR/WM_UNDO
			d.apiAuthSyncDraftFromEdits()
			d.invalidateAPIAuthModal()
		}
	}
	return ret
}

func (d *nativeWindow) apiAuthCycleFocus(back bool) {
	st := d.modal.apiAuth
	if st == nil {
		return
	}
	fields := make([]uintptr, 0, 3)
	for _, h := range []uintptr{st.refEdit, st.userEdit, st.secretEdit} {
		if h != 0 {
			fields = append(fields, h)
		}
	}
	if len(fields) == 0 {
		return
	}
	cur, _, _ := settingsGetFocus.Call()
	idx := 0
	for i, h := range fields {
		if h == cur {
			idx = i
			break
		}
	}
	if back {
		idx = (idx - 1 + len(fields)) % len(fields)
	} else {
		idx = (idx + 1) % len(fields)
	}
	wapi.SetFocus(fields[idx])
}

func (d *nativeWindow) apiAuthFocusFirst() {
	if d.modal.kind == modalAPIAuth && d.modal.apiAuth != nil && d.modal.apiAuth.refEdit != 0 {
		wapi.SetFocus(d.modal.apiAuth.refEdit)
	}
}

// ---------- paint ----------

func (d *nativeWindow) paintAPIAuthModal(dc uintptr, r wapi.RECT) {
	m := &d.modal
	if m.apiAuth == nil {
		m.apiAuth = &apiAuthModalState{}
	}
	st := m.apiAuth
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	a := &d.app.api
	style := effectiveAuthDraftStyle(a)
	l := d.apiAuthModalLayout()
	st.refShell, st.userShell, st.secretShell = l.refShell, l.userShell, l.secretShell
	st.refEditRect, st.userEditRect, st.secretEditRect = l.refEditRect, l.userEditRect, l.secretEditRect
	st.errorRect, st.cancelRect, st.saveRect = l.errorRect, l.cancelRect, l.saveRect
	st.eyeRect = wapi.RECT{}

	// Header 60：品牌徽标 + 标题 + 草稿状态胶囊（统一关闭按钮由 paintModal 画）。
	badge := box(px(apiAuthPadX), px(18), px(24), px(24))
	aaFillRoundRect(dc, p, badge, px(6), pal.AccentSoft)
	p.textCenter(dc, badge, p.status, pal.Accent, "API")
	p.textLeft(dc, box(badge.Right+px(10), px(15), r.Right-badge.Right-px(10)-px(140), px(30)), p.panelTitle, pal.Text, "认证设置")
	dk := authDraftStateKind(a)
	dl := authDraftStateLabel(dk)
	pillBG, pillFG := pal.Surface2, pal.Text2
	switch dk {
	case "referenced":
		pillBG, pillFG = c.SuccessBg, c.Success
	case "new":
		pillBG, pillFG = pal.AccentSoft, pal.Accent
	case "invalid":
		pillBG, pillFG = c.DangerBg, c.Danger
	}
	pillW := textWidth(dc, p.status, dl) + px(20)
	pill := box(r.Right-px(48)-pillW, px(18), pillW, px(24))
	aaFillRoundRect(dc, p, pill, px(12), pillBG)
	p.textCenter(dc, pill, p.status, pillFG, dl)
	p.hLine(dc, px(apiAuthPadX), px(apiAuthHeaderH-1), r.Right-px(2*apiAuthPadX), c.SoftBorder)

	// 四段滑块直选认证方式。
	d.paintConnSegmented(dc, "apiAuthStyle", l.seg, apiAuthStyleLabels, apiAuthStyleIndex(style), pal)
	st.segRects = append(st.segRects[:0], d.modal.connSegRects["apiAuthStyle"]...)
	// 自动注入说明条。
	aaFillRoundRect(dc, p, l.hint, px(6), pal.Surface2)
	p.textLeft(dc, box(l.hint.Left+px(10), l.hint.Top, l.hint.Right-l.hint.Left-px(20), l.hint.Bottom-l.hint.Top), p.status, pal.Text2, apiAuthStyleHint(style))

	if !isProtectedAuthStyle(style) {
		aaFillRoundRect(dc, p, l.emptyCard, px(8), pal.Surface2)
		p.textCenter(dc, box(l.emptyCard.Left, l.emptyCard.Top+px(28), l.emptyCard.Right-l.emptyCard.Left, px(24)), p.bodyStrong, pal.Text2, "认证凭据加密保存在本机，跨请求可复用")
		p.textCenter(dc, box(l.emptyCard.Left, l.emptyCard.Top+px(58), l.emptyCard.Right-l.emptyCard.Left, px(22)), p.status, pal.Text3, "如需启用，请点击上方认证方式切换")
		d.paintAPIAuthFooter(dc, r, l, pal, c)
		return
	}

	st.pickRects, st.pickRefs, st.deleteRects, st.deleteRefs = nil, nil, nil, nil
	d.paintAPIAuthField(dc, l.refLabel, l.refShell, "凭据引用", st.focus == "ref", pal)
	d.paintModalFieldShell(dc, l.refShell, st.focus == "ref", px)
	if style == "basic" {
		d.paintAPIAuthField(dc, l.userLabel, l.userShell, "Basic 用户名", st.focus == "user", pal)
		d.paintModalFieldShell(dc, l.userShell, st.focus == "user", px)
	}
	d.paintAPIAuthField(dc, l.secretLabel, l.secretShell, "秘密值", st.focus == "secret", pal)
	d.paintModalFieldShell(dc, l.secretShell, st.focus == "secret", px)
	d.paintAPIAuthEye(dc, l, pal, c, px, st)

	// 已有 API 凭据列表：按当前认证种类过滤，最多可见 4 条（basic 三字段下可见 3 条）。
	p.textLeft(dc, l.listTitle, p.status, pal.Text3, "已有 API 凭据")
	y := l.listArea.Top
	shown := 0
	draftNorm, _ := normalizeAPIAuthRef(a.authDraftRef)
	kind := string(authKindForStyle(style))
	for _, rr := range a.authRefs {
		if rr.kind != kind || y+px(apiAuthListRowH) > l.listArea.Bottom {
			continue
		}
		row := box(l.listArea.Left, y, l.listArea.Right-l.listArea.Left, px(apiAuthListRowH))
		delOK := d.apiAuthHasDeleter()
		delW := int32(0)
		confirmingDelete := delOK && st.confirmDeleteRef == rr.ref
		if delOK {
			delW = px(22)
			if confirmingDelete {
				delW = px(56)
			}
		}
		textR := box(row.Left+px(6), row.Top, row.Right-row.Left-px(76)-delW, row.Bottom-row.Top)
		if rr.ref == draftNorm {
			aaFillRoundRect(dc, p, row, px(4), pal.AccentSoft)
			p.textLeft(dc, textR, p.code, pal.Accent, truncateStr(rr.ref, 36))
		} else {
			p.textLeft(dc, textR, p.code, pal.Text2, truncateStr(rr.ref, 36))
		}
		p.textRight(dc, box(row.Left, row.Top, row.Right-row.Left-px(8)-delW, row.Bottom-row.Top), p.status, pal.Text3, rr.updatedAt)
		if delOK {
			var dr wapi.RECT
			if confirmingDelete {
				dr = box(row.Right-px(60), row.Top+px(2), px(56), row.Bottom-row.Top-px(4))
				aaFillRoundRect(dc, p, dr, px(4), c.DangerBg)
				p.textCenter(dc, dr, p.status, c.Danger, "确认删除")
			} else {
				dr = box(row.Right-px(24), row.Top+px(3), px(20), px(18))
				p.textCenter(dc, dr, p.status, pal.Text3, "×")
			}
			st.deleteRects = append(st.deleteRects, dr)
			st.deleteRefs = append(st.deleteRefs, rr.ref)
		}
		st.pickRects = append(st.pickRects, row)
		st.pickRefs = append(st.pickRefs, rr.ref)
		y += px(apiAuthListRowH)
		shown++
		if shown >= 4 {
			break
		}
	}
	if shown == 0 {
		p.textLeft(dc, box(l.listArea.Left, l.listArea.Top+px(2), l.listArea.Right-l.listArea.Left, px(22)), p.status, pal.Text3, "暂无已存 API 凭据，可直接输入名称与秘密新建")
	}
	d.paintAPIAuthFooter(dc, r, l, pal, c)
}

func (d *nativeWindow) paintAPIAuthField(dc uintptr, label, shell wapi.RECT, text string, focused bool, pal wsPalette) {
	p := d.painter
	p.textLeft(dc, label, p.body, pal.Text2, text)
}

func (d *nativeWindow) paintAPIAuthEye(dc uintptr, l apiAuthModalLayout, pal wsPalette, c colorToken, px func(int32) int32, st *apiAuthModalState) {
	st.eyeRect = l.eye
	ink := pal.Text3
	if st.pwVisible || st.focus == "secret" {
		ink = pal.Text
	}
	cx, cy := (l.eye.Left+l.eye.Right)/2, (l.eye.Top+l.eye.Bottom)/2
	aaStrokeRoundRect(dc, d.painter, box(cx-px(8), cy-px(5), px(16), px(10)), px(5), ink, 1)
	if st.pwVisible {
		aaCircleFill(dc, cx, cy, max(1, px(2)), ink)
	} else {
		aaLine(dc, cx-px(8), cy+px(5), cx+px(8), cy-px(5), ink, 1.2)
	}
}

func (d *nativeWindow) paintAPIAuthFooter(dc uintptr, r wapi.RECT, l apiAuthModalLayout, pal wsPalette, c colorToken) {
	p, px := d.painter, d.px
	a := &d.app.api
	p.hLine(dc, px(apiAuthPadX), l.footerTop, r.Right-px(2*apiAuthPadX), c.SoftBorder)
	if a.authErr != "" {
		aaFillRoundRect(dc, p, l.errorRect, px(6), c.DangerBg)
		p.textLeft(dc, box(l.errorRect.Left+px(10), l.errorRect.Top, l.errorRect.Right-l.errorRect.Left-px(20), l.errorRect.Bottom-l.errorRect.Top), p.status, c.Danger, a.authErr)
	} else if st := d.modal.apiAuth; st != nil && st.confirmDeleteRef != "" {
		aaFillRoundRect(dc, p, l.errorRect, px(6), c.DangerBg)
		p.textLeft(dc, box(l.errorRect.Left+px(10), l.errorRect.Top, l.errorRect.Right-l.errorRect.Left-px(20), l.errorRect.Bottom-l.errorRect.Top), p.status, c.Danger, d.apiAuthDeleteConfirmHint(st.confirmDeleteRef))
	}
	aaFillRoundRect(dc, p, l.cancelRect, px(6), pal.Surface2)
	aaStrokeRoundRect(dc, p, l.cancelRect, px(6), pal.Border, 1)
	p.textCenter(dc, l.cancelRect, p.bodyStrong, pal.Text, "取消")
	label := "保存并绑定"
	if !isProtectedAuthStyle(effectiveAuthDraftStyle(a)) {
		label = "保存"
	}
	aaFillRoundRect(dc, p, l.saveRect, px(6), c.Primary)
	p.textCenter(dc, l.saveRect, p.bodyStrong, c.PrimaryText, label)
}

// apiAuthModalClick 处理 ModalDialogFrame 内所有自绘点击区。
func (d *nativeWindow) apiAuthModalClick(x, y int32) bool {
	st := d.modal.apiAuth
	if st == nil {
		return false
	}
	// 分段直选：切换草稿方式并重建对应原生 EDIT。
	if st.segRects == nil {
		if rs := d.modal.connSegRects["apiAuthStyle"]; len(rs) > 0 {
			st.segRects = rs
		}
	}
	deleteHit := -1
	for i, rr := range st.deleteRects {
		if inside(rr, x, y) && i < len(st.deleteRefs) {
			deleteHit = i
			break
		}
	}
	// 点击任何非「确认删除」热区，都取消待确认态。
	if deleteHit < 0 && st.confirmDeleteRef != "" {
		st.confirmDeleteRef = ""
		d.invalidateAPIAuthModal()
	}
	for i, rr := range st.segRects {
		if inside(rr, x, y) && i < len(apiAuthStyleOrder) {
			d.apiAuthSetDraftStyle(apiAuthStyleOrder[i])
			return true
		}
	}
	if inside(st.eyeRect, x, y) {
		st.pwVisible = !st.pwVisible
		if st.secretEdit != 0 {
			setEditPasswordVisible(st.secretEdit, st.pwVisible)
		}
		d.invalidateAPIAuthModal()
		return true
	}
	if inside(st.saveRect, x, y) {
		d.apiAuthSyncDraftFromEdits()
		d.commitAuthDraft()
		return true
	}
	if inside(st.cancelRect, x, y) {
		d.cancelAuthModal()
		return true
	}
	if deleteHit >= 0 {
		ref := st.deleteRefs[deleteHit]
		if st.confirmDeleteRef == ref {
			st.confirmDeleteRef = ""
			d.apiAuthDeleteRef(ref)
		} else {
			st.confirmDeleteRef = ref
			d.invalidateAPIAuthModal()
		}
		return true
	}
	for i, rr := range st.pickRects {
		if inside(rr, x, y) && i < len(st.pickRefs) {
			d.apiAuthPickRef(st.pickRefs[i])
			return true
		}
	}
	return false
}
