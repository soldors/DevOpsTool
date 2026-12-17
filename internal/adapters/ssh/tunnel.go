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
	spec     TunnelSpec
	status   TunnelStatus
	lastErr  string
	started  time.Time
	listen   string
	active   int64
	bytesIn  int64
	bytesOut int64
	cancel   context.CancelFunc
	conns    map[net.Conn]struct{}
	clients  []*Conn
	listener net.Listener
	wg       sync.WaitGroup
	mu       sync.Mutex
}

// TunnelManager 管理全部隧道。
type TunnelManager struct {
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
	if err := m.Stop(id); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.tunnels, id)
	for i, v := range m.order {
		if v == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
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
	client, err := m.dial(ctx, spec.HostID)
	if err != nil {
		return fail(err)
	}
	tctx, cancel := context.WithCancel(context.Background())
	rt.cancel = cancel
	switch spec.Mode {
	case TunnelLocal, TunnelDynamic:
		addr := net.JoinHostPort(tunnelBind(spec), strconv.Itoa(spec.LocalPort))
		ln, lerr := net.Listen("tcp", addr)
		if lerr != nil {
			client.Close()
			return fail(core.NewError(core.ErrAddress, "tunnel.start", "无法监听本地地址 "+addr, lerr))
		}
		rt.listener = ln
		rt.listen = ln.Addr().String()
		m.mu.Lock()
		rt.clients = append(rt.clients, client)
		rt.status = TunnelRunning
		rt.started = time.Now()
		rt.lastErr = ""
		m.mu.Unlock()
		rt.wg.Add(1)
		go m.acceptLoop(tctx, rt, ln, client, spec)
	case TunnelRemote:
		remoteAddr := net.JoinHostPort(spec.RemoteHost, strconv.Itoa(spec.RemotePort))
		ln, lerr := client.Listen("tcp", remoteAddr)
		if lerr != nil {
			client.Close()
			return fail(core.NewError(core.ErrAddress, "tunnel.start", "远端监听失败："+remoteAddr, lerr))
		}
		rt.listener = ln
		rt.listen = remoteAddr
		m.mu.Lock()
		rt.clients = append(rt.clients, client)
		rt.status = TunnelRunning
		rt.started = time.Now()
		rt.lastErr = ""
		m.mu.Unlock()
		rt.wg.Add(1)
		go m.acceptLoop(tctx, rt, ln, client, spec)
	}
	m.publish(id, "running", nil)
	return nil
}

func (m *TunnelManager) acceptLoop(ctx context.Context, rt *tunnelRuntime, ln net.Listener, client *Conn, spec TunnelSpec) {
	defer rt.wg.Done()
	for {
		c, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			default:
			}
			m.mu.Lock()
			if rt.status == TunnelRunning {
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
		remote, err = net.DialTimeout("tcp", net.JoinHostPort(firstNonEmpty(spec.LocalHost, "127.0.0.1"), strconv.Itoa(spec.LocalPort)), 10*time.Second)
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
	select {
	case <-done:
	case <-ctx.Done():
	}
	_ = local.SetDeadline(time.Now())
	_ = remote.SetDeadline(time.Now())
}

// Stop 停止单条隧道并等待活动连接退出。
func (m *TunnelManager) Stop(id string) error {
	m.mu.Lock()
	rt := m.tunnels[id]
	if rt == nil {
		m.mu.Unlock()
		return core.NewError(core.ErrNotFound, "tunnel.stop", "隧道不存在", nil)
	}
	m.mu.Unlock()
	m.stopRuntime(rt)
	m.publish(id, "stopped", nil)
	return nil
}

func (m *TunnelManager) stopRuntime(rt *tunnelRuntime) {
	if rt.cancel != nil {
		rt.cancel()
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
	m.mu.Lock()
	for _, cl := range rt.clients {
		if cl != nil {
			_ = cl.Close()
		}
	}
	rt.clients = nil
	rt.listener = nil
	rt.listen = ""
	rt.status = TunnelStopped
	rt.lastErr = ""
	m.mu.Unlock()
}

// Close 停止并释放全部隧道。
func (m *TunnelManager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	rts := make([]*tunnelRuntime, 0, len(m.tunnels))
	for _, id := range m.order {
		rts = append(rts, m.tunnels[id])
	}
	m.mu.Unlock()
	for i := len(rts) - 1; i >= 0; i-- {
		m.stopRuntime(rts[i])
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
	if m.ephemeral == nil {
		m.ephemeral = map[string]*ephemeralTunnel{}
	}
	if e := m.ephemeral[key]; e != nil && e.port > 0 {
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
	e := &ephemeralTunnel{key: key, listener: ln, client: client, port: ln.Addr().(*net.TCPAddr).Port, refs: 1,
		host: host, remotePort: port, conns: map[net.Conn]struct{}{}}
	m.mu.Lock()
	m.ephemeral[key] = e
	m.mu.Unlock()
	go e.accept()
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
	e.close()
}

// DialContext 返回经指定 SSH 主机的 net.Conn 拨号器，用于 httpsvc 的
// http.Transport.DialContext。
func (m *TunnelManager) DialContext(ctx context.Context, hostID string) (func(context.Context, string, string) (net.Conn, error), error) {
	if m.dial == nil {
		return nil, core.NewError(core.ErrState, "tunnel.dial", "未配置 SSH 拨号器", nil)
	}
	client, err := m.dial(ctx, hostID)
	if err != nil {
		return nil, err
	}
	return func(dctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			return nil, core.NewError(core.ErrInvalid, "tunnel.dial", "仅支持 TCP 隧道", nil)
		}
		type result struct {
			c   net.Conn
			err error
		}
		ch := make(chan result, 1)
		go func() {
			c, e := client.Dial("tcp", addr)
			ch <- result{c, e}
		}()
		select {
		case <-dctx.Done():
			return nil, core.NewError(core.ErrCanceled, "tunnel.dial", "操作已取消", dctx.Err())
		case r := <-ch:
			return r.c, r.err
		}
	}, nil
}

type ephemeralTunnel struct {
	key        string
	listener   net.Listener
	client     *Conn
	port       int
	refs       int
	host       string
	remotePort int
	conns      map[net.Conn]struct{}
	mu         sync.Mutex
	once       sync.Once
}

func (e *ephemeralTunnel) accept() {
	for {
		c, err := e.listener.Accept()
		if err != nil {
			return
		}
		go func(local net.Conn) {
			remote, derr := e.client.Dial("tcp", net.JoinHostPort(e.host, strconv.Itoa(e.remotePort)))
			if derr != nil {
				local.Close()
				return
			}
			e.mu.Lock()
			e.conns[local] = struct{}{}
			e.conns[remote] = struct{}{}
			e.mu.Unlock()
			go func() { _, _ = io.Copy(remote, local); remote.Close() }()
			go func() { _, _ = io.Copy(local, remote); local.Close() }()
			e.mu.Lock()
			delete(e.conns, local)
			delete(e.conns, remote)
			e.mu.Unlock()
		}(c)
	}
}

func (e *ephemeralTunnel) close() {
	e.once.Do(func() {
		_ = e.listener.Close()
		e.mu.Lock()
		for c := range e.conns {
			_ = c.Close()
		}
		e.mu.Unlock()
		if e.client != nil {
			_ = e.client.Close()
		}
	})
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
