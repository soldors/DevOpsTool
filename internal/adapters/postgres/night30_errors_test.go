package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

func TestNight30C31ErrorClassificationAndScrub(t *testing.T) {
	cases := []struct {
		name string
		err  error
		kind core.ErrorKind
	}{
		{"canceled", context.Canceled, core.ErrCanceled},
		{"deadline", context.DeadlineExceeded, core.ErrTimeout},
		{"auth", &pgconn.PgError{Code: "28P01", Message: "password authentication failed for synthetic_user"}, core.ErrAuth},
		{"permission", &pgconn.PgError{Code: "42501", Message: "permission denied for table synthetic"}, core.ErrPermission},
		{"read_only", &pgconn.PgError{Code: "25006", Message: "cannot execute INSERT in a read-only transaction"}, core.ErrPermission},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classify(tc.err, "postgres.test", nil)
			if !core.IsKind(got, tc.kind) {
				t.Fatalf("classification = %v, want %s", got, tc.kind)
			}
		})
	}
	secrets := core.Secrets{"username": "synthetic_user", "password": "synthetic-password"}
	got := classify(errors.New("synthetic-password rejected synthetic_user"), "postgres.test", secrets)
	if got == nil || strings.Contains(got.Error(), "synthetic-password") || strings.Contains(got.Error(), "synthetic_user") {
		t.Fatalf("credentials leaked: %v", got)
	}
}
