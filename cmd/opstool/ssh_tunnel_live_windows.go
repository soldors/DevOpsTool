package main

// ssh_tunnel_live_windows.go · 隧道管理器到真实 SSH 主机（含跳板链/Agent）的拨号桥。

import (
	"context"
	"strconv"
	"strings"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

func (b *sshLive) dialTunnelHost(ctx context.Context, hostID string) (*ssh.Conn, error) {
	var host sshHost
	found := false
	for _, h := range b.d.app.ssh.hosts {
		if h.id == hostID {
			host, found = h, true
			break
		}
	}
	if !found {
		return nil, core.NewError(core.ErrNotFound, "tunnel.dial", "隧道关联的 SSH 主机不存在", nil)
	}
	secrets, err := b.hostSecrets(ctx, host)
	if err != nil {
		return nil, err
	}
	opts, err := b.hostDialOptions(ctx, host)
	if err != nil {
		return nil, err
	}
	port := atoiPos(strings.TrimSpace(host.port))
	if port <= 0 {
		port = 22
	}
	target := core.Target{Host: host.host, Port: port, ConnectUser: host.user}
	return b.client.Dial(ssh.WithDialOptions(ctx, opts), target, secrets)
}

var _ = strconv.Itoa
