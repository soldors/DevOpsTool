package postgres

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
)

func night30Fields(fields ...pgconn.FieldDescription) []pgconn.FieldDescription { return fields }

func TestNight30C1SnapshotShapes(t *testing.T) {
	t.Run("short row is padded with null", func(t *testing.T) {
		src := &fakeRows{
			fields: night30Fields(fd("a"), intFD("b"), fd("c")),
			values: [][]any{{"x", int32(2)}},
		}
		snap, err := buildSnapshot(src, 10, target(), "SELECT a,b,c", core.PermissionReadOnly, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Rows) != 1 || len(snap.Rows[0]) != 3 {
			t.Fatalf("snapshot shape = %d rows x %d cells", len(snap.Rows), len(snap.Rows[0]))
		}
		if snap.Rows[0][0].Text != "x" || snap.Rows[0][1].Text != "2" || snap.Rows[0][2].Value != nil {
			t.Fatalf("short row mapping = %+v", snap.Rows[0])
		}
	})

	t.Run("empty row preserves columns", func(t *testing.T) {
		src := &fakeRows{fields: night30Fields(fd("a"), fd("b")), values: [][]any{{}}}
		snap, err := buildSnapshot(src, 10, target(), "SELECT a,b", core.PermissionReadOnly, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if len(snap.Columns) != 2 || len(snap.Rows[0]) != 2 || snap.Rows[0][0].Value != nil || snap.Rows[0][1].Value != nil {
			t.Fatalf("empty row shape = %+v", snap)
		}
	})

	t.Run("extra values reject incomplete snapshot", func(t *testing.T) {
		src := &fakeRows{fields: night30Fields(fd("a")), values: [][]any{{"x", "unexpected"}}}
		snap, err := buildSnapshot(src, 10, target(), "SELECT a", core.PermissionReadOnly, time.Now())
		if err == nil || snap != nil || !core.IsKind(err, core.ErrInternal) {
			t.Fatalf("inconsistent row = snapshot %+v, error %v", snap, err)
		}
	})

	t.Run("value failure returns no partial snapshot", func(t *testing.T) {
		src := &fakeRows{
			fields: night30Fields(fd("a")), values: [][]any{{"partial"}, {"unread"}},
			nextErr: errors.New("synthetic decode failure"),
		}
		snap, err := buildSnapshot(src, 10, target(), "SELECT a", core.PermissionReadOnly, time.Now())
		if err == nil || snap != nil || !core.IsKind(err, core.ErrInternal) {
			t.Fatalf("decode failure = snapshot %+v, error %v", snap, err)
		}
	})

	t.Run("stream failure returns no partial snapshot", func(t *testing.T) {
		src := &fakeRows{
			fields: night30Fields(fd("a")), values: [][]any{{"partial"}},
			finalErr: errors.New("synthetic stream failure"),
		}
		snap, err := buildSnapshot(src, 10, target(), "SELECT a", core.PermissionReadOnly, time.Now())
		if err == nil || snap != nil || !core.IsKind(err, core.ErrInternal) {
			t.Fatalf("stream failure = snapshot %+v, error %v", snap, err)
		}
	})
}
