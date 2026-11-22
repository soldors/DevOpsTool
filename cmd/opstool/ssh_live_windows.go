package main

// D63–D74 · 真实 SSH/SFTP 原生接线（桌面侧窄接口）。
//
// 复用基线服务（均已有独立测试）：
//   - ssh.Client.InspectHostKey / BeginHostKeyConfirmation  （首次指纹探查）
//   - sshcfg.Store.ConfirmPending / CancelPending            （待确认令牌）
//   - ssh.Manager.Start / Reconnect / Session.Write/Resize/Close（终端会话）
//   - ssh.BrowseManager.ListDir / Cancel                     （SFTP 目录）
//   - ssh.TransferManager.Download / Cancel                  （SFTP 下载）
//
// 本文件只做编排与事件归属：所有后台输出/终态经 postToUI 回 UI 线程，按 sshID +
// 代次归属；用户动作才发起真实连接/下载（默认 Demo 不联网）。秘密只在出站时从
// credentials.Store 解析，不进入 UI/审计。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/sshcfg"
)

// sshLive 是 -live 下的 SSH/SFTP 桥。
type sshLive struct {
	ctx      context.Context
	cancel   context.CancelFunc
	trust    *sshcfg.Store
	client   *ssh.Client
	sessions *ssh.Manager
	browse   *ssh.BrowseManager
	transfer *ssh.TransferManager
	creds    core.CredentialResolver
	audit    *audit.Service
	d        *nativeWindow
	disp     *core.Dispatcher
	unsub    func()

	mu         sync.Mutex
	uiToSSH    map[int]core.SSHID // UI 会话 id ↔ SSHID
	sshToUI    map[core.SSHID]int
	sshGen     map[core.SSHID]uint64
	transfers  map[core.TransferID]int // TransferID ↔ UI 会话 id
	browseToUI map[core.BrowseID]int   // BrowseID ↔ UI 会话 id
	pendingBrowse map[core.BrowseID]browseDelivery // 早于映射到达的目录结果
	pendingSftp   map[core.TransferID][]sftpDelivery // 早于映射到达的下载事件
	wg         sync.WaitGroup
}

// openSSHLive 打开信任存储与各服务。dir 为数据目录。
func openSSHLive(d *nativeWindow, dir string, creds core.CredentialResolver, auditSvc *audit.Service) (*sshLive, error) {
	trust, err := sshcfg.Open(filepath.Join(dir, "ssh_trust.json"))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	disp := core.NewDispatcher()
	b := &sshLive{
		ctx: ctx, cancel: cancel, trust: trust,
		client: ssh.New(trust), sessions: ssh.NewManager(trust, disp),
		browse: ssh.NewBrowseManager(trust, disp), transfer: ssh.NewTransferManager(trust, disp),
		creds: creds, audit: auditSvc, d: d, disp: disp,
		uiToSSH: map[int]core.SSHID{}, sshToUI: map[core.SSHID]int{},
		sshGen: map[core.SSHID]uint64{}, transfers: map[core.TransferID]int{},
		browseToUI: map[core.BrowseID]int{}, pendingBrowse: map[core.BrowseID]browseDelivery{},
		pendingSftp: map[core.TransferID][]sftpDelivery{},
	}
	b.unsub = disp.Subscribe(func(ev core.Event) { b.route(ev) })
	return b, nil
}

func (b *sshLive) close() {
	b.cancel()
	if b.unsub != nil {
		b.unsub()
	}
	b.sessions.Close()
	b.browse.Close()
	b.transfer.Close()
	b.wg.Wait()
}

// target 构造 core.Target（从 UI sshHost）。
func sshTarget(h *sshHost) core.Target {
	port, _ := strconv.Atoi(h.port)
	return core.Target{Host: h.host, Port: port}
}

