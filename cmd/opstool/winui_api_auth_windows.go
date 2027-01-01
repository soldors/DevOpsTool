package main

// winui_api_auth_windows.go：API 认证设置弹窗（modalAPIAuth）的 WinUI 视图。
// 布局与消息的唯一来源；认证方式联动、短名称规范化、草稿回滚、保存绑定与
// 带引用计数的两步删除仍由 api_auth_windows.go 的共用业务实现完成。
// 秘密值输入保持遮蔽（host.Edit.Password），明文仅存在于控件 Value 内，
// 不进入日志、快照或无障碍名称。

import (
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"

	"opstool/internal/core"
)

const (
	apiAuthSaveCmd host.CommandID = iota + 1
	apiAuthCancelCmd
	apiAuthEyeCmd
	apiAuthClearConfirmCmd
	apiAuthStyleCmdBase // +0..len(apiAuthStyleOrder)-1 直选认证方式
)

const (
	apiAuthPickCmdBase   host.CommandID = 100
	apiAuthDeleteCmdBase host.CommandID = 200
	apiAuthRefRowMax     int            = 4
)

// apiAuthModalState 是认证弹窗打开期间的视图状态。草稿仍存于
// app.api.authDraft*，控件文本每帧单向镜像回草稿（与网络设置视图一致）。
type apiAuthModalState struct {
	d   *nativeWindow
	win *host.Window

	ref    host.Edit
	user   host.Edit
	secret host.Edit

	viewID                  uint64
	requestID, collectionID string
	pwVisible               bool
	confirmDeleteRef        string

	// 布局结果（物理像素，Draw 每帧刷新；命中与测试共用）。
	seg, hint, body                  gfx.Rect
	refShell, userShell, secretShell gfx.Rect
	eye                              gfx.Rect
	emptyCard                        gfx.Rect
	listTitle, listArea              gfx.Rect
	errRect, cancelRect, saveRect    gfx.Rect
	pickRects                        []gfx.Rect
	pickRefs                         []string
	deleteRects                      []gfx.Rect
	deleteRefs                       []string
}

// configureEdits 依据打开时的草稿初始化三个输入框。
func (st *apiAuthModalState) currentTarget() bool {
	if st == nil || st.d == nil || st.d.app == nil {
		return false
	}
	a := &st.d.app.api
	return a.viewID == st.viewID && a.activeRequestID() == st.requestID && a.activeCollectionID() == st.collectionID
}

func (st *apiAuthModalState) configureEdits() {
	a := &st.d.app.api
	st.ref = host.Edit{
		Value:       a.authDraftRef,
		Placeholder: "输入名称（如 his-gateway），自动保存为 cred://api/…",
		Submit:      apiAuthSaveCmd,
	}
	st.user = host.Edit{Value: a.authDraftUser, Placeholder: "Basic 用户名", Submit: apiAuthSaveCmd}
	st.secret = host.Edit{
		Value:       a.authDraftKey,
		Placeholder: st.d.apiAuthSecretCue(effectiveAuthDraftStyle(a)),
		Password:    true,
		Submit:      apiAuthSaveCmd,
	}
}

func (st *apiAuthModalState) refresh() {
	if st != nil && st.win != nil {
		st.win.Invalidate()
	}
}

// syncDraftFromEdits 把控件文本镜像回草稿（Draw 每帧与提交前调用）。
func (st *apiAuthModalState) syncDraftFromEdits() {
	a := &st.d.app.api
	a.authDraftRef = st.ref.Value
	a.authDraftUser = st.user.Value
	a.authDraftKey = st.secret.Value
}

// syncEditsFromDraft 把草稿回填到控件（删除凭据等外部草稿变更后）。
func (st *apiAuthModalState) syncEditsFromDraft() {
	a := &st.d.app.api
	st.ref.Value = a.authDraftRef
	st.user.Value = a.authDraftUser
	st.secret.Value = a.authDraftKey
}

// apiAuthSyncDraftFromEdits 兼容旧调用点：提交前强制吸取控件真值。
func (d *nativeWindow) apiAuthSyncDraftFromEdits() {
	if st := d.modal.apiAuth; st != nil {
		st.syncDraftFromEdits()
	}
}

