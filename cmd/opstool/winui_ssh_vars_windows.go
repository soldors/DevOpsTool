package main

// SSH 片段变量填写弹窗（modalSSHSnippetVars）的 WinUI 视图。
// 变量解析、去重、顺序与展开仍由 ssh_snippet_template_windows.go 的共用实现完成；
// 本视图只保存独立草稿、稳定控件状态并在关闭后按原目标及会话代次重新校验。

import (
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	sshSnippetVarsExecute host.CommandID = iota + 1
	sshSnippetVarsFill
	sshSnippetVarsCancel
)

// sshSnippetVarsState 是变量填写弹窗打开期间的会话与视图状态。
type sshSnippetVarsState struct {
	d         *nativeWindow
	target    sshTargetPin
	snippet   sshSnippet
	sessionID int
	vars      []sshSnippetVar
	edits     []host.Edit

	subtitle    string
	scroll      modalScroll
	body        gfx.Rect
	editRects   []gfx.Rect
	previewRect gfx.Rect
	altRect     gfx.Rect
	noRect      gfx.Rect
	okRect      gfx.Rect
	focusIdx    int
	acting      bool
}

func sshSnippetVarsModalHeightDip(n int) int32 {
	return max(int32(300), 96+int32(n)*54+150)
}

// sshSnippetVarsModalHeight 计算变量填写弹窗高度（物理像素，兼容旧调用）。
func (d *nativeWindow) sshSnippetVarsModalHeight(n int) int32 {
	return d.px(sshSnippetVarsModalHeightDip(n))
}

func (st *sshSnippetVarsState) values() map[string]string {
	values := make(map[string]string, len(st.vars))
	for i, v := range st.vars {
		if i < len(st.edits) {
			values[v.Name] = st.edits[i].Value
		} else {
			values[v.Name] = v.Default
		}
	}
	return values
}

func (st *sshSnippetVarsState) expanded() string {
	if st == nil {
		return ""
	}
	return sshSnippetExpandTemplate(st.snippet.Command, st.values())
}

func (st *sshSnippetVarsState) editID(i int) host.WidgetID {
	return host.WidgetID(1000 + uint64(i))
}

// ensureFocusVisible keeps the focused input on screen when a long form is
// scrolled with the wheel. If the old input leaves the viewport, focus moves
// to the nearest visible input so keystrokes never land on a hidden control.
func (st *sshSnippetVarsState) ensureFocusVisible() {
	if len(st.edits) == 0 || st.focusIdx < 0 || st.focusIdx >= len(st.edits) || st.scroll.visible <= 0 {
		return
	}
	first, last := st.scroll.scroll, st.scroll.scroll+st.scroll.visible-1
	if st.focusIdx >= first && st.focusIdx <= last {
		return
	}
	target := first
	if st.focusIdx > last {
		target = last
	}
	target = max(0, min(len(st.edits)-1, target))
	st.focusIdx = target
	st.edits[target].RequestFocus()
}

func (st *sshSnippetVarsState) Wheel(p gfx.Point, delta int) {
	st.scroll.Wheel(p, delta)
	st.ensureFocusVisible()
}

func (st *sshSnippetVarsState) Drag(id host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if !st.scroll.Drag(id, cmd, p, start) {
		return false
	}
	st.ensureFocusVisible()
	return true
}

