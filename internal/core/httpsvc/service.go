// Package httpsvc 实现 API 请求执行与响应模型（G16）。
//
// 契约：
//   - 发送冻结目标（apicfg.FrozenRequest）+ 凭据解析结果；按 RequestID 归属。
//   - 超时与取消：默认 30 秒；用户取消与超时可区分。
//   - 响应预览限制：正文最多保留 limit 字节（默认 1MiB），Truncated 标记。
//   - 基本 TLS 校验：不跳过证书校验；证书错误单独分类。
//   - 非 2xx 状态是合法响应而非错误；错误只覆盖网络/超时/取消/TLS/输入。
//   - 错误文案用已解析秘密脱敏；Authorization 等头不进入错误。
package httpsvc

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
	"opstool/internal/core/credentials"
)

// 事件与模型中的体积上限（G28 冻结值）。
const (
	eventBodyPreviewLimit = 16 << 10 // 事件载荷中的正文预览上限（16 KiB，UTF-8 安全截断）
	maxResponseHeaders    = 64       // 响应头条目上限
	maxHeaderTotalBytes   = 64 << 10 // 响应头总字节上限
)

// Response 是一次请求的完整响应模型。
type Response struct {
	RequestID         string          `json:"requestId"`
	StatusCode        int             `json:"statusCode"`
	StatusText        string          `json:"statusText"`
	Headers           []apicfg.Header `json:"headers"`
	HeadersTruncated  bool            `json:"headersTruncated,omitempty"` // G28：头数量/总字节超限
	BodyPreview       string          `json:"bodyPreview"`
	BodyCharset       string          `json:"bodyCharset,omitempty"`
	IsBinary          bool            `json:"isBinary,omitempty"`
	ContentType       string          `json:"contentType,omitempty"`
	SuggestedFilename string          `json:"suggestedFilename,omitempty"`
	BodyRaw           []byte          `json:"-"`
	BodyBytes         int64           `json:"bodyBytes"`  // 实际读取的字节数（截断时为上限）
	TotalBytes        int64           `json:"totalBytes"` // Content-Length；-1 表示未知
	Truncated         bool            `json:"truncated"`
	TLSUsed           bool            `json:"tlsUsed"`
	TLSInsecure       bool            `json:"tlsInsecure,omitempty"`
	RemoteTLS         string          `json:"remoteTls,omitempty"` // TLS 版本描述
	Elapsed           time.Duration   `json:"elapsedNanos"`
	CompletedAt       time.Time       `json:"completedAt"`

	// 分段计时（G29）：全部基于实测；未采集的阶段时长为 0 且
	// StagesCollected 对应位不置位（区分"未采集"与 0）。
	StageWrite      time.Duration `json:"stageWriteNanos,omitempty"`
	StageWait       time.Duration `json:"stageWaitNanos,omitempty"`
	StageRead       time.Duration `json:"stageReadNanos,omitempty"`
	Reused          bool          `json:"reused,omitempty"`
	Hops            int           `json:"hops,omitempty"`
	StageDNS        time.Duration `json:"stageDnsNanos,omitempty"`
	StageConnect    time.Duration `json:"stageConnectNanos,omitempty"`
	StageTLS        time.Duration `json:"stageTlsNanos,omitempty"`
	StageFirstByte  time.Duration `json:"stageFirstByteNanos,omitempty"`
	StagesCollected uint32        `json:"stagesCollected,omitempty"`

	// 逻辑身份与尝试序号（G79 审计对账；独立发送 Attempt=1）。
	LogicalID string `json:"logicalId,omitempty"`
	Attempt   int    `json:"attempt,omitempty"`
}

// AuditCorrelation 声明本次发送的归属链（审计对账 G79）。
func (r *Response) AuditCorrelation() core.AttemptInfo {
	return core.AttemptInfo{CorrID: r.LogicalID, Attempt: r.Attempt}
}

// StagesCollected 位标志。
const (
	StageDNSBit       = 1 << iota // DNS 解析
	StageConnectBit               // TCP 建连
	StageTLSBit                   // TLS 握手
	StageFirstByteBit             // 请求发出到首字节
	StageWriteBit
	StageWaitBit
	StageReadBit
)

