package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

func TestImportDriverErrorDoesNotExposeServerValue(t *testing.T) {
	original := &pgconn.PgError{Code: "22P02", Severity: "ERROR", Message: `invalid input syntax for type integer: "SECRET-VALUE"`}
	err := classifyImportError(original, "postgres.import.exec", core.Secrets{})
	if err == nil || strings.Contains(err.Error(), "SECRET-VALUE") {
		t.Fatalf("err=%v", err)
	}
	var diagnosed *pgconn.PgError
	if !errors.As(err, &diagnosed) || diagnosed.Code != "22P02" {
		t.Fatalf("diagnostic chain lost: %v", err)
	}
}

func TestImportRowsRejectsContinueOnErrorBeforeConnect(t *testing.T) {
	_, err := New().ImportRows(context.Background(), core.Target{}, core.Secrets{}, `"public"."t"`, []string{"id"}, [][]string{{"1"}}, 1, true, true, nil)
	if err == nil || !core.IsKind(err, core.ErrInvalid) || !strings.Contains(err.Error(), "continueOnError") {
		t.Fatalf("err=%v", err)
	}
}
