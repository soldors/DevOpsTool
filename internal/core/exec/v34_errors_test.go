package exec

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestC3656DiagnosticErrorSummaries(t *testing.T) {
	cases := []struct {
		round string
		kind  core.ErrorKind
		want  string
	}{
		{"C3656_domain", core.ErrAddress, "无法连接数据库，请检查地址与网络"},
		{"C3657_tls", core.ErrTLS, "TLS 或证书校验失败"},
		{"C3658_auth", core.ErrAuth, "数据库认证失败"},
		{"C3659_permission", core.ErrPermission, "数据库拒绝本次操作，请检查账号权限"},
		{"C3660_sql", core.ErrInvalid, "执行请求或 SQL 无效"},
	}
	for _, tc := range cases {
		t.Run(tc.round, func(t *testing.T) {
			events, service, runner := lifecycleFixture(t)
			defer service.Close()
			runner.err = core.NewError(tc.kind, "driver", "server detail synthetic-secret", nil)
			id, got := diagnosticEvents(t, service, events, request("SELEC 1"))
			terminal := got[len(got)-1]
			diag, ok := terminal.Payload.(*Diagnostic)
			if !ok || diag.Stage != StageCompleted || diag.RunID != id || diag.ErrorKind != tc.kind || diag.Message != tc.want {
				t.Fatalf("terminal=%+v diag=%+v", terminal, diag)
			}
			if strings.Contains(diag.Message, "synthetic-secret") || strings.Contains(diag.Message, "server detail") {
				t.Fatalf("diagnostic leaked driver detail: %+v", diag)
			}
			if terminal.Err == nil || terminal.Err.Kind != tc.kind {
				t.Fatalf("terminal error=%+v", terminal.Err)
			}
		})
	}
}

func TestDiagnosticDistinguishesApplicationReadOnlyProtection(t *testing.T) {
	err := core.NewError(core.ErrPermission, "mssql.run", "synthetic statement text", core.ErrReadOnlyProtection)
	diag := (&Service{}).diagnostic(&activeRun{}, StageCompleted, 0, false, err)
	if diag.ErrorKind != core.ErrPermission || diag.Message != "应用只读保护已拦截本次操作" {
		t.Fatalf("unexpected application read-only diagnostic: %+v", diag)
	}
}

type sqlServerLocationError struct{}

func (sqlServerLocationError) Error() string         { return "synthetic server detail" }
func (sqlServerLocationError) SQLErrorNumber() int32 { return 208 }
func (sqlServerLocationError) SQLErrorLineNo() int32 { return 7 }

func TestDiagnosticRetainsSQLServerLocationWithoutDriverText(t *testing.T) {
	err := core.NewError(core.ErrInvalid, "mssql.run", "synthetic server detail", sqlServerLocationError{})
	diag := (&Service{}).diagnostic(&activeRun{}, StageCompleted, 0, false, err)
	want := "执行请求或 SQL 无效（SQL Server 错误 208，第 7 行）"
	if diag.Message != want {
		t.Fatalf("diagnostic message = %q, want %q", diag.Message, want)
	}
}