// Draw renders the fixed subtitle and footer, a clipped scrolling form and a
// live preview. Control IDs depend only on variable order, not scroll offset.
func (st *sshSnippetVarsState) Draw(f *host.Frame) {
	if st == nil {
		return
	}
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.CardSurface)
	left, right := b.Left+px(24), b.Right-px(24)
	f.Text(gfx.Rect{Left: left, Top: b.Top + px(8), Right: right, Bottom: b.Top + px(30)},
		gfx.FontSub, c.Muted, st.subtitle, gfx.AlignLeft)

	btnH := px(34)
	btnY := b.Bottom - px(52)
	footerTop := max(b.Top, btnY-px(12))
	st.body = gfx.Rect{Left: b.Left, Top: b.Top + px(34), Right: b.Right, Bottom: footerTop}
	if st.body.Bottom < st.body.Top {
		st.body.Bottom = st.body.Top
	}
	lineH := px(54)
	total := len(st.vars) + 2
	st.scroll.layout(f, st.body, total, lineH)

	editRects := st.editRects
	if len(editRects) != len(st.vars) {
		editRects = make([]gfx.Rect, len(st.vars))
		st.editRects = editRects
	}
	focused := f.FocusedEditID()
	fi := -1
	for i := range st.edits {
		if focused == st.editID(i) {
			fi = i
			break
		}
	}
	firstLine, lastLine := st.scroll.scroll, st.scroll.scroll+st.scroll.visible-1
	if fi >= firstLine && fi <= lastLine {
		st.focusIdx = fi
	} else if st.focusIdx < firstLine || st.focusIdx > lastLine {
		// Keep the target selected by ensureFocusVisible until the newly focused
		// native edit reports back on the following frame.
		st.focusIdx = -1
	}

	f.WithClip(st.body, func() {
		first, end := st.scroll.scroll, st.scroll.scroll+st.scroll.visible
		for i := first; i < end && i < len(st.vars); i++ {
			if i < 0 || i >= len(st.vars) {
				continue
			}
			top := st.body.Top + int32(i-st.scroll.scroll)*lineH + px(4)
			row := gfx.Rect{Left: left, Top: top, Right: right, Bottom: top + lineH}
			editRects[i] = gfx.Rect{Left: row.Left, Top: top + px(22), Right: row.Right, Bottom: top + px(52)}
			f.Text(gfx.Rect{Left: row.Left, Top: top, Right: row.Right, Bottom: top + px(18)},
				gfx.FontSub, c.Muted, st.vars[i].Name, gfx.AlignLeft)
			_, _ = widget.TextField(f, st.editID(i), &st.edits[i], editRects[i])
		}
		previewTop := st.body.Top + int32(len(st.vars)-st.scroll.scroll)*lineH + px(8)
		previewBottom := st.body.Bottom - px(8)
		if previewBottom < previewTop+px(52) {
			previewBottom = previewTop + px(52)
		}
		preview := gfx.Rect{Left: left, Top: previewTop, Right: right, Bottom: previewBottom}
		st.previewRect = preview
		if preview.Bottom > st.body.Top && preview.Top < st.body.Bottom {
			widget.Panel(f, preview, px(7), c.Border, c.Panel)
			f.Text(gfx.Rect{Left: preview.Left + px(10), Top: preview.Top + px(6), Right: preview.Right - px(10), Bottom: preview.Top + px(24)},
				gfx.FontSub, c.Muted, "命令预览", gfx.AlignLeft)
			textRect := gfx.Rect{Left: preview.Left + px(10), Top: preview.Top + px(26), Right: preview.Right - px(10), Bottom: preview.Bottom - px(6)}
			if textRect.Bottom > textRect.Top {
				f.TextWrapped(textRect, gfx.FontMono, c.Text, st.expanded())
			}
		}
	})

	f.Fill(gfx.Rect{Left: b.Left, Top: footerTop, Right: b.Right, Bottom: b.Bottom}, c.CardSurface)
	f.Fill(gfx.Rect{Left: left, Top: footerTop, Right: right, Bottom: footerTop + 1}, c.Border)

	room := max(int32(0), right-left)
	execW, cancelW, fillW := px(110), px(84), px(120)
	gap := px(8)
	if needed := execW + cancelW + fillW + 2*gap; needed > room {
		scaleW := func(w int32) int32 { return max(px(44), room*w/needed) }
		execW, cancelW, fillW = scaleW(execW), scaleW(cancelW), scaleW(fillW)
		if sum := execW + cancelW + fillW + 2*gap; sum > room && room > 2*gap {
			execW = max(px(32), room-2*gap-cancelW-fillW)
		}
	}
	st.okRect = gfx.Rect{Left: right - execW, Top: btnY, Right: right, Bottom: btnY + btnH}
	st.noRect = gfx.Rect{Left: st.okRect.Left - gap - cancelW, Top: btnY, Right: st.okRect.Left - gap, Bottom: btnY + btnH}
	st.altRect = gfx.Rect{Left: left, Top: btnY, Right: left + fillW, Bottom: btnY + btnH}
	dialogButton(f, sshSnippetVarsFill, st.altRect, "填充到终端", 0)
	dialogButton(f, sshSnippetVarsCancel, st.noRect, "取消", 0)
	dialogButton(f, sshSnippetVarsExecute, st.okRect, "直接执行", widget.Primary)
}

