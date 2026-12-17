package core

// tunnel_dial.go · 经 SSH 隧道的 TCP 拨号辅助。
//
// SQL/API 适配器只依赖 core；本文件把 ResolveSSHTunnel 的临时环回端口
// 转成 net.Conn 拨号函数，并在连接 Close 时释放隧道引用。

import (
	"context"
	"net"
	"strconv"
	"sync"
)

// SSHTunnelDialContext 返回一个拨号函数：每次拨号都为 t 解析/复用临时
// 本地隧道并连接其 127.0.0.1 端口；返回的连接在 Close 时释放引用。
// 调用方保留原始地址用于 TLS ServerName 等校验，拨号实际走隧道。
func SSHTunnelDialContext(t Target) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network != "tcp" && network != "tcp4" && network != "tcp6" {
			network = "tcp"
		}
		resolved, release, err := ResolveSSHTunnel(ctx, t)
		if err != nil {
			return nil, err
		}
		target := net.JoinHostPort(resolved.Host, strconv.Itoa(resolved.Port))
		conn, derr := (&net.Dialer{}).DialContext(ctx, network, target)
		if derr != nil {
			if release != nil {
				release()
			}
			return nil, derr
		}
		if release == nil {
			return conn, nil
		}
		return &tunnelLeaseConn{Conn: conn, release: release}, nil
	}
}

type tunnelLeaseConn struct {
	net.Conn
	once    sync.Once
	release func()
}

func (c *tunnelLeaseConn) Close() error {
	err := c.Conn.Close()
	c.once.Do(func() {
		if c.release != nil {
			c.release()
		}
	})
	return err
}

// UnregisterSSHTunnelResolver 仅当当前解析器就是 r 时清除，避免误清后续注册。
func UnregisterSSHTunnelResolver(r SSHTunnelResolver) {
	sshTunnelMu.Lock()
	if sshTunnelResolver == r {
		sshTunnelResolver = nil
	}
	sshTunnelMu.Unlock()
}
