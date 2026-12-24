package main

// D39–D44 · SSH 会话操作（模拟 + -live 适配器门禁）。
//
// Demo：mock 连接（延迟→已连接），首发连接触发主机密钥确认（hostKeyPrompt）。
// -live：UI 侧 ssh 适配器复用基线 ssh.Client/Manager；真实连接入口在信任、取消、
// 会话与资源释放在 G33–G42 与 UI 一起验收前保持关闭，给出明确提示。

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"
)

// sshService 是 UI 侧 SSH 会话边界。
type sshService interface {
	// Connect 建立会话；hostKey 回调返回是否继续（首次确认）。
	Connect(ctx context.Context, host sshHost, emit func(sshEvent))
	Close(sessionID int)
}

type sshEventKind int

const (
	sshEvtState sshEventKind = iota
	sshEvtOutput
	sshEvtClosed
)

type sshEvent struct {
	sessionID int
	gen       int
	kind      sshEventKind
	status    sshSessionStatus
	output    string
	message   string
}

// mockSSHService 用延迟模拟连接/输出/断开。
type mockSSHService struct{ emit func(func()) }

func (m *mockSSHService) Connect(ctx context.Context, host sshHost, emit func(sshEvent)) {
	_ = m.emit
	go func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(300 * time.Millisecond):
		}
	}()
}

func (m *mockSSHService) Close(sessionID int) {}

// ssh-toggle：连接 / 断开当前会话（D43）。
func (d *nativeWindow) toggleSSHSession() {
	s := &d.app.ssh
	sess := s.activeSession()
	if sess == nil {
		return
	}
	if sess.status == sshConnected || sess.status == sshConnecting || sess.status == sshAwaitTrust {
		d.disconnectSSH(sess)
		return
	}
	d.connectSSH(sess)
}

// connectSSH 发起会话连接（Demo 触发主机密钥确认或直接连；-live 走门禁）。
func (d *nativeWindow) connectSSH(sess *sshSession) {
	host := d.sshHostByID(sess.hostID)
	if host == nil {
		return
	}
	if d.sshLive != nil && host.live && host.credRef == "" && host.authKind != sshAuthAgent {
		d.openSSHHostEditForm(host.id)
		d.setToast("请先补充主机认证信息")
		return
	}
	d.resetSSHSessionOutput(sess)
	if d.sshLive != nil {
		// D64：真实模式先探查主机指纹（用户动作触发），首次需确认，变更阻断。
		sess.gen++
		sess.status = sshConnecting
		sess.lines = append(sess.lines, sshLine{"正在探查 " + host.host + ":" + host.port + " 的主机指纹…", "muted"})
		d.syncSSHRemoteMonitors()
		d.invalidate()
		d.sshLive.inspectAndPrompt(sess, host)
		return
	}
	// 首发连接：进入等待确认（模拟首次指纹）。
	if sess.gen <= 1 && sess.status != sshConnected {
		d.app.ssh.prompt = hostKeyPrompt{
			open: true, hostID: host.id, session: sess.id, host: host.host, port: host.port,
			algorithm: "ssh-ed25519", fingerprint: "SHA256:demo" + host.id + "fingerprint",
		}
		sess.status = sshAwaitTrust
		sess.lines = append(sess.lines, sshLine{"等待确认主机指纹…", "muted"})
		d.syncSSHRemoteMonitors()
		d.invalidate()
		return
	}
	sess.status = sshConnecting
	sess.lines = append(sess.lines, sshLine{"正在连接 " + host.host + ":" + host.port + " …", "muted"})
	d.syncSSHRemoteMonitors()
	d.invalidate()
	d.completeMockConnect(sess, host)
}

// completeMockConnect 模拟连接完成。
func (d *nativeWindow) completeMockConnect(sess *sshSession, host *sshHost) {
	gen := sess.gen
	hostSnapshot := *host
	go func() {
		time.Sleep(400 * time.Millisecond)
		d.postToUI(func() {
			cur := d.sshSessionByID(sess.id)
			if cur == nil || cur.gen != gen {
				return // 旧代次丢弃
			}
			cur.status = sshConnected
			d.sshConnectionReady(cur, hostSnapshot)
			cur.lines = append(cur.lines, sshLine{fmt.Sprintf("已连接 %s（%s）。", sshDisplayAddress(hostSnapshot), sshAlg(&hostSnapshot)), "good"})
			if d.textTargetKind != "ssh-host-filter" && d.sshShouldAutoFocusOnConnect(cur) {
				d.sshTermFocusViewport(cur)
			}
			d.invalidate()
		})
	}()
}

