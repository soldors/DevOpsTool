package exec

import (
	"context"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// activeRun 是进行中的全局运行任务（首期全局一条）。
type activeRun struct {
	id         core.RunID
	req        Request
	cancel     context.CancelFunc
	state      core.RunState
	started    time.Time
	events     []core.Event
	publishing bool
}

// Start 异步发起执行并返回 RunID。事件按
// connecting → running →（cancel-requested）→ 终态 发布，
// 成功终态的 Payload 为 *Result。全局同时只允许一条任务。
func (s *Service) Start(parent context.Context, req Request) (core.RunID, error) {
	req = freezeRequest(req)
	if err := Validate(req); err != nil {
		return "", err
	}
	if req.Attempt == 0 {
		req.Attempt = 1
	}
	s.mu.Lock()
	runner, ok := s.runners[req.Target.Driver]
	if !ok {
		s.mu.Unlock()
		return "", core.NewError(core.ErrInvalid, "exec.start", "该驱动的执行不可用", nil)
	}
	if req.Object != nil {
		if _, ok := runner.(browse.ObjectPreviewRunner); !ok {
			s.mu.Unlock()
			return "", core.NewError(core.ErrInvalid, "exec.preview", "该驱动不支持受限对象预览", nil)
		}
	}
	if s.closed {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "exec.start", "服务已关闭", nil)
	}
	if s.active != nil || s.syncActive {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "exec.start",
			"已有查询任务在运行，请等待完成或先停止", core.ErrAlreadyRunning)
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		return "", classifyCtx("exec.start", err)
	}
	id := core.NewRunID()
	ctx, cancel := context.WithTimeout(parent, timeoutOf(req))
	active := &activeRun{id: id, req: req, cancel: cancel, state: core.RunConnecting, started: time.Now(), publishing: true}
	active.appendEvent(core.RunConnecting, s.diagnostic(active, StageQueued, 0, false, nil), nil)
	s.active = active
	s.wg.Add(1)
	s.mu.Unlock()

	go s.runTask(ctx, active, runner)
	return id, nil
}

// Retry 由用户显式发起独立重试；上一次任务必须已有终态。
func (s *Service) Retry(parent context.Context, previous core.RunID, req Request) (core.RunID, error) {
	s.mu.Lock()
	base, ok := s.completed[previous]
	s.mu.Unlock()
	if !ok {
		if active, _, ok := s.ActiveRun(); ok && active == previous {
			return "", core.NewError(core.ErrState, "exec.retry", "上一次执行尚未结束", nil)
		}
		return "", core.NewError(core.ErrNotFound, "exec.retry", "找不到可重试的上一次执行", nil)
	}
	req.Attempt = base.Attempt + 1
	req.RetryOf = previous
	return s.Start(parent, req)
}

// Cancel 请求取消指定任务；只作用于该任务，其他 ID 忽略。
func (s *Service) Cancel(id core.RunID) {
	s.mu.Lock()
	active := s.active
	s.mu.Unlock()
	if active == nil || active.id != id {
		return
	}
	s.transition(active, core.RunCancelRequested, nil, nil)
	active.cancel()
}

// ActiveRun 报告当前运行中的任务（诊断用）。
func (s *Service) ActiveRun() (core.RunID, core.RunState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil {
		return "", "", false
	}
	return s.active.id, s.active.state, true
}

// Close 回收服务：取消运行中的任务并等待其退出。
func (s *Service) Close() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		if s.active != nil {
			s.active.cancel()
		}
		if s.syncCancel != nil {
			s.syncCancel()
		}
		s.mu.Unlock()
		s.wg.Wait()
		s.syncWG.Wait()
		s.mu.Lock()
		runners := make([]core.QueryRunner, 0, len(s.runners))
		for _, runner := range s.runners {
			runners = append(runners, runner)
		}
		s.mu.Unlock()
		for _, runner := range runners {
			if closer, ok := runner.(interface{ Close() }); ok {
				closer.Close()
			}
		}
	})
}

