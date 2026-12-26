package ssh

import (
	"context"
	"io"
	"sync"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// WindowSize 是 PTY 尺寸（列/行）。
type WindowSize struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// Session 是一个独立 SSH 终端会话。
// 输出通过 onOutput 回调发布（UI 自行投递到主线程）；关闭后回调不再触发。
type Session struct {
	writeMu     sync.Mutex
	inputOnce   sync.Once
	inputs      chan sessionInput
	queuedBytes int

	closeTransport func() error // 主动关闭、输出泵和保活共享一次关闭结果
	ID             core.SSHID
	Generation     uint64 // 重连代次：1 起；Reconnect 递增（G38）
	conn           *Conn
	session        *gossh.Session
	stdin          io.WriteCloser
	mu             sync.Mutex
	closed         bool
	notify         sync.Once
	onOutput       func(core.SSHID, []byte)
	onClose        func(core.SSHID, error)
	pumpDone       chan struct{}
	keepalive      *keepaliveConfig
	agentConn      io.Closer
}

// Write 发送 PTY 输入；已关闭的会话返回错误。
func (s *Session) Write(data []byte) (int, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return 0, core.NewError(core.ErrState, "ssh.write", "会话已关闭", nil)
	}
	n, err := s.stdin.Write(data)
	if err != nil {
		return n, core.NewError(core.ErrAddress, "ssh.write", "会话写入失败，连接可能已断开", err)
	}
	return n, nil
}

// Resize 发送窗口变化请求。
func (s *Session) Resize(cols, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return core.NewError(core.ErrState, "ssh.resize", "会话已关闭", nil)
	}
	if rows < 1 || cols < 1 {
		return core.NewError(core.ErrInvalid, "ssh.resize", "窗口尺寸必须为正数", nil)
	}
	if err := s.session.WindowChange(rows, cols); err != nil {
		return core.NewError(core.ErrAddress, "ssh.resize", "窗口变化请求失败", err)
	}
	return nil
}

// Close 断开会话并释放资源；幂等。
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	s.mu.Unlock()
	// 释放顺序：会话 → 连接；关闭会使输出泵的 Read 返回错误而退出。
	sErr := s.session.Close()
	cErr := s.closeTransport()
	select {
	case <-s.pumpDone: // 等待输出泵退出，避免残余回调
	case <-time.After(2 * time.Second):
	}
	s.notifyClosed(ErrLocalClose)
	if sErr != nil {
		return sErr
	}
	return cErr
}

// notifyClosed 恰好触发一次关闭回调（本地关闭与远端断开两条路径都走这里）。
func (s *Session) notifyClosed(cause error) {
	s.notify.Do(func() {
		if s.onClose != nil {
			s.onClose(s.ID, cause)
		}
	})
}

// Done 返回会话退出信号（远程断开或本地关闭）。
func (s *Session) Done() <-chan struct{} { return s.pumpDone }

// MonitorClient 返回会话底层 SSH 客户端，供远程监控打开独立的只读 exec 会话、
// 目录浏览打开独立 SFTP 通道（均与终端 PTY 完全分离，不得用于向终端注入
// 输入，也不得关闭该客户端）。会话关闭后返回 nil。
func (s *Session) MonitorClient() *gossh.Client {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if s.conn == nil {
		return nil
	}
	return s.conn.Client
}

// Manager 管理多个独立终端会话。
type Manager struct {
	trust  *sshcfg.Store
	events *core.Dispatcher

	mu          sync.Mutex
	sessions    map[core.SSHID]*Session
	generations map[core.SSHID]uint64
	wg          sync.WaitGroup
	closed      bool
}

func NewManager(trust *sshcfg.Store, events *core.Dispatcher) *Manager {
	return &Manager{
		trust:       trust,
		events:      events,
		sessions:    make(map[core.SSHID]*Session),
		generations: make(map[core.SSHID]uint64),
	}
}

