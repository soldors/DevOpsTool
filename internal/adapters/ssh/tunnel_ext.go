package ssh

// tunnel_ext.go · P1-2 由 UI/调用方使用的补充入口：导出受控 Dial 与
// 可编辑隧道配置（Update）。单独的隧道连接仍经跳板链与凭据解析。

import (
	"context"

	"opstool/internal/core"
)

// Dial 建立一条经已配置跳板链与认证方式的 SSH 连接，供隧道管理器作为
// TunnelDialer 使用。ctx 可携带 WithDialOptions(opts)。
func (c *Client) Dial(ctx context.Context, t core.Target, s core.Secrets) (*Conn, error) {
	conn, _, err := c.dialWithAuth(ctx, t, s)
	return conn, err
}

// Update 修改已存在隧道的配置。运行中的隧道先停止，保存后需重新 Start。
func (m *TunnelManager) Update(spec TunnelSpec) error {
	if err := validateTunnelSpec(spec); err != nil {
		return err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return core.NewError(core.ErrState, "tunnel.update", "隧道管理器已关闭", nil)
	}
	rt := m.tunnels[spec.ID]
	if rt == nil {
		m.mu.Unlock()
		return core.NewError(core.ErrNotFound, "tunnel.update", "隧道不存在", nil)
	}
	running := rt.status == TunnelRunning || rt.status == TunnelStarting
	m.mu.Unlock()
	if running {
		if err := m.Stop(spec.ID); err != nil {
			return err
		}
	}
	m.mu.Lock()
	rt = m.tunnels[spec.ID]
	if rt == nil {
		m.mu.Unlock()
		return core.NewError(core.ErrNotFound, "tunnel.update", "隧道不存在", nil)
	}
	rt.spec = spec
	rt.status = TunnelStopped
	rt.listen = ""
	rt.lastErr = ""
	m.mu.Unlock()
	return m.Save()
}