func (d *nativeWindow) invalidateAPIAuthModal() {
	if st := d.modal.apiAuth; st != nil {
		st.refresh()
	} else if d.modal.winuiWin != nil {
		d.modal.winuiWin.Invalidate()
	}
}

// apiAuthLayout 是认证弹窗的几何真源（96 DPI 逻辑值 × px）。
type apiAuthLayout struct {
	seg, hint, body                  gfx.Rect
	refShell, userShell, secretShell gfx.Rect
	eye                              gfx.Rect
	emptyCard                        gfx.Rect
	listTitle, listArea              gfx.Rect
	footerTop                        int32
	errRect, cancelRect, saveRect    gfx.Rect
}

// apiAuthLayoutFor 计算弹窗布局；空态（无认证）只包含分段/说明/页脚卡片。
func apiAuthLayoutFor(b gfx.Rect, px func(int32) int32, style string) apiAuthLayout {
	w := b.Right - b.Left
	var l apiAuthLayout
	l.seg = dialogBox(b.Left+px(apiAuthPadX), b.Top+px(70), w-px(2*apiAuthPadX), px(32))
	l.hint = dialogBox(b.Left+px(apiAuthPadX), b.Top+px(108), w-px(2*apiAuthPadX), px(32))
	l.footerTop = b.Bottom - px(apiAuthFooterH)
	l.errRect = dialogBox(b.Left+px(apiAuthPadX), l.footerTop+px(4), w-px(2*apiAuthPadX), px(26))
	l.saveRect = dialogBox(b.Right-px(apiAuthPadX)-px(104), l.footerTop+px(34), px(104), px(30))
	l.cancelRect = dialogBox(l.saveRect.Left-px(8)-px(76), l.footerTop+px(34), px(76), px(30))
	bodyTop := b.Top + px(146)
	l.body = dialogBox(b.Left+px(apiAuthPadX), bodyTop, w-px(2*apiAuthPadX), max(0, l.footerTop-px(6)-bodyTop))
	if !isProtectedAuthStyle(style) {
		l.emptyCard = dialogBox(b.Left+px(apiAuthPadX), b.Top+px(154), w-px(2*apiAuthPadX), px(132))
		return l
	}
	labelW := px(apiAuthLabelCol)
	fieldW := max(0, w-px(2*apiAuthPadX)-labelW)
	y := bodyTop
	l.refShell = dialogBox(b.Left+px(apiAuthPadX)+labelW, y, fieldW, px(apiAuthFieldH))
	y += px(apiAuthFieldH + apiAuthFieldGap)
	if style == "basic" {
		l.userShell = dialogBox(b.Left+px(apiAuthPadX)+labelW, y, fieldW, px(apiAuthFieldH))
		y += px(apiAuthFieldH + apiAuthFieldGap)
	}
	l.secretShell = dialogBox(b.Left+px(apiAuthPadX)+labelW, y, fieldW, px(apiAuthFieldH))
	l.eye = dialogBox(l.secretShell.Right-px(32), l.secretShell.Top+px(2), px(28), px(apiAuthFieldH-4))
	y += px(apiAuthFieldH + apiAuthFieldGap)
	l.listTitle = dialogBox(b.Left+px(apiAuthPadX), y, w-px(2*apiAuthPadX), px(18))
	listTop := l.listTitle.Top + px(22)
	l.listArea = dialogBox(b.Left+px(apiAuthPadX), listTop, w-px(2*apiAuthPadX), max(0, l.footerTop-px(6)-listTop))
	return l
}

// drawAPIAuthEye 用 SDF 原语绘制显隐眼睛（不承载文字，不泄露内容）。
func drawAPIAuthEye(f *host.Frame, r gfx.Rect, visible, hover bool) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c := f.Theme
	ink := c.Muted
	if hover || visible {
		ink = c.Text
	}
	cx := (r.Left + r.Right) / 2
	cy := (r.Top + r.Bottom) / 2
	f.Raster.Circle(f.DC, gfx.Point{X: cx, Y: cy}, f.Px(8), ink, float32(f.Px(1)))
	if visible {
		f.Raster.Circle(f.DC, gfx.Point{X: cx, Y: cy}, max(1, f.Px(2)), ink, 0)
	} else {
		f.Raster.Line(f.DC, gfx.Point{X: cx - f.Px(8), Y: cy + f.Px(5)}, gfx.Point{X: cx + f.Px(8), Y: cy - f.Px(5)}, ink, 1.2)
	}
}