// inspectAndPrompt 探查主机指纹并发起首次确认/变更阻断流程（D64）。
// 用户动作触发，不自动连接。返回提示状态。
func (b *sshLive) inspectAndPrompt(sess *sshSession, host *sshHost) {
	port, _ := strconv.Atoi(host.port)
	ctx, cancel := context.WithTimeout(b.ctx, 15*time.Second)
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer cancel()
		info, state, err := b.client.InspectHostKey(ctx, host.host, port)
		// ErrHostKey 表示 unknown/changed（指纹仍有效，需确认/阻断），非真正失败。
		if err != nil && !core.IsKind(err, core.ErrHostKey) {
			e := err
			b.d.postToUI(func() {
				cur := b.d.sshSessionByID(sess.id)
				if cur == nil || cur.gen != sess.gen {
					return
				}
				cur.status = sshFailed
				cur.lines = append(cur.lines, sshLine{"探查主机失败：" + sshErrText(e), "danger"})
				b.d.invalidate()
			})
			return
		}
		b.d.postToUI(func() {
			cur := b.d.sshSessionByID(sess.id)
			if cur == nil || cur.gen != sess.gen {
				return
			}
			switch state {
			case sshcfg.TrustChanged:
				// 变更：只阻断，不提供就地接受。
				b.d.app.ssh.prompt = hostKeyPrompt{
					open: true, changed: true, hostID: host.id, session: cur.id,
					host: host.host, port: host.port, algorithm: info.Algorithm, fingerprint: info.Fingerprint,
				}
				cur.status = sshAwaitTrust
				b.d.invalidate()
			case sshcfg.TrustConfirmed:
				// 已信任且指纹匹配：直接进入握手连接。
				b.d.finishInspectConnect(cur, host)
			default: // TrustUnknown 首次
				pending, perr := b.client.BeginHostKeyConfirmation(host.host, port, info)
				if perr != nil {
					cur.status = sshFailed
					cur.lines = append(cur.lines, sshLine{"无法登记指纹确认：" + sshErrText(perr), "danger"})
					b.d.invalidate()
					return
				}
				b.d.app.ssh.prompt = hostKeyPrompt{
					open: true, hostID: host.id, session: cur.id,
					host: host.host, port: host.port, algorithm: info.Algorithm, fingerprint: info.Fingerprint,
				}
				// 暫存 token 供确认使用（放在 host 上）。
				b.d.sshPendingToken[cur.id] = string(pending.Token)
				cur.status = sshAwaitTrust
				b.d.invalidate()
			}
		})
	}()
}

// confirmPrompt 用户在确认对话框点“接受”：确认令牌并以真实连接建立会话。
func (b *sshLive) confirmPrompt(sess *sshSession, token string) (bool, error) {
	if token == "" {
		return false, core.NewError(core.ErrState, "ssh.confirm", "确认令牌缺失", nil)
	}
	if _, err := b.trust.ConfirmPending(token); err != nil {
		return false, err
	}
	return true, nil
}
// startSession 以已确认信任建立真实终端会话。返回是否成功。
func (b *sshLive) startSession(sess *sshSession, host *sshHost) {
	port, _ := strconv.Atoi(host.port)
	resolver := b.creds
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	size := ssh.WindowSize{Cols: intMax(sess.cols, 80), Rows: intMax(sess.rows, 24)}
	gen := sess.gen
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		secrets, rerr := resolver.Resolve(b.ctx, core.CredentialRef(host.credRef))
		if rerr != nil {
			b.d.postToUI(func() {
				cur := b.d.sshSessionByID(sess.id)
				if cur == nil || cur.gen != gen {
					return
				}
				cur.status = sshFailed
				cur.lines = append(cur.lines, sshLine{"凭据解析失败：" + sshErrText(rerr), "danger"})
				b.d.invalidate()
			})
			return
		}
		id, _, serr := b.sessions.Start(b.ctx, target, secrets, size,
			func(sid core.SSHID, data []byte) {
				b.d.postToUI(func() { b.d.onLiveSSHOutput(sid, data) })
			},
			func(sid core.SSHID, err error) {
				b.d.postToUI(func() { b.d.onLiveSSHClosed(sid, err) })
			})
		b.d.postToUI(func() {
			cur := b.d.sshSessionByID(sess.id)
			if cur == nil || cur.gen != gen {
				return
			}
			if serr != nil {
				cur.status = sshFailed
				cur.lines = append(cur.lines, sshLine{"连接失败：" + sshErrText(serr), "danger"})
				b.d.invalidate()
				return
			}
			b.mu.Lock()
			b.uiToSSH[cur.id] = id
			b.sshToUI[id] = cur.id
			b.mu.Unlock()
			cur.sshID = string(id)
			cur.status = sshConnected
			cur.lines = append(cur.lines, sshLine{"已连接 "+host.user+"@"+host.host+":"+host.port+"。", "good"})
			b.d.invalidate()
		})
	}()
}

// writeInput 把用户输入发送到活动会话（仅活动会话）。
func (b *sshLive) writeInput(uiSessionID int, data []byte) error {
	b.mu.Lock()
	id, ok := b.uiToSSH[uiSessionID]
	b.mu.Unlock()
	if !ok {
		return core.NewError(core.ErrState, "ssh.write", "会话未连接", nil)
	}
	sess, ok := b.sessions.Get(id)
	if !ok {
		return core.NewError(core.ErrState, "ssh.write", "会话不存在", nil)
	}
	_, err := sess.Write(data)
	return err
}