// Start 建立新会话（独立连接）：握手 → PTY → shell。代次 1。
// onOutput 在后台 goroutine 触发；onClose 在会话结束时触发一次。
func (m *Manager) Start(ctx context.Context, t core.Target, s core.Secrets, size WindowSize,
	onOutput func(core.SSHID, []byte), onClose func(core.SSHID, error)) (core.SSHID, *Session, error) {
	return m.startWithID(ctx, core.NewSSHID(), t, s, size, onOutput, onClose)
}

// startWithID 以指定 ID 与代次建立会话（Start/Reconnect 的公共实现）。
func (m *Manager) startWithID(ctx context.Context, id core.SSHID, t core.Target, s core.Secrets, size WindowSize,
	onOutput func(core.SSHID, []byte), onClose func(core.SSHID, error)) (core.SSHID, *Session, error) {

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return id, nil, core.NewError(core.ErrState, "ssh.start", "管理器已关闭", nil)
	}
	m.mu.Unlock()
	m.publish(id, m.currentGeneration(id), "connecting")
	// 包装关闭回调：发布 closed 终态事件并从管理器移除。
	userClose := onClose
	managedClose := func(sid core.SSHID, err error) {
		m.mu.Lock()
		if cur, ok := m.sessions[sid]; ok && cur == nil {
			delete(m.sessions, sid)
		}
		delete(m.sessions, sid)
		gen := m.generations[sid]
		m.mu.Unlock()
		m.publish(sid, gen, "closed", err)
		if userClose != nil {
			userClose(sid, err)
		}
	}
	onClose = managedClose

	generation := m.currentGeneration(id)
	client := New(m.trust)
	conn, _, err := client.dialWithAuth(ctx, t, s)
	if err != nil {
		m.publish(id, generation, "closed", err)
		return id, nil, err
	}
	stopSetupCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopSetupCancel()
	sess, err := conn.NewSession()
	if err != nil {
		conn.Close()
		m.publish(id, generation, "closed", err)
		return id, nil, core.NewError(core.ErrInternal, "ssh.session", "无法打开会话通道", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		conn.Close()
		m.publish(id, generation, "closed", err)
		return id, nil, core.NewError(core.ErrInternal, "ssh.session", "无法打开输入通道", err)
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		conn.Close()
		m.publish(id, generation, "closed", err)
		return id, nil, core.NewError(core.ErrInternal, "ssh.session", "无法打开输出通道", err)
	}
	if size.Rows < 1 || size.Cols < 1 {
		size = WindowSize{Cols: 80, Rows: 24}
	}
	if err := sess.RequestPty("xterm-256color", size.Rows, size.Cols, gossh.TerminalModes{}); err != nil {
		conn.Close()
		m.publish(id, generation, "closed", err)
		return id, nil, core.NewError(core.ErrInternal, "ssh.pty", "PTY 请求被拒绝", err)
	}
	var agentConn io.Closer
	if dialOptionsFromContext(ctx).ForwardAgent {
		ac, aerr := sshStartAgentForwarding(conn.Client, sess)
		if aerr != nil {
			if onOutput != nil {
				onOutput(id, []byte("\r\n[警告] 已启用 SSH Agent 转发，但本机 ssh-agent 不可用："+aerr.Error()+"\r\n"))
			}
		} else {
			agentConn = ac
		}
	}
	if err := sess.Shell(); err != nil {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		conn.Close()
		m.publish(id, generation, "closed", err)
		return id, nil, core.NewError(core.ErrInternal, "ssh.shell", "Shell 启动被拒绝", err)
	}
	stopSetupCancel()
	if err := ctx.Err(); err != nil {
		if agentConn != nil {
			_ = agentConn.Close()
		}
		_ = conn.Close()
		cause := classifyDial(err)
		m.publish(id, generation, "closed", cause)
		return id, nil, cause
	}

	closeTransport := sync.OnceValue(func() error {
		err := conn.Close()
		if agentConn != nil {
			if cerr := agentConn.Close(); err == nil {
				err = cerr
			}
		}
		return err
	})
	session := &Session{
		closeTransport: closeTransport,
		ID:             id,
		Generation:     m.currentGeneration(id),
		conn:           conn,
		session:        sess,
		stdin:          stdin,
		onOutput:       onOutput,
		onClose:        onClose,
		pumpDone:       make(chan struct{}),
		agentConn:      agentConn,
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		_ = session.closeTransport()
		return id, nil, core.NewError(core.ErrState, "ssh.start", "管理器已关闭", nil)
	}
	m.sessions[id] = session
	m.wg.Add(1)
	m.mu.Unlock()

	// 输出泵：单 goroutine 顺序回调，UI 收到后自行投递主线程。
	go func() {
		defer m.wg.Done()
		defer close(session.pumpDone)
		buf := make([]byte, 8192)
		for {
			n, readErr := stdout.Read(buf)
			if n > 0 && onOutput != nil {
				data := make([]byte, n)
				copy(data, buf[:n])
				onOutput(id, data)
			}
			if readErr != nil {
				// 记录是否为本地已先行关闭（Close 设置 closed）。
				session.mu.Lock()
				localClosed := session.closed
				session.closed = true
				session.mu.Unlock()
				if localClosed {
					_ = session.closeTransport()
					session.notifyClosed(ErrLocalClose)
					return
				}
				// EOF 既可能来自远端正常退出，也可能来自网络中断：
				// 用 sess.Wait() 判定——远端 shell 干净退出返回 nil/ExitError；
				// 连接断开返回传输错误。
				waitErr := sess.Wait()
				_ = session.closeTransport()
				if isCleanRemoteExit(readErr, waitErr) {
					session.notifyClosed(ErrRemoteExit)
				} else {
					session.notifyClosed(core.NewError(core.ErrAddress, "ssh.interrupt", "连接意外中断", waitErr))
				}
				return
			}
		}
	}()
	m.publish(id, session.Generation, "connected")
	return id, session, nil
}

