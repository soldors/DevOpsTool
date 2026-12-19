package main

// ssh_zmodem_ui_windows.go · ZMODEM 传输的 UI 桥（P2-4）。
//
// 在远端输出进入 VT 解析器之前，用 ssh.ZmodemSniffer 流式检测协议起始头。
// 检测到后，终端字节继续显示，协议字节全部转入一个受控 io.ReadWriter：
//   - 读端由本文件的有界队列提供，支持 SetReadDeadline（取消/超时可中断）；
//   - 写端直接写远端 PTY（活动会话的真实写入通道，测试可通过 seam 注入）。
// 传输期间新的远端字节全部进入该队列，绝不进入终端网格。传输结束或取消后
// 清理状态、恢复终端输出与键盘输入，并写审计记录。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/audit"
)

// sshZmodemAbortSeq 是 lrzsz 约定的取消序列：CAN×5 + BS×5（末尾 NUL）。
var sshZmodemAbortSeq = []byte{0x18, 0x18, 0x18, 0x18, 0x18, 0x08, 0x08, 0x08, 0x08, 0x08, 0x00}

// 测试注入：
//   - sshZmodemRawWriteHook 替代真实 PTY 写入，返回是否已消费全部字节；
//   - sshZmodemPickFile 替代系统文件选择框；
//   - sshZmodemOverwriteConfirmHook 替代覆盖确认弹窗；
//   - sshZmodemConfirmHook 允许测试阻塞式确认桥（可选）。
var (
	sshZmodemRawWriteHook         func(sessionID int, data []byte) bool
	sshZmodemPickFile             func(initialDir string) (string, bool)
	sshZmodemOverwriteConfirmHook func(name string, existing os.FileInfo) bool
	// sshZmodemStartHook 允许测试把检测结果接到自定义执行函数（不触碰真实协议）。
	sshZmodemStartHook func(d *nativeWindow, sess *sshSession, dir ssh.ZmodemDirection, proto []byte)
)

// sshZmodemSession 挂在 sshSession 上：sniffer 常驻，transfer 仅在传输期间非空。
type sshZmodemSession struct {
	sniffer  *ssh.ZmodemSniffer
	transfer *sshZmodemTransfer
}

type sshZmodemTransfer struct {
	mu             sync.Mutex
	direction      ssh.ZmodemDirection
	fileName       string
	total          int64
	bytes          int64
	started        time.Time
	cancel         context.CancelFunc
	canceling      bool
	payloadTracked bool
	done           chan struct{}
	doneOnce       sync.Once
	pipe           *sshZmodemPipe
}

func (t *sshZmodemTransfer) addBytes(n int) {
	if t == nil || n <= 0 {
		return
	}
	t.mu.Lock()
	if !t.payloadTracked {
		t.bytes += int64(n)
	}
	t.mu.Unlock()
}

func (t *sshZmodemTransfer) setProgress(p ssh.ZmodemProgress) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.payloadTracked = true
	if p.FileName != "" && p.FileName != t.fileName {
		t.started = time.Now()
	}
	if p.FileName != "" {
		t.fileName = p.FileName
	}
	if p.Total >= 0 {
		t.total = p.Total
	}
	if p.Bytes >= 0 {
		t.bytes = p.Bytes
	}
	t.mu.Unlock()
}

func (d *nativeWindow) sshZmodemProgress(sess *sshSession, p ssh.ZmodemProgress) {
	if sess == nil || sess.zmodem == nil || sess.zmodem.transfer == nil {
		return
	}
	sess.zmodem.transfer.setProgress(p)
}

func (t *sshZmodemTransfer) closeDone() {
	if t == nil {
		return
	}
	t.doneOnce.Do(func() { close(t.done) })
}

func (t *sshZmodemTransfer) setCanceling() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.canceling = true
	t.mu.Unlock()
}

type sshZmodemLiveInfo struct {
	direction ssh.ZmodemDirection
	fileName  string
	total     int64
	bytes     int64
	started   time.Time
	canceling bool
}

