package tnsnet

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"opstool/internal/adapters/tracer"
)

const (
	maxProxyConns      = 64
	maxCachedConnect   = 16 * 1024
	maxHandshakeBuffer = 64 * 1024
)

type proxyStats struct {
	listen, targetHost string
	targetPort         int
	active, accepted   int64
	captured, dropped  int64
	bytesFwd           int64
	lastError          string
}

type proxy struct {
	cfg        Config
	listener   net.Listener
	listenAddr string
	mu         sync.Mutex
	conns      map[int64]*proxyConn
	nextID     int64
	wg         sync.WaitGroup
	closed     atomic.Bool
	emit       func(ev tracer.TraceEvent)
	onEncrypt  func()
	lastErr    string
	accepted   atomic.Int64
	captured   atomic.Int64
	dropped    atomic.Int64
	bytesFwd   atomic.Int64
}

func startProxy(cfg Config, emit func(ev tracer.TraceEvent), onEncrypt func()) (*proxy, error) {
	if emit == nil {
		return nil, fmt.Errorf("代理事件回调为空")
	}
	if strings.TrimSpace(cfg.TargetHost) == "" {
		return nil, fmt.Errorf("目标数据库主机不能为空")
	}
	if cfg.TargetPort <= 0 {
		cfg.TargetPort = 1521
	}
	if cfg.ListenPort < 0 || cfg.ListenPort > 65535 {
		return nil, fmt.Errorf("本地监听端口必须在 1–65535 之间")
	}
	addr := fmt.Sprintf("127.0.0.1:%d", cfg.ListenPort)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("监听 127.0.0.1:%d 失败: %w", cfg.ListenPort, err)
	}
	p := &proxy{
		cfg: cfg, listener: ln, listenAddr: ln.Addr().String(),
		conns: make(map[int64]*proxyConn), emit: emit, onEncrypt: onEncrypt,
	}
	p.wg.Add(1)
	go p.acceptLoop()
	return p, nil
}

func (p *proxy) stop() {
	if p == nil || !p.closed.CompareAndSwap(false, true) {
		return
	}
	p.listener.Close()
	p.mu.Lock()
	conns := make([]*proxyConn, 0, len(p.conns))
	for id, pc := range p.conns {
		conns = append(conns, pc)
		delete(p.conns, id)
	}
	p.mu.Unlock()
	for _, pc := range conns {
		pc.closeBoth()
	}
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func (p *proxy) snapshot() proxyStats {
	p.mu.Lock()
	active := int64(len(p.conns))
	lastErr := p.lastErr
	p.mu.Unlock()
	return proxyStats{listen: p.listenAddr, targetHost: p.cfg.TargetHost, targetPort: p.cfg.TargetPort,
		active: active, accepted: p.accepted.Load(), captured: p.captured.Load(),
		dropped: p.dropped.Load(), bytesFwd: p.bytesFwd.Load(), lastError: lastErr}
}

func (p *proxy) setError(msg string) {
	p.mu.Lock()
	p.lastErr = msg
	p.mu.Unlock()
}

func (p *proxy) acceptLoop() {
	defer p.wg.Done()
	for {
		client, err := p.listener.Accept()
		if err != nil {
			if p.closed.Load() {
				return
			}
			return
		}
		if p.closed.Load() {
			client.Close()
			return
		}
		p.mu.Lock()
		if len(p.conns) >= maxProxyConns {
			p.mu.Unlock()
			client.Close()
			continue
		}
		id := p.nextID
		p.nextID++
		_, portText, _ := net.SplitHostPort(p.listenAddr)
		listenPort, _ := strconv.Atoi(portText)
		remote, _ := client.RemoteAddr().(*net.TCPAddr)
		clientPort, clientIP := 0, "127.0.0.1"
		if remote != nil {
			clientPort = remote.Port
			if remote.IP != nil {
				clientIP = remote.IP.String()
			}
		}
		pc := &proxyConn{proxy: p, id: id, client: client, clientIP: clientIP,
			clientPort: clientPort, listenPort: listenPort, clientDone: make(chan struct{})}
		pc.parser = newParser(pc.emitSQL)
		pc.parser.onEncrypt = p.onEncrypt
		pc.pid, pc.appName = lookupProcess(clientIP, uint16(clientPort), "127.0.0.1", uint16(listenPort))
		p.conns[id] = pc
		p.accepted.Add(1)
		p.mu.Unlock()
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			pc.serve()
		}()
	}
}

