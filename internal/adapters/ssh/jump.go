package ssh

// jump.go · 跳板机（ProxyJump）级联拨号与复合连接清理。
//
// 每一跳都独立执行 TOFU 指纹核验；未知/变更指纹返回带该跳身份与
// HostKeyInfo 的 *HostKeyPromptError（Kind=ErrHostKey），由 UI 逐跳确认。
// 连接关闭时按内层到外层的逆序释放全部 gossh.Client 与 net.Conn。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

const MaxJumpHops = 5

// Keep the library defaults untouched unless this particular hop opts in.
// x/crypto/ssh does not implement AES-256-CBC or DSA.
func applyLegacySSHAlgorithms(cfg *gossh.ClientConfig) {
	cfg.SetDefaults()
	extend := func(base []string, extra ...string) []string {
		out := slices.Clone(base)
		for _, name := range extra {
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
		return out
	}
	cfg.KeyExchanges = extend(cfg.KeyExchanges, "diffie-hellman-group-exchange-sha256", gossh.InsecureKeyExchangeDHGEXSHA1, gossh.InsecureKeyExchangeDH14SHA1, gossh.InsecureKeyExchangeDH1SHA1)
	cfg.Ciphers = extend(cfg.Ciphers, gossh.InsecureCipherAES128CBC, gossh.InsecureCipherTripleDESCBC)
	cfg.MACs = extend(cfg.MACs, "hmac-sha1")
	if cfg.HostKeyAlgorithms == nil {
		cfg.HostKeyAlgorithms = gossh.SupportedAlgorithms().HostKeys
	}
	cfg.HostKeyAlgorithms = extend(cfg.HostKeyAlgorithms, gossh.KeyAlgoRSA, gossh.CertAlgoRSAv01)
}

// JumpHost 是一跳的拨号参数。ID 用于环路检测，Secrets 只驻留内存。
type JumpHost struct {
	LegacyCrypto bool
	ID           string
	Name         string
	Host         string
	Port         int
	User         string
	JumpHostID   string
	Secrets      core.Secrets
}

// ChallengeHandler 处理 keyboard-interactive 挑战；返回的应答仅驻留内存，
// 调用方用后清零。取消应返回 context.Canceled（映射为 core.ErrCanceled）。
type ChallengeHandler func(ctx context.Context, name, instruction string, questions []string, echos []bool) ([]string, error)

// DialOptions 附加在 context 上，随 Manager/Browse/Transfer 的 ctx 透传。
type DialOptions struct {
	LegacyCrypto bool
	JumpHosts    []JumpHost
	Challenge    ChallengeHandler
	ForwardAgent bool
}

type dialOptionsKey struct{}

// WithDialOptions 返回携带跳板链/挑战回调的 context。
func WithDialOptions(ctx context.Context, opts DialOptions) context.Context {
	return context.WithValue(ctx, dialOptionsKey{}, opts)
}

func dialOptionsFromContext(ctx context.Context) DialOptions {
	if ctx == nil {
		return DialOptions{}
	}
	if v, ok := ctx.Value(dialOptionsKey{}).(DialOptions); ok {
		return v
	}
	return DialOptions{}
}

// HostKeyPromptError 携带跳板链中某一跳的主机标识与指纹信息。
type HostKeyPromptError struct {
	HostKeyInfo
	HostID string
	Host   string
	Port   int
	State  sshcfg.TrustState
	cause  *core.Error
}

func (e *HostKeyPromptError) Error() string {
	if e == nil || e.cause == nil {
		return ""
	}
	return e.cause.Error()
}

func (e *HostKeyPromptError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.cause
}

// ResolveJumpChain 根据 target.JumpHostID 解析跳板链，返回从最外层到紧邻
// 目标之前的顺序（不含目标自身）。出现环路或超过 MaxJumpHops 返回 ErrInvalid。
func ResolveJumpChain(target JumpHost, lookup func(id string) (JumpHost, bool)) ([]JumpHost, error) {
	if strings.TrimSpace(target.JumpHostID) == "" {
		return nil, nil
	}
	seen := map[string]bool{}
	if target.ID != "" {
		seen[target.ID] = true
	}
	var chain []JumpHost
	id := target.JumpHostID
	for depth := 0; ; depth++ {
		if depth >= MaxJumpHops {
			return nil, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机链超过最大 5 跳限制", nil)
		}
		if id == "" {
			break
		}
		if seen[id] {
			return nil, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机链存在环路："+id, nil)
		}
		seen[id] = true
		hop, ok := lookup(id)
		if !ok || strings.TrimSpace(hop.Host) == "" {
			return nil, core.NewError(core.ErrInvalid, "ssh.jump", "跳板机不存在或已删除："+id, nil)
		}
		hop.ID = id
		chain = append(chain, hop)
		id = strings.TrimSpace(hop.JumpHostID)
	}
	// 解析顺序是目标→近端跳板→…→最外层；拨号需从最外层开始。
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain, nil
}

// Conn 是带级联清理的 SSH 客户端连接。Close 按内层到外层的逆序释放。
type Conn struct {
	*gossh.Client
	cleanup  []io.Closer // 创建顺序：外层→内层；关闭逆序
	once     sync.Once
	closeErr error
	// dialFn/listenFn 供测试注入转发目标；生产为 nil，走 gossh.Client。
	dialFn   func(network, addr string) (net.Conn, error)
	listenFn func(network, addr string) (net.Listener, error)
}

func (c *Conn) Dial(network, addr string) (net.Conn, error) {
	if c.dialFn != nil {
		return c.dialFn(network, addr)
	}
	return c.Client.Dial(network, addr)
}

func (c *Conn) Listen(network, addr string) (net.Listener, error) {
	if c.listenFn != nil {
		return c.listenFn(network, addr)
	}
	return c.Client.Listen(network, addr)
}

func (c *Conn) Close() error {
	if c == nil {
		return nil
	}
	c.once.Do(func() {
		var first error
		if c.Client != nil {
			if err := c.Client.Close(); err != nil {
				first = err
			}
		}
		// 下层对象可能已被上层关闭连带关闭；清理错误不覆盖主关闭结果。
		for i := len(c.cleanup) - 1; i >= 0; i-- {
			if c.cleanup[i] == nil {
				continue
			}
			_ = c.cleanup[i].Close()
		}
		c.closeErr = first
	})
	return c.closeErr
}

func hostKeyCallback(c *Client, hop JumpHost, host string, port int) gossh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key gossh.PublicKey) error {
		info := fingerprintOf(key)
		state := sshcfg.TrustUnknown
		if c.Trust != nil {
			state = c.Trust.Verify(host, port, info.Algorithm, info.Fingerprint)
		}
		if state == sshcfg.TrustConfirmed {
			return nil
		}
		msg := fmt.Sprintf("首次连接，请确认主机 %s 的新指纹", sshcfg.NormalizeHost(host, port))
		if state == sshcfg.TrustChanged {
			msg = fmt.Sprintf("主机密钥已变化，连接被阻断：请经人工核验流程确认主机 %s 的新指纹", sshcfg.NormalizeHost(host, port))
		}
		return &HostKeyPromptError{
			HostKeyInfo: info, HostID: hop.ID, Host: host, Port: port, State: state,
			cause: core.NewError(core.ErrHostKey, "ssh.jump", msg, nil),
		}
	}
}