func sshAlg(h *sshHost) string { return "ssh-ed25519" }

func (d *nativeWindow) cancelSSHWork(sess *sshSession) {
	if sess == nil {
		return
	}
	// P2-2：停止该会话的远程监控运行，取消 context 并等待 Stop。
	d.stopSSHRemoteMonitorRun(sess)
	// P2-4：断线/关闭/重连/退出前先取消 ZMODEM 传输并落盘会话日志。
	d.sshZmodemCancel(sess)
	d.sshStopRecording(sess)
	if sess.connectCancel != nil {
		sess.connectCancel()
		sess.connectCancel = nil
	}
	sess.sftpGen++
	d.cancelSFTPFollow(sess)
	d.closeSFTPEditorsForSession(sess.id)
	sess.sftpLoading = false
	sess.terminalTail = nil
	sess.termParser = sshTermParser{}
	sess.sshID = ""
	if sess.sftpCancel != nil {
		sess.sftpCancel()
		sess.sftpCancel = nil
	}
	if d.sshLive != nil {
		if token := d.sshPendingToken[sess.id]; token != "" {
			_ = d.sshLive.trust.CancelPending(token)
			delete(d.sshPendingToken, sess.id)
		}
		if work := sess.sftpTrans; work != nil && work.pending {
			d.sshLive.cancelTransfer(work.id)
		}
	}
	if d.app.ssh.prompt.open && d.app.ssh.prompt.session == sess.id {
		d.app.ssh.prompt = hostKeyPrompt{}
	}
}

// disconnectSSH 断开当前会话。
func (d *nativeWindow) disconnectSSH(sess *sshSession) {
	d.cancelSSHWork(sess)
	delete(d.app.inventory.sshOK, "ssh:"+sess.hostID)
	delete(d.app.inventory.tests, "ssh:"+sess.hostID)
	sess.userDisconnected = true
	d.cancelSSHAutoReconnect(sess)
	if d.sshLive != nil {
		d.sshLive.disconnect(sess.id)
	}
	sess.status = sshDisconnected
	sess.gen++
	sess.lines = append(sess.lines, sshLine{"会话已断开。", "danger"})
	d.syncSSHRemoteMonitors()
	d.invalidate()
}

// reconnectSSH 重连（同会话，代次+1）。
func (d *nativeWindow) reconnectSSH() {
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status == sshConnecting || sess.status == sshAwaitTrust {
		return
	}
	host := d.sshHostByID(sess.hostID)
	if host == nil {
		return
	}
	if d.sshLive != nil && host.live && host.credRef == "" && host.authKind != sshAuthAgent {
		d.openSSHHostEditForm(host.id)
		d.setToast("请先补充主机认证信息")
		return
	}
	d.resetSSHSessionOutput(sess)
	if d.sshLive != nil {
		// 真实模式：先关闭旧连接，再按已信任流程重连（代次+1）。
		sess.userDisconnected = false
		sess.autoReconnectTries = 0
		d.cancelSSHAutoReconnect(sess)
		d.cancelSSHWork(sess)
		d.sshLive.disconnect(sess.id)
		sess.gen++
		sess.status = sshConnecting
		sess.lines = append(sess.lines, sshLine{"重新连接中…", "muted"})
		d.syncSSHRemoteMonitors()
		d.invalidate()
		d.sshLive.inspectAndPrompt(sess, host)
		return
	}
	sess.gen++
	sess.status = sshConnecting
	sess.lines = append(sess.lines, sshLine{"重新连接中…", "muted"})
	d.syncSSHRemoteMonitors()
	d.invalidate()
	d.completeMockConnect(sess, host)
}

func (d *nativeWindow) resetSSHSessionOutput(sess *sshSession) {
	d.memoryDropped(sshDropSize(sess, true), false)
	sshTermGridInit(sess)
	sess.curRow, sess.curCol, sess.scroll = 0, 0, 0
	sess.terminalTail = nil
	sess.termParser = sshTermParser{}
	// 新连接代次：Bracketed Paste、滚动与路径编辑状态归零（旧远端模式不继承）。
	sess.bracketedPaste = false
	sess.sftpScroll = 0
	sess.sftpPathEditing = false
	d.destroySFTPPathEdit()
	sshTermSyncLines(sess)
	if sess == d.app.ssh.activeSession() {
		d.sshTermClearSelection()
	}
}

