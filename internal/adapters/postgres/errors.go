package postgres

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

// classify 把驱动错误映射为统一分类错误（CON-02 / SQL-04）。
// 文案中出现的秘密用 secrets 脱敏；底层错误保留供诊断。
func classify(err error, op string, secrets core.Secrets) *core.Error {
	if err == nil {
		return nil
	}
	if ce, ok := err.(*core.Error); ok {
		return core.NewError(ce.Kind, op, core.Scrub(ce.Message, secrets), core.ScrubError(ce, secrets))
	}
	if errors.Is(err, context.Canceled) {
		return core.NewError(core.ErrCanceled, op, "操作已取消", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return core.NewError(core.ErrTimeout, op, "操作超时", err)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return classifyPgError(pgErr, op, secrets)
	}
	var connErr *pgconn.ConnectError
	if errors.As(err, &connErr) {
		return classifyConnectMessage(connErr.Error(), op, secrets, err)
	}
	msg := err.Error()
	if isTLSFailure(msg) {
		return core.NewError(core.ErrTLS, op, "TLS/证书校验失败，请检查服务器证书配置", core.ScrubError(err, secrets))
	}
	if isAddressFailure(msg) {
		return core.NewError(core.ErrAddress, op, "无法连接到服务器，请检查地址、端口与网络", core.ScrubError(err, secrets))
	}
	return core.NewError(core.ErrInternal, op, core.Scrub(msg, secrets), err)
}

// 服务器错误码 → 分类（PostgreSQL error codes）。
func classifyPgError(pgErr *pgconn.PgError, op string, secrets core.Secrets) *core.Error {
	switch pgErr.Code {
	case "28P01", "28000": // invalid_password / invalid_authorization_specification
		return core.NewError(core.ErrAuth, op, "数据库认证失败，请检查用户名与密码", core.ScrubError(pgErr, secrets))
	case "42501": // insufficient_privilege
		return core.NewError(core.ErrPermission, op, "权限不足，操作被服务器拒绝", core.ScrubError(pgErr, secrets))
	case "25006": // read_only_sql_transaction
		return core.NewError(core.ErrPermission, op, "只读会话拒绝写入，操作被服务器回滚", core.ScrubError(pgErr, secrets))
	case "3D000", "58P01": // invalid_catalog_name / undefined_file
		return core.NewError(core.ErrNotFound, op, "数据库不存在", core.ScrubError(pgErr, secrets))
	case "42P01": // undefined_table
		msg := "对象不存在或预览文本已失效"
		if detail := strings.TrimSpace(pgErr.Message); detail != "" {
			msg = "对象不存在：" + core.Scrub(detail, secrets)
		}
		return core.NewError(core.ErrNotFound, op, msg, core.ScrubError(pgErr, secrets))
	case "42703": // undefined_column
		msg := "预览列已失效，请刷新对象目录"
		if detail := strings.TrimSpace(pgErr.Message); detail != "" {
			msg = "列不存在：" + core.Scrub(detail, secrets)
		}
		return core.NewError(core.ErrInvalid, op, msg, core.ScrubError(pgErr, secrets))
	case "42601": // syntax_error
		return core.NewError(core.ErrInvalid, op, core.Scrub(pgErr.Severity+" "+pgErr.Message, secrets), core.ScrubError(pgErr, secrets))
	case "57014": // query_canceled
		if strings.Contains(strings.ToLower(pgErr.Message), "statement timeout") {
			return core.NewError(core.ErrTimeout, op, "语句执行超时", core.ScrubError(pgErr, secrets))
		}
		return core.NewError(core.ErrCanceled, op, "语句已取消", core.ScrubError(pgErr, secrets))
	case "57003": // statement_too_complex / timeout 也不在此列；57014 覆盖 statement timeout
		return core.NewError(core.ErrTimeout, op, "语句执行超时", core.ScrubError(pgErr, secrets))
	case "42501C", "38001":
		return core.NewError(core.ErrPermission, op, "只读会话拒绝写入", core.ScrubError(pgErr, secrets))
	}
	if pgErr.Severity == "FATAL" && strings.Contains(pgErr.Message, "does not exist") {
		return core.NewError(core.ErrNotFound, op, "目标数据库或对象不存在", core.ScrubError(pgErr, secrets))
	}
	// SQL 语句错误（语法、对象不存在等）保留服务器描述，供消息区展示。
	return core.NewError(core.ErrInternal, op,
		core.Scrub(pgErr.Severity+" "+pgErr.Message, secrets), core.ScrubError(pgErr, secrets))
}

func classifyConnectMessage(msg, op string, secrets core.Secrets, orig error) *core.Error {
	switch {
	case isTLSFailure(msg):
		return core.NewError(core.ErrTLS, op, "TLS/证书校验失败，请检查服务器证书配置", core.ScrubError(orig, secrets))
	case isAuthFailure(msg):
		return core.NewError(core.ErrAuth, op, "数据库认证失败，请检查用户名与密码", core.ScrubError(orig, secrets))
	case strings.Contains(msg, "database") && strings.Contains(msg, "does not exist"):
		return core.NewError(core.ErrNotFound, op, "数据库不存在", core.ScrubError(orig, secrets))
	case isAddressFailure(msg):
		return core.NewError(core.ErrAddress, op, "无法连接到服务器，请检查地址、端口与网络", core.ScrubError(orig, secrets))
	}
	return core.NewError(core.ErrInternal, op, core.Scrub(msg, secrets), core.ScrubError(orig, secrets))
}

func isTLSFailure(msg string) bool {
	for _, key := range []string{"certificate", "x509", "SSL error", "TLS", "sslmode", "server refused"} {
		if strings.Contains(strings.ToLower(msg), strings.ToLower(key)) {
			return true
		}
	}
	return false
}

func isAuthFailure(msg string) bool {
	for _, key := range []string{"password authentication failed", "no pg_hba.conf entry", "authentication"} {
		if strings.Contains(strings.ToLower(msg), strings.ToLower(key)) {
			return true
		}
	}
	return false
}

func isAddressFailure(msg string) bool {
	for _, key := range []string{
		"connection refused", "connection timed out", "no such host",
		"unknown host", "network is unreachable", "host unreachable",
		"i/o timeout", "connection reset", "connect: ", "connectex", "failed to connect", "refused",
	} {
		if strings.Contains(strings.ToLower(msg), strings.ToLower(key)) {
			return true
		}
	}
	return false
}
