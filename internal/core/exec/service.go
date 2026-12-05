// Package exec 实现 SQL 执行服务（G08/G09）。
//
// 契约：
//   - 执行在发起时冻结 sessionID、runID、目标、权限与所选 SQL；
//     首期全局同时运行一条任务（G09 强制）。
//   - 只读由账号、会话（SET SESSION CHARACTERISTICS AS TRANSACTION READ
//     ONLY）与服务器共同落实；写入拒绝（25006/42501）映射为权限错误。
//   - SQL 错误原样保留服务器描述（已脱敏）供消息区展示。
//   - 结果快照携带真实生效权限；零行是合法结果而非错误。
package exec

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// Request 是一次执行的冻结请求。提交后调用方不得修改其字段。
type Request struct {
	SessionID    core.SessionID               `json:"sessionId"`
	Generation   uint64                       `json:"generation"` // 会话代次；换代后结果作废
	Target       core.Target                  `json:"target"`     // 冻结的执行目标
	SQL          string                       `json:"sql"`        // 已定位的单条语句
	Preview      int                          `json:"preview"`    // 行数上限；<=0 用默认 10,000
	Object       *browse.ObjectPreviewRequest `json:"object,omitempty"`
	Procedure    *browse.ProcedureAction      `json:"-"`
	ObjectAction *browse.ObjectAction         `json:"-"`
	Timeout      time.Duration                `json:"timeout"` // <=0 用默认 30s
	// NoTimeout 显式声明"不设执行超时"：仅在用户选择「不限」时置位。
	// 与 Timeout<=0 区分开，避免把"未设置"误当成"永不超时"。
	NoTimeout bool       `json:"noTimeout,omitempty"`
	Attempt   int        `json:"attempt,omitempty"`
	RetryOf   core.RunID `json:"retryOf,omitempty"`
}

// Result 是一次成功执行的结果。
type Result struct {
	RunID      core.RunID
	Snapshot   *core.ResultSnapshot
	Diagnostic *Diagnostic `json:"diagnostic,omitempty"`
}

// Service 编排执行任务。G08 提供同步 Run；G09 增加全局单任务并发规则、
// 异步启动与取消。
type Service struct {
	events   *core.Dispatcher
	resolver core.CredentialResolver

	mu      sync.Mutex
	runners map[core.Driver]core.QueryRunner
	// runs 是"有上限的并发运行表"：只读查询可并行（默认上限 maxConcurrent），
	// 写操作/非只读与同步任务仍独占（exclusive）。
	runs          map[core.RunID]*activeRun
	latest        core.RunID // 最近一次发起的任务（ActiveRun 诊断用）
	exclusive     bool       // 有写操作/非只读任务独占执行
	maxConcurrent int        // 只读并发上限；<=0 时按 defaultMaxConcurrent
	completed     map[core.RunID]Request
	history       []core.RunID
	closed        bool
	wg            sync.WaitGroup
	syncWG        sync.WaitGroup
	syncActive    bool
	syncCancel    context.CancelFunc
	closeOnce     sync.Once
}

func NewService(events *core.Dispatcher, resolver core.CredentialResolver) *Service {
	return &Service{
		events:    events,
		resolver:  resolver,
		runners:   make(map[core.Driver]core.QueryRunner),
		runs:      make(map[core.RunID]*activeRun),
		completed: make(map[core.RunID]Request),
	}
}

// RegisterRunner 注册驱动的执行器。
func (s *Service) RegisterRunner(driver core.Driver, r core.QueryRunner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runners[driver] = r
}

// Validate 检查请求的结构有效性（发起前调用，不冻结任何状态）。
func Validate(req Request) *core.Error {
	switch {
	case req.SessionID == "":
		return core.NewError(core.ErrInvalid, "exec.run", "缺少会话标识", nil)
	case req.Target.AssetID == "":
		return core.NewError(core.ErrInvalid, "exec.run", "缺少执行目标", nil)
	case req.Target.Host == "" || req.Target.Port < 1 || req.Target.Port > 65535:
		return core.NewError(core.ErrInvalid, "exec.run", "执行目标地址不完整", nil)
	case req.Target.CredentialRef == "":
		return core.NewError(core.ErrInvalid, "exec.run", "执行目标缺少凭据引用", nil)
	case req.Attempt < 0:
		return core.NewError(core.ErrInvalid, "exec.run", "重试次数不能为负数", nil)
	case req.ObjectAction != nil && (req.Target.ReadOnly || req.Object != nil || req.Procedure != nil):
		return core.NewError(core.ErrPermission, "exec.object-action", "当前请求不允许修改目录对象", nil)
	case req.Procedure != nil && (req.Target.ReadOnly || req.Object != nil):
		return core.NewError(core.ErrPermission, "exec.procedure", "当前请求不允许写入存储过程", nil)
	case req.Object != nil && req.SQL != "":
		return core.NewError(core.ErrInvalid, "exec.preview", "对象预览不接受 SQL 文本", nil)
	case req.Object != nil && (req.Object.Limit < 0 || req.Object.Limit > core.PreviewRowLimit):
		return core.NewError(core.ErrInvalid, "exec.preview", "对象预览行数超出允许范围", nil)
	case req.Object != nil:
		if err := req.Object.Object.Validate(); err != nil {
			return err
		}
		if req.Object.Object.AssetID != req.Target.AssetID || req.Object.Object.Driver != req.Target.Driver {
			return core.NewError(core.ErrInvalid, "exec.preview", "对象引用与执行目标不一致", nil)
		}
		if req.Object.Object.Kind != browse.ObjectTable && req.Object.Object.Kind != browse.ObjectView {
			return core.NewError(core.ErrInvalid, "exec.preview", "对象预览只允许表或视图", nil)
		}
	case req.SQL == "":
		return core.NewError(core.ErrInvalid, "exec.run", "语句为空", nil)
	}
	return nil
}