type activeRequest struct {
	id     string
	cancel context.CancelFunc
}

// Service 编排 HTTP 请求任务。
type Service struct {
	events *core.Dispatcher

	mu     sync.Mutex
	tasks  map[string]*activeRequest
	wg     sync.WaitGroup
	closed bool
	// client 供测试注入（本地 TLS 服务用）；生产为共享默认客户端。
	client *http.Client
	// sshTunnels 是可选的 SSH 代理拨号器（生产为 *ssh.TunnelManager）。
	sshTunnels SSHTunnelDialer
}

// SSHTunnelDialer 与 ssh.TunnelManager.DialContext 的签名一致，避免
// httpsvc 反向依赖 SSH 适配器。nil 时保持现有直连行为。
type SSHTunnelDialer interface {
	DialContext(ctx context.Context, hostID string) (func(context.Context, string, string) (net.Conn, error), error)
}

// SetSSHTunnelDialer 注入 SSH 拨号器；请求冻结了 SSHHostID 时，Send 会
// 为该请求构造经隧道的 Transport（TLS 校验、重定向策略与预览限制不变）。
func (s *Service) SetSSHTunnelDialer(d SSHTunnelDialer) {
	s.sshTunnels = d
}

// NewService 创建服务。
func NewService(events *core.Dispatcher) *Service {
	s := &Service{
		events: events,
		tasks:  make(map[string]*activeRequest),
		client: &http.Client{},
	}
	s.client.CheckRedirect = redirectPolicy
	return s
}

// outboundGuard 是按请求冻结的重定向防护配置（G26）。
type outboundGuard struct {
	originalURL *url.URL
	hasAuth     bool // 携带认证凭据
	hasBody     bool // 携带正文
	hasQuery    bool // URL 含查询参数（可能携带已解析变量）
	noFollow    bool // 单请求强制不跟随重定向
}

type redirectGuardKey struct{}

// redirectPolicy 冻结重定向语义：
//   - 携带认证、正文或查询参数的请求：一律不自动跟随，原样返回 3xx
//     响应由调用方显式处理（防止认证头、正文与已解析变量跨目标泄露）；
//   - 匿名请求允许重定向，但 HTTPS→HTTP 降级阻断并返回分类错误；
//   - 最多跟随 5 跳。
func redirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return core.NewError(core.ErrInvalid, "http.redirect", "重定向次数超过上限", nil)
	}
	guard, _ := req.Context().Value(redirectGuardKey{}).(*outboundGuard)
	if guard == nil {
		return http.ErrUseLastResponse
	}
	if guard.noFollow {
		return http.ErrUseLastResponse // 单请求：停在 3xx 原样返回
	}
	if guard.hasAuth || guard.hasBody || guard.hasQuery {
		return http.ErrUseLastResponse // 显式流程：3xx 原样返回
	}
	if guard.originalURL != nil && guard.originalURL.Scheme == "https" && req.URL.Scheme != "https" {
		return core.NewError(core.ErrTLS, "http.redirect",
			"HTTPS 到非 HTTPS 的降级重定向被阻断", nil)
	}
	return nil
}

// Send 同步发送请求并返回响应；事件按 sending → 终态发布。
// 实现体在 retry.go 的 sendOnce（Send 与 SendRetry 共用同一语义）。
func (s *Service) Send(ctx context.Context, frozen apicfg.FrozenRequest, secrets core.Secrets, limit int) (core.RequestID, *Response, error) {
	return s.sendOnce(ctx, frozen, secrets, limit, 1)
}

// Cancel 取消进行中的请求。
func (s *Service) Cancel(id string) {
	s.mu.Lock()
	task, ok := s.tasks[id]
	s.mu.Unlock()
	if ok {
		task.cancel()
	}
}

