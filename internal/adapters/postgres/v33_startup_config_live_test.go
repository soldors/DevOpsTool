//go:build live && windows

package postgres

import (
	"context"
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestV33C3551StartupConfig(t *testing.T) {
	pg := newV33PG(t, 16)
	t.Run("C3551", func(t *testing.T) {
		target, secrets := pg.target()
		info, err := New().Ping(context.Background(), target, secrets)
		if err != nil || info.Database != v33Database || info.Permission != core.PermissionReadOnly {
			t.Fatalf("normal asset info=%+v err=%v", info, err)
		}
	})
	t.Run("C3552", func(t *testing.T) {
		target, secrets := pg.target()
		target.Database = "missing_v33_database"
		_, err := New().Ping(context.Background(), target, secrets)
		if !core.IsKind(err, core.ErrNotFound) {
			t.Fatalf("wrong database error = %v", err)
		}
		v33AssertSafeError(t, err, secrets)
	})
	t.Run("C3553", func(t *testing.T) {
		target, secrets := pg.target()
		if err := pg.conn.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		pg.conn = nil
		if err := pg.stop(); err != nil {
			t.Fatal(err)
		}
		_, err := New().Ping(context.Background(), target, secrets)
		if !core.IsKind(err, core.ErrAddress) {
			t.Fatalf("disconnected database error = %v", err)
		}
		v33AssertSafeError(t, err, secrets)
		if err := pg.start(); err != nil {
			t.Fatal(err)
		}
		pg.reconnect(t)
		if _, err := New().Ping(context.Background(), target, secrets); err != nil {
			t.Fatalf("recovered database ping: %v", err)
		}
	})
	t.Run("C3554", func(t *testing.T) {
		target, _ := pg.target()
		secrets := core.Secrets{"username": "missing_v33_role", "password": "do-not-log-this-password"}
		_, err := New().Ping(context.Background(), target, secrets)
		if !core.IsKind(err, core.ErrAuth) {
			t.Fatalf("role mismatch error = %v", err)
		}
		v33AssertSafeError(t, err, secrets)
	})
	t.Run("C3555", func(t *testing.T) {
		target, secrets := pg.target()
		target.Port = 0
		_, err := New().Ping(context.Background(), target, secrets)
		if !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("bad connection parameter error = %v", err)
		}
		v33AssertSafeError(t, err, secrets)
	})
}

func v33AssertSafeError(t *testing.T, err error, secrets core.Secrets) {
	t.Helper()
	if err == nil {
		t.Fatal("expected safe error")
	}
	text := err.Error()
	for _, value := range secrets {
		if value != "" && strings.Contains(text, value) {
			t.Fatalf("error leaked secret: %s", text)
		}
	}
}
