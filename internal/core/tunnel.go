package core

// tunnel.go · 跨模块 SSH 隧道解析入口。
//
// SQL/API 模块只依赖该接口，不直接依赖 SSH 适配器；桌面启动时注册
// *ssh.TunnelManager 实现。解析成功返回改写后的 Target（Host=127.0.0.1、
// Port=临时环回端口）与释放函数；原 Target.Host 保留在 Target.OriginalHost
// 之外由调用方用于 TLS ServerName。

import (
	"context"
	"sync"
)

type SSHTunnelResolver interface {
	EnsureEphemeralLocal(ctx context.Context, sshHostID, host string, port int) (int, error)
	ReleaseEphemeralLocal(sshHostID, host string, port int)
}

var (
	sshTunnelMu       sync.RWMutex
	sshTunnelResolver SSHTunnelResolver
)

func RegisterSSHTunnelResolver(r SSHTunnelResolver) {
	sshTunnelMu.Lock()
	sshTunnelResolver = r
	sshTunnelMu.Unlock()
}

func sshTunnelFor() SSHTunnelResolver {
	sshTunnelMu.RLock()
	r := sshTunnelResolver
	sshTunnelMu.RUnlock()
	return r
}

// ResolveSSHTunnel 在目标配置了 SSHTunnelHostID 时分配临时本地端口。
// 返回的 release 必须在连接/连接池关闭时调用；未配置隧道时 release 为 nil。
func ResolveSSHTunnel(ctx context.Context, t Target) (Target, func(), error) {
	if t.SSHTunnelHostID == "" {
		return t, nil, nil
	}
	r := sshTunnelFor()
	if r == nil {
		return t, nil, NewError(ErrState, "tunnel.resolve", "SSH 隧道管理器尚未就绪", nil)
	}
	port, err := r.EnsureEphemeralLocal(ctx, t.SSHTunnelHostID, t.Host, t.Port)
	if err != nil {
		return t, nil, err
	}
	origHost, origPort := t.Host, t.Port
	t.Host = "127.0.0.1"
	t.Port = port
	return t, func() { r.ReleaseEphemeralLocal(t.SSHTunnelHostID, origHost, origPort) }, nil
}