// Draw 渲染认证弹窗：头部、分段直选、凭据字段、引用列表与固定页脚。
func (st *apiAuthModalState) Draw(f *host.Frame) {
	if st == nil || st.d == nil {
		return
	}
	b, px, c := f.Bounds, f.Px, f.Theme
	a := &st.d.app.api
	if !st.currentTarget() {
		f.Fill(b, c.CardSurface)
		f.Text(b, gfx.FontBody, c.Danger, "当前请求已变更，请关闭后重新打开认证设置", gfx.AlignCenter)
		return
	}
	st.syncDraftFromEdits()
	style := effectiveAuthDraftStyle(a)
	l := apiAuthLayoutFor(b, px, style)
	st.seg, st.hint, st.body = l.seg, l.hint, l.body
	st.refShell, st.userShell, st.secretShell = l.refShell, l.userShell, l.secretShell
	st.eye, st.emptyCard = l.eye, l.emptyCard
	st.listTitle, st.listArea = l.listTitle, l.listArea
	st.errRect, st.cancelRect, st.saveRect = l.errRect, l.cancelRect, l.saveRect
	st.pickRects = st.pickRects[:0]
	st.pickRefs = st.pickRefs[:0]
	st.deleteRects = st.deleteRects[:0]
	st.deleteRefs = st.deleteRefs[:0]

	f.Fill(b, c.CardSurface)

	// Header 60：品牌徽标 + 标题 + 草稿状态胶囊。
	badge := dialogBox(b.Left+px(24), b.Top+px(18), px(24), px(24))
	widget.Panel(f, badge, px(6), c.Border, c.AccentSoft)
	f.Text(badge, gfx.FontSub, c.AccentText, "API", gfx.AlignCenter)
	f.Text(dialogBox(badge.Right+px(10), b.Top+px(15), max(1, b.Right-badge.Right-px(150)), px(30)),
		gfx.FontBodyBold, c.Text, "认证设置", gfx.AlignLeft)
	dk := authDraftStateKind(a)
	dl := authDraftStateLabel(dk)
	pillBG, pillFG := c.Raised, c.Muted
	switch dk {
	case "referenced":
		pillBG, pillFG = c.SuccessBg, c.Success
	case "new":
		pillBG, pillFG = c.AccentSoft, c.Accent
	case "invalid":
		pillBG, pillFG = c.DangerBg, c.Danger
	}
	pillW := px(20)
	if n, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, dl); n > 0 {
		pillW += n
	} else {
		pillW += px(72)
	}
	pill := dialogBox(b.Right-px(48)-pillW, b.Top+px(18), pillW, px(24))
	widget.Panel(f, pill, px(12), pillBG, pillBG)
	f.Text(pill, gfx.FontSub, pillFG, dl, gfx.AlignCenter)
	f.Fill(dialogBox(b.Left+px(apiAuthPadX), b.Top+px(59), max(0, b.Right-b.Left-px(2*apiAuthPadX)), 1), c.SoftBorder)

	// 四段滑块直选认证方式。
	widget.ButtonGroup(f, host.HashID(f.ID(30), 1), l.seg, []widget.Tab{
		{Command: apiAuthStyleCmdBase, Label: apiAuthStyleLabels[0]},
		{Command: apiAuthStyleCmdBase + 1, Label: apiAuthStyleLabels[1]},
		{Command: apiAuthStyleCmdBase + 2, Label: apiAuthStyleLabels[2]},
		{Command: apiAuthStyleCmdBase + 3, Label: apiAuthStyleLabels[3]},
	}, apiAuthStyleCmdBase+host.CommandID(apiAuthStyleIndex(style)))

	// 自动注入说明条。
	widget.Panel(f, l.hint, px(6), c.Border, c.Panel)
	f.Text(dialogBox(l.hint.Left+px(10), l.hint.Top, max(1, l.hint.Right-l.hint.Left-px(20)), l.hint.Bottom-l.hint.Top),
		gfx.FontSub, c.Muted, apiAuthStyleHint(style), gfx.AlignLeft)

	// 认证方式外的整块命中：取消待确认删除态（先注册，具体控件后注册覆盖）。
	f.Hit(f.ID(90), apiAuthClearConfirmCmd, l.body)

	if !isProtectedAuthStyle(style) {
		widget.Panel(f, l.emptyCard, px(8), c.Border, c.Panel)
		f.Text(dialogBox(l.emptyCard.Left, l.emptyCard.Top+px(28), max(1, l.emptyCard.Right-l.emptyCard.Left), px(24)),
			gfx.FontBodyBold, c.Muted, "认证凭据加密保存在本机，跨请求可复用", gfx.AlignCenter)
		f.Text(dialogBox(l.emptyCard.Left, l.emptyCard.Top+px(58), max(1, l.emptyCard.Right-l.emptyCard.Left), px(22)),
			gfx.FontSub, c.Subtle, "如需启用，请点击上方认证方式切换", gfx.AlignCenter)
		st.drawFooter(f, l)
		return
	}

	// 凭据引用 / Basic 用户名 / 秘密值（遮蔽）。
	labelW := px(apiAuthLabelCol)
	f.Text(dialogBox(b.Left+px(apiAuthPadX), l.refShell.Top, labelW-px(12), l.refShell.Bottom-l.refShell.Top),
		gfx.FontSub, c.Muted, "凭据引用", gfx.AlignLeft)
	if _, err := widget.TextField(f, f.ID(41), &st.ref, l.refShell); err != nil {
		st.drawFooter(f, l)
		return
	}
	if style == "basic" {
		f.Text(dialogBox(b.Left+px(apiAuthPadX), l.userShell.Top, labelW-px(12), l.userShell.Bottom-l.userShell.Top),
			gfx.FontSub, c.Muted, "Basic 用户名", gfx.AlignLeft)
		_, _ = widget.TextField(f, f.ID(42), &st.user, l.userShell)
	}
	f.Text(dialogBox(b.Left+px(apiAuthPadX), l.secretShell.Top, labelW-px(12), l.secretShell.Bottom-l.secretShell.Top),
		gfx.FontSub, c.Muted, "秘密值", gfx.AlignLeft)
	secretShell := l.secretShell
	secretShell.Right = max(secretShell.Left, secretShell.Right-px(30))
	_, _ = widget.TextField(f, f.ID(43), &st.secret, secretShell)
	eyeState := f.Hit(f.ID(44), apiAuthEyeCmd, l.eye)
	f.Cursor(l.eye, host.CursorHand)
	drawAPIAuthEye(f, l.eye, st.pwVisible, eyeState.Hovered)

	// 已有 API 凭据列表：按当前认证种类过滤，最多可见 4 条。
	f.Text(l.listTitle, gfx.FontSub, c.Subtle, "已有 API 凭据", gfx.AlignLeft)
	draftNorm, _ := normalizeAPIAuthRef(a.authDraftRef)
	kind := string(authKindForStyle(style))
	y := l.listArea.Top
	shown := 0
	for _, rr := range a.authRefs {
		if rr.kind != kind || y+px(apiAuthListRowH) > l.listArea.Bottom {
			continue
		}
		row := dialogBox(l.listArea.Left, y, max(0, l.listArea.Right-l.listArea.Left), px(apiAuthListRowH))
		delOK := st.d.apiAuthHasDeleter()
		delW := int32(0)
		confirming := delOK && st.confirmDeleteRef == rr.ref
		dr := gfx.Rect{}
		if delOK {
			delW = px(22)
			if confirming {
				delW = px(56)
			}
		}
		ink := c.Muted
		if rr.ref == draftNorm {
			widget.Panel(f, row, px(4), c.Accent, c.AccentSoft)
			ink = c.Accent
		}
		f.Text(dialogBox(row.Left+px(6), row.Top, max(1, row.Right-row.Left-px(76)-delW), px(apiAuthListRowH)),
			gfx.FontSub, ink, truncateStr(rr.ref, 36), gfx.AlignLeft)
		f.Text(dialogBox(row.Left, row.Top, max(1, row.Right-row.Left-px(8)-delW), px(apiAuthListRowH)),
			gfx.FontSub, c.Subtle, rr.updatedAt, gfx.AlignRight)
		if delOK {
			if confirming {
				dr = dialogBox(row.Right-px(60), row.Top+px(2), px(56), px(apiAuthListRowH-4))
				widget.Panel(f, dr, px(4), c.Danger, c.DangerBg)
				f.Text(dr, gfx.FontSub, c.Danger, "确认删除", gfx.AlignCenter)
			} else {
				dr = dialogBox(row.Right-px(24), row.Top+px(3), px(20), px(18))
			}
			f.Cursor(dr, host.CursorHand)
			f.Hit(f.ID(uint64(700+len(st.deleteRefs))), apiAuthDeleteCmdBase+host.CommandID(len(st.deleteRefs)), dr)
			st.deleteRects = append(st.deleteRects, dr)
			st.deleteRefs = append(st.deleteRefs, rr.ref)
		}
		pick := row
		if delOK {
			pick.Right = max(pick.Left, dr.Left)
		}
		f.Hit(f.ID(uint64(600+len(st.pickRefs))), apiAuthPickCmdBase+host.CommandID(len(st.pickRefs)), pick)
		st.pickRects = append(st.pickRects, pick)
		st.pickRefs = append(st.pickRefs, rr.ref)
		y += px(apiAuthListRowH)
		shown++
		if shown >= apiAuthRefRowMax {
			break
		}
	}
	if shown == 0 {
		f.Text(dialogBox(l.listArea.Left, l.listArea.Top+px(2), max(1, l.listArea.Right-l.listArea.Left), px(22)),
			gfx.FontSub, c.Subtle, "暂无已存 API 凭据，可直接输入名称与秘密新建", gfx.AlignLeft)
	}
	st.drawFooter(f, l)
}

