package main

// ssh_jump_windows.go · 桌面侧跳板机链解析与拨号选项组装。
//
// 主机清单的 JumpHostID 形成链；这里按连接→库→Schema 无关的 SSH 主机模型
// 解析，环路/超过 5 跳在拨号前就返回明确错误。每跳凭据在内存解析，不落盘。

import (
	"context"
	"strings"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

func (b *sshLive) hostSecrets(ctx context.Context, h sshHost) (core.Secrets, error) {
	if h.authKind == sshAuthAgent {
		return core.Secrets{"username": h.user, "authMode": "agent"}, nil
	}
	secrets, err := b.creds.Resolve(ctx, core.CredentialRef(h.credRef))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(secrets["username"]) == "" {
		secrets["username"] = h.user
	}
	return secrets, nil
}

// hostDialOptions 解析 host 的跳板链并返回 adapter 拨号选项。
func (b *sshLive) hostDialOptions(ctx context.Context, host sshHost) (ssh.DialOptions, error) {
	lookup := func(id string) (sshHost, bool) {
		for _, h := range b.d.app.ssh.hosts {
			if h.id == id {
				return h, true
			}
		}
		return sshHost{}, false
	}
	seen := map[string]bool{host.id: true}
	var chain []sshHost
	id := strings.TrimSpace(host.jumpHostID)
	for depth := 0; id != ""; depth++ {
		if depth >= ssh.MaxJumpHops {
			return ssh.DialOptions{}, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机链超过最大 5 跳限制", nil)
		}
		if seen[id] {
			return ssh.DialOptions{}, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机链存在环路："+id, nil)
		}
		seen[id] = true
		h, ok := lookup(id)
		if !ok {
			return ssh.DialOptions{}, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机不存在或已删除："+id, nil)
		}
		chain = append(chain, h)
		id = strings.TrimSpace(h.jumpHostID)
	}
	// 从最外层（链尾）开始拨号。
	opts := ssh.DialOptions{}
	for i := len(chain) - 1; i >= 0; i-- {
		h := chain[i]
		secrets, err := b.hostSecrets(ctx, h)
		if err != nil {
			return ssh.DialOptions{}, err
		}
		port := atoiPos(strings.TrimSpace(h.port))
		if port <= 0 {
			port = 22
		}
		opts.JumpHosts = append(opts.JumpHosts, ssh.JumpHost{
			ID: h.id, Name: h.name, Host: h.host, Port: port, User: h.user,
			JumpHostID: h.jumpHostID, Secrets: secrets,
		})
	}
	return opts, nil
}
