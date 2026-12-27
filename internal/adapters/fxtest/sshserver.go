// Package fxtest 提供可重复的进程内协议测试夹具（G21）。
//
// 使用回环地址与本机密钥，不发起任何外联请求；供 GLM 线路的自动化验收
// 与 DeepSeek 线路的本地联调复用。全部入口注册 t.Cleanup 自动回收。
//
//   - NewSSHServer：受控 SSH 服务（密码认证、回显 shell、可选 SFTP 子系统、
//     密钥轮换、活跃会话计数）。
//   - OpenTrustStore：独立的临时主机信任存储。
package fxtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"

	gossh "golang.org/x/crypto/ssh"
)

// SSHServer 是进程内受控 SSH 服务。
type SSHServer struct {
	t        *testing.T
	listener net.Listener
	config   *gossh.ServerConfig
	key      gossh.Signer

	activeSessions       int32
	sessionSeq           int32
	sftpRoot             string
	sftpGate             *sftpOutputGate
	stallSFTP            atomic.Bool
	sftpRequests         atomic.Int32
	initialPTY           atomic.Uint64
	currentPTY           atomic.Uint64
	authCounter          *int32       // 认证回调计数（G65 阶段边界验证）
	keepaliveCount       atomic.Int32 // keepalive@openssh.com 请求计数
	stallKeepalive       atomic.Bool  // true = 不回应心跳（超时/断连夹具）
	agentForwardRequests atomic.Int32 // auth-agent-req@openssh.com 请求计数

	connsMu sync.Mutex
	conns   map[net.Conn]struct{}
	setupMu sync.Mutex // guards config/sftpRoot/sftpGate against setter vs accept goroutine
}

// NewSSHServer 启动受控服务。allowedUser/allowedPass 为空时拒绝一切密码认证。
// 关闭通过 t.Cleanup 自动执行，也可提前调用 Close。
func NewSSHServer(t *testing.T, allowedUser, allowedPass string) *SSHServer {
	return NewSSHServerWithKeys(t, allowedUser, allowedPass, nil)
}

// NewSSHServerWithKeys 启动受控服务，并额外接受给定公钥（SSH 私钥认证测试）。
// allowedKeys 为空时保持「仅密码认证」的原行为。
func NewSSHServerWithKeys(t *testing.T, allowedUser, allowedPass string, allowedKeys []gossh.PublicKey) *SSHServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("生成主机密钥失败: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("构建签名器失败: %v", err)
	}
	var authAttempts int32
	config := &gossh.ServerConfig{
		PasswordCallback: func(conn gossh.ConnMetadata, password []byte) (*gossh.Permissions, error) {
			atomic.AddInt32(&authAttempts, 1)
			if allowedUser != "" && conn.User() == allowedUser && string(password) == allowedPass {
				return &gossh.Permissions{}, nil
			}
			return nil, fmt.Errorf("password rejected for %q", conn.User())
		},
	}
	if len(allowedKeys) > 0 {
		allowed := make(map[string]bool, len(allowedKeys))
		for _, k := range allowedKeys {
			allowed[string(k.Marshal())] = true
		}
		config.PublicKeyCallback = func(conn gossh.ConnMetadata, key gossh.PublicKey) (*gossh.Permissions, error) {
			atomic.AddInt32(&authAttempts, 1)
			if allowedUser != "" && conn.User() == allowedUser && allowed[string(key.Marshal())] {
				return &gossh.Permissions{}, nil
			}
			return nil, fmt.Errorf("public key rejected for %q", conn.User())
		}
	}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	srv := &SSHServer{t: t, listener: listener, config: config, key: signer}
	srv.authCounter = &authAttempts
	go srv.acceptLoop()
	t.Cleanup(srv.Close)
	return srv
}

func (s *SSHServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *SSHServer) handleConn(conn net.Conn) {
	s.connsMu.Lock()
	if s.conns == nil {
		s.conns = make(map[net.Conn]struct{})
	}
	s.conns[conn] = struct{}{}
	s.connsMu.Unlock()
	defer func() {
		s.connsMu.Lock()
		delete(s.conns, conn)
		s.connsMu.Unlock()
	}()
	s.setupMu.Lock()
	sconn, chans, reqs, err := gossh.NewServerConn(conn, s.config)
	s.setupMu.Unlock()
	if err != nil {
		return // 认证或握手失败
	}
	_ = sconn
	go discardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() == "session" {
			go s.handleSession(newChan)
			continue
		}
		if newChan.ChannelType() == "direct-tcpip" {
			go s.handleDirectTCPIP(newChan)
			continue
		}
		newChan.Reject(gossh.UnknownChannelType, "unsupported")
	}
}

// SetKeyboardInteractive 启用 keyboard-interactive 认证（必须在连接前调用）。
// 服务端按给定问题/回显标记发起挑战，接受任意应答（测试自动密码回落/UI 回调）。
func (s *SSHServer) SetKeyboardInteractive(questions []string, echos []bool) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	s.config.KeyboardInteractiveCallback = func(conn gossh.ConnMetadata, client gossh.KeyboardInteractiveChallenge) (*gossh.Permissions, error) {
		if _, err := client(conn.User(), "", questions, echos); err != nil {
			return nil, err
		}
		return &gossh.Permissions{}, nil
	}
}