func (d *nativeWindow) clearSSHScreen(sess *sshSession) {
	if sess == nil || sess.status != sshConnected {
		return
	}
	d.memoryDropped(sshDropSize(sess, false), false)
	sess.scrollback = nil
	sess.historyWrap = nil
	sess.historyStart = 0
	sess.scrollBack, sess.scroll = 0, 0
	sess.curRow, sess.curCol = 0, 0
	sess.lines = nil
	if sess.grid != nil {
		sess.grid.clearAll(termSGR{})
		sshTermSyncLines(sess)
	}
	d.sshTermClearSelection()
	d.sshTermFocusViewport(sess)
	d.resetSSHCursorBlink()
}

// confirmHostKey 用户确认首次指纹（D41）。
func (d *nativeWindow) confirmHostKey() {
	s := &d.app.ssh
	pr := s.prompt
	if !pr.open || pr.changed {
		return
	}
	s.prompt = hostKeyPrompt{}
	sess := d.sshSessionByID(pr.session)
	if sess == nil {
		return
	}
	sess.lines = append(sess.lines, sshLine{"已接受主机指纹：" + pr.fingerprint, "quiet"})
	if d.sshLive != nil {
		token := d.sshPendingToken[sess.id]
		delete(d.sshPendingToken, sess.id)
		if ok, err := d.sshLive.confirmPrompt(sess, token); !ok {
			sess.status = sshFailed
			sess.lines = append(sess.lines, sshLine{"确认指纹失败：" + sshErrText(err), "danger"})
			d.invalidate()
			return
		}
		host := d.sshHostByID(sess.hostID)
		if host != nil {
			sess.status = sshConnecting
			d.sshLive.startSession(sess, host)
		}
		d.invalidate()
		return
	}
	d.completeMockConnect(sess, d.sshHostByID(sess.hostID))
	d.invalidate()
}

// rejectHostKey 取消确认：旧确认作废。
func (d *nativeWindow) rejectHostKey() {
	s := &d.app.ssh
	pr := s.prompt
	s.prompt = hostKeyPrompt{}
	if sess := d.sshSessionByID(pr.session); sess != nil {
		d.cancelSSHWork(sess)
		sess.gen++
		sess.status = sshDisconnected
		sess.lines = append(sess.lines, sshLine{"已取消主机指纹确认。", "muted"})
	}
	d.invalidate()
}

// newSSHSession 为选定主机会话（D39）。
func (d *nativeWindow) newSSHSession(hostID string) {
	s := &d.app.ssh
	id := s.nextID
	s.nextID++
	sess := &sshSession{
		id: id, hostID: hostID, title: sshSessionTitleFor(s.sessions, hostID), status: sshDisconnected, gen: 1,
		cols: 80, rows: 24, sftpPath: "/home/" + sshUser(hostID),
		lines: []sshLine{{"新会话：" + hostID, "quiet"}},
	}
	// P2-2：设置开启时新会话自动启用远程监控（连接成功后开始采样）。
	sess.monitor.on = d.app.settings.SSHRemoteMonitor
	sess.scrollbackMax = d.app.settings.SSHScrollbackLines
	if sess.scrollbackMax <= 0 {
		sess.scrollbackMax = 10000
	}
	sess.sftpFollow = true
	if d.sshLive != nil {
		sess.sftpPath = "."
	}
	sshTermGridInit(sess)
	s.sessions = append(s.sessions, sess)
	s.active = len(s.sessions) - 1
	// 新会话成为激活标签：结束分屏回到单窗（分屏创建路径会自行恢复窗格）。
	if s.splitActive() {
		s.clearSplit()
	}
	d.syncSSHRemoteMonitors()
	d.syncSSHActivePTY()
	d.invalidate()
}

func sshUser(hostID string) string { return "ops" }