func (p *proxy) removeConn(id int64) {
	p.mu.Lock()
	delete(p.conns, id)
	p.mu.Unlock()
}

func (p *proxy) emitEvent(ev tracer.TraceEvent) {
	p.captured.Add(1)
	p.emit(ev)
}

type proxyConn struct {
	proxy      *proxy
	id         int64
	client     net.Conn
	clientIP   string
	clientPort int
	listenPort int
	pid        uint32
	appName    string

	mu         sync.Mutex
	server     net.Conn
	closed     bool
	closeOnce  sync.Once
	parser     *parser
	clientDone chan struct{}

	hsMu         sync.Mutex
	hsBuf        []byte
	connectCache []byte
	hsReleased   bool
}

// observeClientHandshake caches the client's original TNS CONNECT packet(s)
// so a server REDIRECT can be handled transparently by replaying the handshake
// to the redirected target instead of leaking the real address to the client.
func (pc *proxyConn) observeClientHandshake(data []byte) {
	pc.hsMu.Lock()
	defer pc.hsMu.Unlock()
	if pc.hsReleased {
		return
	}
	pc.hsBuf = append(pc.hsBuf, data...)
	for len(pc.hsBuf) >= tnsHeaderLen {
		length := int(pc.hsBuf[0])<<8 | int(pc.hsBuf[1])
		if length < tnsHeaderLen || length > 2*1024*1024 {
			pc.hsBuf = pc.hsBuf[1:]
			continue
		}
		if len(pc.hsBuf) < length {
			break
		}
		pkt := pc.hsBuf[:length]
		pc.hsBuf = pc.hsBuf[length:]
		switch pkt[4] {
		case tnsTypeConnect:
			if len(pc.connectCache)+length <= maxCachedConnect {
				pc.connectCache = append(pc.connectCache, pkt...)
			}
		case tnsTypeData:
			// Handshake is over; release the cached CONNECT packet.
			pc.hsReleased = true
			pc.connectCache = nil
			pc.hsBuf = nil
			return
		}
	}
	if len(pc.hsBuf) > maxHandshakeBuffer {
		pc.hsReleased = true
		pc.connectCache = nil
		pc.hsBuf = nil
	}
}

func (pc *proxyConn) cachedConnect() []byte {
	pc.hsMu.Lock()
	defer pc.hsMu.Unlock()
	if len(pc.connectCache) == 0 {
		return nil
	}
	return append([]byte(nil), pc.connectCache...)
}

func (pc *proxyConn) setServer(server net.Conn) {
	pc.mu.Lock()
	pc.server = server
	pc.mu.Unlock()
}

func (pc *proxyConn) detachServer(server net.Conn) {
	pc.mu.Lock()
	if pc.server == server {
		pc.server = nil
	}
	pc.mu.Unlock()
	server.Close()
}

func (pc *proxyConn) closeBoth() {
	pc.closeOnce.Do(func() {
		pc.mu.Lock()
		pc.closed = true
		srv := pc.server
		pc.server = nil
		pc.mu.Unlock()
		pc.client.Close()
		if srv != nil {
			srv.Close()
		}
	})
}