func (s *Service) runTask(ctx context.Context, active *activeRun, runner core.QueryRunner) {
	defer s.wg.Done()
	defer active.cancel()
	defer func() {
		s.mu.Lock()
		if s.active == active {
			s.active = nil
		}
		s.mu.Unlock()
	}()

	s.mu.Lock()
	s.publishPending(active)
	s.publishStage(active, StageConnecting, 0, false)

	secrets, err := s.resolver.Resolve(ctx, active.req.Target.CredentialRef)
	if err != nil {
		ce := wrapExec("exec.resolve", err)
		switch {
		case isCanceled(ctx, err):
			ce = canceledError(ctx, err)
			s.transition(active, core.RunCanceled, s.diagnostic(active, StageCompleted, 0, false, ce), ce)
		case isTimedOut(ctx, err):
			ce = timeoutError(ctx, err)
			s.transition(active, core.RunTimedOut, s.diagnostic(active, StageCompleted, 0, false, ce), ce)
		default:
			s.fail(active, ce)
		}
		return
	}
	s.transition(active, core.RunRunning, s.diagnostic(active, StageExecuting, 0, false, nil), nil)

	var snapshot *core.ResultSnapshot
	if active.req.Object != nil {
		snapshot, err = runner.(browse.ObjectPreviewRunner).RunObjectPreview(ctx, active.req.Target, secrets, *active.req.Object)
	} else if progressRunner, ok := runner.(ProgressRunner); ok {
		snapshot, err = progressRunner.RunQueryWithProgress(ctx, active.req.Target, secrets, active.req.SQL, previewOf(active.req), func(rows int, truncated bool) {
			s.publishStage(active, StageFirstRow, rows, truncated)
		})
	} else {
		snapshot, err = runner.RunQuery(ctx, active.req.Target, secrets, active.req.SQL, previewOf(active.req))
	}
	var ce *core.Error
	switch {
	case err == nil:
		// 回填请求侧上下文；RunID 与任务一致，UI 按它归属结果。
		snapshot.RunID = active.id
		snapshot.Target = active.req.Target
		if active.req.SQL != "" {
			snapshot.SQL = active.req.SQL
		}
		if snapshot.Permission == "" {
			snapshot.Permission = core.PermissionUnknown
		}
		diag := s.diagnostic(active, StageCompleted, len(snapshot.Rows), snapshot.Truncated, nil)
		s.transition(active, core.RunSucceeded, &Result{RunID: active.id, Snapshot: snapshot, Diagnostic: diag}, nil)
	case isCanceled(ctx, err):
		ce = canceledError(ctx, err)
		s.transition(active, core.RunCanceled, s.diagnostic(active, StageCompleted, 0, false, ce), ce)
	case isTimedOut(ctx, err):
		ce = timeoutError(ctx, err)
		s.transition(active, core.RunTimedOut, s.diagnostic(active, StageCompleted, 0, false, ce), ce)
	default:
		s.fail(active, wrapExec("exec.run", err))
	}
}

// fail 发布失败终态。
func (s *Service) fail(active *activeRun, err *core.Error) {
	s.transition(active, core.RunFailed, s.diagnostic(active, StageCompleted, 0, false, err), err)
}

// transition 按 G01 冻结的迁移表驱动状态机；
// 非法迁移（如终态后再迁移）视为过期事件直接丢弃。
func (s *Service) transition(active *activeRun, to core.RunState, payload any, err *core.Error) {
	s.mu.Lock()
	if !core.RunCanTransition(active.state, to) {
		s.mu.Unlock()
		return
	}
	active.state = to
	if to.Terminal() {
		s.recordCompletedLocked(active.id, active.req)
	}
	if to.Terminal() && s.active == active {
		s.active = nil
	}
	active.appendEvent(to, payload, err)
	if active.publishing {
		s.mu.Unlock()
		return
	}
	active.publishing = true
	s.publishPending(active)
}

func (s *Service) recordCompletedLocked(id core.RunID, req Request) {
	if _, exists := s.completed[id]; exists {
		return
	}
	s.completed[id] = req
	s.history = append(s.history, id)
	const maxCompleted = 64
	if len(s.history) > maxCompleted {
		oldest := s.history[0]
		s.history = s.history[1:]
		delete(s.completed, oldest)
	}
}

func (active *activeRun) appendEvent(to core.RunState, payload any, err *core.Error) {
	target := active.req.Target
	active.events = append(active.events, core.Event{
		Kind:       core.EventRun,
		ID:         string(active.id),
		SessionID:  active.req.SessionID,
		Generation: active.req.Generation,
		StartedAt:  active.started,
		Target:     &target,
		State:      string(to),
		Payload:    payload,
		Err:        err,
	})
}

// publishPending drains a task's ordered events with the service mutex held on
// entry. It releases the lock around subscribers and unlocks before returning.
func (s *Service) publishPending(active *activeRun) {
	for len(active.events) > 0 {
		ev := active.events[0]
		active.events[0] = core.Event{}
		active.events = active.events[1:]
		s.mu.Unlock()
		s.events.Publish(ev)
		s.mu.Lock()
	}
	active.publishing = false
	s.mu.Unlock()
}

func isCanceled(ctx context.Context, err error) bool {
	if err == context.Canceled || ctx.Err() == context.Canceled {
		return true
	}
	return core.IsKind(err, core.ErrCanceled)
}

func isTimedOut(ctx context.Context, err error) bool {
	if err == context.DeadlineExceeded || ctx.Err() == context.DeadlineExceeded {
		return true
	}
	return core.IsKind(err, core.ErrTimeout)
}

func canceledError(ctx context.Context, err error) *core.Error {
	if ce, ok := err.(*core.Error); ok {
		return ce
	}
	return core.NewError(core.ErrCanceled, "exec.run", "查询已取消", err)
}

func timeoutError(ctx context.Context, err error) *core.Error {
	if ce, ok := err.(*core.Error); ok {
		return ce
	}
	return core.NewError(core.ErrTimeout, "exec.run", "查询超时（默认 30 秒）", err)
}