func (st *apiAuthModalState) drawFooter(f *host.Frame, l apiAuthLayout) {
	b, px, c := f.Bounds, f.Px, f.Theme
	a := &st.d.app.api
	f.Fill(dialogBox(b.Left+px(apiAuthPadX), l.footerTop, max(0, b.Right-b.Left-px(2*apiAuthPadX)), 1), c.SoftBorder)
	msg := a.authErr
	if msg == "" && st.confirmDeleteRef != "" {
		msg = st.d.apiAuthDeleteConfirmHint(st.confirmDeleteRef)
	}
	if msg != "" {
		widget.Panel(f, l.errRect, px(6), c.Danger, c.DangerBg)
		f.Text(dialogBox(l.errRect.Left+px(10), l.errRect.Top, max(1, l.errRect.Right-l.errRect.Left-px(20)), l.errRect.Bottom-l.errRect.Top),
			gfx.FontSub, c.Danger, msg, gfx.AlignLeft)
	}
	dialogButton(f, apiAuthCancelCmd, l.cancelRect, "取消", 0)
	label := "保存并绑定"
	if !isProtectedAuthStyle(effectiveAuthDraftStyle(a)) {
		label = "保存"
	}
	dialogButton(f, apiAuthSaveCmd, l.saveRect, label, widget.Primary)
}