func freezeRequest(req Request) Request {
	if req.ObjectAction != nil {
		action := *req.ObjectAction
		req.ObjectAction = &action
	}
	if req.Procedure != nil {
		p := *req.Procedure
		p.Call.Params = slices.Clone(p.Call.Params)
		p.Call.Values = maps.Clone(p.Call.Values)
		req.Procedure = &p
	}
	if req.Object != nil {
		object := *req.Object
		if object.Limit == 0 {
			object.Limit = browse.DefaultObjectPreviewLimit
		}
		req.Object = &object
	}
	return req
}

func (s *Service) beginSync(parent context.Context, op string) (context.Context, func(), *core.Error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, nil, core.NewError(core.ErrState, op, "服务已关闭", nil)
	}
	if len(s.runs) > 0 || s.exclusive || s.syncActive {
		s.mu.Unlock()
		return nil, nil, core.NewError(core.ErrState, op, "已有查询任务在运行，请等待完成或先停止", core.ErrAlreadyRunning)
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		return nil, nil, classifyCtx(op, err)
	}
	ctx, cancel := context.WithCancel(parent)
	s.syncActive = true
	s.syncCancel = cancel
	s.syncWG.Add(1)
	s.mu.Unlock()
	finish := func() {
		cancel()
		s.mu.Lock()
		s.syncActive = false
		s.syncCancel = nil
		s.mu.Unlock()
		s.syncWG.Done()
	}
	return ctx, finish, nil
}

// Run 同步执行一条语句或受限对象预览。快照不可变；错误为分类错误。
func (s *Service) Run(ctx context.Context, req Request) (*Result, error) {
	req = freezeRequest(req)
	if err := Validate(req); err != nil {
		return nil, err
	}
	runCtx, finish, ce := s.beginSync(ctx, "exec.run")
	if ce != nil {
		return nil, ce
	}
	defer finish()
	s.mu.Lock()
	runner, ok := s.runners[req.Target.Driver]
	s.mu.Unlock()
	if !ok {
		return nil, core.NewError(core.ErrInvalid, "exec.run", "该驱动的执行不可用", nil)
	}
	if req.Object != nil {
		if _, ok := runner.(browse.ObjectPreviewRunner); !ok {
			return nil, core.NewError(core.ErrInvalid, "exec.preview", "该驱动不支持受限对象预览", nil)
		}
	}

	secrets, err := s.resolver.Resolve(runCtx, req.Target.CredentialRef)
	if err != nil {
		return nil, wrapExec("exec.resolve", err)
	}

	queryCtx, cancel := runContext(runCtx, req)
	defer cancel()
	var snapshot *core.ResultSnapshot
	if req.Object != nil {
		snapshot, err = runner.(browse.ObjectPreviewRunner).RunObjectPreview(queryCtx, req.Target, secrets, *req.Object)
	} else if req.ObjectAction != nil {
		snapshot, err = runObjectAction(queryCtx, runner, req, secrets)
	} else if req.Procedure != nil {
		snapshot, err = runProcedure(queryCtx, runner, req, secrets)
	} else {
		snapshot, err = runner.RunQuery(queryCtx, req.Target, secrets, req.SQL, previewOf(req))
	}
	if err != nil {
		return nil, wrapExec("exec.run", err)
	}
	// 回填请求侧上下文（驱动不知道会话与代次）。
	snapshot.RunID = core.NewRunID()
	snapshot.Target = req.Target
	if req.SQL != "" {
		snapshot.SQL = req.SQL
	}
	if snapshot.Permission == "" {
		snapshot.Permission = core.PermissionUnknown
	}
	return &Result{RunID: snapshot.RunID, Snapshot: snapshot}, nil
}

func runObjectAction(ctx context.Context, runner core.QueryRunner, req Request, secrets core.Secrets) (*core.ResultSnapshot, error) {
	handler, ok := runner.(browse.ObjectActionRunner)
	if !ok {
		return nil, core.NewError(core.ErrInvalid, "exec.object-action", "当前驱动不支持目录维护", nil)
	}
	return handler.RunObjectAction(ctx, req.Target, secrets, *req.ObjectAction)
}