// Close 取消全部进行中的请求并等待其退出（G27 资源归属：服务关闭即回收）。
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	for _, task := range s.tasks {
		task.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

func validate(f apicfg.FrozenRequest) *core.Error {
	// G25：统一使用替换后校验（方案/主机/内嵌凭据/头注入）。
	if strings.TrimSpace(f.URL) == "" {
		return core.NewError(core.ErrInvalid, "http.send", "URL 为空", nil)
	}
	return apicfg.ValidateFrozen(f)
}

// validateOutboundAuth 冻结出站凭据策略：
//   - 认证风格非 none 时必须提供秘密；
//   - 方法必须是已登记的 HTTP 方法；
//   - 凭据仅允许经 HTTPS 出站；本机回环（127.0.0.1/localhost/::1）豁免，
//     用于受控测试与本地联调。
func validateOutboundAuth(f apicfg.FrozenRequest, secrets core.Secrets) *core.Error {
	method := strings.ToUpper(string(f.Method))
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
	default:
		return core.NewError(core.ErrInvalid, "http.send", "HTTP 方法不受支持", nil)
	}
	switch f.AuthStyle {
	case "", apicfg.AuthNone, apicfg.AuthBearer, apicfg.AuthBasic, apicfg.AuthAPIKey:
	default:
		return core.NewError(core.ErrInvalid, "http.send", "认证方式不受支持", nil)
	}
	// G56：认证字段校验在出站前完成（零出站保证）。字段缺失或为空均拒绝。
	var missing []string
	for _, field := range credentials.RequiredFieldsFor(string(f.AuthStyle)) {
		if strings.TrimSpace(secrets[field]) == "" {
			missing = append(missing, field)
		}
	}
	if len(missing) > 0 {
		return core.NewError(core.ErrInvalid, "http.send",
			"凭据缺少字段: "+strings.Join(missing, ", "), nil)
	}
	if !requestHasProtectedValues(f) {
		return nil
	}
	u, err := url.Parse(f.URL)
	if err != nil {
		return core.NewError(core.ErrInvalid, "http.send", "URL 无法解析", err)
	}
	if u.Scheme == "https" {
		return nil
	}
	if isLoopbackHost(u.Hostname()) {
		return nil
	}
	return core.NewError(core.ErrInvalid, "http.send",
		"受保护凭据仅允许通过 HTTPS 发送（本机回环除外）", nil)
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(strings.Trim(host, "[]")) {
	case "127.0.0.1", "localhost", "::1":
		return true
	}
	return false
}

func timeoutOf(f apicfg.FrozenRequest) time.Duration {
	if f.TimeoutSec > 0 {
		return time.Duration(f.TimeoutSec) * time.Second
	}
	return core.DefaultQueryTimeout // 默认 30 秒
}

