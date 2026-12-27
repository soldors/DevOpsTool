package ssh

// tunnel.go · SSH 端口转发隧道（-L / -R / -D）核心引擎。
//
// 隧道共享调用方提供的 SSH 拨号器（可复用 P1-1 跳板链/agent 认证）。
// 每条隧道维护状态、活跃连接数、累计字节与最近错误；Close/Stop 逆序释放
// 监听器、活动连接与底层 SSH 客户端，确保无端口/连接残留。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"opstool/internal/core"
)

type TunnelMode string

const (
	TunnelLocal   TunnelMode = "local"
	TunnelRemote  TunnelMode = "remote"
	TunnelDynamic TunnelMode = "dynamic"
)

type TunnelStatus string

const (
	TunnelStopped  TunnelStatus = "stopped"
	TunnelStarting TunnelStatus = "starting"
	TunnelRunning  TunnelStatus = "running"
	TunnelError    TunnelStatus = "error"
)

// TunnelSpec 是一条隧道的持久配置。
type TunnelSpec struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	HostID     string     `json:"hostId"`
	Mode       TunnelMode `json:"mode"`
	BindAddr   string     `json:"bindAddr"`
	LocalPort  int        `json:"localPort"`
	RemoteHost string     `json:"remoteHost,omitempty"`
	RemotePort int        `json:"remotePort,omitempty"`
	LocalHost  string     `json:"localHost,omitempty"`
	AutoStart  bool       `json:"autoStart"`
}

// TunnelState 是运行期状态快照。
type TunnelState struct {
	Spec       TunnelSpec
	Status     TunnelStatus
	Active     int64
	BytesIn    int64
	BytesOut   int64
	LastError  string
	StartedAt  time.Time
	ListenAddr string
}

type tunnelRuntime struct {
	active   int64
	bytesIn  int64
	bytesOut int64

	stopOnce sync.Once
	spec     TunnelSpec
	status   TunnelStatus
	lastErr  string
	started  time.Time
	listen   string
	cancel   context.CancelFunc
	conns    map[net.Conn]struct{}
	clients  []*Conn
	listener net.Listener
	wg       sync.WaitGroup
	mu       sync.Mutex
}

// TunnelManager 管理全部隧道。
type TunnelManager struct {
	saveMu    sync.Mutex
	mu        sync.Mutex
	tunnels   map[string]*tunnelRuntime
	order     []string
	closed    bool
	dial      func(ctx context.Context, hostID string) (*Conn, error)
	path      string
	events    *core.Dispatcher
	ephemeral map[string]*ephemeralTunnel
}

// TunnelDialer 为隧道提供目标 SSH 连接（通常经 P1-1 跳板链）。
type TunnelDialer func(ctx context.Context, hostID string) (*Conn, error)

func NewTunnelManager(trust any, events *core.Dispatcher, dial TunnelDialer, path string) *TunnelManager {
	m := &TunnelManager{tunnels: map[string]*tunnelRuntime{}, dial: dial, path: path, events: events}
	m.load()
	return m
}

func (m *TunnelManager) load() {
	if m.path == "" {
		return
	}
	data, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	var specs []TunnelSpec
	if json.Unmarshal(data, &specs) != nil {
		return
	}
	for _, s := range specs {
		if s.ID == "" {
			continue
		}
		m.tunnels[s.ID] = &tunnelRuntime{spec: s, status: TunnelStopped, conns: map[net.Conn]struct{}{}}
		m.order = append(m.order, s.ID)
	}
}

