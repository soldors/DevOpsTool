// Package ssh 是 SSH 协议适配器（G17/G18）。
//
// 主机信任流程：
//  1. InspectHostKey 在不做认证的前提下获取服务器指纹并给出信任状态；
//  2. UI 将未知/变更指纹呈现给用户确认（sshcfg.Store.Confirm）；
//  3. Ping/Test 执行完整连接与认证，指纹不符时拒绝并返回 host-key 错误。
//
// 认证：密码认证（凭据引用解析出 username/password）。
package ssh

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// HostKeyInfo 是服务器主机密钥信息（确认对话框使用）。
type HostKeyInfo struct {
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
}

// Client 是 SSH 连接客户端。
type Client struct {
	Trust *sshcfg.Store
}

// New 返回客户端。
func New(trust *sshcfg.Store) *Client { return &Client{Trust: trust} }

// InspectHostKey 只获取主机密钥与信任状态，不做认证。
// 状态 unknown/changed 时错误为 ErrHostKey，HostKeyInfo 仍返回供确认对话框使用。
func (c *Client) InspectHostKey(ctx context.Context, host string, port int) (HostKeyInfo, sshcfg.TrustState, error) {
	info, state, err := c.inspect(ctx, host, port)
	if err != nil {
		return info, state, err
	}
	switch state {
	case sshcfg.TrustConfirmed:
		return info, state, nil
	default:
		// G36：未确认与已变更指纹使用可区分的固定文案（主机键为归一化标识）。
		if state == sshcfg.TrustChanged {
			return info, state, core.NewError(core.ErrHostKey, "ssh.inspect",
				fmt.Sprintf("主机密钥已变化，连接被阻断：请经人工核验流程确认主机 %s 的新指纹",
					sshcfg.NormalizeHost(host, port)), nil)
		}
		return info, state, core.NewError(core.ErrHostKey, "ssh.inspect",
			fmt.Sprintf("首次连接，请确认主机 %s 的新指纹", sshcfg.NormalizeHost(host, port)), nil)
	}
}

// capturedKey 通过 HostKeyCallback 捕获服务器密钥后中断连接（不做认证）。
var errKeyCaptured = fmt.Errorf("host key captured")