func runProcedure(ctx context.Context, runner core.QueryRunner, req Request, secrets core.Secrets) (*core.ResultSnapshot, error) {
	handler, ok := runner.(browse.ProcedureRunner)
	if !ok {
		return nil, core.NewError(core.ErrInvalid, "exec.procedure", "当前驱动不支持此存储过程操作", nil)
	}
	return handler.RunProcedure(ctx, req.Target, secrets, *req.Procedure, previewOf(req))
}

func timeoutOf(req Request) time.Duration {
	if req.Timeout > 0 {
		return req.Timeout
	}
	return core.DefaultQueryTimeout
}

// runContext 为一次执行构造上下文：
//   - NoTimeout（用户选择「不限」）或 Timeout<0：只挂可取消，不设截止时间；
//   - 其余：按 Timeout（<=0 回落默认 30s）设置截止时间。
//
// 取消（用户点「停止」/关闭服务）在任何情况下都仍然生效。
func runContext(parent context.Context, req Request) (context.Context, context.CancelFunc) {
	if req.NoTimeout || req.Timeout < 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, timeoutOf(req))
}

func previewOf(req Request) int {
	if req.Preview > 0 {
		return req.Preview
	}
	return core.PreviewRowLimit
}

func classifyCtx(op string, err error) *core.Error {
	if err == context.Canceled {
		return core.NewError(core.ErrCanceled, op, "执行已取消", err)
	}
	return core.NewError(core.ErrTimeout, op, "执行超时", err)
}

func wrapExec(op string, err error) *core.Error {
	if err == nil {
		return nil
	}
	var ce *core.Error
	if asExecCoreError(err, &ce) {
		return ce
	}
	if err == context.Canceled {
		return core.NewError(core.ErrCanceled, op, "执行已取消", err)
	}
	if err == context.DeadlineExceeded {
		return core.NewError(core.ErrTimeout, op, "执行超时", err)
	}
	return core.NewError(core.ErrInternal, op, err.Error(), err)
}

func asExecCoreError(err error, target **core.Error) bool {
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

// Explainer 是可选出执行计划能力的执行器（SQL Server 使用独占连接执行 SHOWPLAN）。
type Explainer interface {
	Explain(ctx context.Context, t core.Target, s core.Secrets, sql string) (*core.ResultSnapshot, error)
}

// StructuredExplainer 返回带列定义的执行计划（SQL Server SHOWPLAN_ALL）。
type StructuredExplainer interface {
	ExplainStructured(ctx context.Context, t core.Target, s core.Secrets, sql string) (*core.ResultSnapshot, error)
}

// Explain 为当前驱动生成执行计划（同步执行，供工具栏「解释计划」调用）。
func (s *Service) Explain(ctx context.Context, t core.Target, sql string) (*core.ResultSnapshot, error) {
	return s.ExplainWithTimeout(ctx, t, sql, core.DefaultQueryTimeout)
}

// ExplainWithTimeout applies the workbench timeout to credential resolution and plan generation.
func (s *Service) ExplainWithTimeout(ctx context.Context, t core.Target, sql string, timeout time.Duration) (*core.ResultSnapshot, error) {
	if timeout == 0 {
		timeout = core.DefaultQueryTimeout
	}
	s.mu.Lock()
	runner, ok := s.runners[t.Driver]
	s.mu.Unlock()
	if !ok {
		return nil, core.NewError(core.ErrInvalid, "exec.explain", "该驱动的执行不可用", nil)
	}
	explainer, ok := runner.(Explainer)
	if !ok {
		return nil, core.NewError(core.ErrInvalid, "exec.explain", "该驱动暂不支持执行计划", nil)
	}
	runCtx, finish, ce := s.beginSync(ctx, "exec.explain")
	if ce != nil {
		return nil, ce
	}
	defer finish()
	queryCtx, cancel := explainContext(runCtx, timeout)
	defer cancel()
	secrets, err := s.resolver.Resolve(queryCtx, t.CredentialRef)
	if err != nil {
		return nil, wrapExec("exec.explain", err)
	}
	var snapshot *core.ResultSnapshot
	if structured, ok := runner.(StructuredExplainer); ok {
		snapshot, err = structured.ExplainStructured(queryCtx, t, secrets, sql)
	} else {
		snapshot, err = explainer.Explain(queryCtx, t, secrets, sql)
	}
	if err != nil {
		return nil, wrapExec("exec.explain", err)
	}
	snapshot.RunID = core.NewRunID()
	snapshot.Target = t
	snapshot.SQL = sql
	if snapshot.Permission == "" {
		snapshot.Permission = core.PermissionUnknown
	}
	return snapshot, nil
}

// explainContext 为执行计划构造上下文：timeout<0 表示不限（不设截止时间）。
func explainContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout < 0 {
		return context.WithCancel(parent)
	}
	return context.WithTimeout(parent, timeout)
}