func (m *TunnelManager) Save() error {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()
	if m.path == "" {
		return nil
	}
	m.mu.Lock()
	specs := make([]TunnelSpec, 0, len(m.order))
	for _, id := range m.order {
		if rt := m.tunnels[id]; rt != nil {
			specs = append(specs, rt.spec)
		}
	}
	m.mu.Unlock()
	data, err := json.MarshalIndent(specs, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".ssh-tunnels-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, m.path)
}

func (m *TunnelManager) Add(spec TunnelSpec) error {
	if err := validateTunnelSpec(spec); err != nil {
		return err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return core.NewError(core.ErrState, "tunnel.add", "隧道管理器已关闭", nil)
	}
	if _, exists := m.tunnels[spec.ID]; exists {
		m.mu.Unlock()
		return core.NewError(core.ErrInvalid, "tunnel.add", "隧道 ID 已存在", nil)
	}
	m.tunnels[spec.ID] = &tunnelRuntime{spec: spec, status: TunnelStopped, conns: map[net.Conn]struct{}{}}
	m.order = append(m.order, spec.ID)
	m.mu.Unlock()
	return m.Save()
}

func (m *TunnelManager) Remove(id string) error {
	m.mu.Lock()
	rt := m.tunnels[id]
	if rt == nil || m.closed {
		m.mu.Unlock()
		return core.NewError(core.ErrState, "tunnel.remove", "隧道不存在或管理器已关闭", nil)
	}
	delete(m.tunnels, id)
	for i, v := range m.order {
		if v == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	m.stopRuntime(rt)
	return m.Save()
}

func validateTunnelSpec(s TunnelSpec) error {
	if strings.TrimSpace(s.ID) == "" {
		return core.NewError(core.ErrInvalid, "tunnel", "隧道 ID 不能为空", nil)
	}
	if strings.TrimSpace(s.HostID) == "" {
		return core.NewError(core.ErrInvalid, "tunnel", "请选择关联的 SSH 主机", nil)
	}
	switch s.Mode {
	case TunnelLocal:
		if s.LocalPort < 1 || s.LocalPort > 65535 {
			return core.NewError(core.ErrInvalid, "tunnel", "本地端口必须在 1-65535 之间", nil)
		}
		if strings.TrimSpace(s.RemoteHost) == "" || s.RemotePort < 1 || s.RemotePort > 65535 {
			return core.NewError(core.ErrInvalid, "tunnel", "请填写有效的远端主机与端口", nil)
		}
	case TunnelRemote:
		if s.RemotePort < 1 || s.RemotePort > 65535 {
			return core.NewError(core.ErrInvalid, "tunnel", "远端监听端口必须在 1-65535 之间", nil)
		}
		if strings.TrimSpace(s.RemoteHost) == "" {
			return core.NewError(core.ErrInvalid, "tunnel", "请填写远端监听地址", nil)
		}
		if s.LocalPort < 1 || s.LocalPort > 65535 {
			return core.NewError(core.ErrInvalid, "tunnel", "本地目标端口必须在 1-65535 之间", nil)
		}
	case TunnelDynamic:
		if s.LocalPort < 1 || s.LocalPort > 65535 {
			return core.NewError(core.ErrInvalid, "tunnel", "SOCKS5 监听端口必须在 1-65535 之间", nil)
		}
	default:
		return core.NewError(core.ErrInvalid, "tunnel", "未知隧道模式", nil)
	}
	if strings.TrimSpace(s.BindAddr) == "" {
		s.BindAddr = "127.0.0.1"
	}
	return nil
}

func tunnelBind(s TunnelSpec) string {
	bind := strings.TrimSpace(s.BindAddr)
	if bind == "" {
		bind = "127.0.0.1"
	}
	return bind
}

// Start 启动一条已配置的隧道（幂等：已运行直接返回）。
func (m *TunnelManager) Start(ctx context.Context, id string) error {
	m.mu.Lock()
	rt := m.tunnels[id]
	if rt == nil {
		m.mu.Unlock()
		return core.NewError(core.ErrNotFound, "tunnel.start", "隧道不存在", nil)
	}
	if rt.status == TunnelRunning || rt.status == TunnelStarting {
		m.mu.Unlock()
		return nil
	}
	if m.closed {
		m.mu.Unlock()
		return core.NewError(core.ErrState, "tunnel.start", "隧道管理器已关闭", nil)
	}
	if rt.status == TunnelError && rt.listener != nil {
		m.mu.Unlock()
		return core.NewError(core.ErrState, "tunnel", "请先停止异常隧道再重启", nil)
	}
	attempt, abort := context.WithCancel(ctx)
	defer abort()
	rt.cancel = abort
	rt.status = TunnelStarting
	spec := rt.spec
	m.mu.Unlock()

	fail := func(err error) error {
		m.mu.Lock()
		rt.status = TunnelError
		if err != nil {
			rt.lastErr = core.Scrub(err.Error(), nil)
		}
		m.mu.Unlock()
		return err
	}
	if m.dial == nil {
		return fail(core.NewError(core.ErrState, "tunnel.start", "未配置 SSH 拨号器", nil))
	}
	client, err := m.dial(attempt, spec.HostID)
	if err != nil {
		return fail(err)
	}
	stop := context.AfterFunc(attempt, func() { client.Close() })
	var ln net.Listener
	if spec.Mode == TunnelRemote {
		ln, err = client.Listen("tcp", net.JoinHostPort(spec.RemoteHost, strconv.Itoa(spec.RemotePort)))
	} else {
		ln, err = net.Listen("tcp", net.JoinHostPort(tunnelBind(spec), strconv.Itoa(spec.LocalPort)))
	}
	stop()
	if err != nil {
		client.Close()
		return fail(core.NewError(core.ErrAddress, "tunnel.start", "隧道监听失败", err))
	}
	m.mu.Lock()
	if m.closed || m.tunnels[id] != rt || attempt.Err() != nil {
		m.mu.Unlock()
		client.Close()
		ln.Close()
		return fail(context.Canceled)
	}
	tctx, cancel := context.WithCancel(context.Background())
	rt.cancel = cancel
	rt.listener, rt.listen = ln, ln.Addr().String()
	rt.clients = []*Conn{client}
	rt.status, rt.started, rt.lastErr = TunnelRunning, time.Now(), ""
	rt.wg.Add(1)
	m.mu.Unlock()
	go m.acceptLoop(tctx, rt, ln, client, spec)
	m.publish(id, "running", nil)
	return nil
}

func (m *TunnelManager) acceptLoop(ctx context.Context, rt *tunnelRuntime, ln net.Listener, client *Conn, spec TunnelSpec) {
	// A local listener does not observe SSH transport EOF. Wake Accept on disconnect.
	if client.Client != nil {
		rt.wg.Add(1)
		go func() {
			defer rt.wg.Done()
			_ = client.Wait()
			if ctx.Err() == nil {
				_ = ln.Close()
			}
		}()
	}
	defer func() {
		rt.wg.Done()
		if ctx.Err() == nil {
			m.stopRuntime(rt)
		}
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
			}
			m.mu.Lock()
			if ctx.Err() == nil {
				rt.listen = ""
				rt.status = TunnelError
				rt.lastErr = core.Scrub(err.Error(), nil)
			}
			m.mu.Unlock()
			return
		}
		rt.wg.Add(1)
		go func(local net.Conn) {
			defer rt.wg.Done()
			m.handleTunnelConn(ctx, rt, local, client, spec)
		}(c)
	}
}