// closeSSHSession 关闭会话并释放（D43）。
func (d *nativeWindow) closeSSHSession(index int) {
	s := &d.app.ssh
	if index < 0 || index >= len(s.sessions) {
		return
	}
	sess := s.sessions[index]
	delete(d.app.inventory.sshOK, "ssh:"+sess.hostID)
	delete(d.app.inventory.tests, "ssh:"+sess.hostID)
	sess.userDisconnected = true
	d.cancelSSHAutoReconnect(sess)
	sess.gen++ // 使任何在途自动重连事件失效
	d.cancelSSHWork(sess)
	if d.sshLive != nil {
		d.sshLive.disconnect(sess.id)
	}
	sess.gen++ // 使迟到事件失效
	dropped := sshDropSize(sess, true)
	// 关闭会话前确保其监控运行已停止并断开大对象引用。
	d.stopSSHRemoteMonitorRun(sess)
	sess.monitor = sshRemoteMonitorState{}
	sess.scrollback = nil
	sess.mainGrid = nil
	sess.altGrid = nil
	s.sessions = slices.Delete(s.sessions, index, index+1)
	if len(s.sessions) == 0 {
		s.active = -1
	} else if index < s.active {
		s.active--
	} else if s.active >= len(s.sessions) {
		s.active = len(s.sessions) - 1
	}
	if len(s.sessions) == 0 {
		s.clearSplit()
		d.sshBroadcastDisable()
	} else {
		d.sshPruneSplit()
	}
	d.memoryDropped(dropped, true)
	d.syncSSHRemoteMonitors()
	d.syncSSHActivePTY()
	d.invalidate()
}

func (d *nativeWindow) sshHostByID(id string) *sshHost {
	for i := range d.app.ssh.hosts {
		if d.app.ssh.hosts[i].id == id {
			return &d.app.ssh.hosts[i]
		}
	}
	return nil
}

func (d *nativeWindow) sshSessionByID(id int) *sshSession {
	for _, s := range d.app.ssh.sessions {
		if s.id == id {
			return s
		}
	}
	return nil
}

func trimSpace(s string) string {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}

// openSSHHostForm 打开新建主机表单（D40）。打开不建立会话。
func (d *nativeWindow) openSSHHostForm() {
	d.openSSHHostFormInGroup("")
}

// openSSHHostFormInGroup 打开新建主机表单并预填分组（分组右键「新建该组主机」）。
func (d *nativeWindow) openSSHHostFormInGroup(group string) {
	// 复用「新建数据库连接」底座：遮罩 + 圆角卡片 + 原生 EDIT。
	// 默认密码认证；端口 22；用户名留空（不再硬填 ops），凭据引用由字段派生。
	d.app.ssh.hostForm = sshHostForm{
		open: true, authMode: sshAuthPassword, port: "22",
		group: group, env: envTest, envSet: true,
	}
	d.openSSHHostModal()
	d.invalidate()
}

// sshFormConnect 校验并连接新主机（新增到清单并建会话）。
func (d *nativeWindow) sshFormConnect() {
	f := &d.app.ssh.hostForm
	if trimSpace(f.name) == "" || trimSpace(f.host) == "" {
		f.err = "名称和主机不能为空"
		d.invalidate()
		return
	}
	if trimSpace(f.port) == "" {
		f.port = "22"
	}
	// D63：端口与用户名校验。
	if p, err := strconv.Atoi(trimSpace(f.port)); err != nil || p < 1 || p > 65535 {
		f.err = "端口必须是 1-65535 的整数"
		d.invalidate()
		return
	}
	if trimSpace(f.user) == "" {
		f.err = "用户名不能为空"
		d.invalidate()
		return
	}
	id := f.name
	if d.sshHostByID(id) != nil {
		f.err = "主机名称已存在"
		d.invalidate()
		return
	}
	liveHost := d.sshLive != nil
	keyPath := ""
	if f.authMode == sshAuthKey && !trimSpaceHasPrefix(f.keyPath, "cred://") {
		keyPath = trimSpace(f.keyPath)
	}
	d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{
		id: id, name: f.name, host: trimSpace(f.host), port: trimSpace(f.port), user: trimSpace(f.user),
		JumpHostID: trimSpace(f.jumpHostID), credRef: f.credRef, authKind: f.authMode, keyPath: keyPath, env: sshFormEnv(f),
		Group: trimSpace(f.group), live: liveHost,
	})
	// D63：保存后写回磁盘，重开可恢复主机列表。
	if liveHost {
		if err := d.persistLiveSSHHosts(); err != nil {
			d.app.ssh.hosts = d.app.ssh.hosts[:len(d.app.ssh.hosts)-1]
			f.err = "无法保存 SSH 主机，原有配置已保留"
			d.invalidate()
			return
		}
	}
	d.app.ssh.hostForm = sshHostForm{}
	d.newSSHSession(id)
	sess := d.app.ssh.activeSession()
	if sess != nil {
		d.connectSSH(sess)
	}
	d.invalidate()
}