func (t *sshZmodemTransfer) info() sshZmodemLiveInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	return sshZmodemLiveInfo{direction: t.direction, fileName: t.fileName, total: t.total,
		bytes: t.bytes, started: t.started, canceling: t.canceling}
}

// sshZmodemPipe 是 zmodem 引擎的 io.ReadWriter：Read 从 UI 注入的远端字节
// 队列读取，Write 走远端 PTY；实现 SetReadDeadline 以支持引擎的取消/超时。
type sshZmodemPipe struct {
	mu              sync.Mutex
	buf             []byte
	closed          bool
	closeErr        error
	notify          chan struct{}
	readDeadline    time.Time
	writeDeadline   time.Time
	backend         *ssh.Session
	deadlineChanged chan struct{}
	writeRaw        func([]byte) (int, error)
	onReadBytes     func(int)
	onWriteBytes    func(int)
}

func newSSHZmodemPipe(writeRaw func([]byte) (int, error), onRead, onWrite func(int)) *sshZmodemPipe {
	return &sshZmodemPipe{deadlineChanged: make(chan struct{}, 1), notify: make(chan struct{}), writeRaw: writeRaw, onReadBytes: onRead, onWriteBytes: onWrite}
}

func (p *sshZmodemPipe) signalLocked() {
	close(p.notify)
	p.notify = make(chan struct{})
}

// Feed 由 UI 线程写入远端来的协议字节。
func (p *sshZmodemPipe) Feed(data []byte) {
	if len(data) == 0 {
		return
	}
	p.mu.Lock()
	if !p.closed {
		if len(data) > (8<<20)-len(p.buf) {
			p.closed = true
			p.closeErr = errors.New("Zmodem 接收缓冲区已满")
		} else {
			p.buf = append(p.buf, data...)
		}
		p.signalLocked()
	}
	p.mu.Unlock()
}

// Close 关闭读端；已缓冲的字节仍可读完。
func (p *sshZmodemPipe) Close(err error) {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		p.closeErr = err
		p.signalLocked()
	}
	p.mu.Unlock()
}

func (p *sshZmodemPipe) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	for {
		p.mu.Lock()
		if len(p.buf) > 0 {
			n := copy(b, p.buf)
			p.buf = p.buf[n:]
			p.mu.Unlock()
			if p.onReadBytes != nil {
				p.onReadBytes(n)
			}
			return n, nil
		}
		if p.closed {
			err := p.closeErr
			p.mu.Unlock()
			if err == nil {
				err = io.EOF
			}
			return 0, err
		}
		deadline := p.readDeadline
		notify := p.notify
		p.mu.Unlock()
		if deadline.IsZero() {
			<-notify
			continue
		}
		wait := time.Until(deadline)
		if wait <= 0 {
			return 0, os.ErrDeadlineExceeded
		}
		timer := time.NewTimer(wait)
		select {
		case <-notify:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-timer.C:
			return 0, os.ErrDeadlineExceeded
		}
	}
}

func (p *sshZmodemPipe) Write(b []byte) (int, error) {
	p.mu.Lock()
	deadline := p.writeDeadline
	closed := p.closed
	p.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return 0, os.ErrDeadlineExceeded
	}
	if p.writeRaw == nil {
		return 0, errors.New("zmodem: no terminal writer")
	}
	var n int
	var err error
	if p.backend != nil {
		done := make(chan error, 1)
		if err = p.backend.QueueInput(b, func(e error) { done <- e }); err != nil {
			return 0, err
		}
		for {
			p.mu.Lock()
			deadline = p.writeDeadline
			p.mu.Unlock()
			var timer *time.Timer
			var timeout <-chan time.Time
			if !deadline.IsZero() {
				timer = time.NewTimer(time.Until(deadline))
				timeout = timer.C
			}
			select {
			case <-p.deadlineChanged:
				if timer != nil {
					timer.Stop()
				}
				continue
			case <-timeout:
				p.backend.AbortTransport()
				return 0, os.ErrDeadlineExceeded
			case <-p.backend.Done():
				if timer != nil {
					timer.Stop()
				}
				return 0, io.ErrClosedPipe
			case err = <-done:
				if timer != nil {
					timer.Stop()
				}
				if err != nil {
					return 0, err
				}
				n = len(b)
			}
			break
		}
	} else {
		n, err = p.writeRaw(b)
	}
	if n > 0 && p.onWriteBytes != nil {
		p.onWriteBytes(n)
	}
	return n, err
}

