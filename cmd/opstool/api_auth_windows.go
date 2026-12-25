package main

// D57–D58 · 受保护 API 认证：认证方式、凭据引用选择与受遮蔽录入。
//
// 设计（桌面窄接口，不依赖 GLM 私有实现）：
//   - authProvider 抽象凭据服务（List/Put/Resolve）；-live 下接 credentials.Store，
//     Demo 下用内存 mock，便于零联网验证界面状态。
//   - 认证方式 none/bearer/basic/apikey；受保护方式需绑定凭据引用。
//   - 录入秘密用遮蔽字段（authDraftKey 不读回控件、不进入绘制明文）。
//   - 录入/替换失败时保留草稿与上一次有效 credRef（不改变既有绑定）。
//   - 五种状态可区分：无认证 / 未配置 / 已引用 / 失效 / 取消。
//
// 测试：go test ./cmd/opstool/ -run 'TestD57|TestD58'

import (
	"context"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/credentials"
)

// authProvider 是认证凭据服务的最小窄接口。
type authProvider interface {
	List() []credentials.Entry
	Put(ref core.CredentialRef, kind credentials.Kind, fields map[string]string) error
	Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error)
}

// credentials.Store 满足 authProvider。
var _ authProvider = (*credentials.Store)(nil)

// mockAuthProvider 是 Demo 下的内存凭据服务（零联网）。
type mockAuthProvider struct {
	entries map[core.CredentialRef]credentials.Entry
	secrets map[core.CredentialRef]map[string]string
	failPut bool // 注入 Put 失败以验证草稿恢复
}

func newMockAuthProvider() *mockAuthProvider {
	return &mockAuthProvider{
		entries: map[core.CredentialRef]credentials.Entry{},
		secrets: map[core.CredentialRef]map[string]string{},
	}
}

func (m *mockAuthProvider) List() []credentials.Entry {
	out := make([]credentials.Entry, 0, len(m.entries))
	for _, e := range m.entries {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
	return out
}

func (m *mockAuthProvider) Put(ref core.CredentialRef, kind credentials.Kind, fields map[string]string) error {
	if m.failPut {
		return core.NewError(core.ErrStorage, "mock.put", "模拟存储失败", nil)
	}
	if strings.TrimSpace(string(ref)) == "" {
		return core.NewError(core.ErrInvalid, "mock.put", "凭据引用不能为空", nil)
	}
	m.entries[ref] = credentials.Entry{Ref: ref, Kind: kind, UpdatedAt: time.Now().UTC()}
	cp := map[string]string{}
	for k, v := range fields {
		cp[k] = v
	}
	m.secrets[ref] = cp
	return nil
}

func (m *mockAuthProvider) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error) {
	if s, ok := m.secrets[ref]; ok {
		out := core.Secrets{}
		for k, v := range s {
			out[k] = v
		}
		return out, nil
	}
	return nil, core.NewError(core.ErrNotFound, "mock.resolve", "凭据引用不存在", nil)
}

// Delete removes a mock credential; used for rollback when host persistence fails.
func (m *mockAuthProvider) Delete(ref core.CredentialRef) error {
	delete(m.entries, ref)
	delete(m.secrets, ref)
	return nil
}

// isProtectedAuthStyle 判断认证方式是否需要凭据。
func isProtectedAuthStyle(style string) bool {
	switch style {
	case "bearer", "basic", "apikey":
		return true
	}
	return false
}

// authKindForStyle 按认证方式给出凭据种类。
func authKindForStyle(style string) credentials.Kind {
	switch style {
	case "basic":
		return credentials.KindUserPass
	case "apikey", "bearer":
		return credentials.KindAPIKey
	}
	return credentials.KindAPIKey
}

// authStateKind 返回认证配置状态：none/unconfigured/referenced/invalid。
// 反映的是「已保存」的请求配置，因此读 authStyle 而非弹窗草稿。
func authStateKind(a *apiState) string {
	if !isProtectedAuthStyle(a.authStyle) {
		return "none"
	}
	if strings.TrimSpace(a.credRef) == "" {
		return "unconfigured"
	}
	for _, r := range a.authRefs {
		if r.ref == a.credRef && r.kind == string(authKindForStyle(a.authStyle)) {
			return "referenced"
		}
	}
	return "invalid"
}

// authStateLabel 返回状态中文标签。
func authStateLabel(a *apiState) string {
	switch authStateKind(a) {
	case "none":
		return "无认证"
	case "unconfigured":
		return "受保护 · 未配置凭据"
	case "referenced":
		return "受保护 · 已引用凭据"
	case "invalid":
		return "受保护 · 引用已失效"
	}
	return "未知"
}

