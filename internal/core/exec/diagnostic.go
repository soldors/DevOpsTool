package exec

import (
	"context"
	"errors"
	"fmt"
	"time"

	"opstool/internal/core"
)

type DiagnosticStage string

const (
	StageQueued     DiagnosticStage = "queued"
	StageConnecting DiagnosticStage = "connecting"
	StageExecuting  DiagnosticStage = "executing"
	StageFirstRow   DiagnosticStage = "first-row"
	StageCompleted  DiagnosticStage = "completed"
)

type Diagnostic struct {
	RunID        core.RunID      `json:"runId"`
	Stage        DiagnosticStage `json:"stage"`
	Attempt      int             `json:"attempt"`
	RetryOf      core.RunID      `json:"retryOf,omitempty"`
	ElapsedNanos time.Duration   `json:"elapsedNanos"`
	RowsRead     int             `json:"rowsRead"`
	Truncated    bool            `json:"truncated"`
	ErrorKind    core.ErrorKind  `json:"errorKind,omitempty"`
	Message      string          `json:"message,omitempty"`
}

type ProgressRunner interface {
	RunQueryWithProgress(ctx context.Context, t core.Target, s core.Secrets, sql string, limit int, report func(rows int, truncated bool)) (*core.ResultSnapshot, error)
}

func (s *Service) diagnostic(active *activeRun, stage DiagnosticStage, rows int, truncated bool, err *core.Error) *Diagnostic {
	diag := &Diagnostic{
		RunID: active.id, Stage: stage, Attempt: active.req.Attempt, RetryOf: active.req.RetryOf,
		ElapsedNanos: time.Since(active.started), RowsRead: rows, Truncated: truncated,
	}
	if err != nil {
		diag.ErrorKind = err.Kind
		diag.Message = diagnosticMessage(err.Kind)
		if errors.Is(err, core.ErrReadOnlyProtection) {
			diag.Message = "应用只读保护已拦截本次操作"
		}
		var serverError interface {
			SQLErrorNumber() int32
			SQLErrorLineNo() int32
		}
		if errors.As(err, &serverError) {
			diag.Message += fmt.Sprintf("（SQL Server 错误 %d，第 %d 行）", serverError.SQLErrorNumber(), serverError.SQLErrorLineNo())
		}
	}
	return diag
}

func diagnosticMessage(kind core.ErrorKind) string {
	switch kind {
	case core.ErrAddress:
		return "无法连接数据库，请检查地址与网络"
	case core.ErrTLS:
		return "TLS 或证书校验失败"
	case core.ErrAuth:
		return "数据库认证失败"
	case core.ErrPermission:
		return "数据库拒绝本次操作，请检查账号权限"
	case core.ErrInvalid:
		return "执行请求或 SQL 无效"
	case core.ErrCanceled:
		return "执行已取消"
	case core.ErrTimeout:
		return "执行已超时"
	case core.ErrNotFound:
		return "目标对象或凭据不存在"
	default:
		return "SQL 执行失败"
	}
}

func (s *Service) publishStage(active *activeRun, stage DiagnosticStage, rows int, truncated bool) {
	s.mu.Lock()
	if active.state.Terminal() {
		s.mu.Unlock()
		return
	}
	active.appendEvent(active.state, s.diagnostic(active, stage, rows, truncated, nil), nil)
	if active.publishing {
		s.mu.Unlock()
		return
	}
	active.publishing = true
	s.publishPending(active)
}