// sshFormCancel 取消表单（回焦，不建立会话）。
func (d *nativeWindow) sshFormCancel() {
	d.app.ssh.hostForm = sshHostForm{}
	d.invalidate()
}

// sshFormAppend 输入到当前表单字段。
func (d *nativeWindow) sshFormAppend(text string) {
	f := &d.app.ssh.hostForm
	switch f.editing {
	case "name":
		f.name += text
	case "host":
		f.host += text
	case "port":
		f.port += text
	case "user":
		f.user += text
	case "cred":
		f.credRef += text
	}
}

// sshFormBackspace 删除表单字段末字符。
func (d *nativeWindow) sshFormBackspace() {
	f := &d.app.ssh.hostForm
	del := func(s string) string { return trimLastRune(s) }
	switch f.editing {
	case "name":
		f.name = del(f.name)
	case "host":
		f.host = del(f.host)
	case "port":
		f.port = del(f.port)
	case "user":
		f.user = del(f.user)
	case "cred":
		f.credRef = del(f.credRef)
	}
}

// sshFormEnv 依据表单环境单选返回目标环境。
func sshFormEnv(f *sshHostForm) environment {
	if f.envSet {
		return f.env
	}
	if f.envProd {
		return envProd
	}
	return envTest
}

// trimSpaceHasPrefix 报告去空白后的字符串是否以 prefix 开头（避免额外 import strings）。
func trimSpaceHasPrefix(s, prefix string) bool {
	return len(trimSpace(s)) >= len(prefix) && trimSpace(s)[:len(prefix)] == prefix
}

// countHostSessions 统计该主机已有的会话数（用于标签编号）。
func (s *sshState) countHostSessions(hostID string) int {
	n := 0
	for _, sess := range s.sessions {
		if sess.hostID == hostID {
			n++
		}
	}
	return n
}

// hostOnline 报告该主机是否存在至少一个已连接会话。
func (s *sshState) hostOnline(hostID string) bool {
	for _, sess := range s.sessions {
		if sess.hostID == hostID && sess.status == sshConnected {
			return true
		}
	}
	return false
}

// closeSSHOtherSessions 关闭除 index 外的全部会话。
func (d *nativeWindow) closeSSHOtherSessions(index int) {
	if index < 0 || index >= len(d.app.ssh.sessions) {
		return
	}
	keep := d.app.ssh.sessions[index]
	closedOthers := len(d.app.ssh.sessions) > 1
	var totalDropped uint64
	for i, sess := range d.app.ssh.sessions {
		if i == index || sess == nil {
			continue
		}
		d.stopSSHRemoteMonitorRun(sess)
		sess.monitor = sshRemoteMonitorState{}
		sess.userDisconnected = true
		d.cancelSSHAutoReconnect(sess)
		sess.gen++
		d.cancelSSHWork(sess)
		if d.sshLive != nil {
			d.sshLive.disconnect(sess.id)
		}
		sess.gen++
		totalDropped += sshDropSize(sess, true)
		sess.scrollback = nil
		sess.mainGrid = nil
		sess.altGrid = nil
	}
	d.app.ssh.sessions = []*sshSession{keep}
	d.app.ssh.active = 0
	d.app.ssh.clearSplit()
	if closedOthers {
		d.memoryDropped(totalDropped, true)
	}
	d.syncSSHRemoteMonitors()
	d.syncSSHActivePTY()
	d.invalidate()
}

// closeSSHAllSessions 关闭全部会话。
func (d *nativeWindow) closeSSHAllSessions() {
	var totalDropped uint64
	for _, sess := range d.app.ssh.sessions {
		if sess == nil {
			continue
		}
		delete(d.app.inventory.sshOK, "ssh:"+sess.hostID)
		delete(d.app.inventory.tests, "ssh:"+sess.hostID)
		sess.userDisconnected = true
		d.cancelSSHAutoReconnect(sess)
		sess.gen++
		d.cancelSSHWork(sess)
		if d.sshLive != nil {
			d.sshLive.disconnect(sess.id)
		}
		sess.gen++
		d.stopSSHRemoteMonitorRun(sess)
		sess.monitor = sshRemoteMonitorState{}
		totalDropped += sshDropSize(sess, true)
		sess.scrollback = nil
		sess.mainGrid = nil
		sess.altGrid = nil
	}
	d.app.ssh.sessions = nil
	d.app.ssh.active = -1
	d.app.ssh.clearSplit()
	d.sshBroadcastDisable()
	d.sshTermBlurViewport()
	d.memoryDropped(totalDropped, true)
	d.syncSSHRemoteMonitors()
	d.syncSSHActivePTY()
	d.invalidate()
}

