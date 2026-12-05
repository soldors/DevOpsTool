package exec

import (
	"context"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

// activeRun 是一个进行中的运行任务。只读查询可有多个并行（受上限约束），
// 写操作/非只读任务独占。
type activeRun struct {
	id         core.RunID
	req        Request
	cancel     context.CancelFunc
	state      core.RunState
	started    time.Time
	events     []core.Event
	publishing bool
	readOnly   bool // 本任务是否按只读放行（决定它是否占用并发槽位）
}

// defaultMaxConcurrent 是只读并发查询的默认上限（2~4 之间取 4，桌面端足够且安全）。
const defaultMaxConcurrent = 4

// SetMaxConcurrent 配置只读并发上限；<=0 时回落默认值。返回实际生效值。
func (s *Service) SetMaxConcurrent(n int) int {
	if n <= 0 {
		n = defaultMaxConcurrent
	}
	s.mu.Lock()
	s.maxConcurrent = n
	s.mu.Unlock()
	return n
}

// maxConcurrentLocked 返回当前只读并发上限（调用方持锁）。
func (s *Service) maxConcurrentLocked() int {
	if s.maxConcurrent <= 0 {
		return defaultMaxConcurrent
	}
	return s.maxConcurrent
}

// runReadOnly 判定请求是否可按只读并行放行。
// 对象预览天然只读；SQL 走与只读校验同一套分类器（含 SELECT INTO / FOR UPDATE 拦截）。
func runReadOnly(req Request) bool {
	if req.Procedure != nil || req.ObjectAction != nil {
		return false
	}
	if req.Object != nil {
		return true
	}
	if strings.TrimSpace(req.SQL) == "" {
		return false
	}
	write, _ := sqltext.ClassifySQLWriteRisk(req.SQL, string(req.Target.Driver))
	return !write
}

// Start 异步发起执行并返回 RunID。事件按
// connecting → running →（cancel-requested）→ 终态 发布，
// 成功终态的 Payload 为 *Result。
//
// 并发规则（G09 演进版）：
//   - 只读查询可并行，上限 maxConcurrent（默认 4），同一 SessionID 只允许一条；
//   - 写操作/非只读查询与同步任务仍独占：独占期间拒绝任何新任务。
func (s *Service) Start(parent context.Context, req Request) (core.RunID, error) {
	req = freezeRequest(req)
	if err := Validate(req); err != nil {
		return "", err
	}
	if req.Attempt == 0 {
		req.Attempt = 1
	}
	readOnly := runReadOnly(req)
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
	if s.syncActive || s.exclusive {
		s.mu.Unlock()
		return "", core.NewError(core.ErrState, "exec.start",
			"已有写操作或同步任务在运行，请等待完成或先停止", core.ErrAlreadyRunning)
	}
	if readOnly {
		if len(s.runs) >= s.maxConcurrentLocked() {
			s.mu.Unlock()
			return "", core.NewError(core.ErrState, "exec.start",
				"并行只读查询已达上限，请等待其它标签完成或先停止", core.ErrAlreadyRunning)
		}
		// 同一标签（会话）最多一条查询，防止重复触发。
		for _, r := range s.runs {
			if req.SessionID != "" && r.req.SessionID == req.SessionID {
				s.mu.Unlock()
				return "", core.NewError(core.ErrState, "exec.start",
					"当前标签已有查询在运行，请等待完成或先停止", core.ErrAlreadyRunning)
			}
		}
	} else {
		// 独占任务：任何在跑的任务都会让位。
		if len(s.runs) > 0 {
			s.mu.Unlock()
			return "", core.NewError(core.ErrState, "exec.start",
				"已有查询任务在运行，请等待完成或先停止", core.ErrAlreadyRunning)
		}
		s.exclusive = true
	}
	if err := parent.Err(); err != nil {
		if !readOnly && len(s.runs) == 0 {
			s.exclusive = false
		}
		s.mu.Unlock()
		return "", classifyCtx("exec.start", err)
	}
	id := core.NewRunID()
	ctx, cancel := runContext(parent, req)
	active := &activeRun{id: id, req: req, cancel: cancel, state: core.RunConnecting,
		started: time.Now(), publishing: true, readOnly: readOnly}
	active.appendEvent(core.RunConnecting, s.diagnostic(active, StageQueued, 0, false, nil), nil)
	s.runs[id] = active
	s.latest = id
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

// Cancel 请求取消指定任务；只作用于该任务，其他并行任务不受影响。
func (s *Service) Cancel(id core.RunID) {
	s.mu.Lock()
	active := s.runs[id]
	s.mu.Unlock()
	if active == nil {
		return
	}
	s.transition(active, core.RunCancelRequested, nil, nil)
	active.cancel()
}

// ActiveRun 报告最近发起且仍在运行的任务（诊断用）。
// 并发场景下如需枚举全部任务，使用 ActiveRuns。
func (s *Service) ActiveRun() (core.RunID, core.RunState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if active := s.runs[s.latest]; active != nil {
		return active.id, active.state, true
	}
	for _, active := range s.runs {
		return active.id, active.state, true
	}
	return "", "", false
}

// ActiveRuns 返回全部运行中任务（并发诊断/测试用），顺序不定。
func (s *Service) ActiveRuns() []core.RunID {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]core.RunID, 0, len(s.runs))
	for id := range s.runs {
		ids = append(ids, id)
	}
	return ids
}

// Close 回收服务：取消运行中的任务并等待其退出。
func (s *Service) Close() {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		for _, active := range s.runs {
			active.cancel()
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
		s.finishRunLocked(active)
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
	} else if active.req.ObjectAction != nil {
		snapshot, err = runObjectAction(ctx, runner, active.req, secrets)
	} else if active.req.Procedure != nil {
		snapshot, err = runProcedure(ctx, runner, active.req, secrets)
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
	if to.Terminal() {
		s.finishRunLocked(active)
	}
	active.appendEvent(to, payload, err)
	if active.publishing {
		s.mu.Unlock()
		return
	}
	active.publishing = true
	s.publishPending(active)
}

// finishRunLocked 把任务移出并发运行表；若它是独占任务则释放独占门禁。
// 调用方必须持有 s.mu。
func (s *Service) finishRunLocked(active *activeRun) {
	if active == nil {
		return
	}
	if _, ok := s.runs[active.id]; ok {
		delete(s.runs, active.id)
	}
	if !active.readOnly && len(s.runs) == 0 {
		s.exclusive = false
	}
	if s.latest == active.id {
		s.latest = ""
	}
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
