package postgres

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"opstool/internal/core"
	"opstool/internal/core/result"
)

func TestNight30C19UnknownOIDDoesNotGuessType(t *testing.T) {
	fields := night30Fields(pgconn.FieldDescription{Name: "mystery", DataTypeOID: 999999999})
	src := &fakeRows{fields: fields, values: [][]any{{time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)}}}
	snap, err := buildSnapshot(src, 10, target(), "SELECT mystery", core.PermissionReadOnly, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Columns[0].TypeName != "" || snap.Rows[0][0].Text != "2024-01-02 03:04:05" {
		t.Fatalf("unknown OID mapping = %+v", snap)
	}
	other := core.Cell{Value: "!", Text: "!"}
	if result.CompareCells(snap.Rows[0][0], other, snap.Columns[0].TypeName) <= 0 {
		t.Fatal("unknown OID was guessed as a time or number")
	}
}