// Reconnect 断开旧会话并以同一 SSHID、更高代次重建（UI 绑定不变）。
// 旧会话先完全关闭（输出泵退出），保证旧代次输出不会在新代次建立后继续投递。
func (m *Manager) Reconnect(ctx context.Context, id core.SSHID, t core.Target, s core.Secrets, size WindowSize,
	onOutput func(core.SSHID, []byte), onClose func(core.SSHID, error)) (*Session, error) {
	m.mu.Lock()
	old := m.sessions[id]
	oldGen := m.generations[id]
	m.mu.Unlock()
	if old != nil {
		old.Close() // 同步等待旧输出泵退出
	}
	_ = oldGen
	nextGen := m.nextGeneration(id) // 新代次 = 旧代次 + 1
	_, session, err := m.startWithID(ctx, id, t, s, size, onOutput, onClose)
	if err != nil {
		return nil, err
	}
	session.Generation = nextGen
	return session, nil
}

// Count 报告活跃会话数（诊断用）。
func (m *Manager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// Get 返回会话。
func (m *Manager) Get(id core.SSHID) (*Session, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	return s, ok
}

// nextGeneration 递增并返回会话代次（Reconnect 使用）。
func (m *Manager) nextGeneration(id core.SSHID) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.generations[id]++
	return m.generations[id]
}

// currentGeneration 返回当前代次（无记录则为 1）。
func (m *Manager) currentGeneration(id core.SSHID) uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if gen, ok := m.generations[id]; ok && gen > 0 {
		return gen
	}
	m.generations[id] = 1
	return 1
}

// Close 断开并释放全部会话。
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.mu.Unlock()
	var closes sync.WaitGroup
	for _, s := range sessions {
		closes.Go(func() { _ = s.Close() })
	}
	closes.Wait()
	m.wg.Wait()
}