func (m *TunnelManager) handleTunnelConn(ctx context.Context, rt *tunnelRuntime, local net.Conn, client *Conn, spec TunnelSpec) {
	rt.mu.Lock()
	if ctx.Err() != nil {
		rt.mu.Unlock()
		local.Close()
		return
	}
	rt.conns[local] = struct{}{}
	rt.mu.Unlock()
	atomic.AddInt64(&rt.active, 1)
	defer func() {
		atomic.AddInt64(&rt.active, -1)
		rt.mu.Lock()
		delete(rt.conns, local)
		rt.mu.Unlock()
		_ = local.Close()
	}()
	var remote net.Conn
	var err error
	switch spec.Mode {
	case TunnelLocal:
		remote, err = client.Dial("tcp", net.JoinHostPort(spec.RemoteHost, strconv.Itoa(spec.RemotePort)))
	case TunnelRemote:
		remote, err = (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(firstNonEmpty(spec.LocalHost, "127.0.0.1"), strconv.Itoa(spec.LocalPort)))
	case TunnelDynamic:
		remote, err = acceptSOCKS5(ctx, local, client)
	}
	if err != nil {
		m.mu.Lock()
		rt.lastErr = core.Scrub(err.Error(), nil)
		m.mu.Unlock()
		return
	}
	defer remote.Close()
	rt.mu.Lock()
	if ctx.Err() != nil {
		rt.mu.Unlock()
		return
	}
	rt.conns[remote] = struct{}{}
	rt.mu.Unlock()
	defer func() {
		rt.mu.Lock()
		delete(rt.conns, remote)
		rt.mu.Unlock()
	}()
	done := make(chan struct{}, 2)
	go func() {
		n, _ := io.Copy(remote, local)
		atomic.AddInt64(&rt.bytesIn, n)
		done <- struct{}{}
	}()
	go func() {
		n, _ := io.Copy(local, remote)
		atomic.AddInt64(&rt.bytesOut, n)
		done <- struct{}{}
	}()
	remaining := 2
	select {
	case <-done:
		remaining--
	case <-ctx.Done():
	}
	_ = local.Close()
	_ = remote.Close()
	for ; remaining > 0; remaining-- {
		<-done
	}
}