// writeServer routes client bytes to the current upstream. During a REDIRECT
// reconnect the old server is detached briefly; retry until the new upstream
// is ready instead of dropping the client connection.
func (pc *proxyConn) writeServer(data []byte) error {
	deadline := time.Now().Add(6 * time.Second)
	for {
		pc.mu.Lock()
		srv, closed := pc.server, pc.closed
		pc.mu.Unlock()
		if closed {
			return net.ErrClosed
		}
		if srv != nil {
			if _, err := srv.Write(data); err == nil {
				return nil
			}
			pc.mu.Lock()
			current := pc.server
			closed = pc.closed
			pc.mu.Unlock()
			if current == srv && !closed {
				return fmt.Errorf("proxy write upstream failed")
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("proxy upstream unavailable")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (pc *proxyConn) serve() {
	defer pc.proxy.removeConn(pc.id)
	defer pc.closeBoth()
	go func() {
		defer close(pc.clientDone)
		pc.pumpClientToServer()
	}()
	target := net.JoinHostPort(pc.proxy.cfg.TargetHost, strconv.Itoa(pc.proxy.cfg.TargetPort))
	reconnect := false
	for attempt := 0; attempt < 4; attempt++ {
		pc.parser.setTarget(target)
		server, err := net.DialTimeout("tcp", target, 5*time.Second)
		if err != nil {
			if reconnect {
				pc.proxy.setError("REDIRECT 目标连接失败: " + err.Error())
			}
			break
		}
		if reconnect {
			// A server REDIRECT is never forwarded to the client. Replay the
			// client's original TNS CONNECT to the new listener so ACCEPT and
			// all later traffic stay on this local proxy connection.
			connect := pc.cachedConnect()
			if len(connect) == 0 {
				pc.proxy.setError("收到 REDIRECT 但缺少可重放的 CONNECT 握手包，已断开连接")
				server.Close()
				break
			}
			if _, werr := server.Write(connect); werr != nil {
				pc.proxy.setError("REDIRECT 重放 CONNECT 失败: " + werr.Error())
				server.Close()
				break
			}
		}
		pc.setServer(server)
		next := pc.pumpServerToClient(server)
		pc.detachServer(server)
		if pc.proxy.closed.Load() {
			break
		}
		if next == "" {
			break
		}
		target = next
		reconnect = true
	}
	pc.closeBoth()
	select {
	case <-pc.clientDone:
	case <-time.After(500 * time.Millisecond):
	}
}

func (pc *proxyConn) pumpClientToServer() {
	buf := make([]byte, 32*1024)
	for {
		n, err := pc.client.Read(buf)
		if n > 0 {
			data := buf[:n]
			pc.observeClientHandshake(data)
			pc.parser.feed(data)
			pc.proxy.bytesFwd.Add(int64(n))
			if werr := pc.writeServer(data); werr != nil {
				pc.closeBoth()
				return
			}
		}
		if err != nil {
			pc.closeBoth()
			return
		}
	}
}

func (pc *proxyConn) pumpServerToClient(server net.Conn) string {
	buf := make([]byte, 32*1024)
	for {
		n, err := server.Read(buf)
		if n > 0 {
			data := buf[:n]
			pc.parser.response(time.Now())
			if addr := pc.parser.detectRedirect(data); addr != "" {
				// Swallow REDIRECT: the client must never learn the real target
				// address and bypass the proxy. serve() reconnects and replays
				// the cached CONNECT instead.
				return addr
			}
			if _, werr := pc.client.Write(data); werr != nil {
				pc.closeBoth()
				return ""
			}
		}
		if err != nil {
			return ""
		}
	}
}

func (pc *proxyConn) emitSQL(sql string, params []tracer.Param, durationMS float64, now time.Time) {
	service := pc.parser.serviceOf()
	if strings.TrimSpace(service) == "" {
		service = pc.proxy.cfg.Service
	}
	target := pc.parser.targetOf()
	route := fmt.Sprintf("%s:%d → %s", pc.clientIP, pc.clientPort, target)
	ev := buildNetworkEvent(tracer.ModeOracleProxy, sql, params, durationMS, now,
		pc.clientIP, pc.pid, pc.appName, service, route)
	pc.proxy.emitEvent(ev)
}