// handleDirectTCPIP 支持 ProxyJump/端口转发的 direct-tcpip 通道。
func (s *SSHServer) handleDirectTCPIP(newChan gossh.NewChannel) {
	payload := newChan.ExtraData()
	readString := func() string {
		if len(payload) < 4 {
			return ""
		}
		n := int(binary.BigEndian.Uint32(payload[:4]))
		payload = payload[4:]
		if n < 0 || n > len(payload) {
			return ""
		}
		v := string(payload[:n])
		payload = payload[n:]
		return v
	}
	host := readString()
	if len(payload) < 4 {
		newChan.Reject(gossh.ConnectionFailed, "bad payload")
		return
	}
	port := int(binary.BigEndian.Uint32(payload[:4]))
	payload = payload[4:]
	_ = readString()
	if len(payload) < 4 {
		newChan.Reject(gossh.ConnectionFailed, "bad payload")
		return
	}
	_ = binary.BigEndian.Uint32(payload[:4])
	remote, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)), 5*time.Second)
	if err != nil {
		newChan.Reject(gossh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := newChan.Accept()
	if err != nil {
		remote.Close()
		return
	}
	go gossh.DiscardRequests(reqs)
	go func() { _, _ = io.Copy(ch, remote); ch.Close(); remote.Close() }()
	go func() { _, _ = io.Copy(remote, ch); remote.Close(); ch.Close() }()
}

// discardRequests 消费全局请求（keepalive 等），并确认心跳。
func discardRequests(reqs <-chan *gossh.Request) {
	for req := range reqs {
		if req.WantReply {
			req.Reply(true, nil)
		}
	}
}

func (s *SSHServer) handleSession(newChan gossh.NewChannel) {
	channel, reqs, err := newChan.Accept()
	if err != nil {
		return
	}
	atomic.AddInt32(&s.activeSessions, 1)
	defer atomic.AddInt32(&s.activeSessions, -1)

	marker := fmt.Sprintf("s%d>", atomic.AddInt32(&s.sessionSeq, 1))
	shellStarted := false
	startShell := func() {
		if shellStarted {
			return
		}
		shellStarted = true
		fmt.Fprintf(channel, "%s echo ready\r\n", marker)
		go func() {
			buf := make([]byte, 1024)
			for {
				n, readErr := channel.Read(buf)
				if readErr != nil {
					channel.Close()
					return
				}
				input := strings.TrimSpace(string(buf[:n]))
				if input == "exit" {
					// 模拟远端 shell 正常退出：先发 exit-status=0，再关闭通道
					// （客户端 Wait 得到 nil，而非 ExitMissing）。
					channel.SendRequest("exit-status", false, gossh.Marshal(struct{ Status uint32 }{0}))
					channel.Close()
					return
				}
				fmt.Fprintf(channel, "%s %s\r\n", marker, buf[:n])
			}
		}()
	}
	for req := range reqs {
		switch req.Type {
		case "pty-req":
			var size struct {
				Term                      string
				Cols, Rows, Width, Height uint32
				Modes                     string
			}
			if err := gossh.Unmarshal(req.Payload, &size); err == nil {
				value := uint64(size.Cols)<<32 | uint64(size.Rows)
				s.initialPTY.Store(value)
				s.currentPTY.Store(value)
			}
			req.Reply(true, nil)
		case "shell":
			req.Reply(true, nil)
			startShell()
		case "exec":
			req.Reply(true, nil)
			fmt.Fprintf(channel, "%s exec-ok\r\n", marker)
			channel.Close()
			return
		case "window-change":
			var size struct{ Cols, Rows, Width, Height uint32 }
			if err := gossh.Unmarshal(req.Payload, &size); err == nil {
				s.currentPTY.Store(uint64(size.Cols)<<32 | uint64(size.Rows))
			}
			req.Reply(true, nil)
		case "keepalive@openssh.com":
			s.keepaliveCount.Add(1)
			if s.stallKeepalive.Load() {
				continue // 不应答心跳：驱动客户端超时保护
			}
			req.Reply(true, nil)
		case "auth-agent-req@openssh.com":
			s.agentForwardRequests.Add(1)
			req.Reply(true, nil)
		case "subsystem":
			if len(req.Payload) > 4 && string(req.Payload[4:]) == "sftp" {
				s.sftpRequests.Add(1)
				if s.stallSFTP.Load() {
					// 阻塞夹具：不应答子系统请求（客户端挂在建立阶段）。
					continue
				}
				req.Reply(true, nil)
				s.serveSFTP(channel)
				return
			}
			req.Reply(false, nil)
		default:
			req.Reply(false, nil)
		}
	}
	channel.Close()
}

// serveSFTP 在指定根目录上运行真实 SFTP 服务端。
func (s *SSHServer) serveSFTP(channel gossh.Channel) {
	s.setupMu.Lock()
	root, gate := s.sftpRoot, s.sftpGate
	s.setupMu.Unlock()
	if root == "" {
		channel.Close()
		return
	}
	var transport io.ReadWriteCloser = channel
	if gate != nil {
		transport = &gatedSFTPChannel{ReadWriteCloser: channel, remaining: gate.bytes, release: gate.release}
	}
	server, err := sftp.NewServer(transport, sftp.WithServerWorkingDirectory(root))
	if err != nil {
		channel.Close()
		return
	}
	if serveErr := server.Serve(); serveErr != nil {
		s.t.Logf("sftp server exit: %v", serveErr)
	}
	channel.Close()
}

type sftpOutputGate struct {
	bytes   int
	release <-chan struct{}
}

type gatedSFTPChannel struct {
	io.ReadWriteCloser
	mu        sync.Mutex
	remaining int
	release   <-chan struct{}
}

func (c *gatedSFTPChannel) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.remaining <= 0 {
		<-c.release
	}
	n, err := c.ReadWriteCloser.Write(p)
	c.remaining -= n
	return n, err
}

