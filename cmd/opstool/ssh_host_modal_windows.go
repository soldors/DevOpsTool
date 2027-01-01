package main

// ssh_host_modal_windows.go · 「新建 / 编辑 SSH 主机」模态弹窗：共用业务实现。
//
// P30 起弹窗本体（布局、控件、消息）迁至 winui_ssh_host_windows.go 的 WinUI
// 视图；本文件保留字段契约、行计划（视觉顺序真源）、保存/测试连接的业务
// 校验与凭据写入，以及仍被其他弹窗复用的 openModalFrame 底座。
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
	"strconv"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"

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

// sshHostModalFieldIsEdit 报告该行是否有原生输入框。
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
	case "keepalive":
		return "心跳保活"
	}
	return ""
}

// sshHostModalLabelW 返回标签列宽（逻辑 px）。
func sshHostModalLabelW(px func(int32) int32) int32 { return px(100) }

// 三种认证方式共用固定高度，切换时只替换凭据控件。
const (
	sshHostHeader       = formModalHeaderH
	sshHostFooter       = formModalFooterH
	sshHostRowStep      = 36
	sshHostSectionH     = 24
	sshHostSectionGap   = 6
	sshHostFieldPad     = 8
	sshHostFieldH       = 30
	sshHostInlineLabelW = 36
	sshHostEyeTrailing  = 30
)

type sshHostSectionTitle struct {
	title string
	top   int32
}

type sshHostLayoutPlan struct {
	rowTops    map[string]int32
	metaTops   map[string]int32
	order      []string
	basicTitle int32
	advDivider int32
	advTitle   int32
	contentH   int32
}