func (p *sshZmodemPipe) SetReadDeadline(t time.Time) error {
	p.mu.Lock()
	p.readDeadline = t
	p.signalLocked()
	p.mu.Unlock()
	return nil
}

func (p *sshZmodemPipe) SetWriteDeadline(t time.Time) error {
	p.mu.Lock()
	p.writeDeadline = t
	select {
	case p.deadlineChanged <- struct{}{}:
	default:
	}
	p.mu.Unlock()
	return nil
}

func (d *nativeWindow) sshZmodemState(sess *sshSession) *sshZmodemSession {
	if sess.zmodem == nil {
		sess.zmodem = &sshZmodemSession{}
	}
	return sess.zmodem
}

// sshZmodemTransportActive 报告会话是否正在传输（期间禁止交互输入）。
func sshZmodemTransportActive(sess *sshSession) bool {
	return sess != nil && sess.zmodem != nil && sess.zmodem.transfer != nil
}

// sshZmodemFilterOutput 是终端输出入口的 ZMODEM 过滤器：返回可进入 VT 的
// 终端字节；检测到协议起始或传输进行中时，协议字节被转入传输引擎。
func (d *nativeWindow) sshZmodemFilterOutput(sess *sshSession, data []byte) []byte {
	if sess == nil || len(data) == 0 {
		return data
	}
	st := d.sshZmodemState(sess)
	if st.transfer != nil {
		if pipe := st.transfer.pipe; pipe != nil {
			pipe.Feed(data)
		}
		return nil
	}
	if st.sniffer == nil {
		st.sniffer = ssh.NewZmodemSniffer()
	}
	terminal, dir, started := st.sniffer.Feed(data)
	if !started {
		return terminal
	}
	proto := st.sniffer.TakeProtocol()
	st.sniffer.Reset()
	// 开始传输：同步建立状态（上传时同步弹出文件选择框），保证调用返回后
	// 后续到达的字节直接进入协议队列而不是终端。
	if sshZmodemStartHook != nil {
		sshZmodemStartHook(d, sess, dir, proto)
	} else {
		d.sshZmodemStart(sess, st, dir, proto)
	}
	return terminal
}

// sshZmodemWriteRaw 把协议字节写到远端 PTY（测试可注入）。
func (d *nativeWindow) sshZmodemWriteRaw(sess *sshSession, data []byte) (int, error) {
	if sess == nil {
		return 0, errors.New("zmodem: no session")
	}
	if sess.zmodemRawWrite != nil {
		return sess.zmodemRawWrite(data)
	}
	if sshZmodemRawWriteHook != nil {
		if sshZmodemRawWriteHook(sess.id, data) {
			return len(data), nil
		}
		// Hook 返回 false 表示未消费；继续尝试真实通道。
	}
	if d.sshLive != nil {
		if err := d.sshLive.writeInput(sess.id, data); err != nil {
			return 0, err
		}
		return len(data), nil
	}
	return 0, errors.New("zmodem: terminal is not connected")
}