// execute 构建请求、发送并读取响应。
func (s *Service) execute(ctx context.Context, id string, f apicfg.FrozenRequest, secrets core.Secrets, limit int, redact map[string]string, attempt int) (*Response, error) {
	guard := buildOutboundGuard(f)
	req, err := buildRequest(context.WithValue(ctx, redirectGuardKey{}, guard), f, secrets)
	if err != nil {
		ce := err
		s.publish(id, "failed", nil, ce, f.RequestID, attempt)
		return nil, ce
	}
	failTransfer := func(ce *core.Error) (*Response, error) {
		s.publish(id, "failed", nil, ce, f.RequestID, attempt)
		return nil, ce
	}
	transfer, _ := ctx.Value(transferKey{}).(Transfer)
	session, _ := ctx.Value(sessionKey{}).(SessionOptions)
	if len(session.Cookies) > 0 {
		if !SecureSessionURL(f.URL) {
			return failTransfer(transferError("Cookie 仅允许 HTTPS 或本机回环"))
		}
		for i, c := range session.Cookies {
			req.AddCookie(c)
			redact["cookie:"+strconv.Itoa(i)] = c.Value
		}
	}
	if session.NoRedirect || len(session.Cookies) > 0 {
		guard.hasAuth = true
	}
	if stream, e := transfer.prepare(req, f.Body); e != nil {
		return failTransfer(transferError(e.Error()))
	} else if stream != nil {
		defer stream.Close()
		guard.hasBody = true
	}
	started := time.Now()
	stages := &stageCollector{started: started}
	req = req.WithContext(withStageTrace(req.Context(), stages))
	client, cerr := s.requestClient(ctx, f, secrets)
	if cerr != nil {
		s.publish(id, "failed", nil, cerr, f.RequestID, attempt)
		return nil, cerr
	}
	if client != s.client {
		defer client.CloseIdleConnections()
	}
	httpResp, doErr := client.Do(req)
	if doErr != nil {
		ce := classify("http.send", doErr, redact)
		state := "failed"
		if ce.Kind == core.ErrCanceled {
			state = "canceled"
		}
		s.publish(id, state, nil, ce, f.RequestID, attempt)
		return nil, ce
	}
	defer httpResp.Body.Close()

	resp := &Response{
		RequestID:  id,
		StatusCode: httpResp.StatusCode,
		StatusText: httpResp.Status,
		TotalBytes: httpResp.ContentLength,
		Elapsed:    time.Since(started),
	}
	if httpResp.TLS != nil {
		resp.TLSUsed = true
		resp.RemoteTLS = tlsVersionName(httpResp.TLS.Version)
		if f.InsecureTLS {
			resp.TLSInsecure = true
			resp.RemoteTLS += "（已跳过证书校验）"
		}
	}
	// 读取正文：最多 limit 字节，多读 1 字节探测截断。
	var body []byte
	var n int
	var readErr error
	if transfer.DownloadPath != "" && httpResp.StatusCode >= 200 && httpResp.StatusCode < 300 {
		body, resp.TotalBytes, readErr = transfer.download(ctx, httpResp, limit)
		if readErr != nil {
			if ctx.Err() != nil {
				return failTransfer(classify("http.download", ctx.Err(), redact))
			}
			return failTransfer(transferError(readErr.Error()))
		}
		n = len(body)
	} else {
		body = make([]byte, limit+1)
		n, readErr = io.ReadFull(httpResp.Body, body)
	}
	if readErr == io.ErrUnexpectedEOF || readErr == io.EOF {
		readErr = nil
	}
	if readErr != nil {
		ce := classify("http.read", readErr, redact)
		ce.Message = "响应读取中断: " + ce.Message
		s.publish(id, "failed", nil, ce, f.RequestID, attempt)
		return nil, ce
	}
	if n > limit {
		resp.Truncated = true
		n = limit
	}
	stages.snapshot(resp, time.Now())
	if session.Capture != nil && ctx.Err() == nil && (httpResp.Request == nil || httpResp.Request.URL.String() == req.URL.String()) {
		for k, v := range session.Capture(httpResp.StatusCode, httpResp.Header, body[:n], resp.Truncated) {
			redact["extract:"+k] = v
		}
	}
	resp.Headers = make([]apicfg.Header, 0, len(httpResp.Header))
	headerBytes := 0
	for key, vals := range httpResp.Header {
		for _, v := range vals {
			if len(resp.Headers) >= maxResponseHeaders || headerBytes+len(key)+len(v) > maxHeaderTotalBytes {
				resp.HeadersTruncated = true
				continue // 超限的头不入模型
			}
			headerBytes += len(key) + len(v)
			if isSecretHeader(key) {
				// G28：已知敏感响应头的值不进入可展示模型。
				resp.Headers = append(resp.Headers, apicfg.Header{Key: key, Value: "", Secret: true})
				continue
			}
			// G54：响应头值等于已解析秘密（服务器回显）→ 移除值。
			if containsSecretValue(v, redact) {
				resp.Headers = append(resp.Headers, apicfg.Header{Key: key, Value: "", Secret: true})
				continue
			}
			resp.Headers = append(resp.Headers, apicfg.Header{Key: key, Value: v})
		}
	}
	resp.BodyBytes = int64(n)
	ctype := httpResp.Header.Get("Content-Type")
	isBin, mimeName, suggested := detectBinaryResponse(ctype, httpResp.Header.Get("Content-Disposition"), body[:n])
	resp.IsBinary, resp.ContentType, resp.SuggestedFilename = isBin, mimeName, suggested
	if isBin {
		resp.BodyPreview = scrubAPIPreview(binaryBodyPreview(true, mimeName, suggested, int64(n)), redact)
		if !resp.Truncated && int64(n) <= 4<<20 {
			resp.BodyRaw = append([]byte(nil), body[:n]...)
		}
	} else {
		decodedPreview, bodyCharset := decodeResponsePreview(ctype, body[:n])
		resp.BodyPreview = scrubAPIPreview(decodedPreview, redact)
		resp.BodyCharset = bodyCharset
	}
	resp.Elapsed = time.Since(started)
	resp.CompletedAt = time.Now()
	// 逻辑身份与尝试序号（G79 审计对账）。
	resp.LogicalID = f.RequestID
	resp.Attempt = attempt
	// 事件载荷的正文预览单独限幅（UI 不需要完整预览）。
	s.publish(id, "succeeded", eventResponse(resp), nil, f.RequestID, attempt)
	return resp, nil
}

