package httpsvc

// G77 · 显式重试入口与结果摘要/比较契约。
//
// 契约：
//   - 重试 = 用已冻结请求与配置重新执行；每次发送生成独立 RequestID
//     （运行身份），经 SendSummary.LogicalID 关联同一逻辑请求；
//   - 授权与出站策略沿用 Send 的全部校验（方法白名单、HTTPS 门禁、
//     回环豁免、凭据字段校验），重试不放宽任何一项；
//   - 副作用请求（POST/PUT/PATCH/DELETE）的重试必须经用户显式确认；
//     上次发送取消/超时/失败时远端结果不确定，提示语固定包含警示，
//     避免隐式重复发送；
//   - 比较许可：同 LogicalID 且同 EnvironmentID，且两次都拿到确定性
//     HTTP 结果（succeeded / status-error）。取消、超时、网络失败的
//     远端状态不确定，禁止比较。

import (
	"context"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// SendOutcome 是一次发送终态的稳定分类。
type SendOutcome string

const (
	// OutcomeSucceeded：2xx 合法响应。
	OutcomeSucceeded SendOutcome = "succeeded"
	// OutcomeStatusError：收到完整 HTTP 响应但状态非 2xx。
	OutcomeStatusError SendOutcome = "status-error"
	// OutcomeTimeout：请求超时（远端是否已执行不确定）。
	OutcomeTimeout SendOutcome = "timeout"
	// OutcomeCanceled：用户取消（远端是否已执行不确定）。
	OutcomeCanceled SendOutcome = "canceled"
	// OutcomeFailed：网络/TLS/读取中断等（远端是否已执行不确定）。
	OutcomeFailed SendOutcome = "failed"
)

// SendSummary 是一次发送的稳定结果摘要（比较输入契约）。
// 全部字段可安全展示：不含头、正文与凭据；Message 已脱敏。
type SendSummary struct {
	LogicalID     string          `json:"logicalId"`     // 逻辑请求身份（冻结模板 ID）
	RequestID     core.RequestID  `json:"requestId"`     // 本次发送的运行身份
	Attempt       int             `json:"attempt"`       // 链内序号；独立发送为 1
	EnvironmentID string          `json:"environmentId"` // 冻结环境（参与比较许可）
	Binding       string          `json:"binding"`       // 冻结内容绑定摘要（G80：重试必须绑定原始发送）
	Outcome       SendOutcome     `json:"outcome"`
	StatusCode    int             `json:"statusCode,omitempty"`
	Truncated     bool            `json:"truncated,omitempty"`
	Elapsed       time.Duration   `json:"elapsedNanos,omitempty"`
	CompletedAt   time.Time       `json:"completedAt,omitempty"`
	ErrorKind     core.ErrorKind  `json:"errorKind,omitempty"`
	Message       string          `json:"message,omitempty"` // 已脱敏
	SideEffect    bool            `json:"sideEffect,omitempty"`
}

// sideEffectMethods 是可能产生副作用的 HTTP 方法。
var sideEffectMethods = map[apicfg.RequestMethod]bool{
	apicfg.MethodPost:   true,
	apicfg.MethodPut:    true,
	apicfg.MethodPatch:  true,
	apicfg.MethodDelete: true,
}

// IsSideEffectMethod 报告方法是否可能产生副作用。
func IsSideEffectMethod(m apicfg.RequestMethod) bool { return sideEffectMethods[m] }

// RemoteStateUncertain 报告该终态下远端是否可能已执行（副作用请求的
// "结果不确定" 提示依据）。
func (s *SendSummary) RemoteStateUncertain() bool {
	return s.Outcome == OutcomeCanceled || s.Outcome == OutcomeTimeout || s.Outcome == OutcomeFailed
}

// CanCompare 界定两次发送是否允许结果比较：
//   - 同一 LogicalID（同一逻辑请求）；
//   - 同一 EnvironmentID（变量解析一致，换环境后结果不可比）；
//   - 两次都拿到确定性 HTTP 结果（succeeded / status-error）。
func CanCompare(a, b *SendSummary) bool {
	if a == nil || b == nil {
		return false
	}
	if a.LogicalID == "" || a.LogicalID != b.LogicalID {
		return false
	}
	if a.EnvironmentID != b.EnvironmentID {
		return false
	}
	return deterministic(a.Outcome) && deterministic(b.Outcome)
}

func deterministic(o SendOutcome) bool {
	return o == OutcomeSucceeded || o == OutcomeStatusError
}

// OutcomeOf 从 Send 系列返回值推导稳定摘要。
// attempt 由调用方按链内序号传入（独立发送传 1）。
func OutcomeOf(frozen apicfg.FrozenRequest, id core.RequestID, resp *Response, err error, attempt int) *SendSummary {
	sum := &SendSummary{
		LogicalID:     frozen.RequestID,
		RequestID:     id,
		Attempt:       attempt,
		EnvironmentID: frozen.EnvironmentID,
		Binding:       frozen.Binding(),
		SideEffect:    IsSideEffectMethod(frozen.Method),
	}
	switch {
	case err != nil:
		var ce *core.Error
		if !errorsAsCore(err, &ce) {
			ce = classify("http.send", err, frozen.SecretValues())
		}
		sum.ErrorKind = ce.Kind
		sum.Message = ce.Message
		switch ce.Kind {
		case core.ErrCanceled:
			sum.Outcome = OutcomeCanceled
		case core.ErrTimeout:
			sum.Outcome = OutcomeTimeout
		default:
			sum.Outcome = OutcomeFailed
		}
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		sum.Outcome = OutcomeSucceeded
	default:
		sum.Outcome = OutcomeStatusError
	}
	if resp != nil {
		sum.StatusCode = resp.StatusCode
		sum.Truncated = resp.Truncated
		sum.Elapsed = resp.Elapsed
		sum.CompletedAt = resp.CompletedAt
		if sum.CompletedAt.IsZero() {
			sum.CompletedAt = time.Now()
		}
	}
	return sum
}

// errorsAsCore 与 audit 包相同的链式解包（避免引入反向依赖）。
func errorsAsCore(err error, target **core.Error) bool {
	for err != nil {
		if ce, ok := err.(*core.Error); ok {
			*target = ce
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

// RetryOptions 控制显式重试行为。
type RetryOptions struct {
	// ConfirmSideEffect：副作用请求（POST/PUT/PATCH/DELETE）重试必须
	// 为 true（用户显式动作）；false 时这类请求拒绝重试。
	ConfirmSideEffect bool
}

// sendOnce 是 Send 的实现体（Send 与 SendRetry 共用，保证事件、
// 取消、超时与资源语义完全一致）。attempt 是链内序号（独立发送为 1）。
func (s *Service) sendOnce(ctx context.Context, frozen apicfg.FrozenRequest, secrets core.Secrets, limit int, attempt int) (core.RequestID, *Response, error) {
	if limit <= 0 {
		limit = core.PreviewByteLimit
	}
	if err := validate(frozen); err != nil {
		return "", nil, err
	}
	if err := validateOutboundAuth(frozen, secrets); err != nil {
		return "", nil, err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", nil, core.NewError(core.ErrState, "http.send", "服务已关闭", nil)
	}
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return "", nil, classify("http.send", err, secrets)
	}
	id := core.NewRequestID()
	timeout := timeoutOf(frozen)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	s.tasks[string(id)] = &activeRequest{id: string(id), cancel: cancel}
	s.wg.Add(1)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.tasks, string(id))
		s.mu.Unlock()
		s.wg.Done()
		cancel()
	}()

	s.publish(string(id), "sending", nil, nil, frozen.RequestID, attempt)
	resp, err := s.execute(runCtx, string(id), frozen, secrets, limit, outboundSecrets(frozen, secrets), attempt)
	if err != nil {
		return id, nil, err
	}
	return id, resp, nil
}

// SendRetry 显式重试入口：用已冻结请求与配置重新执行。
//   - prev 为上次发送的摘要；nil 表示按首次发送处理；
//   - prev.LogicalID 必须等于 frozen.RequestID，否则 ErrInvalid（防跨请求误重试）；
//   - prev.Binding 必填且必须等于 frozen.Binding()（G82）：缺失或不一致
//     的重试一律在网络调用前拒绝（零出站），引导用户经 Send 重新发起；
//     prev 应经 OutcomeOf 构建，手工构造的摘要无法通过校验；
//   - 每次重试生成独立 RequestID，摘要 Attempt = prev.Attempt + 1；
//   - 副作用请求未经 ConfirmSideEffect 确认时拒绝；prev 结果不确定
//     （取消/超时/失败）时错误文案固定携带"结果不确定"警示。
func (s *Service) SendRetry(ctx context.Context, prev *SendSummary, frozen apicfg.FrozenRequest,
	secrets core.Secrets, limit int, opts RetryOptions) (core.RequestID, *Response, *SendSummary, error) {

	if prev != nil {
		if prev.LogicalID != frozen.RequestID {
			return "", nil, nil, core.NewError(core.ErrInvalid, "http.retry",
				"重试目标与上次发送不属于同一逻辑请求", nil)
		}
		if prev.Binding == "" {
			return "", nil, nil, core.NewError(core.ErrInvalid, "http.retry",
				"上次发送摘要缺少内容绑定，无法安全重试；如需重新发送请通过发起新请求完成", nil)
		}
		if prev.Binding != frozen.Binding() {
			return "", nil, nil, core.NewError(core.ErrInvalid, "http.retry",
				"重试请求与原始发送内容不一致（环境、解析后目标、方法、头或正文已变化），请重新发起发送", nil)
		}
	}
	if IsSideEffectMethod(frozen.Method) && !opts.ConfirmSideEffect {
		msg := "该请求可能产生副作用，重试需用户显式确认"
		if prev != nil && prev.RemoteStateUncertain() {
			msg = "上次发送" + uncertainText(prev.Outcome) + "，远端结果不确定；" + msg
		}
		return "", nil, nil, core.NewError(core.ErrState, "http.retry", msg, nil)
	}
	attempt := 1
	if prev != nil {
		attempt = prev.Attempt + 1
	}
	id, resp, err := s.sendOnce(ctx, frozen, secrets, limit, attempt)
	if err != nil {
		// 失败同样产出摘要（供下一次重试链关联）。
		return id, nil, OutcomeOf(frozen, id, nil, err, attempt), err
	}
	return id, resp, OutcomeOf(frozen, id, resp, nil, attempt), nil
}

// uncertainText 把不确定终态转为固定提示文案。
func uncertainText(o SendOutcome) string {
	switch o {
	case OutcomeCanceled:
		return "已取消"
	case OutcomeTimeout:
		return "已超时"
	default:
		return "已失败"
	}
}