// effectiveAuthDraftStyle 读取弹窗草稿态认证方式；未初始化草稿时回退到
// 已保存的 authStyle（兼容直接操作 authStyle 的旧测试与旧状态）。
func effectiveAuthDraftStyle(a *apiState) string {
	if a == nil {
		return "none"
	}
	if a.authDraftStyle != "" {
		return a.authDraftStyle
	}
	if a.authStyle != "" {
		return a.authStyle
	}
	return "none"
}

// normalizeAPIAuthRef 把用户输入的简短名称归一化为 API 作用域引用。
// 只允许 cred://api/ 命名空间，拒绝其它 cred:// 引用，避免跨模块凭据泄露。
func normalizeAPIAuthRef(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "凭据名称或引用不能为空"
	}
	hasSpace := false
	for _, r := range trimmed {
		if unicode.IsSpace(r) {
			hasSpace = true
			break
		}
	}
	if strings.HasPrefix(trimmed, "cred://api/") {
		if strings.TrimPrefix(trimmed, "cred://api/") == "" {
			return "", "凭据名称或引用不能为空"
		}
		if hasSpace {
			return "", "凭据引用不能包含空白字符"
		}
		return trimmed, ""
	}
	if strings.HasPrefix(trimmed, "cred://") {
		return "", "API 凭据引用必须位于 cred://api/ 命名空间下"
	}
	if hasSpace {
		return "", "凭据名称或引用不能包含空白字符"
	}
	return "cred://api/" + trimmed, ""
}

// authDraftStateKind 返回弹窗草稿态状态：none/unconfigured/referenced/new/invalid。
func authDraftStateKind(a *apiState) string {
	style := effectiveAuthDraftStyle(a)
	if !isProtectedAuthStyle(style) {
		return "none"
	}
	if a == nil {
		return "unconfigured"
	}
	ref := strings.TrimSpace(a.authDraftRef)
	if ref == "" {
		return "unconfigured"
	}
	norm, msg := normalizeAPIAuthRef(ref)
	if msg != "" {
		return "invalid"
	}
	kind := string(authKindForStyle(style))
	for _, r := range a.authRefs {
		if r.ref == norm && r.kind == kind {
			return "referenced"
		}
	}
	if strings.TrimSpace(a.authDraftKey) != "" {
		return "new"
	}
	return "invalid"
}

func authDraftStateLabel(kind string) string {
	switch kind {
	case "none":
		return "无认证"
	case "unconfigured":
		return "未配置凭据"
	case "referenced":
		return "已关联凭据"
	case "new":
		return "将新建凭据"
	case "invalid":
		return "引用已失效"
	}
	return "未知"
}

// refreshAuthRefs 从提供者刷新可选择的凭据引用元数据（不含秘密）。
func (d *nativeWindow) refreshAuthRefs() {
	a := &d.app.api
	a.authRefs = a.authRefs[:0]
	if d.authProv == nil {
		return
	}
	for _, e := range d.authProv.List() {
		// 仅展示 API 作用域凭据：共享凭据库同时存有 pg-/mssql-/ssh- 记录，
		// 全量列出会跨模块泄露数据库/SSH 凭据引用。
		if !strings.HasPrefix(string(e.Ref), "cred://api/") {
			continue
		}
		a.authRefs = append(a.authRefs, authRefInfo{
			ref: string(e.Ref), kind: string(e.Kind),
			updatedAt: e.UpdatedAt.Format("2006-01-02 15:04"),
		})
	}
}

// openAuthModal 打开认证设置弹窗，预填当前引用与认证方式。
func (d *nativeWindow) openAuthModal() {
	if d.modal.kind == modalAPIAuth && d.modal.open {
		return
	}
	a := &d.app.api
	a.authModal = true
	a.authErr = ""
	a.authDraftRef = a.credRef
	a.authOriginalStyle = a.authStyle
	a.authDraftStyle = a.authStyle
	a.authDraftUser = ""
	a.authDraftKey = ""
	a.authField = 0
	d.refreshAuthRefs()
	if d.hwnd != 0 {
		if d.openModalFrame(modalAPIAuth, "认证设置", d.px(540), d.px(440), func() {
			d.modal.apiAuth = &apiAuthModalState{}
			d.apiAuthBuildEdits()
		}) {
			d.apiAuthFocusFirst()
			return
		}
	}
	d.invalidate()
}