// requestClient 返回本次请求使用的客户端。默认直连且严格校验时复用共享
// 客户端（零开销）；仅当启用 InsecureTLS、ProxyURL 或 SSHHostID 时，
// 从共享 Transport 克隆出按次独立的 Transport，绝不污染共享客户端。
// 重定向策略与响应处理保持原样。
func (s *Service) requestClient(ctx context.Context, f apicfg.FrozenRequest, secrets core.Secrets) (*http.Client, *core.Error) {
	proxy := strings.TrimSpace(f.ProxyURL)
	sshHost := strings.TrimSpace(f.SSHHostID)
	hasClientCert := strings.TrimSpace(f.ClientCertPath) != ""
	if sshHost == "" && !f.InsecureTLS && proxy == "" && !hasClientCert {
		return s.client, nil
	}
	var dial func(context.Context, string, string) (net.Conn, error)
	if sshHost != "" {
		if s.sshTunnels == nil {
			return nil, core.NewError(core.ErrState, "http.send", "SSH 隧道管理器尚未就绪", nil)
		}
		var err error
		dial, err = s.sshTunnels.DialContext(ctx, sshHost)
		if err != nil {
			return nil, classify("http.tunnel", err, nil)
		}
	}
	base, ok := s.client.Transport.(*http.Transport)
	if s.client.Transport == nil {
		base, ok = http.DefaultTransport.(*http.Transport)
	}
	if !ok || base == nil {
		base = http.DefaultTransport.(*http.Transport)
	}
	transport := base.Clone()
	if dial != nil {
		transport.DisableKeepAlives = true // Close the per-request SSH lease after the response.
		transport.Proxy = nil              // 经 SSH 代理时不再叠加环境 HTTP 代理
		transport.DialContext = dial
	}
	if proxy != "" {
		pu, err := url.Parse(proxy)
		if err != nil {
			return nil, core.NewError(core.ErrInvalid, "http.send", "代理地址无法解析", err)
		}
		transport.Proxy = http.ProxyURL(pu)
		transport.DisableKeepAlives = true // 避免代理连接跨请求泄漏
	}
	if f.InsecureTLS {
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		} else {
			transport.TLSClientConfig = transport.TLSClientConfig.Clone()
		}
		transport.TLSClientConfig.InsecureSkipVerify = true
	}
	if hasClientCert {
		cert, cerr := loadClientCertificate(f.ClientCertPath, f.ClientKeyPath, secrets)
		if cerr != nil {
			return nil, cerr
		}
		if transport.TLSClientConfig == nil {
			transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		} else {
			transport.TLSClientConfig = transport.TLSClientConfig.Clone()
		}
		transport.TLSClientConfig.Certificates = append(transport.TLSClientConfig.Certificates, cert)
	}
	return &http.Client{Transport: transport, CheckRedirect: s.client.CheckRedirect}, nil
}

// safeTruncateUTF8 在多字节字符边界处截断（text 已不超过 max 字节）。
func safeTruncateUTF8(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := text[:max]
	for len(cut) > 0 && cut[len(cut)-1]&0xC0 == 0x80 {
		cut = cut[:len(cut)-1]
	}
	if len(cut) > 0 && cut[len(cut)-1]&0xC0 == 0xC0 {
		cut = cut[:len(cut)-1]
	}
	return cut
}