// sshZmodemStart 按检测方向启动传输。上传先弹文件选择框；取消时发送标准
// CAN/BS 中止序列并保持终端可继续使用。
func (d *nativeWindow) sshZmodemStart(sess *sshSession, st *sshZmodemSession, dir ssh.ZmodemDirection, proto []byte) {
	if st == nil || st.transfer != nil {
		return
	}
	host := d.sshHostByID(sess.hostID)
	var hostCopy *sshHost
	if host != nil {
		h := *host
		hostCopy = &h
	}
	if dir == ssh.ZmodemUpload {
		initial := ""
		if d.app != nil {
			initial = d.settingsDownloadDir()
		}
		path, ok := pickSSHZmodemUploadFile(initial)
		if !ok || strings.TrimSpace(path) == "" {
			// 用户取消：向远端发送标准中止序列，清理状态并恢复终端。
			_, _ = d.sshZmodemWriteRaw(sess, sshZmodemAbortSeq)
			return
		}
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			d.setToast("无法发送该文件：" + filepath.Base(path))
			_, _ = d.sshZmodemWriteRaw(sess, sshZmodemAbortSeq)
			return
		}
		file := ssh.ZmodemFile{Path: path, Name: filepath.Base(path)}
		run := func(ctx context.Context, rw io.ReadWriter) ([]string, error) {
			err := ssh.SendZmodem(ctx, rw, []ssh.ZmodemFile{file}, ssh.ZmodemSendOptions{
				Audit:    func(rec ssh.ZmodemAuditRecord) { d.sshZmodemAudit(sess, hostCopy, rec) },
				Progress: func(p ssh.ZmodemProgress) { d.sshZmodemProgress(sess, p) },
			})
			return []string{file.Name}, err
		}
		d.sshZmodemLaunch(sess, st, dir, proto, file.Name, info.Size(), run)
		return
	}
	dirPath := d.settingsDownloadDir()
	run := func(ctx context.Context, rw io.ReadWriter) ([]string, error) {
		opts := d.zmodemReceiveAt(sess, ctx, hostCopy, dirPath)
		files, err := ssh.ReceiveZmodem(ctx, rw, opts)
		names := make([]string, 0, len(files))
		for _, f := range files {
			names = append(names, f.Name)
		}
		return names, err
	}
	d.sshZmodemLaunch(sess, st, dir, proto, "", 0, run)
}

// sshZmodemLaunch 建立传输状态、协议管道并启动执行函数。run 由测试注入
// 时无需真实协议或 SSH。
func (d *nativeWindow) sshZmodemLaunch(sess *sshSession, st *sshZmodemSession, dir ssh.ZmodemDirection,
	proto []byte, fileName string, total int64, run func(ctx context.Context, rw io.ReadWriter) ([]string, error)) bool {
	if st == nil || st.transfer != nil || run == nil {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	trans := &sshZmodemTransfer{direction: dir, fileName: fileName, total: total, started: time.Now(), cancel: cancel, done: make(chan struct{})}
	pipe := newSSHZmodemPipe(
		func(b []byte) (int, error) { return d.sshZmodemWriteRaw(sess, b) },
		func(n int) { trans.addBytes(n) },
		func(n int) { trans.addBytes(n) },
	)
	if d.sshLive != nil && sess.zmodemRawWrite == nil && sshZmodemRawWriteHook == nil {
		backend, ok := d.sshLive.sessions.Get(core.SSHID(sess.sshID))
		if !ok {
			cancel()
			return false
		}
		pipe.backend = backend
	}
	trans.pipe = pipe
	st.transfer = trans
	pipe.Feed(proto)

	go func() {
		defer cancel()
		names, err := run(ctx, pipe)
		trans.closeDone()
		d.postToUI(func() { d.sshZmodemFinish(sess, st, trans, names, err, dir) })
	}()
	// 传输期间刷新底部进度条。
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-trans.done:
				return
			case <-ticker.C:
				d.postToUI(func() {
					if st.transfer == trans {
						d.invalidate()
					}
				})
			}
		}
	}()
	return true
}

// sshZmodemStartWith 测试入口：以自定义执行函数启动传输（不触达真实协议）。
func (d *nativeWindow) sshZmodemStartWith(sess *sshSession, dir ssh.ZmodemDirection, proto []byte,
	fileName string, total int64, run func(ctx context.Context, rw io.ReadWriter) ([]string, error)) bool {
	return d.sshZmodemLaunch(sess, d.sshZmodemState(sess), dir, proto, fileName, total, run)
}

