// Package connect 实现连接测试服务（G04）。
//
// 契约：
//   - 测试流程：解析凭据 → 驱动 Ping，事件序列 connecting → 终态。
//   - 失败可区分：地址、认证、证书、权限分别映射到 ErrorKind；
//     服务对驱动返回的错误文案统一用解析出的秘密做二次脱敏。
//   - 长时间测试可取消；Close 释放全部资源并等待后台 goroutine 退出。
//   - 结果归属 TestID：事件与 TestOutcome 一律携带发起时的 ID。
package connect

import (
	"context"
	"errors"
	"sync"
	"time"

	"opstool/internal/core"
)

// DefaultTestTimeout 是无外部超时时的默认测试上限。
const DefaultTestTimeout = 15 * time.Second

type activeTest struct {
	id      core.TestID
	target  core.Target
	cancel  context.CancelFunc
	started time.Time
}

// Service 管理连接测试任务。
type Service struct {
	events   *core.Dispatcher
	resolver core.CredentialResolver

	mu      sync.Mutex
	dialers map[core.Driver]core.Dialer
	tests   map[core.TestID]*activeTest
	wg      sync.WaitGroup
	closed  bool
}

func NewService(events *core.Dispatcher, resolver core.CredentialResolver) *Service {
	return &Service{
		events:   events,
		resolver: resolver,
		dialers:  make(map[core.Driver]core.Dialer),
		tests:    make(map[core.TestID]*activeTest),
	}
}

// RegisterDialer 注册驱动适配器；同名驱动覆盖。
func (s *Service) RegisterDialer(driver core.Driver, d core.Dialer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dialers[driver] = d
}

// Start 发起一次连接测试并立即返回 TestID。结果通过事件发布。
// parent 无超时时应用 DefaultTestTimeout。
func (s *Service) Start(parent context.Context, target core.Target) (core.TestID, error) {
	id := core.NewTestID()
	ctx, cancel, verr := s.prepareContext(parent, target)
	if verr != nil {
		return "", verr
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return "", core.NewError(core.ErrState, "connect.start", "服务已关闭", nil)
	}
	s.tests[id] = &activeTest{id: id, target: target, cancel: cancel, started: time.Now()}
	s.wg.Add(1)
	s.mu.Unlock()
	go s.run(ctx, id, target)
	return id, nil
}

// StartSync 同步执行一次测试并返回完整结果，事件同样发布。
func (s *Service) StartSync(ctx context.Context, target core.Target) core.TestOutcome {
	id := core.NewTestID()
	runCtx, cancel, verr := s.prepareContext(ctx, target)
	if verr != nil {
		return failureOutcome(id, verr)
	}
	defer cancel()
	return s.execute(runCtx, id, target)
}

// Cancel 请求取消进行中的测试；已完成的测试忽略。
func (s *Service) Cancel(id core.TestID) {
	s.mu.Lock()
	t, ok := s.tests[id]
	s.mu.Unlock()
	if ok {
		t.cancel()
	}
}

// Close 取消全部进行中的测试并等待它们退出，释放驱动资源。
func (s *Service) Close() {
	s.mu.Lock()
	s.closed = true
	for _, t := range s.tests {
		t.cancel()
	}
	s.mu.Unlock()
	s.wg.Wait()
}

// Active 报告进行中的测试数量（诊断用）。
func (s *Service) Active() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.tests)
}

// prepareContext 校验目标并派生带超时的上下文。
func (s *Service) prepareContext(parent context.Context, target core.Target) (context.Context, context.CancelFunc, *core.Error) {
	if err := validate(target, s.registered(target.Driver)); err != nil {
		return nil, nil, err
	}
	if _, hasDeadline := parent.Deadline(); !hasDeadline {
		ctx, cancel := context.WithTimeout(parent, DefaultTestTimeout)
		return ctx, cancel, nil
	}
	ctx, cancel := context.WithCancel(parent)
	return ctx, cancel, nil
}

func (s *Service) registered(driver core.Driver) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.dialers[driver]
	return ok
}