// SetTransportForTest 供本地门禁注入传输（信任测试证书），保留重定向策略。
func (s *Service) SetTransportForTest(rt http.RoundTripper) {
	s.client.Transport = rt
}

// HTTPAuditStats 供审计服务解耦读取状态码与响应字节数。
func (r *Response) HTTPAuditStats() (statusCode int, bytes int64) {
	return r.StatusCode, r.BodyBytes
}

// eventResponse 返回事件载荷副本：正文预览限幅至 eventBodyPreviewLimit。
func eventResponse(resp *Response) *Response {
	if len(resp.BodyPreview) <= eventBodyPreviewLimit {
		return resp
	}
	clone := *resp
	clone.BodyPreview = safeTruncateUTF8(resp.BodyPreview, eventBodyPreviewLimit)
	return &clone
}

// outboundSecrets 汇总发送侧已解析秘密（认证字段 + 冻结受保护值），
// 用于日志、错误、事件与预览的脱敏（G54）。
func outboundSecrets(f apicfg.FrozenRequest, secrets core.Secrets) map[string]string {
	set := map[string]string{}
	for k, v := range secrets {
		set["auth:"+k] = v
	}
	for k, v := range f.SecretValues() {
		set["variable:"+k] = v
	}
	for i, h := range f.Headers {
		if h.Secret || isSecretHeader(h.Key) {
			set["header:"+strconv.Itoa(i)] = h.Value
		}
	}
	if f.AuthStyle == apicfg.AuthBasic && len(secrets) > 0 {
		set["basic"] = base64.StdEncoding.EncodeToString([]byte(secrets["username"] + ":" + secrets["password"]))
	}
	return set
}

func requestHasProtectedValues(f apicfg.FrozenRequest) bool {
	if (f.AuthStyle != "" && f.AuthStyle != apicfg.AuthNone) || len(f.SecretSources) > 0 || len(f.SecretValues()) > 0 || f.ClientKeyPassRef != "" {
		return true
	}
	for _, h := range f.Headers {
		if h.Secret || isSecretHeader(h.Key) {
			return true
		}
	}
	return false
}

func containsSecretValue(text string, redact map[string]string) bool {
	for _, v := range redact {
		if len(v) >= 3 && strings.Contains(text, v) {
			return true
		}
	}
	return false
}

// buildOutboundGuard 按冻结快照推导重定向防护配置。
func buildOutboundGuard(f apicfg.FrozenRequest) *outboundGuard {
	guard := &outboundGuard{hasBody: f.Body != "", hasAuth: requestHasProtectedValues(f), noFollow: f.NoFollowRedirects}
	if u, err := url.Parse(f.URL); err == nil && u.RawQuery != "" {
		guard.hasQuery = true
		guard.originalURL = u
	} else if err == nil {
		guard.originalURL = u
	}
	return guard
}

// buildRequest 组装请求：冻结头 + 认证凭据（按风格覆盖）。
func buildRequest(ctx context.Context, f apicfg.FrozenRequest, secrets core.Secrets) (*http.Request, *core.Error) {
	var body io.Reader
	if f.Body != "" && f.Method != apicfg.MethodGet && f.Method != apicfg.MethodHead {
		body = strings.NewReader(f.Body)
	}
	req, err := http.NewRequestWithContext(ctx, string(f.Method), f.URL, body)
	if err != nil {
		return nil, core.NewError(core.ErrInvalid, "http.build", "请求构建失败", err)
	}
	for _, h := range f.Headers {
		req.Header.Add(h.Key, h.Value) // 同键多次 = 多值头
	}
	applyAuth(req, f.AuthStyle, secrets)
	return req, nil
}

// applyAuth 按认证风格从秘密集合注入凭据头。
func applyAuth(req *http.Request, style apicfg.AuthStyle, secrets core.Secrets) {
	switch style {
	case apicfg.AuthBearer:
		if token, ok := secrets["password"]; ok {
			req.Header.Set("Authorization", "Bearer "+token)
		} else if token, ok := secrets["apiKey"]; ok {
			req.Header.Set("Authorization", "Bearer "+token)
		}
	case apicfg.AuthBasic:
		user := secrets["username"]
		pass := secrets["password"]
		req.SetBasicAuth(user, pass)
	case apicfg.AuthAPIKey:
		if key, ok := secrets["apiKey"]; ok {
			req.Header.Set("X-API-Key", key)
		} else if key, ok := secrets["password"]; ok {
			req.Header.Set("X-API-Key", key)
		}
	}
}