// Activate 分派按钮、分段直选、显隐眼睛、引用选择与两步删除命令。
func (st *apiAuthModalState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d := st.d
	if d == nil || d.modal.apiAuth != st {
		return
	}
	if !st.currentTarget() {
		d.cancelAuthModal()
		return
	}
	switch {
	case cmd == apiAuthSaveCmd:
		d.commitAuthDraft()
	case cmd == apiAuthCancelCmd:
		d.cancelAuthModal()
	case cmd == apiAuthEyeCmd:
		st.pwVisible = !st.pwVisible
		st.secret.Password = !st.pwVisible
		st.refresh()
	case cmd == apiAuthClearConfirmCmd:
		if st.confirmDeleteRef != "" {
			st.confirmDeleteRef = ""
			st.refresh()
		}
	case cmd >= apiAuthStyleCmdBase && cmd < apiAuthStyleCmdBase+host.CommandID(len(apiAuthStyleOrder)):
		d.apiAuthSetDraftStyle(apiAuthStyleOrder[cmd-apiAuthStyleCmdBase])
	case cmd >= apiAuthPickCmdBase && cmd-apiAuthPickCmdBase < host.CommandID(len(st.pickRefs)):
		d.apiAuthPickRef(st.pickRefs[cmd-apiAuthPickCmdBase])
	case cmd >= apiAuthDeleteCmdBase && cmd-apiAuthDeleteCmdBase < host.CommandID(len(st.deleteRefs)):
		ref := st.deleteRefs[cmd-apiAuthDeleteCmdBase]
		if st.confirmDeleteRef == ref {
			st.confirmDeleteRef = ""
			d.apiAuthDeleteRef(ref)
		} else {
			st.confirmDeleteRef = ref
			st.refresh()
		}
	}
}