// GateSFTPOutput pauses writes after a byte budget. Configure it before connecting
// and close release during test cleanup.
func (s *SSHServer) GateSFTPOutput(bytes int, release <-chan struct{}) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	s.sftpGate = &sftpOutputGate{bytes: bytes, release: release}
}

// SetStallSFTP 开启握手后阻塞（子系统请求不应答）夹具（G69）。
func (s *SSHServer) SetStallSFTP(stall bool) { s.stallSFTP.Store(stall) }

// KeepaliveRequests counts observed keepalive@openssh.com requests.
func (s *SSHServer) KeepaliveRequests() int32 { return s.keepaliveCount.Load() }

// AgentForwardRequests counts observed auth-agent-req@openssh.com requests.
func (s *SSHServer) AgentForwardRequests() int32 { return s.agentForwardRequests.Load() }

// SetStallKeepalive 开启后不应答心跳请求（验证回复超时与断连保护）。
func (s *SSHServer) SetStallKeepalive(stall bool) { s.stallKeepalive.Store(stall) }

// SFTPRequests counts observed SFTP subsystem requests.
func (s *SSHServer) SFTPRequests() int32 { return s.sftpRequests.Load() }

// SetSFTPRoot 启用 SFTP 子系统并设定根目录（连接建立前调用）。
// 服务端把请求路径拼接在该目录下；客户端使用相对路径访问。
func (s *SSHServer) SetSFTPRoot(dir string) {
	s.setupMu.Lock()
	s.sftpRoot = dir
	s.setupMu.Unlock()
}

// ActiveSessions 返回当前活跃会话数（资源回收验证）。
func (s *SSHServer) PTYSize(initial bool) (cols, rows int) {
	value := s.currentPTY.Load()
	if initial {
		value = s.initialPTY.Load()
	}
	return int(value >> 32), int(uint32(value))
}

func (s *SSHServer) ActiveSessions() int32 { return atomic.LoadInt32(&s.activeSessions) }

// Addr 返回 "127.0.0.1:port"。
func (s *SSHServer) Addr() string { return s.listener.Addr().String() }

// HostPort 返回拆分后的主机与端口。
func (s *SSHServer) HostPort() (string, int) {
	addr := s.listener.Addr().String()
	idx := strings.LastIndex(addr, ":")
	host := addr[:idx]
	port := 0
	for _, ch := range addr[idx+1:] {
		port = port*10 + int(ch-'0')
	}
	return host, port
}

// Fingerprint 返回服务器公钥指纹（SHA256:…，与客户端计算一致）。
func (s *SSHServer) Fingerprint() string {
	digest := sha256.Sum256(s.key.PublicKey().Marshal())
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(digest[:])
}

// KeyAlgorithm 返回主机密钥算法名。
func (s *SSHServer) KeyAlgorithm() string { return s.key.PublicKey().Type() }

// RotateKey 更换服务器主机密钥（模拟密钥变化场景），立即生效。
func (s *SSHServer) RotateKey() error {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		return err
	}
	s.key = signer
	s.config.AddHostKey(signer)
	return nil
}

// AuthAttempts 返回认证回调触发次数（G65 阶段边界：指纹校验应在认证前）。
func (s *SSHServer) AuthAttempts() int32 {
	if s.authCounter == nil {
		return 0
	}
	return atomic.LoadInt32(s.authCounter)
}

// ConnCount 返回当前已建立的连接数（G44 资源回收测量）。
func (s *SSHServer) ConnCount() int {
	s.connsMu.Lock()
	defer s.connsMu.Unlock()
	return len(s.conns)
}

// CloseConns 断开全部已建立的连接（模拟网络断线）。
func (s *SSHServer) CloseConns() {
	s.connsMu.Lock()
	defer s.connsMu.Unlock()
	for conn := range s.conns {
		conn.Close()
	}
}

// Close 关闭监听器（幂等）。
func (s *SSHServer) Close() { s.listener.Close() }