func isSecretHeader(key string) bool {
	switch strings.ToLower(key) {
	case "authorization", "x-api-key", "cookie", "set-cookie", "proxy-authorization":
		return true
	}
	return false
}

func tlsVersionName(version uint16) string {
	switch version {
	case 0x0301:
		return "TLS 1.0"
	case 0x0302:
		return "TLS 1.1"
	case 0x0303:
		return "TLS 1.2"
	case 0x0304:
		return "TLS 1.3"
	}
	return "unknown(0x" + strconv.FormatInt(int64(version), 16) + ")"
}

// classify 把网络错误映射为分类错误并脱敏。
func classify(op string, err error, secrets core.Secrets) *core.Error {
	if err == nil {
		return nil
	}
	var ce *core.Error
	if errors.As(err, &ce) {
		return ce
	}
	if errors.Is(err, context.Canceled) {
		return core.NewError(core.ErrCanceled, op, "请求已取消", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.NewError(core.ErrTimeout, op, "请求超时", err)
	}
	msg := err.Error()
	if isTLSError(msg) {
		return core.NewError(core.ErrTLS, op, "TLS/证书校验失败，请检查服务器证书", core.ScrubError(err, secrets))
	}
	if isTimeoutError(msg) {
		return core.NewError(core.ErrTimeout, op, "请求超时", core.ScrubError(err, secrets))
	}
	if isAddressError(msg) {
		return core.NewError(core.ErrAddress, op, "请求无法送达，请检查地址与网络", core.ScrubError(err, secrets))
	}
	return core.NewError(core.ErrInternal, op, core.Scrub(msg, secrets), err)
}

func isTLSError(msg string) bool {
	lower := strings.ToLower(msg)
	for _, key := range []string{"x509", "certificate", "tls:", "ssl"} {
		if strings.Contains(lower, key) {
			return true
		}
	}
	return false
}

func isTimeoutError(msg string) bool {
	lower := strings.ToLower(msg)
	return strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out")
}

func isAddressError(msg string) bool {
	lower := strings.ToLower(msg)
	for _, key := range []string{"connection refused", "no such host", "connection reset", "broken pipe", "eof", "network unreachable", "connectex"} {
		if strings.Contains(lower, key) {
			return true
		}
	}
	return false
}

func (s *Service) publish(id string, state string, payload any, err *core.Error, corrID string, attempt int) {
	s.events.Publish(core.Event{
		Kind:    core.EventHTTPRequest,
		ID:      id,
		State:   state,
		Payload: payload,
		Err:     err,
		CorrID:  corrID,
		Attempt: attempt,
	})
}

// httptrace 的回调可能来自并发拨号且晚于响应。按地址配对 TCP，只展示最后一跳，首字节保留累计时间。
type stageCollector struct {
	mu      sync.Mutex
	started time.Time
	hops    int
	hopTiming
}
type hopTiming struct {
	dnsStart, tlsStart, got, wrote, first time.Time
	connects                              map[string]time.Time
	dns, connect, tls                     time.Duration
	seen                                  uint32
	reused                                bool
}

func (c *stageCollector) snapshot(r *Response, end time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r.Hops, r.Reused = c.hops, c.reused
	r.StageDNS, r.StageConnect, r.StageTLS, r.StagesCollected = c.dns, c.connect, c.tls, c.seen
	if !c.wrote.IsZero() && !c.got.IsZero() {
		r.StageWrite = c.wrote.Sub(c.got)
		r.StagesCollected |= StageWriteBit
	}
	if !c.first.IsZero() {
		r.StageFirstByte = c.first.Sub(c.started)
		r.StagesCollected |= StageFirstByteBit
		if !c.wrote.IsZero() && !c.first.Before(c.wrote) {
			r.StageWait = c.first.Sub(c.wrote)
			r.StagesCollected |= StageWaitBit
		}
		if !end.Before(c.first) {
			r.StageRead = end.Sub(c.first)
			r.StagesCollected |= StageReadBit
		}
	}
}
func withStageTrace(ctx context.Context, c *stageCollector) context.Context {
	trace := &httptrace.ClientTrace{
		GetConn:  func(string) { c.mu.Lock(); defer c.mu.Unlock(); c.hops++; c.hopTiming = hopTiming{} },
		DNSStart: func(httptrace.DNSStartInfo) { c.mu.Lock(); defer c.mu.Unlock(); c.dnsStart = time.Now() },
		DNSDone: func(info httptrace.DNSDoneInfo) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if info.Err == nil && !c.dnsStart.IsZero() && c.got.IsZero() {
				c.dns = time.Since(c.dnsStart)
				c.seen |= StageDNSBit
			}
		},
		ConnectStart: func(network, addr string) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.connects == nil {
				c.connects = map[string]time.Time{}
			}
			c.connects[network+addr] = time.Now()
		},
		ConnectDone: func(network, addr string, err error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if t := c.connects[network+addr]; err == nil && !t.IsZero() && c.got.IsZero() && c.seen&StageConnectBit == 0 {
				c.connect = time.Since(t)
				c.seen |= StageConnectBit
			}
		},
		TLSHandshakeStart: func() { c.mu.Lock(); defer c.mu.Unlock(); c.tlsStart = time.Now() },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if err == nil && !c.tlsStart.IsZero() && c.got.IsZero() {
				c.tls = time.Since(c.tlsStart)
				c.seen |= StageTLSBit
			}
		},
		GotConn: func(info httptrace.GotConnInfo) {
			c.mu.Lock()
			defer c.mu.Unlock()
			c.got = time.Now()
			c.reused = info.Reused
			if info.Reused {
				c.seen = 0
				c.connect = 0
				c.dns = 0
				c.tls = 0
			}
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if info.Err == nil {
				c.wrote = time.Now()
			}
		},
		GotFirstResponseByte: func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.first.IsZero() {
				c.first = time.Now()
			}
		},
	}
	return httptrace.WithClientTrace(ctx, trace)
}