func (c *Client) inspect(ctx context.Context, host string, port int) (HostKeyInfo, sshcfg.TrustState, error) {
	var captured HostKeyInfo
	state := sshcfg.TrustUnknown
	callback := func(hostname string, remote net.Addr, key gossh.PublicKey) error {
		captured = fingerprintOf(key)
		if c.Trust != nil {
			state = c.Trust.Verify(host, port, captured.Algorithm, captured.Fingerprint)
		}
		// 已确认且匹配：继续（回调返回 nil 才能完成握手）。
		if state == sshcfg.TrustConfirmed {
			return nil
		}
		return errKeyCaptured
	}
	config := &gossh.ClientConfig{
		User:            "nobody",
		Auth:            []gossh.AuthMethod{gossh.Password("")},
		HostKeyCallback: callback,
		Timeout:         10 * time.Second,
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", portOrDefault(port)))
	conn, err := dialContext(ctx, addr, config)
	if err == nil {
		conn.Close()
		// 已确认且匹配。
		return captured, sshcfg.TrustConfirmed, nil
	}
	if captured.Fingerprint != "" {
		return captured, state, nil // 密钥已捕获，信任状态见返回值
	}
	return HostKeyInfo{}, sshcfg.TrustUnknown, classifyDial(err)
}

func portOrDefault(port int) int {
	if port <= 0 {
		return 22
	}
	return port
}

// Ping 实现 core.Dialer（连接测试）：完整握手 + 密码认证。
func (c *Client) Ping(ctx context.Context, t core.Target, s core.Secrets) (core.ServerInfo, error) {
	started := time.Now()
	// 1. 主机信任检查。
	info, state, err := c.InspectHostKey(ctx, t.Host, t.Port)
	if err != nil {
		return core.ServerInfo{}, err
	}
	_ = info
	_ = state
	// 2. 认证连接。
	conn, version, err := c.dialWithAuth(ctx, t, s)
	if err != nil {
		return core.ServerInfo{}, err
	}
	conn.Close()
	return core.ServerInfo{
		Version:    version,
		Elapsed:    time.Since(started),
		Permission: core.PermissionReadWrite, // SSH 会话可交互执行命令
		Database:   "",
		TLSUsed:    false,
	}, nil
}

func (c *Client) dialWithAuth(ctx context.Context, t core.Target, s core.Secrets) (*gossh.Client, string, error) {
	user := s["username"]
	if user == "" {
		user = t.ConnectUser
	}
	if user == "" {
		return nil, "", core.NewError(core.ErrInvalid, "ssh.auth", "缺少 SSH 用户名", nil)
	}
	// 统一认证构造：「测试连接」与真实终端会话共用（私钥 / 密码）。
	methods, aerr := authMethodsFromSecrets(s)
	if aerr != nil {
		return nil, "", aerr
	}
	usesKey := AuthUsesKey(s)
	callback := func(hostname string, remote net.Addr, key gossh.PublicKey) error {
		fp := fingerprintOf(key)
		if c.Trust != nil {
			state := c.Trust.Verify(t.Host, t.Port, fp.Algorithm, fp.Fingerprint)
			if state == sshcfg.TrustConfirmed {
				return nil
			}
			return core.NewError(core.ErrHostKey, "ssh.handshake",
				"主机指纹未确认或已变化，连接被拒绝", nil)
		}
		return core.NewError(core.ErrHostKey, "ssh.handshake", "未配置主机信任", nil)
	}
	config := &gossh.ClientConfig{
		User:            user,
		Auth:            methods,
		HostKeyCallback: callback,
		Timeout:         10 * time.Second,
	}
	addr := net.JoinHostPort(t.Host, fmt.Sprintf("%d", portOrDefault(t.Port)))
	conn, err := dialContext(ctx, addr, config)
	if err != nil {
		var ce *core.Error
		if errors.As(err, &ce) {
			ce.Message = core.Scrub(ce.Message, s) // 回调错误（如 host-key）保留分类并脱敏
			return nil, "", ce
		}
		msg := err.Error()
		switch {
		case containsAny(msg, []string{"unable to authenticate", "auth failed", "permission denied"}):
			// G36：认证失败使用固定文案，不含服务器原始错误与用户名组合。
			hint := "SSH 认证失败，请检查用户名与密码"
			if usesKey {
				hint = "SSH 认证失败，请检查用户名与私钥（及私钥口令）"
			}
			return nil, "", core.NewError(core.ErrAuth, "ssh.auth", hint, core.ScrubError(err, s))
		case containsAny(msg, []string{"no supported methods remain", "no auth"}):
			hint := "服务器不接受密码认证"
			if usesKey {
				hint = "服务器不接受公钥认证"
			}
			return nil, "", core.NewError(core.ErrAuth, "ssh.auth", hint, core.ScrubError(err, s))
		}
		ce2 := classifyDial(err)
		ce2.Message = core.Scrub(ce2.Message, s) // 其余错误一律脱敏（用户名/密码组合串）
		return nil, "", ce2
	}
	return conn, string(conn.ServerVersion()), nil
}

// dialContext 分两段实现 ctx 取消（G35）：
//   - TCP：net.Dialer.DialContext 原生支持取消，取消后不会留下迟到连接；
//   - 握手：gossh.NewClientConn 的版本交换读取无法被 ctx 打断，
//     用守护 goroutine 在取消时关闭连接，使阻塞读立即返回并回收连接。
func dialContext(ctx context.Context, addr string, config *gossh.ClientConfig) (*gossh.Client, error) {
	d := net.Dialer{}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	handshakeDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			conn.Close() // 解除握手阻塞并关闭迟到连接
		case <-handshakeDone:
		}
	}()
	sconn, chans, reqs, err := gossh.NewClientConn(conn, addr, config)
	close(handshakeDone)
	if err != nil {
		conn.Close() // 握手失败：立即回收（认证从未开始）
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr // 取消优先于握手错误
		}
		return nil, err
	}
	return gossh.NewClient(sconn, chans, reqs), nil
}

func fingerprintOf(key gossh.PublicKey) HostKeyInfo {
	digest := sha256.Sum256(key.Marshal())
	return HostKeyInfo{
		Algorithm:   key.Type(),
		Fingerprint: "SHA256:" + base64.RawStdEncoding.EncodeToString(digest[:]),
	}
}

func containsAny(msg string, keys []string) bool {
	lower := strings.ToLower(msg)
	for _, key := range keys {
		if key != "" && strings.Contains(lower, key) {
			return true
		}
	}
	return false
}

func classifyDial(err error) *core.Error {
	if errors.Is(err, context.Canceled) {
		return core.NewError(core.ErrCanceled, "ssh.dial", "操作已取消", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.NewError(core.ErrTimeout, "ssh.dial", "操作超时", err)
	}
	msg := err.Error()
	switch {
	case containsAny(msg, []string{"no such host", "connection refused", "i/o timeout", "timed out", "network unreachable", "connectex"}):
		return core.NewError(core.ErrAddress, "ssh.dial", "无法连接到 SSH 服务器，请检查地址与端口", err)
	case containsAny(msg, []string{"ssh:", "handshake"}):
		return core.NewError(core.ErrTLS, "ssh.dial", "SSH 协议握手失败", err)
	}
	return core.NewError(core.ErrInternal, "ssh.dial", msg, err)
}

// BeginHostKeyConfirmation 把探查到的指纹登记为待确认项（G34 接线口）。
// UI 展示 PendingConfirmation 的指纹并由用户决定：ConfirmPending（首次）/
// ConfirmPendingAfterReview（变更核验）/ CancelPending（取消）。
func (c *Client) BeginHostKeyConfirmation(host string, port int, info HostKeyInfo) (sshcfg.PendingConfirmation, error) {
	if c.Trust == nil {
		return sshcfg.PendingConfirmation{}, core.NewError(core.ErrState, "ssh.inspect", "未配置主机信任存储", nil)
	}
	return c.Trust.BeginConfirm(host, port, info.Algorithm, info.Fingerprint)
}