// dialHop 建立一跳 SSH 连接（已有 prev 时经其 Dial 转发）。
func (c *Client) dialHop(ctx context.Context, hop JumpHost,
	opts DialOptions, prev *Conn) (*Conn, error) {
	user := strings.TrimSpace(hop.Secrets["username"])
	if user == "" {
		user = strings.TrimSpace(hop.User)
	}
	if user == "" {
		return nil, core.NewError(core.ErrInvalid, "ssh.jump", "缺少跳板机 SSH 用户名", nil)
	}
	authCtx, endAuth := context.WithTimeout(ctx, 90*time.Second)
	defer endAuth()
	ctx = authCtx
	methods, err := authMethodsForDial(authCtx, hop.Secrets, challengeAt(hop.Host, opts.Challenge))
	if err != nil {
		return nil, err
	}
	port := portOrDefault(hop.Port)
	addr := net.JoinHostPort(hop.Host, fmt.Sprintf("%d", port))
	config := &gossh.ClientConfig{
		User:            user,
		Auth:            methods,
		HostKeyCallback: hostKeyCallback(c, hop, hop.Host, port),
		Timeout:         10 * time.Second,
	}
	if hop.LegacyCrypto {
		applyLegacySSHAlgorithms(config)
	}
	var raw net.Conn
	if prev == nil {
		d := net.Dialer{}
		raw, err = d.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, classifyJumpDial(err, hop, hop.Secrets)
		}
	} else {
		type dialResult struct {
			conn net.Conn
			err  error
		}
		ch := make(chan dialResult, 1)
		go func() {
			nc, derr := prev.Dial("tcp", addr)
			ch <- dialResult{nc, derr}
		}()
		select {
		case <-ctx.Done():
			return nil, core.NewError(core.ErrCanceled, "ssh.jump", "操作已取消", ctx.Err())
		case res := <-ch:
			raw, err = res.conn, res.err
			if err != nil {
				return nil, classifyJumpDial(err, hop, hop.Secrets)
			}
		}
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	sconn, chans, reqs, err := gossh.NewClientConn(raw, addr, config)
	if !stop() && err == nil {
		_ = sconn.Close()
		err = ctx.Err()
	}
	if err != nil {
		_ = raw.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, core.NewError(core.ErrCanceled, "ssh.jump", "操作已取消", ctxErr)
		}
		if promptErr := asHostKeyPrompt(err); promptErr != nil {
			return nil, promptErr
		}
		return nil, classifyJumpDial(err, hop, hop.Secrets)
	}
	client := gossh.NewClient(sconn, chans, reqs)
	conn := &Conn{Client: client}
	if prev != nil {
		conn.cleanup = []io.Closer{prev}
	}
	return conn, nil
}

