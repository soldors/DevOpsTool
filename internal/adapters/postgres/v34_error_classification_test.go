package postgres

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

func TestC3656DriverErrorClassification(t *testing.T) {
	secrets := core.Secrets{"username": "reader", "password": "synthetic-secret"}
	cases := []struct {
		round string
		err   error
		kind  core.ErrorKind
	}{
		{"C3656_domain", errors.New("dial tcp 127.0.0.1:1: connectex: No connection could be made"), core.ErrAddress},
		{"C3657_tls", errors.New("x509: certificate signed by unknown authority"), core.ErrTLS},
		{"C3658_auth", &pgconn.PgError{Code: "28P01", Severity: "FATAL", Message: "password authentication failed for synthetic-secret"}, core.ErrAuth},
		{"C3659_permission", &pgconn.PgError{Code: "42501", Severity: "ERROR", Message: "permission denied for table"}, core.ErrPermission},
		{"C3660_sql", &pgconn.PgError{Code: "42601", Severity: "ERROR", Message: "syntax error at or near SELEC"}, core.ErrInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.round, func(t *testing.T) {
			got := classify(tc.err, "postgres.run", secrets)
			if got.Kind != tc.kind {
				t.Fatalf("kind=%s want=%s error=%v", got.Kind, tc.kind, got)
			}
			if containsSecret(got.Message, secrets) || containsSecret(got.Error(), secrets) {
				t.Fatalf("classified error leaked secret: %v", got)
			}
		})
	}
}

func containsSecret(text string, secrets core.Secrets) bool {
	for _, value := range secrets {
		if value != "" && strings.Contains(text, value) {
			return true
		}
	}
	return false
}