// sshHostPlan 计算与认证方式无关的视觉顺序：基础连接在上，认证与路由在下。
// sshHostModalRows 的字段数组顺序契约保持不变，本计划只决定布局位置。
func sshHostPlan(f *sshHostForm, px func(int32) int32) sshHostLayoutPlan {
	if f == nil {
		f = &sshHostForm{}
	}
	plan := sshHostLayoutPlan{rowTops: map[string]int32{}, metaTops: map[string]int32{}}
	rowH := px(sshHostRowStep)
	y := int32(0)
	plan.basicTitle = y
	y += px(sshHostSectionH)
	addRow := func(key string, rowH int32) {
		plan.order = append(plan.order, key)
		plan.rowTops[key] = y
		y += rowH
	}
	// 基础连接：名称、主机+端口同排、用户名、分组，编辑态再加运行环境。
	addRow("name", rowH)
	plan.order = append(plan.order, "host", "port")
	plan.rowTops["host"] = y
	plan.rowTops["port"] = y
	y += rowH
	addRow("user", rowH)
	plan.order = append(plan.order, "group")
	plan.metaTops["group"] = y
	y += rowH
	if f.editingHostID != "" {
		plan.order = append(plan.order, "env")
		plan.metaTops["env"] = y
		y += rowH
	}
	y += px(sshHostSectionGap)
	plan.advDivider = y
	y += px(8)
	plan.advTitle = y
	y += px(sshHostSectionH)
	// 认证与路由：认证方式、凭据字段、跳板机。
	addRow("auth", rowH)
	switch f.authMode {
	case sshAuthKey:
		addRow("keyPath", rowH)
		addRow("keyPass", rowH)
	case sshAuthAgent:
		// Agent 无密码/口令输入框。
	default:
		addRow("password", rowH)
	}
	addRow("jump", rowH)
	addRow("legacy", px(48))
	addRow("keepalive", rowH)
	addRow("forwardAgent", px(48))
	plan.contentH = px(sshHostFieldPad) + y + px(sshHostFieldPad)
	return plan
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

func sshKeepaliveSegmentIndex(sec int) int {
	switch {
	case sec < 0:
		return 1
	case sec == 0:
		return 0
	case sec == 15:
		return 2
	case sec == 30:
		return 3
	case sec == 60:
		return 4
	}
	return 0
}

// sshHostNameTaken 报告除 editingID 外是否已有同名主机。
func sshHostNameTaken(hosts []sshHost, name, editingID string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	for i := range hosts {
		h := &hosts[i]
		if editingID != "" && h.id == editingID {
			continue
		}
		if h.id == name || strings.TrimSpace(h.name) == name {
			return true
		}
	}
	return false
}

type sshCredSnapshot struct {
	exists bool
	kind   credentials.Kind
	fields map[string]string
}

func snapshotSSHCred(prov authProvider, ref core.CredentialRef) sshCredSnapshot {
	if prov == nil || strings.TrimSpace(string(ref)) == "" {
		return sshCredSnapshot{}
	}
	for _, e := range prov.List() {
		if e.Ref != ref {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		sec, err := prov.Resolve(ctx, ref)
		if err != nil {
			return sshCredSnapshot{exists: true, kind: e.Kind}
		}
		fields := map[string]string{}
		for k, v := range sec {
			fields[k] = v
		}
		return sshCredSnapshot{exists: true, kind: e.Kind, fields: fields}
	}
	return sshCredSnapshot{}
}

func restoreSSHCred(prov authProvider, ref core.CredentialRef, snap sshCredSnapshot) {
	if prov == nil || strings.TrimSpace(string(ref)) == "" {
		return
	}
	if snap.exists {
		_ = prov.Put(ref, snap.kind, snap.fields)
		return
	}
	if deleter, ok := prov.(interface {
		Delete(core.CredentialRef) error
	}); ok {
		_ = deleter.Delete(ref)
	}
}

// sshHostModalSave 保存主机：先完成全部表单校验，再写入凭据并落盘。
func (d *nativeWindow) sshHostModalSave() {
	d.sshHostCommitEdits()
	f := &d.app.ssh.hostForm
	f.err = ""
	f.tested = ""

	if strings.TrimSpace(f.group) == "未分组" {
		f.group = ""
	}
	// 前置校验：任一失败都在写凭据之前返回，避免留下孤儿凭据。
	name := strings.TrimSpace(f.name)
	host := strings.TrimSpace(f.host)
	user := strings.TrimSpace(f.user)
	portText := strings.TrimSpace(f.port)
	editingID := strings.TrimSpace(f.editingHostID)
	fail := func(msg string) {
		f.err = msg
		d.invalidateSSHHostModal()
	}
	if ui := d.modal.sshHostUI; ui != nil {
		ui.stopTest()
		if !ui.targetUnchanged() {
			fail("主机已变更，请重新打开后再试")
			return
		}
	} else if editingID != "" && d.sshHostByID(editingID) == nil {
		fail("主机不存在")
		return
	}
	if name == "" {
		fail("请填写主机名称")
		return
	}
	if host == "" {
		fail("请填写主机地址")
		return
	}
	if p, err := strconv.Atoi(portText); err != nil || p < 1 || p > 65535 {
		fail("端口必须是 1-65535 的整数")
		return
	}
	if user == "" {
		fail("请填写用户名")
		return
	}
	if sshHostNameTaken(d.app.ssh.hosts, name, editingID) {
		fail("主机名称已存在")
		return
	}
	jumpID := strings.TrimSpace(f.jumpHostID)
	if err := sshJumpChainValid(d.app.ssh.hosts, firstNonEmptyString(editingID, name), jumpID); err != nil {
		fail(sshErrText(err))
		return
	}
	effective, _ := d.sshHostEffectiveSecrets()
	keyPath := strings.TrimSpace(f.keyPath)
	if f.authMode == sshAuthKey {
		if keyPath == "" {
			fail("请选择私钥文件，或填写已有凭据引用（cred://ssh/…）")
			return
		}
	} else if f.authMode != sshAuthAgent {
		if strings.TrimSpace(effective["password"]) == "" {
			fail("请填写密码")
			return
		}
	}
	f.name, f.host, f.port, f.user = name, host, portText, user

	// 认证字段 → 凭据引用（用户不再手填 cred://ssh/...）。
	// 编辑态下密码/口令留空表示「沿用已存凭据」，绝不用空值覆盖。
	oldCredRef := f.credRef
	var credSnap sshCredSnapshot
	wroteCred := false
	if f.authMode == sshAuthKey {
		if strings.HasPrefix(keyPath, "cred://") {
			// 旧引用保持向后兼容：直接复用既有凭据。
			f.credRef = keyPath
		} else {
			// 真实私钥：路径进主机配置（非秘密），口令进加密凭据存储。
			fields := map[string]string{"username": user, "keyPath": keyPath}
			if pass := effective["passphrase"]; pass != "" {
				fields["passphrase"] = pass // 留空沿用：此处已是旧口令
			}
			ref := core.CredentialRef(sshCredRefForHost(name))
			if d.authProv != nil {
				credSnap = snapshotSSHCred(d.authProv, ref)
				if credSnap.exists && credSnap.fields == nil {
					fail("无法读取原凭据，未修改连接")
					return
				}
				if err := d.authProv.Put(ref, credentials.KindSSHKey, fields); err != nil {
					f.err = "保存私钥凭据失败：" + scrubAuthErr(err)
					d.invalidateSSHHostModal()
					return
				}
				wroteCred = true
			}
			f.credRef = string(ref)
		}
	} else if f.authMode == sshAuthAgent {
		// Agent 模式不保存密码/私钥口令；连接时从本机 OpenSSH Agent 取密钥。
		f.credRef = ""
	} else {
		ref := core.CredentialRef(sshCredRefForHost(name))
		if d.authProv != nil {
			credSnap = snapshotSSHCred(d.authProv, ref)
			if credSnap.exists && credSnap.fields == nil {
				fail("无法读取原凭据，未修改连接")
				return
			}
			if err := d.authProv.Put(ref, credentials.KindUserPass, map[string]string{
				"username": user,
				"password": effective["password"], // 留空沿用：此处已是旧密码
			}); err != nil {
				f.err = "保存凭据失败：" + scrubAuthErr(err)
				d.invalidateSSHHostModal()
				return
			}
			wroteCred = true
		}
		f.credRef = string(ref)
	}
	rollbackCred := func() {
		if wroteCred && d.authProv != nil {
			restoreSSHCred(d.authProv, core.CredentialRef(f.credRef), credSnap)
		}
		f.credRef = oldCredRef
	}

	// 编辑已有主机：原地更新并落盘（不新增主机、不新建会话）；新建走既有连接流程。
	if editingID != "" {
		if d.sshHostUpdateExisting() {
			d.closeModal()
		} else {
			rollbackCred()
			d.invalidateSSHHostModal()
		}
		return
	}
	d.sshFormConnect()
	if f.err != "" {
		rollbackCred()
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
		connSegRects: map[string][]wapi.RECT{},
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