// resize 调整 PTY 尺寸。
func (b *sshLive) resize(uiSessionID, cols, rows int) {
	b.mu.Lock()
	id, ok := b.uiToSSH[uiSessionID]
	b.mu.Unlock()
	if !ok {
		return
	}
	if sess, ok := b.sessions.Get(id); ok {
		_ = sess.Resize(cols, rows)
	}
}

// disconnect 关闭后端会话并清理映射。
func (b *sshLive) disconnect(uiSessionID int) {
	b.mu.Lock()
	id, ok := b.uiToSSH[uiSessionID]
	if ok {
		delete(b.uiToSSH, uiSessionID)
		delete(b.sshToUI, id)
	}
	b.mu.Unlock()
	if ok {
		if sess, ok2 := b.sessions.Get(id); ok2 {
			_ = sess.Close()
		}
	}
}

// listDir 发起 SFTP 目录浏览（可取消，按 BrowseID + 代次归属，结果经事件路由）。
func (b *sshLive) listDir(sess *sshSession, host *sshHost, path string) {
	port, _ := strconv.Atoi(host.port)
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	resolver := b.creds
	ref := host.credRef
	uiID := sess.id
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		secrets, rerr := resolver.Resolve(b.ctx, core.CredentialRef(ref))
		if rerr != nil {
			b.d.postToUI(func() {
				cur := b.d.sshSessionByID(uiID)
				if cur == nil {
					return
				}
				cur.sftpEntries = nil
				b.d.setToast("目录读取失败：" + sshErrText(rerr))
				b.d.invalidate()
			})
			return
		}
		id, berr := b.browse.ListDir(b.ctx, target, secrets, path)
		if berr != nil {
			b.d.postToUI(func() {
				cur := b.d.sshSessionByID(uiID)
				if cur == nil {
					return
				}
				cur.sftpEntries = nil
				b.d.setToast("目录读取失败：" + sshErrText(berr))
				b.d.invalidate()
			})
			return
		}
		b.mu.Lock()
		b.browseToUI[id] = uiID
		pend, hasPend := b.pendingBrowse[id]
		if hasPend {
			delete(b.pendingBrowse, id)
			delete(b.browseToUI, id)
		}
		b.mu.Unlock()
		if hasPend {
			b.d.postToUI(func() { b.d.onLiveBrowseDone(uiID, pend.listing, pend.state, pend.err) })
		}
	}()
}

// route 把服务事件回投 UI（在发布 goroutine 上执行，必须轻量）。
func (b *sshLive) route(ev core.Event) {
	switch ev.Kind {
	case core.EventBrowse:
		if ev.State == "loading" {
			return // 非终态，不消费映射
		}
		payload, _ := ev.Payload.(*ssh.DirListing)
		deliv := browseDelivery{listing: payload, state: ev.State, err: ev.Err}
		uiID, ok := b.takeBrowse(core.BrowseID(ev.ID), deliv)
		if !ok {
			return
		}
		b.d.postToUI(func() { b.d.onLiveBrowseDone(uiID, deliv.listing, deliv.state, deliv.err) })
	case core.EventSFTP:
		var outcome *ssh.TransferOutcome
		var prog *ssh.TransferProgress
		switch p := ev.Payload.(type) {
		case *ssh.TransferOutcome:
			outcome = p
		case *ssh.TransferProgress:
			prog = p
		}
		deliv := sftpDelivery{id: core.TransferID(ev.ID), state: ev.State, outcome: outcome, prog: prog, err: ev.Err}
		uiID, ok := b.takeTransfer(deliv.id, deliv)
		if !ok {
			return
		}
		b.d.postToUI(func() { b.d.onLiveTransferState(uiID, deliv.id, deliv.state, deliv.outcome, deliv.prog, deliv.err) })
	}
}

// browseDelivery 是一次目录终态投递。
type browseDelivery struct {
	listing *ssh.DirListing
	state   string
	err     *core.Error
}

// takeBrowse 若已注册映射则返回 UI 会话；否则暂存结果等待映射（防止竞态丢事件）。
func (b *sshLive) takeBrowse(id core.BrowseID, deliv browseDelivery) (int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ui, ok := b.browseToUI[id]
	if !ok {
		b.pendingBrowse[id] = deliv
		return 0, false
	}
	delete(b.browseToUI, id)
	return ui, true
}

// sftpDelivery 是一次下载事件投递。
type sftpDelivery struct {
	id      core.TransferID
	state   string
	outcome *ssh.TransferOutcome
	prog    *ssh.TransferProgress
	err     *core.Error
}