// openSSHSessionTabMenu 打开会话标签右键菜单（关闭当前/其他/全部）。
func (d *nativeWindow) openSSHSessionTabMenu(x, y int32) bool {
	hit, ok := d.hits.at(x, y)
	if !ok {
		return false
	}
	idx := -1
	switch hit.action.kind {
	case "ssh-sess", "ssh-sess-close":
		idx = hit.action.n
	}
	if idx < 0 {
		return false
	}
	d.sshTabCtx = idx
	d.openToolPopup("ssh-sess-ctx", box(x-1, y-1, 2, 2))
	return true
}

// sshSessionTabItems 返回会话标签右键菜单项（复制/重命名/分屏/关闭）。
func (d *nativeWindow) sshSessionTabItems() []toolPopupItem {
	s := &d.app.ssh
	items := []toolPopupItem{
		{title: "复制会话", sub: "同主机再开一个独立终端", value: "duplicate"},
		{title: "重命名标签", sub: "仅修改标签名，不改变主机", value: "rename"},
	}
	items = append(items,
		toolPopupItem{separator: true},
		toolPopupItem{title: "向右分屏", sub: "新建同主机会话并左右分屏", value: "split-right"},
		toolPopupItem{title: "向下分屏", sub: "新建同主机会话并上下分屏", value: "split-down"},
	)
	if s.splitActive() {
		items = append(items, toolPopupItem{title: "取消分屏", sub: "返回单窗，不断开会话", value: "unsplit"})
	}
	items = append(items,
		toolPopupItem{separator: true},
		toolPopupItem{title: "关闭当前标签", value: "close"},
		toolPopupItem{title: "关闭其他标签", value: "close-others"},
		toolPopupItem{title: "关闭右侧标签", value: "close-right",
			disabled: d.sshTabCtx < 0 || d.sshTabCtx >= len(s.sessions)-1},
		toolPopupItem{title: "关闭全部标签", value: "close-all"},
	)
	return items
}

// sshTabRenamePromptHook 测试注入：替代重命名输入弹窗。
var sshTabRenamePromptHook func(d *nativeWindow, index int) bool

// sshRenameSession 只修改标签标题，不改 hostID/连接/终端内容。
func (d *nativeWindow) sshRenameSession(id int, title string) bool {
	name := trimSpace(title)
	if name == "" {
		return false
	}
	sess := d.sshSessionByID(id)
	if sess == nil {
		return false
	}
	sess.title = name
	d.invalidate()
	return true
}

// sshPromptRenameTab 打开统一输入弹窗重命名标签。
func (d *nativeWindow) sshPromptRenameTab(index int) bool {
	s := &d.app.ssh
	if index < 0 || index >= len(s.sessions) {
		return false
	}
	if sshTabRenamePromptHook != nil {
		return sshTabRenamePromptHook(d, index)
	}
	sess := s.sessions[index]
	id := sess.id
	current := sess.title
	d.showModalValidated(modalInput, "重命名标签", "仅修改标签名称，不改变主机或连接。", current, "", false, "", "", "保存",
		func(value string) string {
			if trimSpace(value) == "" {
				return "标签名不能为空"
			}
			return ""
		},
		func(value string, _ bool) {
			if !d.sshRenameSession(id, value) {
				d.setToast("标签名不能为空")
			}
		})
	return d.modal.open
}

// closeSSHSessionsAfter 关闭某标签右侧的全部会话（逐个清理后收缩）。
func (d *nativeWindow) closeSSHSessionsAfter(index int) {
	s := &d.app.ssh
	if index < 0 || index >= len(s.sessions) {
		return
	}
	for i := len(s.sessions) - 1; i > index; i-- {
		d.closeSSHSession(i)
	}
}

// sshDuplicateSession 按某会话标签的归属主机再新建一个独立会话并自动连接。
func (d *nativeWindow) sshDuplicateSession(index int) {
	s := &d.app.ssh
	if index < 0 || index >= len(s.sessions) {
		return
	}
	d.sshOpenHostSession(s.sessions[index].hostID)
}