func (st *sshSnippetVarsState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if st == nil || st.d == nil || st.d.modal.snippetVars != st {
		return
	}
	switch cmd {
	case sshSnippetVarsFill:
		st.action(false)
	case sshSnippetVarsExecute:
		st.action(true)
	case sshSnippetVarsCancel:
		st.d.closeModal()
	}
}

// action captures values before closing, then resolves the original target
// against its pinned session generation. It runs at most once even if a
// duplicate message arrives while teardown is in progress.
func (st *sshSnippetVarsState) action(execute bool) {
	if st == nil || st.acting {
		return
	}
	st.acting = true
	d := st.d
	expanded := st.expanded()
	target, sessionID := st.target, st.sessionID
	d.closeModal()
	sess := target.resolve(d)
	if sessionID != 0 && (sess == nil || sess.id != sessionID) {
		d.setToast("原目标已断开或重连，未发送")
		return
	}
	d.sshSnippetSend(sess, expanded, execute)
}

// sshSnippetVarsValues 读取弹窗中各变量的当前值。
func (d *nativeWindow) sshSnippetVarsValues() map[string]string {
	if d == nil || d.modal.snippetVars == nil {
		return map[string]string{}
	}
	return d.modal.snippetVars.values()
}

// sshSnippetVarsExpanded 返回按当前输入实时展开的命令。
func (d *nativeWindow) sshSnippetVarsExpanded() string {
	if d == nil || d.modal.snippetVars == nil {
		return ""
	}
	return d.modal.snippetVars.expanded()
}

// sshSnippetVarsAction 以当前输入展开并填充/执行命令。
func (d *nativeWindow) sshSnippetVarsAction(execute bool) {
	if d == nil || d.modal.snippetVars == nil {
		return
	}
	d.modal.snippetVars.action(execute)
}

func (d *nativeWindow) openSSHSnippetVarsModal(snippet sshSnippet, sess *sshSession) {
	vars := sshSnippetParseTemplate(snippet.Command)
	if len(vars) == 0 {
		return
	}
	sessionID := 0
	if sess != nil {
		sessionID = sess.id
	}
	subtitle := snippet.Name
	if sess != nil {
		if h := d.sshHostByID(sess.hostID); h != nil {
			subtitle += " · " + h.name + " · " + sshDisplayAddress(*h) + " · " + h.env.riskLabel()
		}
	}
	if strings.TrimSpace(snippet.Group) != "" {
		subtitle += " · " + snippet.Group
	}
	st := &sshSnippetVarsState{
		d: d, target: pinSSH(sess), snippet: snippet, sessionID: sessionID, vars: vars,
		subtitle: subtitle, edits: make([]host.Edit, len(vars)), editRects: make([]gfx.Rect, len(vars)),
	}
	for i := range vars {
		st.edits[i].Value = vars[i].Default
		st.edits[i].Submit = sshSnippetVarsFill // Enter performs the safe fill action.
	}
	if len(st.edits) > 0 {
		st.focusIdx = 0
		st.edits[0].RequestFocus()
	}
	if !d.openWinUIModal(modalSSHSnippetVars, "填写命令片段变量", 580, sshSnippetVarsModalHeightDip(len(vars)), st, func() {
		if st.sessionID != 0 {
			if s := d.sshSessionByID(st.sessionID); s != nil && s.status == sshConnected {
				d.sshTermFocusViewport(s)
			}
		}
	}) {
		return
	}
	d.modal.snippetVars = st
}
