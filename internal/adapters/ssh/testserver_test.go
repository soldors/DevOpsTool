package ssh

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"

	gossh "golang.org/x/crypto/ssh"
)

// testSSHServer 是进程内受控 SSH 服务（G17/G18/G19 测试用）。
type testSSHServer struct {
	t              *testing.T
	listener       net.Listener
	config         *gossh.ServerConfig
	key            gossh.Signer
	sessions       chan gossh.NewChannel // 每个接受的会话通道
	closeFn        func()
	activeSessions int32 // 活跃会话计数（资源回收验证）
	sessionSeq     int32
	sftpRoot       string
}

// newSSHServer 启动受控服务。allowedUser/allowedPass 为空时拒绝一切密码认证。
func newSSHServer(t *testing.T, allowedUser, allowedPass string) *testSSHServer {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("生成主机密钥失败: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("构建签名器失败: %v", err)
	}
	_ = pub
	config := &gossh.ServerConfig{
		PasswordCallback: func(conn gossh.ConnMetadata, password []byte) (*gossh.Permissions, error) {
			if allowedUser != "" && conn.User() == allowedUser && string(password) == allowedPass {
				return &gossh.Permissions{}, nil
			}
			return nil, fmt.Errorf("password rejected for %q", conn.User())
		},
	}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听失败: %v", err)
	}
	srv := &testSSHServer{
		t:        t,
		listener: listener,
		config:   config,
		key:      signer,
		sessions: make(chan gossh.NewChannel, 32),
	}
	go srv.acceptLoop()
	t.Cleanup(srv.Close)
	return srv
}

func (s *testSSHServer) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(conn)
	}
}

func (s *testSSHServer) handleConn(conn net.Conn) {
	sconn, chans, reqs, err := gossh.NewServerConn(conn, s.config)
	if err != nil {
		return // 认证或握手失败
	}
	_ = sconn
	go gossh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() == "session" {
			go s.handleSession(newChan)
			continue
		}
		newChan.Reject(gossh.UnknownChannelType, "unsupported")
	}
}

// handleSession 运行回显 shell：每个会话有独立标记，输入原样回显。
func (s *testSSHServer) handleSession(newChan gossh.NewChannel) {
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
		fmt.Fprintf(channel, "%s echo ready\n", marker)
		go func() {
			buf := make([]byte, 1024)
			for {
				n, err := channel.Read(buf)
				if err != nil {
					channel.Close()
					return
				}
				fmt.Fprintf(channel, "%s %s\n", marker, buf[:n])
			}
		}()
	}
	for req := range reqs {
		switch req.Type {
		case "pty-req":
			req.Reply(true, nil)
		case "shell":
			req.Reply(true, nil)
			startShell()
		case "exec":
			req.Reply(true, nil)
			fmt.Fprintf(channel, "%s exec-ok\n", marker)
			channel.Close()
			return
		case "window-change":
			req.Reply(true, nil)
		case "keepalive@openssh.com":
			req.Reply(true, nil)
		case "subsystem":
			if len(req.Payload) > 4 && string(req.Payload[4:]) == "sftp" {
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

// serveSFTP 在指定根目录上运行真实 SFTP 服务端（G19 测试）。
func (s *testSSHServer) serveSFTP(channel gossh.Channel) {
	if s.sftpRoot == "" {
		channel.Close()
		return
	}
	server, err := sftp.NewServer(channel, sftp.WithServerWorkingDirectory(s.sftpRoot))
	if err != nil {
		channel.Close()
		return
	}
	if err := server.Serve(); err != nil {
		s.t.Logf("sftp server exit: %v", err)
	}
	channel.Close()
}

// ActiveSessions 返回当前活跃会话数。
func (s *testSSHServer) ActiveSessions() int32 { return atomic.LoadInt32(&s.activeSessions) }

// Addr 返回 "127.0.0.1:port"。
func (s *testSSHServer) Addr() string { return s.listener.Addr().String() }

// Fingerprint 返回服务器密钥指纹（与客户端计算方式一致）。
func (s *testSSHServer) Fingerprint() string {
	digest := sha256Sum(s.key.PublicKey().Marshal())
	return "SHA256:" + base64Raw(digest)
}

func (s *testSSHServer) Close() {
	s.listener.Close()
}

// RotateKey 更换服务器主机密钥（模拟密钥变化场景）。
func (s *testSSHServer) RotateKey() error {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		return err
	}
	s.key = signer
	return nil
}

func sha256Sum(data []byte) []byte {
	digest := sha256.Sum256(data)
	return digest[:]
}

func base64Raw(data []byte) string {
	return base64.RawStdEncoding.EncodeToString(data)
}

// RotateKey 后需要重启监听器才能生效；简单实现：重建 config 中的主机密钥由
// acceptLoop 的下一次握手读取 s.config —— gossh.ServerConfig 的 AddHostKey
// 在握手时读取，因此直接追加新密钥即可生效。
func (s *testSSHServer) rotateConfig() {
	s.config.AddHostKey(s.key)
}

// SetSFTPRoot 启用 SFTP 子系统并设定根目录（必须在连接建立前调用）。
func (s *testSSHServer) SetSFTPRoot(dir string) { s.sftpRoot = dir }