func (m *Manager) publish(id core.SSHID, generation uint64, state string, errs ...error) {
	ev := core.Event{
		Kind:       core.EventSSH,
		ID:         string(id),
		Generation: generation,
		State:      state,
	}
	if len(errs) > 0 && errs[0] != nil {
		if ce, ok := errs[0].(*core.Error); ok {
			ev.Err = ce
		} else {
			ev.Err = core.NewError(core.ErrInternal, "ssh.session", errs[0].Error(), errs[0])
		}
	}
	m.events.Publish(ev)
}

type keepaliveConfig struct {
	interval time.Duration
	onBroken func()
	changed  chan struct{}
}

// StartKeepalive 热更新保活策略。旧循环被唤醒，只有最新策略可以判定断线。
func (s *Session) StartKeepalive(interval time.Duration, onBroken func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	first := s.keepalive == nil
	if first && interval <= 0 {
		return
	}
	if !first {
		close(s.keepalive.changed)
	}
	s.keepalive = &keepaliveConfig{interval, onBroken, make(chan struct{})}
	if first {
		go s.runKeepalive()
	}
}

func (s *Session) runKeepalive() {
	// SSH 通道只允许一个等待应答的请求。调整间隔时复用在途请求，
	// 关闭保活则不再计时，避免反复切换累积阻塞 goroutine。
	var reply chan error
	for {
		s.mu.Lock()
		cfg, closed := s.keepalive, s.closed
		s.mu.Unlock()
		if closed {
			return
		}
		if cfg.interval <= 0 {
			select {
			case <-s.pumpDone:
				return
			case <-cfg.changed:
				continue
			case <-reply:
				reply = nil
				continue
			}
		}
		wait := cfg.interval
		if reply != nil {
			// 同一心跳容忍三个应答窗口的延迟。
			wait = 3 * max(200*time.Millisecond, min(cfg.interval, 5*time.Second))
		}
		timer := time.NewTimer(wait)
		select {
		case <-s.pumpDone:
			timer.Stop()
			return
		case <-cfg.changed:
			timer.Stop()
			continue
		case err := <-reply:
			timer.Stop()
			reply = nil
			if err == nil {
				continue
			}
		case <-timer.C:
			if reply == nil {
				reply = make(chan error, 1)
				go func(ch chan error) {
					_, err := s.session.SendRequest("keepalive@openssh.com", true, nil)
					ch <- err
				}(reply)
				continue
			}
		}
		s.mu.Lock()
		if s.closed || cfg != s.keepalive {
			s.mu.Unlock()
			continue
		}
		s.mu.Unlock()
		// 直接关闭传输层，避免阻塞在 SSH 通道的 Close 写入。
		_ = s.closeTransport()
		if cfg.onBroken != nil {
			cfg.onBroken()
		}
		return
	}
}

// 每条 PTY 独立排队。队列绑定后端会话对象，重连后不重放。
type sessionInput struct {
	data []byte
	done func(error)
}

func (s *Session) QueueInput(data []byte, done func(error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return io.ErrClosedPipe
	}
	s.inputOnce.Do(func() { s.inputs = make(chan sessionInput, 256); go s.pumpInput() })
	if len(s.inputs) == cap(s.inputs) || len(data) > (8<<20)-s.queuedBytes {
		return core.NewError(core.ErrState, "ssh.input", "终端输入队列已满", nil)
	}
	s.queuedBytes += len(data)
	s.inputs <- sessionInput{append([]byte(nil), data...), done}
	return nil
}
func (s *Session) pumpInput() {
	for {
		select {
		case <-s.pumpDone:
			return
		case req := <-s.inputs:
			n, err := s.Write(req.data)
			if err == nil && n != len(req.data) {
				err = io.ErrShortWrite
			}
			s.mu.Lock()
			s.queuedBytes -= len(req.data)
			s.mu.Unlock()
			if req.done != nil {
				req.done(err)
			}
			if err != nil {
				s.AbortTransport()
				return
			}
		}
	}
}

// AbortTransport 用于协议写入阻塞后强制解除底层 I/O，不能在新连接上补发。
func (s *Session) AbortTransport() {
	if s.closeTransport != nil {
		_ = s.closeTransport()
	}
}