// cancelAuthModal 取消录入：不改动既有绑定。
func (d *nativeWindow) cancelAuthModal() {
	d.apiAuthResetDraft()
	if d.modal.kind == modalAPIAuth && d.modal.open {
		d.closeModal()
	}
}

// apiAuthResetDraft 执行取消的纯状态回滚；closeModal 与显式取消共用。
func (d *nativeWindow) apiAuthResetDraft() {
	a := &d.app.api
	a.authModal = false
	a.authStyle = a.authOriginalStyle
	a.authDraftStyle = a.authOriginalStyle
	a.authDraftRef = a.credRef
	a.authDraftUser = ""
	a.authDraftKey = ""
	a.authField = 0
	a.authErr = ""
	d.invalidate()
}

// commitAuthDraft 保存凭据并绑定引用。失败时保留草稿与旧的 credRef（D58）。
// 成功时刷新引用列表并设置 credRef；返回是否成功。
func (d *nativeWindow) commitAuthDraft() bool {
	if d.modal.kind == modalAPIAuth && d.modal.apiAuth != nil {
		// 点保存/按 Enter 时可能还未触发 WM_KILLFOCUS；提交前强制吸一次 EDIT 真值。
		d.apiAuthSyncDraftFromEdits()
	}
	a := &d.app.api
	fail := func(message string) bool {
		a.authErr = message
		d.invalidate()
		if d.modal.kind == modalAPIAuth {
			invalidatePopup(d.modal.hwnd, nil)
		}
		return false
	}
	style := effectiveAuthDraftStyle(a)
	if !isProtectedAuthStyle(style) {
		d.applyAuthBinding(style, "")
		return true
	}
	// 保存动作：此刻才把草稿认证方式落到请求配置（取消/切换不改动）。
	ref, msg := normalizeAPIAuthRef(a.authDraftRef)
	if msg != "" {
		return fail(msg)
	}
	a.authDraftRef = ref
	if d.authProv == nil {
		return fail("未启用凭据服务（-live）")
	}
	kind := authKindForStyle(style)
	if strings.TrimSpace(a.authDraftKey) == "" {
		for _, saved := range a.authRefs {
			if saved.ref == ref && saved.kind == string(kind) {
				d.applyAuthBinding(style, ref)
				return true
			}
		}
		return fail("请填写秘密值，或选择同类型的已有凭据")
	}
	fields := map[string]string{"apiKey": a.authDraftKey}
	if kind == credentials.KindUserPass {
		user := strings.TrimSpace(a.authDraftUser)
		if user == "" || strings.Contains(user, ":") {
			return fail("Basic 用户名不能为空或包含冒号")
		}
		fields = map[string]string{"username": user, "password": a.authDraftKey}
	}
	if err := d.authProv.Put(core.CredentialRef(ref), kind, fields); err != nil {
		return fail("保存失败：" + scrubAuthErr(err))
	}
	d.applyAuthBinding(style, ref)
	return true
}

func (d *nativeWindow) applyAuthBinding(style, ref string) {
	a := &d.app.api
	a.authStyle, a.credRef = style, ref
	a.authDraftKey = ""
	a.authDraftUser = ""
	a.authErr = ""
	a.authModal = false
	d.refreshAuthRefs()
	d.setToast("已保存认证设置")
	d.invalidate()
	if d.modal.kind == modalAPIAuth && d.modal.open {
		d.closeModal()
	}
}

// scrubAuthErr 脱敏错误文案（不泄露秘密）。
func scrubAuthErr(err error) string {
	if ce, ok := err.(*core.Error); ok {
		return ce.Message
	}
	return "内部错误"
}

// appendAuthDraft 把输入字符写入当前认证草稿字段（遮蔽）。
func (d *nativeWindow) appendAuthDraft(text string) {
	a := &d.app.api
	// 无认证模式下凭证输入框禁用：忽略文本输入。
	if effectiveAuthDraftStyle(a) == "none" {
		return
	}
	switch a.authField {
	case 0:
		a.authDraftRef += text
	case 2:
		a.authDraftUser += text
	default:
		a.authDraftKey += text
	}
	a.authErr = ""
	d.invalidate()
}

// backspaceAuthDraft 删除当前认证草稿字段末字符。
func (d *nativeWindow) backspaceAuthDraft() {
	a := &d.app.api
	switch a.authField {
	case 0:
		a.authDraftRef = trimLastRune(a.authDraftRef)
	case 2:
		a.authDraftUser = trimLastRune(a.authDraftUser)
	default:
		a.authDraftKey = trimLastRune(a.authDraftKey)
	}
	d.invalidate()
}