// scrubSecretSet 展开秘密集合：同时包含原文与 JSON 字符串内层转义形式，
// 防止密码含引号/反斜杠/换行时在 JSON 预览里以 \" 等转义形态漏脱敏。
func scrubSecretSet(secrets map[string]string) map[string]string {
	if len(secrets) == 0 {
		return secrets
	}
	out := make(map[string]string, len(secrets)*2)
	for _, v := range secrets {
		if len(v) < 3 {
			continue
		}
		out[v] = v
		if b, err := json.Marshal(v); err == nil && len(b) >= 2 {
			inner := string(b[1 : len(b)-1])
			if inner != v {
				out[inner] = inner
			}
		}
	}
	return out
}

// 保持数字和布尔值脱敏后的 JSON 可解析，保留原有顺序和空白。
func scrubAPIPreview(text string, secrets map[string]string) string {
	scrubSet := scrubSecretSet(secrets)
	masked := core.Scrub(text, scrubSet)
	if masked == text || json.Valid([]byte(masked)) || !json.Valid([]byte(text)) {
		return masked
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var out strings.Builder
	last := 0
	for {
		token, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return masked
		}
		end := int(dec.InputOffset())
		raw := text[last:end]
		v := core.Scrub(raw, scrubSet)
		if v != raw {
			switch token.(type) {
			case json.Number, bool:
				v = strings.TrimRight(raw, "0123456789.+-eEtrufals") + strconv.Quote(core.Redact())
			}
		}
		out.WriteString(v)
		last = end
	}
	out.WriteString(text[last:])
	cand := out.String()
	// 分块替换可能漏掉跨 JSON token 边界的秘密片段；用整串幂等校验兜底，绝不以泄露秘密换取 JSON 格式。
	if json.Valid([]byte(cand)) && core.Scrub(cand, scrubSet) == cand {
		return cand
	}
	return masked
}