// takeTransfer 若已注册映射则返回 UI 会话；否则缓存事件等待映射。
func (b *sshLive) takeTransfer(id core.TransferID, deliv sftpDelivery) (int, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ui, ok := b.transfers[id]
	if !ok {
		b.pendingSftp[id] = append(b.pendingSftp[id], deliv)
		return 0, false
	}
	return ui, true
}

// download 发起下载（保存对话框确认后调用）。
func (b *sshLive) download(sess *sshSession, host *sshHost, remotePath, localPath string) (core.TransferID, error) {
	port, _ := strconv.Atoi(host.port)
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	secrets, err := b.creds.Resolve(b.ctx, core.CredentialRef(host.credRef))
	if err != nil {
		return "", err
	}
	gen := sess.sftpGen
	id, derr := b.transfer.Download(b.ctx, target, secrets, remotePath, localPath,
		func(p ssh.TransferProgress) {
			b.d.postToUI(func() {
				cur := b.d.sshSessionByID(sess.id)
				if cur == nil || cur.sftpGen != gen {
					return
				}
				if cur.sftpTrans != nil && p.Total > 0 {
					cur.sftpTrans.progress = float64(p.Bytes) / float64(p.Total)
					b.d.invalidate()
				}
			})
		})
	if derr != nil {
		return "", derr
	}
	b.mu.Lock()
	b.transfers[id] = sess.id
	pend := b.pendingSftp[id]
	delete(b.pendingSftp, id)
	b.mu.Unlock()
	for _, deliv := range pend {
		b.d.postToUI(func() { b.d.onLiveTransferState(sess.id, deliv.id, deliv.state, deliv.outcome, deliv.prog, deliv.err) })
	}
	return id, nil
}

// cancelTransfer 取消下载。
func (b *sshLive) cancelTransfer(id core.TransferID) { b.transfer.Cancel(id) }

// transferOfSession 返回该 UI 会话当前进行中的 TransferID（若有）。
func (b *sshLive) transferOfSession(uiID int) (core.TransferID, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for tid, sid := range b.transfers {
		if sid == uiID {
			return tid, true
		}
	}
	return "", false
}

// sshErrText 提取 core.Error 的可读文案（不含秘密）。
func sshErrText(err error) string {
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce.Message
	}
	return err.Error()
}

// sshHostRecord 是真实主机持久化记录（不含秘密，只存凭据引用）。
type sshHostRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	Port    string `json:"port"`
	User    string `json:"user"`
	CredRef string `json:"credRef"`
	Env     string `json:"env"`
}

// loadLiveSSHHosts 从 data dir 的 ssh_hosts.json 恢复真实主机；缺失时写入默认示例并可复位。
func (d *nativeWindow) loadLiveSSHHosts(dir string) {
	path := filepath.Join(dir, "ssh_hosts.json")
	data, err := os.ReadFile(path)
	var recs []sshHostRecord
	if err == nil {
		_ = json.Unmarshal(data, &recs)
	}
	if len(recs) == 0 {
		recs = []sshHostRecord{
			{ID: "live-worker", Name: "worker-loopback", Host: "127.0.0.1", Port: "2222", User: "ops", CredRef: "cred://ssh/worker", Env: "test"},
		}
		_ = saveSSHHosts(path, recs)
	}
	d.app.ssh.hosts = d.app.ssh.hosts[:0]
	for _, r := range recs {
		d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{
			id: r.ID, name: r.Name, host: r.Host, port: r.Port, user: r.User,
			credRef: r.CredRef, env: parseEnv(r.Env), live: true,
		})
	}
	d.app.ssh.sessions = nil
	d.app.ssh.active = -1
	d.sshPendingToken = map[int]string{}
}

// saveSSHHosts 原子写 ssh_hosts.json。
func saveSSHHosts(path string, recs []sshHostRecord) error {
	data, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// persistLiveSSHHosts 把当前主机清单写回磁盘（保存后重开恢复）。
func (d *nativeWindow) persistLiveSSHHosts() {
	if d.liveDataDir == "" {
		return
	}
	recs := make([]sshHostRecord, 0, len(d.app.ssh.hosts))
	for _, h := range d.app.ssh.hosts {
		envKey := "test"
		if h.env == envProd {
			envKey = "prod"
		}
		recs = append(recs, sshHostRecord{ID: h.id, Name: h.name, Host: h.host, Port: h.port, User: h.user, CredRef: h.credRef, Env: envKey})
	}
	_ = saveSSHHosts(filepath.Join(d.liveDataDir, "ssh_hosts.json"), recs)
}

func parseEnv(s string) environment {
	if s == "prod" {
		return envProd
	}
	return envTest
}

// intMax 返回两 int 的较大者。
func intMax(a, b int) int {
	if a > b {
		return a
	}
	return b
}