// maskedSecret 返回秘密的遮蔽显示（固定圆点，不反映真实长度）。
func maskedSecret(s string) string {
	if s == "" {
		return ""
	}
	return "••••••"
}

// paintAuthModal 绘制认证设置弹窗（D57），覆盖 API 工作区，寄存器焦点区域。
func (d *nativeWindow) paintAuthModal(dc uintptr, area wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	a := &d.app.api
	style := effectiveAuthDraftStyle(a)
	// 冷暗半透明遮罩：保留主界面可见，避免整张纯白画布盖掉工作区。
	scrimBase := c.Text
	if d.app.theme.dark {
		scrimBase = d.ws().Bg
	}
	p.fillRect(dc, area, blendColor(c.Rail, scrimBase, 0.45))
	// 固定高度：按字段最多的 Basic / API Key 预留，切换认证方式不跳动。
	w, h := px(560), px(438)
	fieldStep := px(52)
	extra := int32(0)
	cx := area.Left + (area.Right-area.Left-w)/2
	cy := area.Top + (area.Bottom-area.Top-h)/2
	card := box(cx, cy, w, h)
	p.roundRect(dc, card, px(radiusPanel), c.Panel)
	p.roundFrame(dc, card, px(radiusPanel), c.Border, 1)
	p.textLeft(dc, box(card.Left+px(20), card.Top+px(16), w-px(40), px(30)), p.pageTitle, c.Text, "认证设置")
	// 认证方式（点击循环）
	styleLabel := map[string]string{"none": "无认证", "bearer": "Bearer", "basic": "Basic", "apikey": "API Key"}[style]
	styleR := box(card.Left+px(20), card.Top+px(56), px(220), px(28))
	drawSelect(dc, p, c, styleR, "方式："+styleLabel, false, d.hoverIn(styleR))
	d.hits.addFocus(styleR, act("api-auth-style", "", 0), "认证方式")

	// 状态行
	draftState := authDraftStateKind(a)
	stateColor := c.Muted
	switch draftState {
	case "referenced":
		stateColor = c.Success
	case "new":
		stateColor = c.Accent
	case "invalid":
		stateColor = c.Danger
	}
	p.textLeft(dc, box(card.Left+px(252), card.Top+px(58), px(290), px(24)), p.status, stateColor, authDraftStateLabel(draftState))

	// 无认证模式：不绘制任何凭据输入框/列表，展示干净说明卡和「保存」。
	if style == "none" {
		info := box(card.Left+px(20), card.Top+px(108), w-px(40), px(120))
		aaFillRoundRect(dc, p, info, px(8), d.ws().Surface2)
		p.textCenter(dc, box(info.Left, info.Top+px(32), info.Right-info.Left, px(24)), p.bodyStrong, c.Text, "认证凭据加密保存在本机，跨请求可复用")
		p.textCenter(dc, box(info.Left, info.Top+px(64), info.Right-info.Left, px(22)), p.status, c.Muted, "如需启用，请点击上方认证方式切换")
		by := card.Bottom - px(52)
		save := box(card.Right-px(104), by, px(84), px(30))
		p.roundRect(dc, save, px(radiusControl), c.Primary)
		p.textCenter(dc, save, p.bodyStrong, c.PrimaryText, "保存")
		d.hits.addFocus(save, act("api-auth-save", "", 0), "保存")
		cancel := box(card.Right-px(200), by, px(84), px(30))
		drawSecondaryButton(dc, p, c, cancel, "取消", true, d.hoverIn(cancel))
		d.hits.addFocus(cancel, act("api-auth-cancel", "", 0), "取消")
		return
	}

	credDisabled := false
	refTop := card.Top + px(106)
	refLabel := box(card.Left+px(20), refTop-px(18), px(200), px(14))
	p.textLeft(dc, refLabel, p.status, c.Text, "凭据引用")
	refRect := box(card.Left+px(20), refTop, px(360), px(30))
	border := c.Border
	if a.authField == 0 {
		border = c.Accent
	}
	if credDisabled {
		p.roundFrame(dc, refRect, px(radiusControl), c.Border, 1)
	} else {
		p.roundFrame(dc, refRect, px(radiusControl), border, condI32(a.authField == 0, 2, 1))
	}
	refShown := a.authDraftRef
	if refShown == "" {
		refShown = "凭据引用（如 cred://api/token）"
	}
	p.textLeft(dc, inset(refRect, px(8), 0), p.body, condU32(a.authDraftRef == "" || credDisabled, c.Muted, c.Text), refShown)
	d.hits.addFocus(refRect, act("api-auth-field", "", 0), "凭据引用")

	if style == "basic" {
		extra = fieldStep
		userTop := refTop + fieldStep
		p.textLeft(dc, box(card.Left+px(20), userTop-px(18), px(200), px(14)), p.status, c.Muted, "Basic 用户名")
		userRect := box(card.Left+px(20), userTop, px(360), px(30))
		border = condU32(a.authField == 2, c.Accent, c.Border)
		p.roundFrame(dc, userRect, px(radiusControl), border, condI32(a.authField == 2, 2, 1))
		user := a.authDraftUser
		if user == "" {
			user = "Basic 用户名"
		}
		p.textLeft(dc, inset(userRect, px(8), 0), p.body, condU32(a.authDraftUser == "", c.Muted, c.Text), user)
		d.hits.addFocus(userRect, act("api-auth-field", "", 2), "Basic 用户名")
	}

	// 秘密字段（遮蔽；标签随 basic 的 extra 下移对齐）
	keyTop := refTop + fieldStep + extra
	p.textLeft(dc, box(card.Left+px(20), keyTop-px(18), px(200), px(14)), p.status, c.Text, "秘密值（遮蔽显示）")
	keyRect := box(card.Left+px(20), keyTop, px(360), px(30))
	border = c.Border
	if a.authField == 1 {
		border = c.Accent
	}
	if credDisabled {
		p.roundFrame(dc, keyRect, px(radiusControl), c.Border, 1)
	} else {
		p.roundFrame(dc, keyRect, px(radiusControl), border, condI32(a.authField == 1, 2, 1))
	}
	keyShown := maskedSecret(a.authDraftKey)
	if keyShown == "" {
		keyShown = "秘密值（遮蔽显示）"
	}
	p.textLeft(dc, inset(keyRect, px(8), 0), p.body, condU32(len(a.authDraftKey) == 0 || credDisabled, c.Muted, c.Text), keyShown)
	d.hits.addFocus(keyRect, act("api-auth-field", "", 1), "秘密值")

	// 已有引用列表（可选择）
	y := keyRect.Bottom + px(14)
	p.textLeft(dc, box(card.Left+px(20), y, px(200), px(18)), p.status, c.Muted, "已有引用：")
	y += px(20)
	shown := 0
	for _, r := range a.authRefs {
		if r.kind != string(authKindForStyle(style)) {
			continue
		}
		if shown >= 3 {
			break
		}
		row := box(card.Left+px(20), y, px(360), px(24))
		selColor := c.Text
		selectedRef, _ := normalizeAPIAuthRef(a.authDraftRef)
		if r.ref == selectedRef || r.ref == a.credRef {
			p.roundRect(dc, row, px(4), c.Selected)
			selColor = c.Accent
		} else if d.hoverIn(row) {
			p.roundRect(dc, row, px(4), c.Hover)
		}
		p.textLeft(dc, inset(row, px(6), 0), p.code, selColor, r.ref+"  ("+r.kind+")")
		d.hits.addFocus(row, act2("api-auth-pick", r.ref, ""), "选择引用 "+r.ref)
		y += px(26)
		shown++
	}
	if shown == 0 {
		p.textLeft(dc, box(card.Left+px(28), y, px(340), px(22)), p.table, c.Muted, "（暂无已存凭据，可直接输入引用名与秘密）")
	}

	// 错误提示
	if a.authErr != "" {
		p.textLeft(dc, box(card.Left+px(20), card.Bottom-px(82), w-px(40), px(20)), p.status, c.Danger, a.authErr)
	}

	// 按钮
	by := card.Bottom - px(52)
	save := box(card.Right-px(104), by, px(84), px(30))
	p.roundRect(dc, save, px(radiusControl), c.Primary)
	p.textCenter(dc, save, p.bodyStrong, c.PrimaryText, "保存并绑定")
	d.hits.addFocus(save, act("api-auth-save", "", 0), "保存并绑定凭据")
	cancel := box(card.Right-px(200), by, px(84), px(30))
	drawSecondaryButton(dc, p, c, cancel, "取消", true, d.hoverIn(cancel))
	d.hits.addFocus(cancel, act("api-auth-cancel", "", 0), "取消")
}
