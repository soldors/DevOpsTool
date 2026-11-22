package main

// D39–D44 · SSH 会话操作（模拟 + -live 适配器门禁）。
//
// Demo：mock 连接（延迟→已连接），首发连接触发主机密钥确认（hostKeyPrompt）。
// -live：UI 侧 ssh 适配器复用基线 ssh.Client/Manager；真实连接入口在信任、取消、
// 会话与资源释放在 G33–G42 与 UI 一起验收前保持关闭，给出明确提示。

import (
	"context"
	"fmt"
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
	if d.sshLive != nil {
		// D64：真实模式先探查主机指纹（用户动作触发），首次需确认，变更阻断。
		sess.gen++
		sess.status = sshConnecting
		sess.lines = append(sess.lines, sshLine{"正在探查 " + host.host + ":" + host.port + " 的主机指纹…", "muted"})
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
		d.invalidate()
		return
	}
	sess.status = sshConnecting
	sess.lines = append(sess.lines, sshLine{"正在连接 " + host.host + ":" + host.port + " …", "muted"})
	d.invalidate()
	d.completeMockConnect(sess, host)
}

// completeMockConnect 模拟连接完成。
func (d *nativeWindow) completeMockConnect(sess *sshSession, host *sshHost) {
	gen := sess.gen
	go func() {
		time.Sleep(400 * time.Millisecond)
		d.postToUI(func() {
			cur := d.sshSessionByID(sess.id)
			if cur == nil || cur.gen != gen {
				return // 旧代次丢弃
			}
			cur.status = sshConnected
			cur.lines = append(cur.lines, sshLine{fmt.Sprintf("已连接 %s@%s:%s（%s）。", host.user, host.host, host.port, sshAlg(host)), "good"})
			d.invalidate()
		})
	}()
}

func sshAlg(h *sshHost) string { return "ssh-ed25519" }

func (d *nativeWindow) cancelSSHWork(sess *sshSession) {
	if sess.connectCancel != nil {
		sess.connectCancel()
		sess.connectCancel = nil
	}
	sess.sftpGen++
	sess.terminalTail = nil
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
	if d.sshLive != nil {
		d.sshLive.disconnect(sess.id)
	}
	sess.status = sshDisconnected
	sess.gen++
	sess.lines = append(sess.lines, sshLine{"会话已断开。", "danger"})
	d.invalidate()
}

// reconnectSSH 重连（同会话，代次+1）。
func (d *nativeWindow) reconnectSSH() {
	sess := d.app.ssh.activeSession()
	if sess == nil {
		return
	}
	if d.sshLive != nil {
		// 真实模式：先关闭旧连接，再按已信任流程重连（代次+1）。
		d.cancelSSHWork(sess)
		d.sshLive.disconnect(sess.id)
		sess.gen++
		sess.status = sshConnecting
		sess.lines = append(sess.lines, sshLine{"重新连接中…", "muted"})
		host := d.sshHostByID(sess.hostID)
		if host == nil {
			return
		}
		d.invalidate()
		d.sshLive.inspectAndPrompt(sess, host)
		return
	}
	sess.gen++
	sess.status = sshConnecting
	sess.lines = append(sess.lines, sshLine{"重新连接中…", "muted"})
	host := d.sshHostByID(sess.hostID)
	if host == nil {
		return
	}
	d.invalidate()
	d.completeMockConnect(sess, host)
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
		id: id, hostID: hostID, title: hostID, status: sshDisconnected, gen: 1,
		cols: 80, rows: 24, sftpPath: "/home/" + sshUser(hostID),
		lines: []sshLine{{"新会话：" + hostID, "quiet"}},
	}
	if d.sshLive != nil {
		sess.sftpPath = "."
	}
	s.sessions = append(s.sessions, sess)
	s.active = len(s.sessions) - 1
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
	d.cancelSSHWork(sess)
	if d.sshLive != nil {
		d.sshLive.disconnect(sess.id)
	}
	sess.gen++ // 使迟到事件失效
	s.sessions = append(s.sessions[:index], s.sessions[index+1:]...)
	if len(s.sessions) == 0 {
		s.active = -1
	} else if index < s.active {
		s.active--
	} else if s.active >= len(s.sessions) {
		s.active = len(s.sessions) - 1
	}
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

// sshInputSubmit 提交终端输入（把命令回显到输出并给模拟响应）。
func (d *nativeWindow) sshInputSubmit() {
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected {
		return
	}
	cmd := trimSpace(sess.input)
	if cmd == "" {
		return
	}
	if d.sshLive != nil {
		// 真实模式：把整行（含换行）发送到活动会话；回显由服务端回传。
		_ = d.sshLive.writeInput(sess.id, []byte(sess.input+"\n"))
		sess.input = ""
		d.invalidate()
		return
	}
	sess.input = ""
	sess.lines = append(sess.lines, sshLine{"ops@host:~$ " + cmd, "quiet"})
	sess.lines = append(sess.lines, sshLine{simulateSSHCommand(cmd), ""})
	// 输出上限：保留最近 2000 行。
	if len(sess.lines) > 2000 {
		sess.lines = sess.lines[len(sess.lines)-2000:]
	}
	d.invalidate()
}

func simulateSSHCommand(cmd string) string {
	switch cmd {
	case "help":
		return "可用命令：ls, pwd, whoami, uptime, help（模拟）"
	case "pwd":
		return "/home/ops"
	case "whoami":
		return "ops"
	case "ls":
		return "logs  deploy  health.txt  deploy-notes.md"
	case "uptime":
		return " 11:20:00 up 42 days,  3:12,  1 user,  load average: 0.08, 0.12, 0.09"
	}
	return "bash: " + cmd + ": 模拟环境中不可用"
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
	d.app.ssh.hostForm = sshHostForm{open: true, port: "22", user: "ops", credRef: "cred://ssh/default"}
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
	d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{
		id: id, name: f.name, host: trimSpace(f.host), port: trimSpace(f.port), user: trimSpace(f.user), credRef: f.credRef, env: envTest, live: liveHost,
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

// presetSSHState 用于 D40/D41/D45 回归截图。
func (d *nativeWindow) presetSSHState(kind string) {
	s := &d.app.ssh
	sess := s.activeSession()
	switch kind {
	case "prompt":
		if sess != nil {
			sess.status = sshAwaitTrust
			s.prompt = hostKeyPrompt{open: true, hostID: sess.hostID, session: sess.id, host: "worker.example", port: "22", algorithm: "ssh-ed25519", fingerprint: "SHA256:9Kq2demoWorkerFingerprintAbCdEf1234567890"}
		}
	case "promptchanged":
		if sess != nil {
			s.prompt = hostKeyPrompt{open: true, changed: true, hostID: sess.hostID, session: sess.id, host: "worker.example", port: "22", algorithm: "ssh-ed25519", fingerprint: "SHA256:CHANGEDfingerprintZzZz9999999999999999"}
		}
	case "form":
		s.hostForm = sshHostForm{open: true, name: "new-host", host: "10.0.0.9", port: "22", user: "ops", credRef: "cred://ssh/new", editing: "host"}
	case "sftp":
		if sess != nil {
			sess.sftpOpen = true
		}
	case "disconnected":
		if sess != nil {
			sess.status = sshDisconnected
		}
	}
}