// Stop 停止单条隧道并等待活动连接退出。
func (m *TunnelManager) Stop(id string) error {
	m.mu.Lock()
	rt := m.tunnels[id]
	if rt == nil {
		m.mu.Unlock()
		return core.NewError(core.ErrNotFound, "tunnel.stop", "隧道不存在", nil)
	}
	// 摘下旧代次。迟到的拨号必须通过身份检查才可发布监听。
	m.tunnels[id] = &tunnelRuntime{spec: rt.spec, status: TunnelStopped, conns: map[net.Conn]struct{}{}}
	m.mu.Unlock()
	m.stopRuntime(rt)
	m.publish(id, "stopped", nil)
	return nil
}

func (m *TunnelManager) stopRuntime(rt *tunnelRuntime) {
	rt.stopOnce.Do(func() {
		if rt.cancel != nil {
			rt.cancel()
		}
		for _, cl := range rt.clients {
			_ = cl.Close()
		}
		if rt.listener != nil {
			_ = rt.listener.Close()
		}
		rt.mu.Lock()
		for c := range rt.conns {
			_ = c.Close()
		}
		rt.mu.Unlock()
		rt.wg.Wait()
	})
}

func (m *TunnelManager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	var rts []*tunnelRuntime
	for id, rt := range m.tunnels {
		rts = append(rts, rt)
		m.tunnels[id] = &tunnelRuntime{spec: rt.spec, status: TunnelStopped}
	}
	for _, e := range m.ephemeral {
		rts = append(rts, e.rt)
	}
	m.ephemeral = nil
	m.mu.Unlock()
	for _, rt := range rts {
		m.stopRuntime(rt)
	}
	return nil
}

// Status 返回全部隧道状态快照。
func (m *TunnelManager) Status() []TunnelState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]TunnelState, 0, len(m.order))
	for _, id := range m.order {
		rt := m.tunnels[id]
		if rt == nil {
			continue
		}
		out = append(out, TunnelState{Spec: rt.spec, Status: rt.status, Active: atomic.LoadInt64(&rt.active),
			BytesIn: atomic.LoadInt64(&rt.bytesIn), BytesOut: atomic.LoadInt64(&rt.bytesOut),
			LastError: rt.lastErr, StartedAt: rt.started, ListenAddr: rt.listen})
	}
	return out
}

