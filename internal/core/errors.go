package core

import (
	"errors"
	"fmt"
)

// ErrorKind 冻结面向 UI 的失败分类。超时、用户取消、权限拒绝与普通失败
// 必须可区分；类别决定消息区的文案与可重试语义（CON-02、SQL-03）。
type ErrorKind string

const (
	// ErrCanceled 用户主动取消，不视为故障。
	ErrCanceled ErrorKind = "canceled"
	// ErrTimeout 达到超时限制（如查询默认 30 秒）。
	ErrTimeout ErrorKind = "timeout"
	// ErrAddress 地址/端口/网络不可达，含 DNS 失败。
	ErrAddress ErrorKind = "address"
	// ErrAuth 认证失败。
	ErrAuth ErrorKind = "auth"
	// ErrTLS 证书或握手失败。
	ErrTLS ErrorKind = "tls"
	// ErrPermission 权限不足或只读会话拒绝写入。
	ErrPermission ErrorKind = "permission"
	// ErrInvalid 输入校验失败（非法 DSN、空语句等）。
	ErrInvalid ErrorKind = "invalid"
	// ErrState 当前状态不允许该操作（重复运行、引用已关闭会话等）。
	ErrState ErrorKind = "state"
	// ErrNotFound 引用的资产、凭据或记录不存在。
	ErrNotFound ErrorKind = "not-found"
	// ErrStorage 本地存储读写失败。
	ErrStorage ErrorKind = "storage"
	// ErrTruncated 结果或响应超出预览上限被截断（伴随成功状态出现）。
	ErrTruncated ErrorKind = "truncated"
	// ErrHostKey SSH 主机密钥未知或与已确认指纹不符（G17 冻结）。
	ErrHostKey ErrorKind = "host-key"
	// ErrInternal 未分类的内部错误；文案不得包含秘密。
	ErrInternal ErrorKind = "internal"
)

// Error 是服务对外返回的统一错误类型。Message 直接面向界面与日志，
// 必须已脱敏；底层细节保留在 err 中仅供诊断，不进入 Message。
type Error struct {
	Kind    ErrorKind `json:"kind"`
	Op      string    `json:"op"`
	Message string    `json:"message"`
	err     error
}

// NewError 构造分类错误。message 应为安全的用户文案。
func NewError(kind ErrorKind, op, message string, err error) *Error {
	return &Error{Kind: kind, Op: op, Message: message, err: err}
}

func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.err != nil {
		return fmt.Sprintf("%s: %s: %s", e.Op, e.Kind, e.Message)
	}
	return fmt.Sprintf("%s: %s: %s", e.Op, e.Kind, e.Message)
}

// Unwrap 暴露底层错误供诊断与 errors.Is/As 使用。
func (e *Error) Unwrap() error { return e.err }

// KindOf 返回错误链中第一个 *Error 的类别；未分类错误返回 ErrInternal。
func KindOf(err error) ErrorKind {
	var e *Error
	if errors.As(err, &e) && e.Kind != "" {
		return e.Kind
	}
	return ErrInternal
}

// IsKind 报告错误链中是否包含指定类别。
func IsKind(err error, kind ErrorKind) bool {
	return KindOf(err) == kind
}

// 便于 errors.Is 判断的哨兵。
var (
	ErrCtxCanceled        = errors.New("context canceled")
	ErrCtxDeadline        = errors.New("context deadline exceeded")
	ErrAlreadyRunning     = errors.New("another run is already active")
	ErrReadOnlyProtection = errors.New("application read-only protection")
)
