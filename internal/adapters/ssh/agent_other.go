//go:build !windows

package ssh

// agent_other.go · 非 Windows 平台从 SSH_AUTH_SOCK 的 Unix socket 读取 agent。

import (
	"net"
	"os"
	"strings"

	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"opstool/internal/core"
)

func agentSigners() ([]gossh.Signer, error) {
	path := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK"))
	if path == "" {
		return nil, core.NewError(core.ErrState, "ssh.agent", "未检测到 SSH Agent（SSH_AUTH_SOCK 未设置）", nil)
	}
	conn, err := net.Dial("unix", path)
	if err != nil {
		return nil, core.NewError(core.ErrState, "ssh.agent", "无法连接 SSH Agent", err)
	}
	signers, err := agent.NewClient(conn).Signers()
	if err != nil || len(signers) == 0 {
		conn.Close()
		return nil, core.NewError(core.ErrAuth, "ssh.agent", "SSH Agent 中没有可用密钥", err)
	}
	return signers, nil
}

func agentAuthMethod() (gossh.AuthMethod, error) {
	signers, err := agentSigners()
	if err != nil {
		return nil, err
	}
	return gossh.PublicKeys(signers...), nil
}