func asHostKeyPrompt(err error) *HostKeyPromptError {
	var pe *HostKeyPromptError
	if errors.As(err, &pe) {
		return pe
	}
	return nil
}

func classifyJumpDial(err error, hop JumpHost, secrets core.Secrets) error {
	if err == nil {
		return nil
	}
	if pe := asHostKeyPrompt(err); pe != nil {
		return pe
	}
	if ctxErr := errors.Unwrap(err); ctxErr != nil && errors.Is(ctxErr, context.Canceled) {
		return core.NewError(core.ErrCanceled, "ssh.jump", "操作已取消", err)
	}
	ce := classifyDial(err)
	if ce.Kind == core.ErrInternal || ce.Kind == core.ErrAddress {
		ce.Message = core.Scrub("经跳板机 "+hop.Name+" 连接失败："+ce.Message, secrets)
	} else {
		ce.Message = core.Scrub(ce.Message, secrets)
	}
	return ce
}

// dialChain 按已解析的跳板链建立目标连接；失败时清理已建立的所有层。
func (c *Client) dialChain(ctx context.Context, t core.Target, s core.Secrets, opts DialOptions) (*Conn, string, error) {
	var prev *Conn
	fail := func(err error) (*Conn, string, error) {
		if prev != nil {
			_ = prev.Close()
		}
		return nil, "", err
	}
	for _, hop := range opts.JumpHosts {
		conn, err := c.dialHop(ctx, hop, opts, prev)
		if err != nil {
			return fail(err)
		}
		// 下一跳经当前客户端转发；保留当前 Conn 作为外层。
		prev = conn
	}
	// 目标连接（经最后一跳或直连）。
	user := strings.TrimSpace(s["username"])
	if user == "" {
		user = strings.TrimSpace(t.ConnectUser)
	}
	if user == "" {
		return fail(core.NewError(core.ErrInvalid, "ssh.auth", "缺少 SSH 用户名", nil))
	}
	authCtx, endAuth := context.WithTimeout(ctx, 90*time.Second)
	defer endAuth()
	ctx = authCtx
	methods, aerr := authMethodsForDial(authCtx, s, challengeAt(t.Host, opts.Challenge))
	if aerr != nil {
		return fail(aerr)
	}
	port := portOrDefault(t.Port)
	addr := net.JoinHostPort(t.Host, fmt.Sprintf("%d", port))
	config := &gossh.ClientConfig{
		User:            user,
		Auth:            methods,
		HostKeyCallback: hostKeyCallback(c, JumpHost{}, t.Host, port),
		Timeout:         10 * time.Second,
	}
	if opts.LegacyCrypto {
		applyLegacySSHAlgorithms(config)
	}
	var raw net.Conn
	var err error
	if prev == nil {
		d := net.Dialer{}
		raw, err = d.DialContext(ctx, "tcp", addr)
	} else {
		type dialResult struct {
			conn net.Conn
			err  error
		}
		ch := make(chan dialResult, 1)
		go func() {
			nc, derr := prev.Dial("tcp", addr)
			ch <- dialResult{nc, derr}
		}()
		select {
		case <-ctx.Done():
			return fail(core.NewError(core.ErrCanceled, "ssh.dial", "操作已取消", ctx.Err()))
		case res := <-ch:
			raw, err = res.conn, res.err
		}
	}
	if err != nil {
		return fail(classifyDial(err))
	}
	stop := context.AfterFunc(ctx, func() { _ = raw.Close() })
	sconn, chans, reqs, err := gossh.NewClientConn(raw, addr, config)
	if !stop() && err == nil {
		_ = sconn.Close()
		err = ctx.Err()
	}
	if err != nil {
		_ = raw.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fail(core.NewError(core.ErrCanceled, "ssh.dial", "操作已取消", ctxErr))
		}
		if pe := asHostKeyPrompt(err); pe != nil {
			return fail(pe)
		}
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "unable to authenticate") || strings.Contains(msg, "no supported methods") ||
			strings.Contains(msg, "permission denied") || strings.Contains(msg, "auth failed") {
			hint := "SSH 认证失败，请检查用户名与密码"
			if AuthUsesKey(s) {
				hint = "SSH 认证失败，请检查用户名与私钥（及私钥口令）"
			} else if AuthUsesAgent(s) {
				hint = "SSH Agent 认证失败，请确认已加载正确密钥"
			}
			return fail(core.NewError(core.ErrAuth, "ssh.auth", hint, core.ScrubError(err, s)))
		}
		ce := classifyDial(err)
		ce.Message = core.Scrub(ce.Message, s)
		return fail(ce)
	}
	targetClient := gossh.NewClient(sconn, chans, reqs)
	version := string(sconn.ServerVersion())
	targetConn := &Conn{Client: targetClient}
	if prev != nil {
		targetConn.cleanup = append(targetConn.cleanup, prev)
	}
	return targetConn, version, nil
}

type challengePeerKey struct{}

func ChallengePeer(ctx context.Context) string {
	v, _ := ctx.Value(challengePeerKey{}).(string)
	return v
}
func challengeAt(host string, handler ChallengeHandler) ChallengeHandler {
	if handler == nil {
		return nil
	}
	return func(ctx context.Context, name, instruction string, questions []string, echos []bool) ([]string, error) {
		return handler(context.WithValue(ctx, challengePeerKey{}, host), name, instruction, questions, echos)
	}
}
