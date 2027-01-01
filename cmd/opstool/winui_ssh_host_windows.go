package main

// winui_ssh_host_windows.go：「新建 / 编辑 SSH 主机」弹窗（modalSSHHost）的
// WinUI 视图。布局与消息的唯一来源；表单模型仍在 app.ssh.hostForm，校验、
// 凭据写入与落盘、回滚、异步测试连接的窗口/代次守卫沿用共用业务实现。
// 字段顺序沿用 sshHostModalRows 契约；隐藏（滚动出视口）的原生输入框由宿主
// park，不进入 Tab 焦点环。

import (
	"context"
	"strings"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

const (
	sshHostTestCmd host.CommandID = iota + 1
	sshHostCancelCmd
	sshHostSaveCmd
	sshHostAuthPwCmd
	sshHostAuthKeyCmd
	sshHostAuthAgentCmd
	sshHostJumpCmd
	sshHostBrowseKeyCmd
	sshHostLegacyCmd
	sshHostForwardCmd
	sshHostGroupPickCmd
	sshHostEyeCmd
	sshHostEnvCmdBase                               // +0..3 生产/测试/开发/自定义（编辑态）
	sshHostKeepaliveCmdBase = sshHostEnvCmdBase + 4 // +0..4 跟随全局/关闭/15s/30s/60s
)

const (
	sshHostGroupChoiceCmdBase host.CommandID = 100
	sshHostSectionTitlesH     int32          = 24
)

// sshHostUIState 是 SSH 主机弹窗打开期间的视图状态。
type sshHostUIState struct {
	d   *nativeWindow
	win *host.Window

	edits          map[string]*host.Edit
	original       sshHost
	testGeneration uint64
	cancelTest     context.CancelFunc

	pwVisible       bool
	groupPickerOpen bool

	scrollY   int32
	wheelStep int32
	lastDPI   int32

	// 布局结果（物理像素，Draw 每帧刷新；命中与测试共用）。
	width, height    int32
	body             gfx.Rect
	contentH         int32
	authSeg          gfx.Rect
	envSeg           gfx.Rect
	keepaliveSeg     gfx.Rect
	legacyRect       gfx.Rect
	forwardRect      gfx.Rect
	jumpRect         gfx.Rect
	eyeRect          gfx.Rect
	groupPickRect    gfx.Rect
	groupPanelRect   gfx.Rect
	groupChoiceRects []gfx.Rect
	groupChoiceNames []string
	footTest         gfx.Rect
	footCancel       gfx.Rect
	footSave         gfx.Rect
	feedbackRect     gfx.Rect
	browseKey        gfx.Rect
	editShells       map[string]gfx.Rect
	editRects        map[string]gfx.Rect
}

func (st *sshHostUIState) refresh() {
	if st != nil && st.win != nil {
		st.win.Invalidate()
	}
}

// configureEdits 依据当前表单初始化全部输入框（三种认证方式共用，值保留）。
func (st *sshHostUIState) configureEdits() {
	f := &st.d.app.ssh.hostForm
	cue := func(edit *host.Edit, text string) { edit.Placeholder = text }
	edit := func(value, cueText string, password bool) *host.Edit {
		e := &host.Edit{Value: value, Password: password, Submit: sshHostSaveCmd}
		cue(e, cueText)
		return e
	}
	st.edits = map[string]*host.Edit{
		"name":     edit(f.name, "例如：生产跳板机", false),
		"host":     edit(f.host, "主机地址或 IP", false),
		"port":     edit(f.port, "22", false),
		"user":     edit(f.user, "登录用户名", false),
		"password": edit(f.password, "密码", true),
		"keyPath":  edit(f.keyPath, "私钥路径，或 cred://ssh/名称", false),
		"keyPass":  edit(f.keyPass, "私钥口令（可选）", true),
		"group":    edit(f.group, "未分组（可输入新分组）", false),
	}
}

// commitEdits 把输入框文本写回表单模型（旧 sshHostCommitEdits 的语义）。
func (st *sshHostUIState) commitEdits() {
	f := &st.d.app.ssh.hostForm
	before := *f
	for key, e := range st.edits {
		sshHostSetFieldValue(f, key, e.Value)
	}
	if *f != before {
		st.stopTest()
		f.tested = ""
	}
}

func (st *sshHostUIState) stopTest() {
	st.testGeneration++
	if st.cancelTest != nil {
		st.cancelTest()
		st.cancelTest = nil
	}
}

func (st *sshHostUIState) targetUnchanged() bool {
	f := &st.d.app.ssh.hostForm
	if f.editingHostID == "" {
		return st.original.id == ""
	}
	h := st.d.sshHostByID(f.editingHostID)
	return h != nil && *h == st.original
}

func (st *sshHostUIState) finishTest(gen uint64, mode, jump string, legacy bool, msg string) {
	if st.d == nil || st.d.modal.sshHostUI != st || st.testGeneration != gen {
		return
	}
	st.commitEdits()
	f := &st.d.app.ssh.hostForm
	if st.testGeneration != gen || f.authMode != mode || f.jumpHostID != jump || f.legacyCrypto != legacy || !st.targetUnchanged() {
		return
	}
	st.stopTest()
	f.tested = msg
	st.refresh()
}

func (d *nativeWindow) sshHostCommitEdits() bool {
	ui := d.modal.sshHostUI
	if d.modal.kind != modalSSHHost || ui == nil {
		return false
	}
	ui.commitEdits()
	return true
}

func (d *nativeWindow) invalidateSSHHostModal() {
	if ui := d.modal.sshHostUI; ui != nil {
		ui.refresh()
	}
}

// sshHostModalHeightDip 返回弹窗高度（96 DPI 逻辑值；私钥态占两行保证恒定）。
func sshHostModalHeightDip() int32 {
	maxForm := sshHostForm{authMode: sshAuthKey}
	plan := sshHostPlan(&maxForm, func(n int32) int32 { return n })
	return sshHostHeader + plan.contentH + sshHostFooter
}

// sshHostGeometry 是一帧内的行几何上下文。
type sshHostGeometry struct {
	b      gfx.Rect
	px     func(int32) int32
	body   gfx.Rect
	fieldX int32
	fieldW int32
	order  []string
	rowTop func(string) int32
}

func (st *sshHostUIState) geometry(f *host.Frame, form *sshHostForm) sshHostGeometry {
	b, px := f.Bounds, f.Px
	plan := sshHostPlan(form, px)
	headerH := px(sshHostHeader)
	footerH := px(sshHostFooter)
	body := gfx.Rect{Left: b.Left, Top: b.Top + headerH, Right: b.Right, Bottom: max(b.Top+headerH, b.Bottom-footerH)}
	st.body = body
	st.contentH = plan.contentH
	maxScroll := max(0, plan.contentH-(body.Bottom-body.Top))
	st.scrollY = max(0, min(st.scrollY, maxScroll))
	contentTop := body.Top + px(sshHostFieldPad) - st.scrollY
	labelW := sshHostModalLabelW(px)
	fieldX := px(24) + labelW
	fieldW := max(0, b.Right-b.Left-fieldX-px(24))
	g := sshHostGeometry{
		b: b, px: px, body: body, fieldX: fieldX, fieldW: fieldW,
		order: plan.order,
		rowTop: func(key string) int32 {
			if t, ok := plan.rowTops[key]; ok {
				return contentTop + t
			}
			return contentTop + plan.metaTops[key]
		},
	}
	return g
}

// shell 行输入框外壳（与旧 sshHostFieldShell 同几何）。
func (g *sshHostGeometry) shell(key string) gfx.Rect {
	px := g.px
	top := g.rowTop(key)
	hostW := int32(float64(max(0, g.fieldW-px(10))) * 0.68)
	portW := max(0, g.fieldW-px(10)-hostW)
	switch key {
	case "host":
		return dialogBox(g.fieldX, top, hostW, px(sshHostFieldH))
	case "port":
		return dialogBox(g.fieldX+hostW+px(10), top, portW, px(sshHostFieldH))
	case "group":
		return dialogBox(g.fieldX, top, max(0, g.fieldW-px(34)), px(sshHostFieldH))
	default:
		return dialogBox(g.fieldX, top, g.fieldW, px(sshHostFieldH))
	}
}

// sshHostGroupOptions 返回快速选择列表：已存在分组（首次出现顺序）+ 未分组。
// sshHostGroupOptions 返回分组快速选择列表：已存在分组（首次出现顺序）+ 未分组。
func (d *nativeWindow) sshHostGroupOptions() []string {
	out := d.app.ssh.sshGroupNames()
	if len(out) >= 8 {
		out = out[:7]
	}
	return append(out, "")
}

func (st *sshHostUIState) sshHostGroupPickerLayout(g *sshHostGeometry) (gfx.Rect, []gfx.Rect, []string) {
	names := st.d.sshHostGroupOptions()
	shell := g.shell("group")
	if shell.Right <= shell.Left || len(names) == 0 {
		return gfx.Rect{}, nil, nil
	}
	px := g.px
	rowH := px(28)
	pad := px(4)
	h := int32(len(names))*rowH + 2*pad
	body := g.body
	top := shell.Bottom + px(4)
	if top+h > body.Bottom-px(4) {
		top = shell.Top - px(4) - h
	}
	if top < body.Top+px(4) {
		top = body.Top + px(4)
	}
	panel := dialogBox(shell.Left, top, max(0, shell.Right-shell.Left), h)
	rows := make([]gfx.Rect, len(names))
	for i := range names {
		rows[i] = dialogBox(panel.Left+pad, panel.Top+pad+int32(i)*rowH, max(0, panel.Right-panel.Left-2*pad), rowH)
	}
	return panel, rows, names
}

func (st *sshHostUIState) drawCheckbox(f *host.Frame, g *sshHostGeometry, r gfx.Rect, label, hint string, checked bool, cmd host.CommandID) {
	px, c := g.px, f.Theme
	boxR := dialogBox(r.Left, r.Top+px(4), px(15), px(15))
	fill, edge := c.Search, c.BorderStrong
	if checked {
		fill, edge = c.Accent, c.Accent
	}
	widget.Panel(f, boxR, px(4), edge, fill)
	if checked {
		f.Raster.Glyph(f.DC, boxR, gfx.GlyphCheck, c.PrimaryText)
	}
	f.Text(dialogBox(boxR.Right+px(8), r.Top, max(1, r.Right-boxR.Right-px(8)), px(22)), gfx.FontSub, c.Text, label, gfx.AlignLeft)
	if hint != "" {
		f.Text(dialogBox(boxR.Right+px(8), boxR.Bottom, max(1, r.Right-boxR.Right-px(8)), px(18)), gfx.FontSub, c.Muted, hint, gfx.AlignLeft)
	}
	f.Hit(f.ID(uint64(500)+uint64(cmd)), cmd, r)
	f.Cursor(r, host.CursorHand)
}

// Draw 渲染 SSH 主机表单：双分区、动态凭据行、跳板、兼容项与固定页脚。
func (st *sshHostUIState) Draw(fr *host.Frame) {
	if st == nil || st.d == nil {
		return
	}
	b, px, c := fr.Bounds, fr.Px, fr.Theme
	form := &st.d.app.ssh.hostForm
	st.commitEdits()
	if st.lastDPI != 0 && st.lastDPI != fr.DPI {
		// 滚动偏移按 DPI 等比换算，保持视觉锚点。
		st.scrollY = int32((int64(st.scrollY)*int64(fr.DPI) + int64(st.lastDPI)/2) / int64(st.lastDPI))
	}
	st.lastDPI = fr.DPI
	g := st.geometry(fr, form)
	st.width, st.height = b.Right-b.Left, b.Bottom-b.Top
	st.wheelStep = px(sshHostRowStep)

	fr.Fill(b, c.CardSurface)
	badge := dialogBox(b.Left+px(24), b.Top+(px(sshHostHeader)-px(BadgeSize))/2, px(BadgeSize), px(BadgeSize))
	widget.Panel(fr, badge, px(6), c.Border, c.AccentSoft)
	fr.Text(badge, gfx.FontSub, c.AccentText, "SSH", gfx.AlignCenter)
	fr.Text(dialogBox(badge.Right+px(10), b.Top+px(14), max(1, b.Right-badge.Right-px(82)), px(36)),
		gfx.FontBodyBold, c.Text, sshHostFormTitle(&st.d.app.ssh.hostForm), gfx.AlignLeft)
	fr.Fill(dialogBox(b.Left+px(24), b.Top+px(sshHostHeader)-1, max(0, b.Right-b.Left-px(48)), 1), c.SoftBorder)

	// 表单体（视口裁剪 + 滚动）
	sections := []struct {
		title string
		top   int32
	}{
		{"基础连接", g.rowTop("name") - px(sshHostSectionH)},
		{"认证与路由", g.rowTop("auth") - px(sshHostSectionH)},
	}
	fr.WithClip(g.body, func() {
		for i := range sections {
			top := sections[i].top
			if i == 1 {
				fr.Fill(dialogBox(b.Left+px(24), top-px(8), max(0, b.Right-b.Left-px(48)), 1), c.SoftBorder)
			}
			fr.Text(dialogBox(px(24), top, max(1, b.Right-px(48)), px(sshHostSectionH)), gfx.FontBodyBold, c.Muted, sections[i].title, gfx.AlignLeft)
		}
		st.drawRows(fr, &g, form)
		st.drawGroupPicker(fr, &g)
		st.drawEye(fr, &g, form)
	})

	// Footer：反馈条 + 测试连接（左） | 取消 + 保存连接（右）
	footerTop := b.Bottom - px(sshHostFooter)
	fr.Fill(dialogBox(b.Left, footerTop, b.Right-b.Left, 1), c.Border)
	btnY := footerTop + px(50)
	st.footSave = dialogBox(b.Right-px(24)-px(104), btnY, px(104), px(32))
	st.footCancel = dialogBox(st.footSave.Left-px(8)-px(80), btnY, px(80), px(32))
	st.footTest = dialogBox(px(24), btnY, px(96), px(32))
	feedback := form.tested
	forceDanger := false
	if form.err != "" {
		feedback, forceDanger = form.err, true
	} else if containsFold(feedback, "失败") || containsFold(feedback, "错误") || containsFold(feedback, "不可达") {
		forceDanger = true
	}
	if b.Right-b.Left > px(48) {
		barH := px(36)
		st.feedbackRect = dialogBox(b.Left+px(24), btnY-px(6)-barH, b.Right-b.Left-px(48), barH)
	} else {
		st.feedbackRect = gfx.Rect{Left: st.footTest.Right + px(10), Right: st.footCancel.Left - px(10), Top: btnY, Bottom: btnY + px(32)}
	}
	st.paintFeedback(fr, feedback, forceDanger)
	dialogButton(fr, sshHostTestCmd, st.footTest, "测试连接", 0)
	dialogButton(fr, sshHostCancelCmd, st.footCancel, "取消", 0)
	dialogButton(fr, sshHostSaveCmd, st.footSave, "保存连接", widget.Primary)
}

func (st *sshHostUIState) drawRows(fr *host.Frame, g *sshHostGeometry, form *sshHostForm) {
	b, px, c := g.b, g.px, fr.Theme
	labelW := sshHostModalLabelW(px)
	labelBoxW := max(0, labelW-px(12))
	drawLabel := func(key, text string) {
		if text == "" || key == "port" {
			return
		}
		fr.Text(dialogBox(px(24), g.rowTop(key), labelBoxW, px(sshHostFieldH)), gfx.FontSub, c.Muted, text, gfx.AlignLeft)
	}
	st.editShells = map[string]gfx.Rect{}
	st.editRects = map[string]gfx.Rect{}
	rowShell := func(key string) gfx.Rect {
		shell := g.shell(key)
		st.editShells[key] = shell
		return shell
	}
	editRect := func(shell gfx.Rect, key string) gfx.Rect {
		r := shell
		switch key {
		case "port":
			r.Left = shell.Left + px(sshHostInlineLabelW)
		case "password", "keyPass":
			r.Right = max(r.Left, shell.Right-px(sshHostEyeTrailing))
		case "keyPath":
			r.Right = max(r.Left, shell.Right-px(72))
		}
		return r
	}
	textField := func(key string) {
		shell := rowShell(key)
		rect := editRect(shell, key)
		st.editRects[key] = rect
		_, _ = widget.TextFieldIn(fr, fr.ID(editKeyID(key)), st.edits[key], rect, g.body)
	}

	// 视觉顺序来自 sshHostPlan（行计划真源）；主机/端口同排分行渲染。
	for _, key := range g.order {
		switch key {
		case "name", "user":
			drawLabel(key, sshHostRowLabel(key))
			textField(key)
		case "host":
			drawLabel(key, sshHostRowLabel(key))
			textField(key)
		case "port":
			// 端口与主机同排：内嵌「端口」小标签。
			shell := rowShell(key)
			fr.Text(dialogBox(shell.Left+px(10), shell.Top, px(sshHostInlineLabelW-px(10)), shell.Bottom-shell.Top),
				gfx.FontSub, c.Muted, "端口", gfx.AlignLeft)
			portRect := editRect(shell, key)
			st.editRects[key] = portRect
			_, _ = widget.TextFieldIn(fr, fr.ID(editKeyID(key)), st.edits[key], portRect, g.body)
		case "group":
			drawLabel("group", "分组")
			shell := rowShell("group")
			_, _ = widget.TextFieldIn(fr, fr.ID(editKeyID("group")), st.edits["group"], shell, g.body)
			st.groupPickRect = dialogBox(shell.Right+px(2), shell.Top, px(30), shell.Bottom-shell.Top)
			if st.groupPickRect.Right > st.groupPickRect.Left {
				edge := c.BorderStrong
				if st.groupPickerOpen {
					edge = c.Accent
				}
				widget.Panel(fr, st.groupPickRect, px(4), edge, c.Search)
				chev := gfx.Rect{Left: st.groupPickRect.Left + px(8), Top: st.groupPickRect.Top + px(8), Right: st.groupPickRect.Right - px(8), Bottom: st.groupPickRect.Bottom - px(8)}
				fr.Raster.Glyph(fr.DC, chev, gfx.GlyphChevronDown, c.Muted)
				fr.Hit(fr.ID(90), sshHostGroupPickCmd, st.groupPickRect)
				fr.Cursor(st.groupPickRect, host.CursorHand)
			}
		case "env":
			drawLabel(key, "运行环境")
			st.envSeg = dialogBox(g.fieldX, g.rowTop(key), g.fieldW, px(sshHostFieldH))
			widget.ButtonGroup(fr, fr.ID(91), st.envSeg, []widget.Tab{
				{Command: sshHostEnvCmdBase, Label: "生产"},
				{Command: sshHostEnvCmdBase + 1, Label: "测试"},
				{Command: sshHostEnvCmdBase + 2, Label: "开发"},
				{Command: sshHostEnvCmdBase + 3, Label: "自定义"},
			}, sshHostEnvCmdBase+host.CommandID(envSegmentIndex(sshFormEnv(form))))
		case "auth":
			drawLabel(key, sshHostRowLabel(key))
			st.authSeg = dialogBox(g.fieldX, g.rowTop(key), g.fieldW, px(sshHostFieldH))
			sel := sshHostAuthPwCmd
			if form.authMode == sshAuthKey {
				sel = sshHostAuthKeyCmd
			} else if form.authMode == sshAuthAgent {
				sel = sshHostAuthAgentCmd
			}
			widget.ButtonGroup(fr, fr.ID(92), st.authSeg, []widget.Tab{
				{Command: sshHostAuthPwCmd, Label: "密码"},
				{Command: sshHostAuthKeyCmd, Label: "私钥"},
				{Command: sshHostAuthAgentCmd, Label: "SSH Agent"},
			}, sel)
		case "password", "keyPath", "keyPass":
			drawLabel(key, sshHostRowLabel(key))
			textField(key)
			if key == "keyPath" {
				st.browseKeyRect(fr, g, rowShell(key))
			}
		case "jump":
			shell := rowShell(key)
			st.jumpRect = shell
			fr.Text(dialogBox(px(24), g.rowTop(key), labelBoxW, px(sshHostFieldH)), gfx.FontSub, c.Muted, sshHostRowLabel(key), gfx.AlignLeft)
			widget.Panel(fr, shell, px(6), c.BorderStrong, c.Search)
			fr.Text(dialogBox(shell.Left+px(10), shell.Top, max(1, shell.Right-shell.Left-px(30)), shell.Bottom-shell.Top),
				gfx.FontBodyBold, c.Text, st.d.sshJumpLabel(), gfx.AlignLeft)
			chev := gfx.Rect{Left: shell.Right - px(20), Top: shell.Top + px(8), Right: shell.Right - px(8), Bottom: shell.Bottom - px(8)}
			fr.Raster.Glyph(fr.DC, chev, gfx.GlyphChevronDown, c.Muted)
			fr.Hit(fr.ID(93), sshHostJumpCmd, shell)
			fr.Cursor(shell, host.CursorHand)
		case "legacy":
			st.legacyRect = dialogBox(px(24), g.rowTop(key), max(0, b.Right-b.Left-px(48)), px(26))
			st.drawCheckbox(fr, g, st.legacyRect, "兼容老旧 SSH 设备（启用传统 RSA / SHA-1 算法）",
				"仅用于无法升级的老旧服务器或网络设备", form.legacyCrypto, sshHostLegacyCmd)
		case "keepalive":
			drawLabel(key, sshHostRowLabel(key))
			st.keepaliveSeg = dialogBox(g.fieldX, g.rowTop(key), g.fieldW, px(sshHostFieldH))
			widget.ButtonGroup(fr, fr.ID(94), st.keepaliveSeg, []widget.Tab{
				{Command: sshHostKeepaliveCmdBase, Label: "跟随全局"},
				{Command: sshHostKeepaliveCmdBase + 1, Label: "关闭"},
				{Command: sshHostKeepaliveCmdBase + 2, Label: "15s"},
				{Command: sshHostKeepaliveCmdBase + 3, Label: "30s"},
				{Command: sshHostKeepaliveCmdBase + 4, Label: "60s"},
			}, sshHostKeepaliveCmdBase+host.CommandID(sshKeepaliveSegmentIndex(form.keepaliveSec)))
		case "forwardAgent":
			st.forwardRect = dialogBox(px(24), g.rowTop(key), max(0, b.Right-b.Left-px(48)), px(26))
			st.drawCheckbox(fr, g, st.forwardRect, "启用 SSH Agent 转发（-A）",
				"仅建议对可信主机开启；远端可临时使用本机已加载的 ssh-agent 密钥", form.forwardAgent, sshHostForwardCmd)
		}
	}
}

func (st *sshHostUIState) browseKeyRect(fr *host.Frame, g *sshHostGeometry, shell gfx.Rect) {
	px := g.px
	w := px(58)
	st.browseKey = dialogBox(shell.Right-w-px(6), shell.Top+(shell.Bottom-shell.Top-px(24))/2, w, px(24))
	if st.browseKey.Right > st.browseKey.Left {
		dialogButton(fr, sshHostBrowseKeyCmd, st.browseKey, "浏览…", 0)
	}
}

func (st *sshHostUIState) drawGroupPicker(fr *host.Frame, g *sshHostGeometry) {
	st.groupPanelRect = gfx.Rect{}
	st.groupChoiceRects = st.groupChoiceRects[:0]
	st.groupChoiceNames = st.groupChoiceNames[:0]
	if !st.groupPickerOpen {
		return
	}
	panel, rows, names := st.sshHostGroupPickerLayout(g)
	st.groupPanelRect = panel
	st.groupChoiceRects = append(st.groupChoiceRects, rows...)
	st.groupChoiceNames = append(st.groupChoiceNames, names...)
	if panel.Right <= panel.Left || len(rows) == 0 {
		return
	}
	px, c := g.px, fr.Theme
	widget.Panel(fr, panel, px(RadiusMenu), c.BorderStrong, c.CardSurface)
	cur := strings.TrimSpace(st.d.app.ssh.hostForm.group)
	for i, row := range rows {
		label := names[i]
		if label == "" {
			label = "未分组"
		}
		if names[i] == cur {
			widget.Panel(fr, row, px(4), c.Accent, c.AccentSoft)
		}
		fr.Text(dialogBox(row.Left+px(8), row.Top, max(1, row.Right-row.Left-px(16)), row.Bottom-row.Top),
			gfx.FontBody, c.Text, label, gfx.AlignLeft)
		fr.Hit(fr.ID(uint64(600+i)), sshHostGroupChoiceCmdBase+host.CommandID(i), row)
		fr.Cursor(row, host.CursorHand)
	}
}

func (st *sshHostUIState) drawEye(fr *host.Frame, g *sshHostGeometry, form *sshHostForm) {
	st.eyeRect = gfx.Rect{}
	key := "password"
	if form.authMode == sshAuthKey {
		key = "keyPass"
	}
	shell := st.editShells[key]
	if shell.Right <= shell.Left {
		return
	}
	eye := dialogBox(shell.Right-px(sshHostEyeTrailing), shell.Top, px(sshHostEyeTrailing), shell.Bottom-shell.Top)
	hit := gfx.Rect{Left: max(eye.Left, g.body.Left), Top: max(eye.Top, g.body.Top), Right: min(eye.Right, g.body.Right), Bottom: min(eye.Bottom, g.body.Bottom)}
	if hit.Right <= hit.Left || hit.Bottom <= hit.Top {
		return
	}
	st.eyeRect = eye
	state := fr.Hit(fr.ID(95), sshHostEyeCmd, hit)
	fr.Cursor(hit, host.CursorHand)
	drawAPIAuthEye(fr, eye, st.pwVisible, state.Hovered)
}

func (st *sshHostUIState) paintFeedback(fr *host.Frame, text string, forceDanger bool) {
	area := st.feedbackRect
	if area.Right <= area.Left || area.Bottom <= area.Top || text == "" {
		return
	}
	c := fr.Theme
	bg, fg := c.Panel, c.Muted
	switch {
	case forceDanger || formFeedbackIsError(text):
		bg, fg = c.DangerBg, c.Danger
	case strings.HasPrefix(text, "正在"):
		bg, fg = c.Panel, c.Muted
	case formFeedbackIsSuccess(text):
		bg, fg = c.SuccessBg, c.Success
	}
	widget.Panel(fr, area, fr.Px(6), bg, bg)
	inner := gfx.Rect{Left: area.Left + fr.Px(10), Top: area.Top + fr.Px(2), Right: area.Right - fr.Px(10), Bottom: area.Bottom - fr.Px(2)}
	fr.TextWrapped(inner, gfx.FontSub, fg, text)
}

func editKeyID(key string) uint64 {
	switch key {
	case "name":
		return 41
	case "host":
		return 42
	case "port":
		return 43
	case "user":
		return 44
	case "group":
		return 45
	case "password":
		return 46
	case "keyPath":
		return 47
	case "keyPass":
		return 48
	}
	return 0
}

// Activate 分派按钮、认证方式、环境/保活分段、跳板、兼容项与分组选择命令。
func (st *sshHostUIState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d := st.d
	if d == nil || d.modal.sshHostUI != st {
		return
	}
	form := &d.app.ssh.hostForm
	switch cmd {
	case sshHostSaveCmd:
		d.sshHostModalSave()
	case sshHostCancelCmd:
		d.closeModal()
	case sshHostTestCmd:
		st.test()
	case sshHostAuthPwCmd:
		d.sshHostSwitchAuth(sshAuthPassword)
	case sshHostAuthKeyCmd:
		d.sshHostSwitchAuth(sshAuthKey)
	case sshHostAuthAgentCmd:
		d.sshHostSwitchAuth(sshAuthAgent)
	case sshHostJumpCmd:
		st.openJumpMenu()
	case sshHostBrowseKeyCmd:
		d.sshHostBrowseKey()
	case sshHostLegacyCmd:
		form.legacyCrypto = !form.legacyCrypto
		form.tested = ""
		st.refresh()
	case sshHostForwardCmd:
		form.forwardAgent = !form.forwardAgent
		form.tested = ""
		st.refresh()
	case sshHostGroupPickCmd:
		st.commitEdits()
		st.groupPickerOpen = !st.groupPickerOpen
		st.refresh()
	case sshHostEyeCmd:
		st.pwVisible = !st.pwVisible
		st.applyPasswordMask()
		st.refresh()
	default:
		switch {
		case cmd >= sshHostEnvCmdBase && cmd < sshHostEnvCmdBase+4 && form.editingHostID != "":
			form.env = envSegmentValue(int(cmd - sshHostEnvCmdBase))
			form.envSet = true
			form.envProd = form.env == envProd
			st.refresh()
		case cmd >= sshHostKeepaliveCmdBase && cmd < sshHostKeepaliveCmdBase+5:
			switch int(cmd - sshHostKeepaliveCmdBase) {
			case 0:
				form.keepaliveSec = 0
			case 1:
				form.keepaliveSec = -1
			case 2:
				form.keepaliveSec = 15
			case 3:
				form.keepaliveSec = 30
			case 4:
				form.keepaliveSec = 60
			}
			form.tested = ""
			st.refresh()
		case cmd >= sshHostGroupChoiceCmdBase && int(cmd-sshHostGroupChoiceCmdBase) < len(st.groupChoiceNames):
			name := st.groupChoiceNames[cmd-sshHostGroupChoiceCmdBase]
			st.commitEdits()
			form.group = name
			if e := st.edits["group"]; e != nil {
				e.Value = name
			}
			st.groupPickerOpen = false
			st.refresh()
		}
	}
}

func (st *sshHostUIState) applyPasswordMask() {
	for _, key := range []string{"password", "keyPass"} {
		if e := st.edits[key]; e != nil {
			e.Password = !st.pwVisible
		}
	}
}

// Wheel 滚轮翻动表单体（步进一行；滚动时收起分组面板）。
func (st *sshHostUIState) Wheel(_ gfx.Point, delta int) {
	if st.wheelStep <= 0 {
		return
	}
	step := st.wheelStep
	if delta > 0 {
		step = -step
	}
	old := st.scrollY
	st.scrollY += step
	st.refresh()
	if old != st.scrollY {
		st.groupPickerOpen = false
	}
}

// KeyDown 支持无焦点时的 Enter 保存；Esc 交还宿主关闭弹窗。
func (st *sshHostUIState) KeyDown(w *host.Window, key uint32) bool {
	if key == 13 && st.d != nil && st.d.modal.sshHostUI == st {
		st.d.sshHostModalSave()
		return true
	}
	return false
}

// openJumpMenu 在跳板字段下方打开共享上下文菜单。
func (st *sshHostUIState) openJumpMenu() {
	d := st.d
	if d.modal.sshHostUI != st || st.jumpRect.Right <= st.jumpRect.Left {
		return
	}
	st.commitEdits()
	h := apiNetworkOwnedHWND(d)
	if h == 0 {
		return
	}
	var origin wapi.POINT
	wapi.ClientToScreen(h, &origin)
	anchor := wapi.RECT{
		Left: origin.X + st.jumpRect.Left, Top: origin.Y + st.jumpRect.Top,
		Right: origin.X + st.jumpRect.Right, Bottom: origin.Y + st.jumpRect.Bottom,
	}
	d.openSSHJumpMenu(&anchor)
}

// sshHostBrowseKey 打开文件选择框并把结果写回「私钥路径」字段。
// 有视图时同步回填控件并刷新；纯逻辑测试（无弹窗）直接写表单。
func (d *nativeWindow) sshHostBrowseKey() {
	f := &d.app.ssh.hostForm
	dialog := d.modal.sshHostUI
	path, ok := pickSSHKeyFile(apiNetworkOwnedHWND(d), sshKeyInitialDir())
	if !ok || path == "" || dialog != d.modal.sshHostUI {
		return
	}
	f.keyPath = path
	if ui := d.modal.sshHostUI; ui != nil {
		if e := ui.edits["keyPath"]; e != nil {
			e.Value = path
		}
		ui.refresh()
	} else {
		d.invalidate()
	}
}

// test 先检查可达性，有凭据时继续验证认证（异步回调按视图生存期守卫）。
func (st *sshHostUIState) test() {
	d := st.d
	if d.modal.sshHostUI != st {
		return
	}
	st.commitEdits()
	st.stopTest()
	f := &d.app.ssh.hostForm
	if !st.targetUnchanged() {
		f.err = "主机已变更，请重新打开后再试"
		st.refresh()
		return
	}
	f.err = ""
	f.tested = ""
	if strings.TrimSpace(f.host) == "" {
		f.err = "请先填写主机地址"
		st.refresh()
		return
	}
	port := 22
	if p := atoiPos(strings.TrimSpace(f.port)); p > 0 {
		port = p
	}
	if d.sshLive == nil || d.sshLive.client == nil {
		f.tested = "演示模式，仅校验表单"
		st.refresh()
		return
	}
	f.tested = "正在测试…"
	st.refresh()
	gen := st.testGeneration
	live := d.sshLive
	authMode := f.authMode
	client := d.sshLive.client
	hostAddr := strings.TrimSpace(f.host)
	// 编辑态留空则沿用已存凭据：测试连接与保存使用同一套有效凭据。
	secrets, _ := d.sshHostEffectiveSecrets()
	user := strings.TrimSpace(f.user)
	legacy := f.legacyCrypto
	jumpHostID := strings.TrimSpace(f.jumpHostID)
	ctx, cancel := context.WithTimeout(live.ctx, 8*time.Second)
	st.cancelTest = cancel
	ctx = ssh.WithDialOptions(ctx, ssh.DialOptions{LegacyCrypto: legacy})
	go func() {
		defer cancel()
		// 跳板链测试：Ping 会逐跳校验指纹/认证；不跳过任何 Trust.Verify。
		if jumpHostID != "" {
			opts, oerr := live.hostDialOptions(ctx, sshHost{id: "ssh-form", LegacyCrypto: legacy, JumpHostID: jumpHostID})
			if oerr != nil {
				d.postToUI(func() {
					st.finishTest(gen, authMode, jumpHostID, legacy, "跳板机配置错误："+sshErrText(oerr))
				})
				return
			}
			ctx = ssh.WithDialOptions(ctx, opts)
		}
		var err error
		if jumpHostID == "" {
			_, _, err = client.InspectHostKey(ctx, hostAddr, port)
		} else if secrets == nil {
			err = core.NewError(core.ErrAuth, "ssh.test", "请先填写认证信息", nil)
		}
		msg := "服务可达"
		if err != nil && !core.IsKind(err, core.ErrHostKey) {
			msg = "服务不可达（" + probeErrSummary(err) + "）"
		} else if secrets != nil {
			// 凭据就绪：进一步验证认证（含沿用已存密码/口令）。
			tgt := core.Target{Host: hostAddr, Port: port, ConnectUser: user}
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
			st.finishTest(gen, authMode, jumpHostID, legacy, msg)
		})
	}()
}