// EnsureEphemeralLocal 为 SQL/API 目标创建/复用一个 127.0.0.1:0 的临时本地转发，
// 返回随机端口。refs 增加引用计数；ReleaseEphemeralLocal 释放。
func (m *TunnelManager) EnsureEphemeralLocal(ctx context.Context, sshHostID, host string, port int) (int, error) {
	if strings.TrimSpace(sshHostID) == "" || strings.TrimSpace(host) == "" || port < 1 || port > 65535 {
		return 0, core.NewError(core.ErrInvalid, "tunnel.ephemeral", "SSH 隧道目标无效", nil)
	}
	key := sshHostID + "|" + net.JoinHostPort(host, strconv.Itoa(port))
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return 0, context.Canceled
	}
	if m.ephemeral == nil {
		m.ephemeral = map[string]*ephemeralTunnel{}
	}
	if e := m.ephemeral[key]; e != nil && e.port > 0 {
		if e.rt.status == TunnelError {
			m.mu.Unlock()
			return 0, core.NewError(core.ErrState, "tunnel.ephemeral", "SSH 已断开，请释放旧连接后重试", nil)
		}
		e.refs++
		m.mu.Unlock()
		return e.port, nil
	}
	m.mu.Unlock()
	if m.dial == nil {
		return 0, core.NewError(core.ErrState, "tunnel.ephemeral", "未配置 SSH 拨号器", nil)
	}
	client, err := m.dial(ctx, sshHostID)
	if err != nil {
		return 0, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		client.Close()
		return 0, core.NewError(core.ErrAddress, "tunnel.ephemeral", "无法分配本地回环端口", err)
	}
	m.mu.Lock()
	if m.closed || ctx.Err() != nil {
		m.mu.Unlock()
		ln.Close()
		client.Close()
		return 0, context.Canceled
	}
	if other := m.ephemeral[key]; other != nil {
		if other.rt.status == TunnelError {
			m.mu.Unlock()
			ln.Close()
			client.Close()
			return 0, context.Canceled
		}
		other.refs++
		m.mu.Unlock()
		ln.Close()
		client.Close()
		return other.port, nil
	}
	tctx, cancel := context.WithCancel(context.Background())
	rt := &tunnelRuntime{cancel: cancel, listener: ln, clients: []*Conn{client}, conns: map[net.Conn]struct{}{}}
	e := &ephemeralTunnel{rt: rt, port: ln.Addr().(*net.TCPAddr).Port, refs: 1}
	m.ephemeral[key] = e
	rt.wg.Add(1)
	m.mu.Unlock()
	go m.acceptLoop(tctx, rt, ln, client, TunnelSpec{Mode: TunnelLocal, RemoteHost: host, RemotePort: port})
	return e.port, nil
}

func (m *TunnelManager) ReleaseEphemeralLocal(sshHostID, host string, port int) {
	key := sshHostID + "|" + net.JoinHostPort(host, strconv.Itoa(port))
	m.mu.Lock()
	e := m.ephemeral[key]
	if e == nil {
		m.mu.Unlock()
		return
	}
	e.refs--
	if e.refs > 0 {
		m.mu.Unlock()
		return
	}
	delete(m.ephemeral, key)
	m.mu.Unlock()
	m.stopRuntime(e.rt)
}

// DialContext 返回经指定 SSH 主机的 net.Conn 拨号器，用于 httpsvc 的
// http.Transport.DialContext。
func (m *TunnelManager) DialContext(ctx context.Context, hostID string) (func(context.Context, string, string) (net.Conn, error), error) {
	if m.dial == nil {
		return nil, core.NewError(core.ErrState, "tunnel.dial", "未配置 SSH 拨号器", nil)
	}
	return func(dctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			return nil, core.NewError(core.ErrInvalid, "tunnel.dial", "仅支持 TCP 隧道", nil)
		}
		host, p, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		port, err := strconv.Atoi(p)
		if err != nil {
			return nil, err
		}
		local, err := m.EnsureEphemeralLocal(dctx, hostID, host, port)
		if err != nil {
			return nil, err
		}
		release := func() { m.ReleaseEphemeralLocal(hostID, host, port) }
		c, err := (&net.Dialer{}).DialContext(dctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(local)))
		if err != nil {
			release()
			return nil, err
		}
		return &apiLease{Conn: c, release: sync.OnceFunc(release)}, nil
	}, nil
}

type apiLease struct {
	net.Conn
	release func()
}

func (c *apiLease) Close() error { err := c.Conn.Close(); c.release(); return err }

type ephemeralTunnel struct {
	rt         *tunnelRuntime
	port, refs int
}

func (m *TunnelManager) publish(id, state string, err error) {
	if m.events == nil {
		return
	}
	ev := core.Event{Kind: core.EventSSH, ID: "tunnel:" + id, State: state}
	if err != nil {
		ev.Err = &core.Error{Kind: core.ErrorKind("tunnel"), Op: "tunnel", Message: core.Scrub(err.Error(), nil)}
	}
	_ = ev
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

var _ = errors.Is
var _ = fmt.Sprintf
