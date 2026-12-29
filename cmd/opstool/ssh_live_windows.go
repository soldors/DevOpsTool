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
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/sshcfg"

	gossh "golang.org/x/crypto/ssh"
)

// sshLive 是 -live 下的 SSH/SFTP 桥。
type sshLive struct {
	hostsMu  sync.RWMutex
	hosts    []sshHost
	ctx      context.Context
	cancel   context.CancelFunc
	trust    *sshcfg.Store
	client   *ssh.Client
	sessions *ssh.Manager
	browse   *ssh.BrowseManager
	transfer *ssh.TransferManager
	tunnels  *ssh.TunnelManager
	creds    core.CredentialResolver
	audit    *audit.Service
	d        *nativeWindow
	unsub    func()

	// 任务中心（G-TC-M1）：持久下载任务存储与应用数据目录下的
	// sftp-downloads。初始化失败时保留 SSH 终端与目录浏览（legacy
	// DownloadOpts 直发仍可用），持久下载入口经 taskCenterErr 明确阻止。
	taskStore     *ssh.TaskStore
	taskCenterErr error
	taskHosts     map[string]sshHost // TaskID → 登记时主机（审计归属）

	mu         sync.Mutex
	uiToSSH    map[int]core.SSHID
	transfers  map[core.TransferID]transferOwner
	browseToUI map[core.BrowseID]browseOwner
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
		creds: creds, audit: auditSvc, d: d,
		uiToSSH: map[int]core.SSHID{}, transfers: map[core.TransferID]transferOwner{},
		browseToUI: map[core.BrowseID]browseOwner{},
		taskHosts:  map[string]sshHost{},
	}
	b.tunnels = ssh.NewTunnelManager(trust, disp, b.dialTunnelHost, filepath.Join(dir, "ssh_tunnels.json"))
	core.RegisterSSHTunnelResolver(b.tunnels)
	// G-TC-M1：持久下载任务存储（应用数据目录下 sftp-downloads）。
	// 初始化失败（含单写者冲突）不拖垮 SSH 终端与目录浏览——legacy
	// DownloadOpts 直发保留；持久下载入口经 taskCenterErr 明确阻止。
	store, terr := ssh.OpenTaskStore(filepath.Join(dir, "sftp-downloads"))
	if terr != nil {
		b.taskCenterErr = terr
	} else {
		mgr, merr := ssh.NewTransferManagerWithStore(trust, disp, store)
		if merr != nil {
			store.Close()
			b.taskCenterErr = merr
		} else {
			b.taskStore = store
			b.transfer = mgr
			// G-TC-M4：持久任务的单一终态审计路径（RefID=TransferID、
			// CorrID=TaskID；RecordOnce 幂等，审计暂不可用保留待对账）。
			mgr.AttachAudit(b.taskAuditWrite())
			// G-TC-M4：冷重开补写待对账尝试（幂等；审计不可用时不影响
			// 任务与文件结果，待对账状态持久保留）。后台执行不阻塞启动。
			b.wg.Add(1)
			go func() {
				defer b.wg.Done()
				if _, err := mgr.ReconcileAudit(b.taskAuditWrite()); err != nil && b.d != nil {
					msg := sshErrText(err)
					b.d.postToUI(func() { b.d.setToast("审计对账部分失败：" + msg) })
				}
			}()
		}
	}
	b.unsub = disp.Subscribe(func(ev core.Event) { b.route(ev) })
	return b, nil
}

func (b *sshLive) close() {
	b.cancel()
	core.UnregisterSSHTunnelResolver(b.tunnels)
	if b.tunnels != nil {
		_ = b.tunnels.Close()
	}
	b.wg.Wait()
	b.sessions.Close()
	b.browse.Close()
	b.transfer.Close()
	if b.taskStore != nil {
		b.taskStore.Close() // 释放单写者锁（重开可接管）
	}
	if b.unsub != nil {
		b.unsub()
	}
}