// sshHostSwitchAuth 切换认证方式（保留已填内容），隐藏凭据字段恢复掩码。
func (d *nativeWindow) sshHostSwitchAuth(mode string) {
	f := &d.app.ssh.hostForm
	if f.authMode == mode {
		return
	}
	d.sshHostCommitEdits()
	f.authMode = mode
	f.err = ""
	f.tested = ""
	ui := d.modal.sshHostUI
	if ui == nil {
		d.invalidate()
		return
	}
	ui.stopTest()
	ui.pwVisible = false
	ui.groupPickerOpen = false
	ui.applyPasswordMask()
	switch mode {
	case sshAuthKey:
		if e := ui.edits["keyPath"]; e != nil {
			e.RequestFocus()
		}
	case sshAuthPassword:
		if e := ui.edits["password"]; e != nil {
			e.RequestFocus()
		}
	}
	ui.refresh()
	d.invalidate()
}

// openSSHHostModal 以 WinUI owned 弹窗打开 SSH 主机表单。
func (d *nativeWindow) openSSHHostModal() {
	if d.hwnd == 0 || d.app == nil || !d.hasModalOwner() {
		return // 无窗口（纯逻辑测试）：仅保留表单状态
	}
	st := &sshHostUIState{d: d}
	if h := d.sshHostByID(d.app.ssh.hostForm.editingHostID); h != nil {
		st.original = *h
	}
	st.configureEdits()
	if e := st.edits["name"]; e != nil {
		e.RequestFocus()
	}
	if !d.openWinUIModal(modalSSHHost, sshHostFormTitle(&st.d.app.ssh.hostForm), connModalDefaultWidth, sshHostModalHeightDip(), st, func() {
		st.stopTest()
		for _, key := range []string{"password", "keyPass"} {
			st.edits[key].Value = ""
			st.edits[key].Password = true
		}
		st.d, st.win = nil, nil
		if d.app != nil {
			// 与旧 closeModal 的 modalSSHHost 清理一致：关闭后清空表单。
			d.app.ssh.hostForm = sshHostForm{}
		}
	}) {
		return
	}
	d.modal.sshHostUI = st
	st.win = d.modal.winuiWin
}

func sshHostFormTitle(f *sshHostForm) string {
	if f.editingHostID != "" {
		return "编辑 SSH 主机"
	}
	return "新建 SSH 主机"
}
