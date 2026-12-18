//go:build windows

package ssh

// agent_windows.go · Windows OpenSSH Agent 命名管道客户端（纯 Go）。
//
// 默认连接 \\.\pipe\openssh-ssh-agent；SSH_AUTH_SOCK 可覆盖（测试用命名管道）。

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"syscall"
	"time"

	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"opstool/internal/core"
)

const defaultAgentPipe = `\\.\pipe\openssh-ssh-agent`

type pipeConn struct {
	f    *os.File
	path string
}

func (p *pipeConn) Read(b []byte) (int, error)         { return p.f.Read(b) }
func (p *pipeConn) Write(b []byte) (int, error)        { return p.f.Write(b) }
func (p *pipeConn) Close() error                       { return p.f.Close() }
func (p *pipeConn) LocalAddr() net.Addr                { return pipeAddr(p.path) }
func (p *pipeConn) RemoteAddr() net.Addr               { return pipeAddr(p.path) }
func (p *pipeConn) SetDeadline(t time.Time) error      { return p.f.SetDeadline(t) }
func (p *pipeConn) SetReadDeadline(t time.Time) error  { return p.f.SetReadDeadline(t) }
func (p *pipeConn) SetWriteDeadline(t time.Time) error { return p.f.SetWriteDeadline(t) }

type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

func openAgentConn() (net.Conn, error) {
	path := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK"))
	if path == "" {
		path = defaultAgentPipe
	}
	if !strings.HasPrefix(strings.ToLower(path), "\\\\.\\pipe\\") {
		return nil, core.NewError(core.ErrInvalid, "ssh.agent", "Windows OpenSSH Agent 的 SSH_AUTH_SOCK 必须是本机命名管道", nil)
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, core.NewError(core.ErrState, "ssh.agent",
				"未检测到 Windows OpenSSH Agent 服务，请确认 ssh-agent 已启动并已加载密钥", err)
		}
		return nil, core.NewError(core.ErrState, "ssh.agent",
			"无法连接 Windows OpenSSH Agent："+core.Scrub(err.Error(), nil), err)
	}
	return &pipeConn{f: os.NewFile(uintptr(handle), path), path: path}, nil
}

// agentSigners 从 OpenSSH Agent 获取可用签名器。
func agentSigners(contexts ...context.Context) ([]gossh.Signer, error) {
	conn, err := openAgentConn()
	if err != nil {
		return nil, err
	}
	if len(contexts) > 0 {
		context.AfterFunc(contexts[0], func() { conn.Close() })
	}
	ag := agent.NewClient(conn)
	signers, err := ag.Signers()
	if err != nil {
		conn.Close()
		return nil, core.NewError(core.ErrAuth, "ssh.agent", "读取 Windows OpenSSH Agent 密钥失败", err)
	}
	if len(signers) == 0 {
		conn.Close()
		return nil, core.NewError(core.ErrAuth, "ssh.agent",
			"未检测到 Windows OpenSSH Agent 服务，请确认 ssh-agent 已启动并已加载密钥", nil)
	}
	return signers, nil
}

func agentAuthMethod(ctx context.Context) (gossh.AuthMethod, error) {
	signers, err := agentSigners(ctx)
	if err != nil {
		return nil, err
	}
	return gossh.PublicKeys(signers...), nil
}