// sshZmodemReceiveOptions 组装下载参数：目标目录=SFTP 下载目录设置；覆盖
// 已存在文件时走统一确认框（默认取消）；每个文件终态写审计。
func (d *nativeWindow) sshZmodemReceiveOptions(sess *sshSession, ctx context.Context, host *sshHost) ssh.ZmodemReceiveOptions {
	return d.zmodemReceiveAt(sess, ctx, host, d.settingsDownloadDir())
}
func (d *nativeWindow) zmodemReceiveAt(sess *sshSession, ctx context.Context, host *sshHost, dir string) ssh.ZmodemReceiveOptions {
	return ssh.ZmodemReceiveOptions{
		Dir:       dir,
		Overwrite: false,
		ConfirmOverwrite: func(name string, existing os.FileInfo) (bool, error) {
			if sshZmodemOverwriteConfirmHook != nil {
				return sshZmodemOverwriteConfirmHook(name, existing), nil
			}
			return d.sshZmodemConfirmOverwrite(ctx, name, existing)
		},
		Audit:    func(rec ssh.ZmodemAuditRecord) { d.sshZmodemAudit(sess, host, rec) },
		Progress: func(p ssh.ZmodemProgress) { d.sshZmodemProgress(sess, p) },
	}
}

// sshZmodemConfirmOverwrite 把覆盖确认投递到 UI 线程并用既有 confirmAction
// （默认焦点取消）阻塞等待结果。ctx 取消时返回取消。
func (d *nativeWindow) sshZmodemConfirmOverwrite(ctx context.Context, name string, existing os.FileInfo) (bool, error) {
	if d == nil || d.hwnd == 0 || d.closed {
		return false, nil
	}
	_ = existing
	result := make(chan bool, 1)
	message := "目标位置已存在同名文件：\n" + name + "\n覆盖后原文件内容将丢失。"
	d.postToUI(func() {
		ok := d.confirmAction("覆盖已存在文件", message, "覆盖")
		select {
		case result <- ok:
		default:
		}
	})
	select {
	case ok := <-result:
		return ok, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// sshZmodemCancel 取消活动传输：取消上下文会让引擎发送中止序列并清理临时文件。
func (d *nativeWindow) sshZmodemCancel(sess *sshSession) {
	if sess == nil || sess.zmodem == nil || sess.zmodem.transfer == nil {
		return
	}
	trans := sess.zmodem.transfer
	trans.setCanceling()
	if trans.cancel != nil {
		trans.cancel()
	}
	// 同时唤醒可能阻塞在 Read 上的协议引擎（真实引擎也会由上下文监听设置
	// 读截止时间；这里兜底确保取消总能返回）。
	if trans.pipe != nil {
		_ = trans.pipe.SetReadDeadline(time.Now())
	}
	d.invalidate()
}

// sshZmodemFinish 在 UI 线程收尾：清理传输状态、恢复终端、提示结果。
func (d *nativeWindow) sshZmodemFinish(sess *sshSession, st *sshZmodemSession, trans *sshZmodemTransfer,
	names []string, err error, dir ssh.ZmodemDirection) {
	if st != nil && st.transfer == trans {
		st.transfer = nil
		st.sniffer = nil
	}
	if trans != nil {
		if trans.pipe != nil {
			trans.pipe.Close(io.EOF)
		}
		trans.closeDone()
	}
	if d == nil {
		return
	}
	verb := "下载"
	if dir == ssh.ZmodemUpload {
		verb = "上传"
	}
	fileList := strings.Join(names, "、")
	switch {
	case err != nil && errors.Is(err, context.Canceled):
		d.setToast("已取消 ZMODEM " + verb)
	case err != nil:
		msg := sshErrText(err)
		if errors.Is(err, ssh.ErrZmodemRemoteCancel) {
			msg = "远端已取消"
		}
		d.setToast("ZMODEM " + verb + "失败：" + msg)
	default:
		if fileList == "" {
			fileList = "文件"
		}
		d.setToast("ZMODEM " + verb + "完成：" + fileList)
	}
	if d.app != nil {
		d.invalidate()
	}
}

// sshZmodemAudit 把后端逐文件终态映射为审计记录（Module=SFTP）。
func (d *nativeWindow) sshZmodemAudit(sess *sshSession, host *sshHost, rec ssh.ZmodemAuditRecord) {
	if d == nil {
		return
	}
	target, assetID, env := "", core.AssetID(""), core.Environment("")
	if host != nil {
		target, assetID, env = auditSSHTarget(*host), core.AssetID(host.id), auditSSHEnv(*host)
	} else if sess != nil {
		target, assetID, env = d.sshAuditParts(sess)
	}
	action := "zmodem-download"
	if rec.Direction == ssh.ZmodemUpload {
		action = "zmodem-upload"
	}
	state := "succeeded"
	switch rec.State {
	case ssh.ZmodemStateCompleted:
		state = "succeeded"
	case ssh.ZmodemStateCanceled:
		state = "canceled"
	default:
		state = "failed"
	}
	message := rec.FileName
	if rec.Err != nil {
		message += "：" + sshErrText(rec.Err)
	}
	finished := rec.FinishedAt
	if finished.IsZero() {
		finished = time.Now()
	}
	started := rec.StartedAt
	if started.IsZero() {
		started = finished
	}
	sessID := 0
	if sess != nil {
		sessID = sess.id
	}
	d.sshAuditAppend(audit.Record{
		ID: core.NewID("audit"), Module: audit.ModuleSFTP, Action: action,
		RefID:   fmt.Sprintf("zmodem:%s:%d:%d:%s", action, sessID, finished.UnixNano(), rec.FileName),
		AssetID: assetID, Environment: env, Target: target,
		Source: audit.SourceLocal, State: state, Message: message,
		StartedAt: started, FinishedAt: finished, Duration: finished.Sub(started),
		Counts: map[string]int64{"bytes": rec.Bytes},
	})
}

// sshZmodemCancelAll 取消所有会话上的活动传输（断开/退出时调用）。
func (d *nativeWindow) sshZmodemCancelAll() {
	if d == nil || d.app == nil {
		return
	}
	for _, sess := range d.app.ssh.sessions {
		if sess != nil && sess.zmodem != nil && sess.zmodem.transfer != nil {
			d.sshZmodemCancel(sess)
		}
	}
}

// sshFeedOutputToTerminal 是 Demo/测试路径的终端输出入口：先过 ZMODEM 检测
// 与录制，再进入 VT 解析器。
func (d *nativeWindow) sshFeedOutputToTerminal(sess *sshSession, data []byte) {
	if sess == nil || len(data) == 0 {
		return
	}
	visible := d.sshZmodemFilterOutput(sess, data)
	if len(visible) == 0 {
		return
	}
	d.sshRecordOutput(sess, visible)
	sshTermFeedVT(sess, string(visible))
}

// ---- 文件选择（comdlg32，与 SSH 私钥选择同源） ----

func pickSSHZmodemUploadFile(initialDir string) (string, bool) {
	if sshZmodemPickFile != nil {
		return sshZmodemPickFile(initialDir)
	}
	buf := make([]uint16, 1024)
	var dirPtr *uint16
	if initialDir != "" {
		dirPtr = mustUTF16(initialDir)
	}
	ofn := openFileNameW{
		owner:       0,
		filter:      mustUTF16("所有文件 (*.*)\x00*.*\x00\x00"),
		filterIndex: 1,
		file:        &buf[0],
		maxFile:     uint32(len(buf)),
		initialDir:  dirPtr,
		title:       mustUTF16("选择要上传的文件（ZMODEM）"),
		flags:       ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnHideReadOnly | ofnExplorer,
	}
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	ofn.instance = wapi.GetModuleHandleW("")
	ret, _, _ := getOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", false
	}
	path := utf16PtrToString(&buf[0])
	if path == "" {
		return "", false
	}
	return path, true
}

// ---- 底部进度条 ----

type sshZmodemBarLayout struct {
	bar    wapi.RECT
	cancel wapi.RECT
	track  wapi.RECT
}

// sshZmodemBarLayoutFor 计算终端底部进度条与取消按钮的几何（绘制/命中唯一来源）。
func sshZmodemBarLayoutFor(d *nativeWindow, r wapi.RECT) sshZmodemBarLayout {
	px := d.px
	w := r.Right - r.Left - px(20)
	if w < px(160) {
		w = r.Right - r.Left - px(4)
	}
	bar := box(r.Left+px(10), r.Bottom-px(10)-px(46), w, px(46))
	cancel := box(bar.Right-px(10)-px(56), bar.Top+px(11), px(56), px(24))
	track := box(bar.Left+px(12), bar.Bottom-px(15), max(px(40), cancel.Left-px(12)-bar.Left), px(6))
	return sshZmodemBarLayout{bar: bar, cancel: cancel, track: track}
}

// paintSSHZmodemBar 在终端底部绘制紧凑传输进度条（文件、进度、速率、取消）。
func (d *nativeWindow) paintSSHZmodemBar(dc uintptr, r wapi.RECT, sess *sshSession, pane int) {
	if sess == nil || sess.zmodem == nil || sess.zmodem.transfer == nil {
		return
	}
	trans := sess.zmodem.transfer
	info := trans.info()
	p, c, px := d.painter, d.painter.col(), d.px
	layout := sshZmodemBarLayoutFor(d, r)
	aaFillRoundRect(dc, p, layout.bar, px(7), c.Panel)
	aaStrokeRoundRect(dc, p, layout.bar, px(7), c.Border, 1)

	verb := "下载"
	if info.direction == ssh.ZmodemUpload {
		verb = "上传"
	}
	name := info.fileName
	if name == "" {
		name = verb + "中"
	}
	if info.canceling {
		name = "正在取消 " + verb + "…"
	}
	p.textLeft(dc, box(layout.bar.Left+px(12), layout.bar.Top+px(6), layout.cancel.Left-layout.bar.Left-px(80), px(18)),
		p.bodyStrong, c.Text, name)

	percentText := "—%"
	progress := 0.0
	if info.total > 0 {
		progress = float64(info.bytes) / float64(info.total)
		if progress > 1 {
			progress = 1
		}
		if progress < 0 {
			progress = 0
		}
		percentText = fmt.Sprintf("%d%%", int(progress*100))
	}
	rate := ""
	if elapsed := time.Since(info.started).Seconds(); elapsed > 0.2 {
		rate = formatRate(float64(info.bytes) / elapsed)
	}
	meta := percentText
	if rate != "" {
		meta += " · " + rate
	}
	p.textRight(dc, box(layout.track.Left, layout.bar.Top+px(6), layout.track.Right-layout.track.Left, px(18)),
		p.status, c.Muted, meta)
	aaFillRoundRect(dc, p, layout.track, px(3), c.Border)
	if info.total > 0 && progress > 0 {
		fill := box(layout.track.Left, layout.track.Top, int32(float64(layout.track.Right-layout.track.Left)*progress), layout.track.Bottom-layout.track.Top)
		if fill.Right > fill.Left {
			aaFillRoundRect(dc, p, fill, px(3), c.Accent)
		}
	} else {
		// 总大小未知（远端 sz 下载）：绘制不确定态短强调条。
		seg := max(px(18), (layout.track.Right-layout.track.Left)/5)
		aaFillRoundRect(dc, p, box(layout.track.Left, layout.track.Top, seg, layout.track.Bottom-layout.track.Top), px(3), c.Accent)
	}
	drawSecondaryButton(dc, p, c, layout.cancel, "取消", !info.canceling, d.hoverIn(layout.cancel))
	if !info.canceling {
		d.hits.addFocus(layout.cancel, act("ssh-zmodem-cancel", "", pane), "取消 ZMODEM 传输")
	}
}

func formatRate(bytesPerSec float64) string {
	if bytesPerSec < 1024 {
		return fmt.Sprintf("%.0f B/s", bytesPerSec)
	}
	if bytesPerSec < 1024*1024 {
		return fmt.Sprintf("%.1f KB/s", bytesPerSec/1024)
	}
	return fmt.Sprintf("%.1f MB/s", bytesPerSec/(1024*1024))
}