func validate(t core.Target, driverRegistered bool) *core.Error {
	switch {
	case t.Host == "":
		return core.NewError(core.ErrInvalid, "connect.test", "主机地址不能为空", nil)
	case t.Port < 1 || t.Port > 65535:
		return core.NewError(core.ErrInvalid, "connect.test", "端口必须在 1-65535 之间", nil)
	case !driverRegistered:
		return core.NewError(core.ErrInvalid, "connect.test", "该驱动的连接测试不可用", nil)
	case t.CredentialRef == "":
		return core.NewError(core.ErrInvalid, "connect.test", "连接缺少凭据引用", nil)
	}
	return nil
}

func (s *Service) run(ctx context.Context, id core.TestID, target core.Target) {
	defer s.wg.Done()
	s.execute(ctx, id, target)
	s.mu.Lock()
	delete(s.tests, id)
	s.mu.Unlock()
}

// execute 是测试的实际流程；事件按 connecting → 终态发布。
func (s *Service) execute(ctx context.Context, id core.TestID, target core.Target) core.TestOutcome {
	s.publish(id, core.TestConnecting, nil)
	started := time.Now()

	if ctx.Err() != nil {
		return s.finish(id, failureOutcome(id, classifyContext(ctx.Err())))
	}
	secrets, err := s.resolver.Resolve(ctx, target.CredentialRef)
	if err != nil {
		return s.finish(id, failureOutcome(id, wrap("connect.resolve", err, secrets)))
	}

	s.mu.Lock()
	dialer := s.dialers[target.Driver]
	s.mu.Unlock()
	info, err := dialer.Ping(ctx, target, secrets)
	if err != nil {
		return s.finish(id, failureOutcome(id, wrap("connect.ping", err, secrets)))
	}
	outcome := core.TestOutcome{
		TestID:  id,
		State:   core.TestSucceeded,
		Info:    &info,
		Elapsed: time.Since(started),
	}
	return s.finish(id, outcome)
}

// finish 发布终态事件并返回结果；错误文案统一脱敏。
func (s *Service) finish(id core.TestID, outcome core.TestOutcome) core.TestOutcome {
	if outcome.Err != nil {
		outcome.Err.Message = core.Scrub(outcome.Err.Message) // 服务层不掌握秘密字段，驱动层已用 secrets 脱敏
	}
	s.publish(id, outcome.State, &outcome)
	return outcome
}

func (s *Service) publish(id core.TestID, state core.TestState, outcome *core.TestOutcome) {
	ev := core.Event{
		Kind:  core.EventConnectTest,
		ID:    string(id),
		State: string(state),
	}
	if outcome != nil {
		ev.Payload = outcome
		if outcome.Err != nil {
			ev.Err = outcome.Err
		}
	}
	s.events.Publish(ev)
}

func failureOutcome(id core.TestID, err *core.Error) core.TestOutcome {
	state := core.TestFailed
	switch err.Kind {
	case core.ErrCanceled:
		state = core.TestCanceled
	case core.ErrTimeout:
		state = core.TestTimedOut
	}
	return core.TestOutcome{TestID: id, State: state, Err: err}
}

// classifyContext 把上下文错误映射为分类错误。
func classifyContext(err error) *core.Error {
	if errors.Is(err, context.Canceled) {
		return core.NewError(core.ErrCanceled, "connect.test", "连接测试已取消", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.NewError(core.ErrTimeout, "connect.test", "连接测试超时", err)
	}
	return core.NewError(core.ErrInternal, "connect.test", "连接测试失败", err)
}

// wrap 统一包装底层错误：分类错误保留类别，其他错误归为内部错误；
// 文案用已解析的秘密做脱敏，防止驱动把密码带进错误串。
func wrap(op string, err error, secrets core.Secrets) *core.Error {
	var ce *core.Error
	if errors.As(err, &ce) {
		ce.Message = core.Scrub(ce.Message, secrets)
		return ce
	}
	if errors.Is(err, context.Canceled) {
		return core.NewError(core.ErrCanceled, op, "操作已取消", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.NewError(core.ErrTimeout, op, "操作超时", err)
	}
	return core.NewError(core.ErrInternal, op, core.Scrub(err.Error(), secrets), err)
}