// apiAuthSetDraftStyle 直选分段控制器的一项；旧 cycleAPIAuth 通道仍保留。
func (d *nativeWindow) apiAuthSetDraftStyle(style string) {
	if apiAuthStyleIndex(style) == 0 && style != "none" {
		return
	}
	a := &d.app.api
	if st := d.modal.apiAuth; st != nil {
		st.confirmDeleteRef = ""
		st.syncDraftFromEdits()
	}
	a.authDraftStyle = style
	a.authField = 0
	a.authDraftKey = ""
	a.authDraftUser = ""
	a.authErr = ""
	d.refreshAuthRefs()
	if st := d.modal.apiAuth; st != nil {
		st.pwVisible = false
		st.secret.Password = true
		st.secret.Value = ""
		st.user.Value = ""
		st.secret.Placeholder = d.apiAuthSecretCue(style)
		st.ref.RequestFocus()
		st.refresh()
	}
	d.invalidate()
}

func (d *nativeWindow) apiAuthPickRef(ref string) {
	a := &d.app.api
	if st := d.modal.apiAuth; st != nil {
		st.confirmDeleteRef = ""
		a.authDraftRef = ref
		a.authDraftKey = ""
		a.authDraftUser = ""
		a.authErr = ""
		a.authField = 0
		st.ref.Value = ref
		st.secret.Value = ""
		st.user.Value = ""
		st.refresh()
		return
	}
	a.authDraftRef = ref
	a.authDraftKey = ""
	a.authDraftUser = ""
	a.authErr = ""
	a.authField = 0
	d.invalidate()
}

// apiAuthDeleteRef 可选增强：只有 provider 实现 Delete 时提供右侧删除入口。
func (d *nativeWindow) apiAuthDeleteRef(ref string) {
	if st := d.modal.apiAuth; st != nil && !st.currentTarget() {
		return
	}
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
		d.invalidateAPIAuthModal()
		return
	}
	if a.credRef == ref {
		a.credRef = ""
	}
	if strings.TrimSpace(a.authDraftRef) == ref {
		a.authDraftRef = ""
	}
	d.refreshAuthRefs()
	if st := d.modal.apiAuth; st != nil {
		st.confirmDeleteRef = ""
		st.syncEditsFromDraft()
	}
	d.setToast("已删除 API 凭据")
	d.invalidateAPIAuthModal()
	d.invalidate()
}

// openAuthModal 打开认证设置弹窗，预填当前引用与认证方式。
// 关闭统一走 openWinUIModal 的销毁回调：回滚未提交草稿（与旧 closeModal
// 的 modalAPIAuth 清理一致；applyAuthBinding 已先置 authModal=false）。
func (d *nativeWindow) openAuthModal() {
	if d.modal.kind == modalAPIAuth && d.modal.open {
		return
	}
	a := &d.app.api
	a.authModal = true
	a.authErr = ""
	a.authDraftRef = a.credRef
	a.authDraftStyle = a.authStyle
	a.authDraftUser = ""
	a.authDraftKey = ""
	a.authField = 0
	d.refreshAuthRefs()
	if d.hasModalOwner() && d.app != nil {
		st := &apiAuthModalState{d: d, viewID: a.viewID, requestID: a.activeRequestID(), collectionID: a.activeCollectionID()}
		st.configureEdits()
		st.ref.RequestFocus()
		if !d.openWinUIModal(modalAPIAuth, "认证设置", apiAuthModalWidth, apiAuthModalHeight, st, func() {
			st.secret.Value, st.user.Value = "", ""
			st.secret.Password = true
			st.pwVisible = false
			if d.app != nil && d.app.api.authModal {
				// cancelAuthModal 的同一语义：回滚草稿并置 authModal=false。
				d.apiAuthResetDraft()
			}
			st.d, st.win = nil, nil
		}) {
			d.apiAuthResetDraft()
			return
		}
		d.modal.apiAuth = st
		st.win = d.modal.winuiWin
		return
	}
	d.invalidate()
}