func (b *sshLive) connectionAttempt(sess *sshSession) (context.Context, context.CancelFunc) {
	if sess.connectCancel != nil {
		sess.connectCancel()
	}
	ctx, cancel := context.WithTimeout(b.ctx, 90*time.Second)
	sess.connectCancel = cancel
	return ctx, cancel
}

// inspectAndPrompt 探查主机指纹并发起首次确认/变更阻断流程（D64）。
// 用户动作触发，不自动连接。返回提示状态。
func (b *sshLive) inspectAndPrompt(sess *sshSession, selected *sshHost) {
	host := *selected
	if host.JumpHostID != "" {
		b.d.finishInspectConnect(sess, &host)
		return
	}
	uiID, gen := sess.id, sess.gen
	port, _ := strconv.Atoi(host.port)
	ctx, cancel := b.connectionAttempt(sess)
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer cancel()
		info, state, err := b.client.InspectHostKey(ssh.WithDialOptions(ctx, ssh.DialOptions{LegacyCrypto: host.LegacyCrypto}), host.host, port)
		// ErrHostKey 表示 unknown/changed（指纹仍有效，需确认/阻断），非真正失败。
		if err != nil && !core.IsKind(err, core.ErrHostKey) {
			e := err
			b.d.postToUI(func() {
				cur := b.d.sshSessionByID(uiID)
				if cur == nil || cur.gen != gen {
					return
				}
				cur.status = sshFailed
				cur.lines = append(cur.lines, sshLine{"探查主机失败：" + sshErrText(e), "danger"})
				b.d.invalidateSSHOutput()
			})
			return
		}
		b.d.postToUI(func() {
			cur := b.d.sshSessionByID(uiID)
			if cur == nil || cur.gen != gen {
				return
			}
			if state != sshcfg.TrustConfirmed && b.d.app.ssh.prompt.open && b.d.app.ssh.prompt.session != uiID {
				b.d.rejectHostKey()
			}
			switch state {
			case sshcfg.TrustChanged:
				// 变更：只阻断，不提供就地接受。
				b.d.app.ssh.prompt = hostKeyPrompt{
					open: true, changed: true, hostID: host.id, session: cur.id,
					host: host.host, port: host.port, algorithm: info.Algorithm, fingerprint: info.Fingerprint,
				}
				cur.status = sshAwaitTrust
				b.d.presentHostKey()
				b.d.invalidateSSHOutput()
			case sshcfg.TrustConfirmed:
				// 已信任且指纹匹配：直接进入握手连接。
				b.d.finishInspectConnect(cur, &host)
			default: // TrustUnknown 首次
				pending, perr := b.client.BeginHostKeyConfirmation(host.host, port, info)
				if perr != nil {
					cur.status = sshFailed
					cur.lines = append(cur.lines, sshLine{"无法登记指纹确认：" + sshErrText(perr), "danger"})
					b.d.invalidateSSHOutput()
					return
				}
				b.d.app.ssh.prompt = hostKeyPrompt{
					open: true, hostID: host.id, session: cur.id,
					host: host.host, port: host.port, algorithm: info.Algorithm, fingerprint: info.Fingerprint,
				}
				// 暫存 token 供确认使用（放在 host 上）。
				b.d.sshPendingToken[cur.id] = string(pending.Token)
				cur.status = sshAwaitTrust
				b.d.presentHostKey()
				b.d.invalidateSSHOutput()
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
func (b *sshLive) startSession(sess *sshSession, selected *sshHost) {
	host := *selected
	port, _ := strconv.Atoi(host.port)
	resolver := b.creds
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	if b.d.app.ssh.activeSession() == sess {
		b.d.syncSSHActivePTY()
	}
	size := ssh.WindowSize{Cols: sess.cols, Rows: sess.rows}
	uiID, gen := sess.id, sess.gen
	ctx, cancel := b.connectionAttempt(sess)
	started := time.Now()
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		defer cancel()
		var secrets core.Secrets
		var rerr error
		if host.authKind == sshAuthAgent {
			secrets = core.Secrets{"username": host.user, "authMode": "agent"}
		} else {
			secrets, rerr = resolver.Resolve(ctx, core.CredentialRef(host.credRef))
		}
		if rerr != nil {
			b.d.postToUI(func() {
				cur := b.d.sshSessionByID(uiID)
				if cur == nil || cur.gen != gen {
					return
				}
				cur.status = sshFailed
				cur.lines = append(cur.lines, sshLine{"凭据解析失败：" + sshErrText(rerr), "danger"})
				b.d.invalidateSSHOutput()
			})
			return
		}
		opts, oerr := b.hostDialOptions(ctx, host)
		if oerr != nil {
			b.d.postToUI(func() {
				cur := b.d.sshSessionByID(uiID)
				if cur == nil || cur.gen != gen {
					return
				}
				cur.status = sshFailed
				cur.lines = append(cur.lines, sshLine{"跳板机配置错误：" + sshErrText(oerr), "danger"})
				b.d.invalidateSSHOutput()
			})
			return
		}
		ctx = ssh.WithDialOptions(ctx, opts)
		id, session, serr := b.sessions.Start(ctx, target, secrets, size,
			func(_ core.SSHID, data []byte) {
				b.d.postToUI(func() { b.d.onLiveSSHOutput(uiID, gen, data) })
			},
			func(sid core.SSHID, err error) {
				b.recordSSH(sid, host, started, err)
				b.d.postToUI(func() { b.d.onLiveSSHClosed(uiID, gen, sid, err) })
			})
		if serr == nil {
			b.mu.Lock()
			active := ctx.Err() == nil
			if active {
				b.uiToSSH[uiID] = id
			}
			b.mu.Unlock()
			if !active {
				_ = session.Close()
				return
			}
		} else {
			b.recordSSH(id, host, started, serr)
		}
		b.d.postToUI(func() {
			cur := b.d.sshSessionByID(uiID)
			if cur == nil || cur.gen != gen || cur.status != sshConnecting {
				return
			}
			if serr != nil {
				var pe *ssh.HostKeyPromptError
				if errors.As(serr, &pe) && !b.d.app.ssh.prompt.open {
					pr := hostKeyPrompt{open: true, changed: pe.State == sshcfg.TrustChanged, hostID: host.id, session: cur.id, host: pe.Host, port: strconv.Itoa(pe.Port), algorithm: pe.Algorithm, fingerprint: pe.Fingerprint}
					if !pr.changed {
						pending, e := b.client.BeginHostKeyConfirmation(pe.Host, pe.Port, pe.HostKeyInfo)
						if e != nil {
							cur.status = sshFailed
							b.d.setToast(sshErrText(e))
							b.d.invalidate()
							return
						}
						b.d.sshPendingToken[cur.id] = string(pending.Token)
					}
					b.d.app.ssh.prompt = pr
					cur.status = sshAwaitTrust
					b.d.presentHostKey()
					b.d.invalidateSSHOutput()
					return
				}
				cur.status = sshFailed
				cur.lines = append(cur.lines, sshLine{"连接失败：" + sshErrText(serr), "danger"})
				b.d.invalidateSSHOutput()
				return
			}
			cur.sshID = string(id)
			cur.status = sshConnected
			b.d.sshConnectionReady(cur, host)
			// 真实会话建立后按设置挂载心跳保活（重连后的新代次同样走这里）。
			if sec := effectiveSSHKeepaliveSec(host.KeepaliveSec, b.d.app.settings.SSHKeepaliveSec); sec > 0 {
				if liveSess, ok := b.sessions.Get(id); ok {
					liveSess.StartKeepalive(time.Duration(sec)*time.Second, nil)
				}
			}
			if cur.cols != size.Cols || cur.rows != size.Rows {
				b.resize(cur.id, cur.cols, cur.rows)
			}
			cur.autoReconnectTries = 0
			cur.userDisconnected = false
			cur.lines = append(cur.lines, sshLine{"已连接 " + host.user + "@" + host.host + ":" + host.port + "。", "good"})
			if b.d.textTargetKind != "ssh-host-filter" && b.d.sshShouldAutoFocusOnConnect(cur) {
				b.d.sshTermFocusViewport(cur)
			}
			b.d.invalidateSSHOutput()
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
	}
	b.mu.Unlock()
	if ok {
		if sess, ok2 := b.sessions.Get(id); ok2 {
			_ = sess.Close()
		}
	}
}

type browseOwner struct {
	uiID, generation int
}

type transferOwner struct {
	uiID    int
	gen     int
	host    sshHost
	started time.Time
	taskID  string // G-TC-M1：持久任务身份（空 = legacy DownloadOpts 直发）
}

// activeClient 返回 UI 会话当前已连接终端会话的底层 SSH 客户端，供目录浏览
// 复用以免去重复握手；未连接或已关闭返回 nil（浏览回退独立拨号）。
func (b *sshLive) activeClient(uiID int) *gossh.Client {
	b.mu.Lock()
	id, ok := b.uiToSSH[uiID]
	b.mu.Unlock()
	if !ok {
		return nil
	}
	sess, ok := b.sessions.Get(id)
	if !ok {
		return nil
	}
	return sess.MonitorClient()
}

func (b *sshLive) listDir(sess *sshSession, host *sshHost, path string) {
	port, _ := strconv.Atoi(host.port)
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	snapshot := *host
	owner := browseOwner{uiID: sess.id, generation: sess.sftpGen}
	if sess.sftpCancel != nil {
		sess.sftpCancel()
	}
	ctx, cancel := context.WithCancel(b.ctx)
	sess.sftpCancel = cancel
	scope := sess.sshID
	reuse := b.activeClient(sess.id)
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		ctx, secrets, err := b.transferAuth(ctx, snapshot)
		if err == nil {
			b.mu.Lock()
			if scope != "" && string(b.uiToSSH[owner.uiID]) != scope {
				b.mu.Unlock()
				return
			}
			id, startErr := b.browse.ListDirWithClient(ctx, target, secrets, path, scope, reuse)
			if startErr == nil {
				b.browseToUI[id] = owner
			}
			b.mu.Unlock()
			err = startErr
		}
		if err != nil {
			cancel()
			b.d.postToUI(func() { b.d.onLiveBrowseDone(owner, nil, "failed", err) })
		}
	}()
}

func (b *sshLive) route(ev core.Event) {
	switch ev.Kind {
	case core.EventBrowse:
		if ev.State == "loading" {
			return
		}
		id := core.BrowseID(ev.ID)
		b.mu.Lock()
		owner, ok := b.browseToUI[id]
		delete(b.browseToUI, id)
		b.mu.Unlock()
		if ok {
			listing, _ := ev.Payload.(*ssh.DirListing)
			var err error
			if ev.Err != nil {
				err = ev.Err
			}
			b.d.postToUI(func() { b.d.onLiveBrowseDone(owner, listing, ev.State, err) })
		}
	case core.EventSFTP:
		id := core.TransferID(ev.ID)
		b.mu.Lock()
		owner, ok := b.transfers[id]
		if ev.State != "running" {
			delete(b.transfers, id)
		}
		b.mu.Unlock()
		if !ok {
			return
		}
		host := owner.host
		// G-TC-M4：持久任务的终态审计走 AttachAudit 单一路径（CorrID=
		// TaskID + 尝试序号 + 待对账合并）；legacy 直发沿用本处。
		if owner.taskID == "" {
			if rec, terminal := audit.RecordForSFTPAsset(ev, auditSSHTarget(host), core.AssetID(host.id), auditSSHEnv(host), owner.started); terminal {
				b.record(rec)
			}
		}
		outcome, _ := ev.Payload.(*ssh.TransferOutcome)
		progress, _ := ev.Payload.(*ssh.TransferProgress)
		b.d.postToUI(func() { b.d.onLiveTransferState(owner.uiID, id, ev.State, outcome, progress, ev.Err, owner.gen) })
	}
}

func (b *sshLive) download(sess *sshSession, host *sshHost, remotePath, localPath string, overwrite bool) (core.TransferID, error) {
	port, _ := strconv.Atoi(host.port)
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	ctx, secrets, err := b.transferAuth(b.ctx, *host)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	id, err := b.transfer.DownloadOpts(ctx, target, secrets, remotePath, localPath, ssh.DownloadOptions{Overwrite: overwrite}, nil)
	if err != nil {
		return "", err
	}
	sess.sftpTrans.id = id
	b.transfers[id] = transferOwner{uiID: sess.id, gen: sess.gen, host: *host, started: time.Now()}
	return id, nil
}

func (b *sshLive) cancelTransfer(id core.TransferID) { b.transfer.Cancel(id) }

// upload 发起真实 SFTP 上传（流式、进度与审计事件经 EventSFTP 回投）。
func (b *sshLive) upload(sess *sshSession, host *sshHost, localPath, remotePath string, overwrite bool) (core.TransferID, error) {
	port, _ := strconv.Atoi(host.port)
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	ctx, secrets, err := b.transferAuth(b.ctx, *host)
	if err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	id, err := b.transfer.Upload(ctx, target, secrets, localPath, remotePath,
		ssh.UploadOpts{Overwrite: overwrite}, nil)
	if err != nil {
		return "", err
	}
	b.transfers[id] = transferOwner{uiID: sess.id, gen: sess.gen, host: *host, started: time.Now()}
	return id, nil
}

// downloadTask 以持久任务发起下载（G-TC-M1）：冻结资产/远端/目标/覆盖
// 授权登记任务（TaskID 落盘），启动第 1 次尝试。持久化失败返回明确错
// 误，调用方阻止本次传输。返回 TransferID 与 TaskID（界面事件关联）。
func (b *sshLive) downloadTask(sess *sshSession, host *sshHost, remotePath, localPath string,
	overwrite bool) (core.TransferID, string, error) {
	return b.downloadTaskWithFingerprint(sess, host, remotePath, localPath, overwrite, "")
}

// downloadTaskWithFingerprint 同 downloadTask，但携带覆盖确认时读取的
// 目标指纹（G-TC-FIX2；目标不存在时为空）——内核提交前复核目标仍与确
// 认时一致才放行。
func (b *sshLive) downloadTaskWithFingerprint(sess *sshSession, host *sshHost, remotePath, localPath string,
	overwrite bool, confirmedFingerprint string) (core.TransferID, string, error) {
	if b.taskCenterErr != nil {
		return "", "", b.taskCenterErr
	}
	port, _ := strconv.Atoi(host.port)
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	ctx, secrets, err := b.transferAuth(b.ctx, *host)
	if err != nil {
		return "", "", err
	}
	spec := ssh.NewTransferTaskSpec(core.AssetID(host.id), target, remotePath, localPath, overwrite)
	// G-TC-FIX2：覆盖授权绑定用户确认时看到的文件。
	spec.TargetFingerprint = confirmedFingerprint
	// G-TC-FIX3：登记时冻结审计环境归属——即时审计与冷重开补写均依据
	// 该归属，不依赖 UI 主机清单加载时机，也不随主机编辑改写历史。
	spec.Environment = auditSSHEnv(*host)
	id, err := b.transfer.DownloadTask(ctx, spec, secrets, nil)
	if err != nil {
		return "", spec.TaskID, err
	}
	b.mu.Lock()
	b.transfers[id] = transferOwner{uiID: sess.id, gen: sess.gen, host: *host, started: time.Now(), taskID: spec.TaskID}
	b.taskHosts[spec.TaskID] = *host
	b.mu.Unlock()
	return id, spec.TaskID, nil
}

// taskAttribution 返回任务的审计资产/环境归属（G-TC-FIX3）：即时路径
// 用登记时主机；冷重开补写用任务冻结 spec 持久化的归属（不依赖 UI 主
// 机清单的加载时机，也不用编辑后的主机配置改写历史）。known=false 表示
// 记录缺少环境证据（旧格式）——调用方保留待对账并明确原因，不得默认
// 记为测试环境。
func (b *sshLive) taskAttribution(taskID string) (core.AssetID, core.Environment, bool) {
	b.mu.Lock()
	host, ok := b.taskHosts[taskID]
	b.mu.Unlock()
	if ok {
		return core.AssetID(host.id), auditSSHEnv(host), true
	}
	if b.transfer != nil {
		if view, ok := b.transfer.TaskView(taskID); ok {
			if view.Environment != "" {
				return view.AssetID, view.Environment, true
			}
		}
	}
	return "", "", false
}

// taskAuditWrite 是持久任务的审计写入回调（G-TC-M4）：RefID=TransferID、
// CorrID=TaskID、Attempt 为尝试序号；经 RecordOnce 幂等（唯一终态记录）。
// 审计暂不可用时返回错误，待对账状态由任务记录持久保留，重开补写。
func (b *sshLive) taskAuditWrite() ssh.TaskAuditWriteFunc {
	return func(req ssh.TaskAuditRequest) (bool, error) {
		if b.audit == nil {
			// G-TC-M4：审计暂不可用必须返回错误——内核据此保留待对账
			// 状态（不预置 AuditWritten），恢复后补写。
			return false, core.NewError(core.ErrStorage, "sftp.audit",
				"审计服务不可用，保留待对账状态", nil)
		}
		ev := core.Event{Kind: core.EventSFTP, ID: req.TransferID, State: req.State,
			CorrID: req.TaskID, Attempt: req.Attempt}
		if req.ErrKind != "" {
			ev.Err = &core.Error{Kind: core.ErrorKind(req.ErrKind), Op: "sftp.download", Message: req.ErrMessage}
		}
		ev.Payload = &ssh.TransferOutcome{
			TransferID: core.TransferID(req.TransferID), RemotePath: req.RemotePath,
			LocalPath: req.LocalPath, Bytes: req.Bytes, Elapsed: req.Elapsed,
			CompletedAt: req.FinishedAt, TaskID: req.TaskID, AttemptIndex: req.Attempt,
		}
		assetID, env, known := b.taskAttribution(req.TaskID)
		if !known {
			// G-TC-FIX3：旧记录缺少环境证据——保留待对账并明确原因，
			// 不默认记为测试环境。
			return false, core.NewError(core.ErrStorage, "sftp.audit",
				"任务缺少环境归属证据，保留待对账", nil)
		}
		rec, ok := audit.RecordForSFTPAsset(ev, req.Target, assetID, env, req.StartedAt)
		if !ok {
			return false, nil
		}
		appended, err := b.audit.RecordOnce(rec)
		if appended {
			b.d.postToUI(func() {
				b.d.prependAuditHistory(auditHistoryEntry(rec))
				b.d.invalidate()
			})
		}
		return appended, err
	}
}

func (b *sshLive) recordSSH(id core.SSHID, host sshHost, started time.Time, err error) {
	ev := core.Event{Kind: core.EventSSH, ID: string(id), State: "closed"}
	errors.As(err, &ev.Err)
	if rec, ok := audit.RecordForSSHAsset(ev, auditSSHTarget(host), core.AssetID(host.id), auditSSHEnv(host), started); ok {
		b.record(rec)
	}
}

func auditSSHTarget(host sshHost) string {
	return net.JoinHostPort(host.host, host.port)
}

func auditSSHEnv(host sshHost) core.Environment {
	switch host.env {
	case envProd, envTest, envDev, envCustom:
		return core.Environment(envCanonical(host.env))
	default:
		return ""
	}
}

func (b *sshLive) record(rec audit.Record) {
	if b.audit == nil {
		return
	}
	appended, err := b.audit.RecordOnce(rec)
	if appended {
		b.d.postToUI(func() {
			b.d.prependAuditHistory(auditHistoryEntry(rec))
			b.d.invalidate()
		})
	} else if err != nil {
		b.d.postToUI(func() { b.d.setToast("无法写入审计记录"); b.d.invalidate() })
	}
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
	ID           string `json:"id"`
	Name         string `json:"name"`
	Host         string `json:"host"`
	Port         string `json:"port"`
	User         string `json:"user"`
	CredRef      string `json:"credRef"`
	AuthKind     string `json:"authKind,omitempty"` // password / key（旧档缺省按 password）
	KeyPath      string `json:"keyPath,omitempty"`  // 私钥路径（非秘密；口令在凭据存储）
	Env          string `json:"env"`
	Group        string `json:"group,omitempty"`
	LegacyCrypto bool   `json:"legacyCrypto,omitempty"`
	JumpHostID   string `json:"jumpHostId,omitempty"`
	KeepaliveSec int    `json:"keepaliveSec,omitempty"`
	ForwardAgent bool   `json:"forwardAgent,omitempty"`
}

// loadLiveSSHHosts 从 data dir 的 ssh_hosts.json 恢复真实主机。
func (d *nativeWindow) loadLiveSSHHosts(dir string) {
	path := filepath.Join(dir, "ssh_hosts.json")
	data, err := os.ReadFile(path)
	var recs []sshHostRecord
	d.sshHostsErr = nil
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err == nil:
		err = json.Unmarshal(data, &recs)
		d.sshHostsErr = err
	default:
		d.sshHostsErr = err
	}
	if d.sshHostsErr != nil {
		d.setToast("无法读取 SSH 主机文件")
		return
	}
	if d.sshLive != nil {
		defer d.sshLive.refreshHosts()
	}
	d.app.ssh.hosts = d.app.ssh.hosts[:0]
	legacy := sshHostRecord{ID: "live-worker", Name: "worker-loopback", Host: "127.0.0.1",
		Port: "2222", User: "ops", CredRef: "cred://ssh/worker", Env: "test"}
	for _, r := range recs {
		if r == legacy && !d.hasSavedSSHCredential(legacy.CredRef) {
			continue
		}
		d.app.ssh.hosts = append(d.app.ssh.hosts, sshHost{
			id: r.ID, name: r.Name, host: r.Host, port: r.Port, user: r.User,
			credRef: r.CredRef, authKind: r.AuthKind, keyPath: r.KeyPath, env: parseEnv(r.Env),
			Group: r.Group, JumpHostID: r.JumpHostID, LegacyCrypto: r.LegacyCrypto,
			KeepaliveSec: r.KeepaliveSec, ForwardAgent: r.ForwardAgent, live: true,
		})
	}
}

func (d *nativeWindow) initializeSSHHosts(dir string) {
	d.app.ssh.hosts = nil
	d.loadLiveSSHHosts(dir)
	d.loadSSHSidebar()
	d.app.ssh.hostSel = -1
	d.app.ssh.sessions = nil
	d.app.ssh.active = -1
	d.app.ssh.clearSplit()
	d.sshPendingToken = map[int]string{}
}

func (d *nativeWindow) hasSavedSSHCredential(ref string) bool {
	if d.live != nil && d.live.creds != nil {
		for _, entry := range d.live.creds.List() {
			if string(entry.Ref) == ref {
				return true
			}
		}
	}
	return false
}

// saveSSHHosts 原子写 ssh_hosts.json。
func saveSSHHosts(path string, recs []sshHostRecord) error {
	return saveSSHJSON(path, recs)
}

func saveSSHJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".ssh-hosts-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

// persistLiveSSHHosts 把当前主机清单写回磁盘（保存后重开恢复）。
func (d *nativeWindow) persistLiveSSHHosts() error {
	if d.sshHostsErr != nil {
		return d.sshHostsErr
	}
	if d.liveDataDir == "" {
		return nil
	}
	err := d.saveSSHHostList(d.app.ssh.hosts)
	if err == nil && d.sshLive != nil {
		d.sshLive.refreshHosts()
	}
	return err
}

// sshHostRecords 把内存主机清单转换成持久化记录（不含任何秘密）。
func sshHostRecords(hosts []sshHost) []sshHostRecord {
	recs := make([]sshHostRecord, 0, len(hosts))
	for _, h := range hosts {
		recs = append(recs, sshHostRecord{
			ID: h.id, Name: h.name, Host: h.host, Port: h.port, User: h.user,
			CredRef: h.credRef, AuthKind: h.authKind, KeyPath: h.keyPath,
			Env: envCanonical(h.env), Group: h.Group, JumpHostID: h.JumpHostID, LegacyCrypto: h.LegacyCrypto,
			KeepaliveSec: h.KeepaliveSec, ForwardAgent: h.ForwardAgent,
		})
	}
	return recs
}

// saveSSHHostList 原子保存给定的主机清单；失败时不改动调用方的内存状态。
func (d *nativeWindow) saveSSHHostList(hosts []sshHost) error {
	if d.sshHostsErr != nil {
		return d.sshHostsErr
	}
	if d.liveDataDir == "" {
		return nil
	}
	return saveSSHHosts(filepath.Join(d.liveDataDir, "ssh_hosts.json"), sshHostRecords(hosts))
}

func parseEnv(s string) environment {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "prod", "production":
		return envProd
	case "dev", "development":
		return envDev
	case "custom":
		return envCustom
	}
	return envTest
}

func (b *sshLive) updateKeepalive(seconds int) {
	if b.sessions == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for uiID, id := range b.uiToSSH {
		host := b.keepaliveHostForUISession(uiID)
		if host == nil || host.KeepaliveSec != 0 {
			continue // 仅跟随全局的主机才热更新；独立秒数/强制关闭绝不被覆写
		}
		if sess, ok := b.sessions.Get(id); ok {
			sess.StartKeepalive(time.Duration(effectiveSSHKeepaliveSec(host.KeepaliveSec, seconds))*time.Second, nil)
		}
	}
}

func (b *sshLive) keepaliveHostForUISession(uiID int) *sshHost {
	if b == nil || b.d == nil {
		return nil
	}
	uiSess := b.d.sshSessionByID(uiID)
	if uiSess == nil {
		return nil
	}
	hosts := b.hostList()
	for i := range hosts {
		if hosts[i].id == uiSess.hostID {
			return &hosts[i]
		}
	}
	if b.d.app != nil {
		for i := range b.d.app.ssh.hosts {
			if b.d.app.ssh.hosts[i].id == uiSess.hostID {
				return &b.d.app.ssh.hosts[i]
			}
		}
	}
	return nil
}

// effectiveSSHKeepaliveSec 解析主机级 KeepAlive 覆盖：-1 强制关闭、>0 独立秒数、0 跟随全局。
func effectiveSSHKeepaliveSec(hostKeepalive, globalKeepalive int) int {
	if hostKeepalive < 0 {
		return 0
	}
	if hostKeepalive > 0 {
		return hostKeepalive
	}
	return globalKeepalive
}

func (b *sshLive) startTunnels() {
	b.refreshHosts()
	// 持久化隧道在启动时自动拉起（失败保留 error 状态，不阻塞 SSH 主流程）。
	for _, st := range b.tunnels.Status() {
		if st.Spec.AutoStart {
			spec := st.Spec
			b.wg.Add(1)
			go func() {
				defer b.wg.Done()
				_ = b.tunnels.Start(b.ctx, spec.ID)
			}()
		}
	}

}
func (b *sshLive) refreshHosts() {
	b.hostsMu.Lock()
	b.hosts = append([]sshHost(nil), b.d.app.ssh.hosts...)
	b.hostsMu.Unlock()
}
func (b *sshLive) hostList() []sshHost {
	b.hostsMu.RLock()
	defer b.hostsMu.RUnlock()
	return b.hosts
}
func (b *sshLive) transferAuth(ctx context.Context, h sshHost) (context.Context, core.Secrets, error) {
	opts, err := b.hostDialOptions(ctx, h)
	if err != nil {
		return ctx, nil, err
	}
	secrets, err := b.hostSecrets(ctx, h)
	return ssh.WithDialOptions(ctx, opts), secrets, err
}
