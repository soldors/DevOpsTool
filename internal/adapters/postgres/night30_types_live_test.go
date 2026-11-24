//go:build live

package postgres

import (
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/result"
)

func TestNight30TypesLive(t *testing.T) {
	t.Run("C18", func(t *testing.T) { testNight30C18TimePass(t, newNight30Live(t)) })
	t.Run("C19", func(t *testing.T) { testNight30C19TypePolicy(t, newNight30Live(t)) })
}

func testNight30C18TimePass(t *testing.T, live *night30Live) {
	adapter := New()
	adapter.ReadOnlySession = true
	snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, `SELECT
		'2024-01-01T23:30:00-02:00'::timestamptz AS aware,
		'2024-01-01 23:59:59.123456'::timestamp AS naive,
		'2024-01-01 00:00:00.000000'::timestamp AS padded,
		'2024-01-02'::date AS day`, 10)
	if err != nil {
		t.Fatal(err)
	}
	wantTypes := []string{"timestamptz", "timestamp", "timestamp", "date"}
	gotTypes := make([]string, len(snap.Columns))
	for i, col := range snap.Columns {
		gotTypes[i] = col.TypeName
	}
	wantText := []string{"2024-01-02T01:30:00Z", "2024-01-01 23:59:59.123456", "2024-01-01 00:00:00", "2024-01-02 00:00:00"}
	gotText := make([]string, len(wantText))
	for i := range wantText {
		gotText[i] = snap.Rows[0][i].Text
	}
	if !reflect.DeepEqual(gotTypes, wantTypes) || !reflect.DeepEqual(gotText, wantText) {
		t.Fatalf("time mapping = types %v text %q", gotTypes, gotText)
	}
	if result.CompareCells(snap.Rows[0][0], core.Cell{Value: "2024-01-02T01:30:00Z", Text: "2024-01-02T01:30:00Z"}, "timestamptz") != 0 {
		t.Fatal("aware time not comparable by instant")
	}
	if result.CompareCells(snap.Rows[0][3], core.Cell{Value: "2024-01-02", Text: "2024-01-02"}, "date") != 0 {
		t.Fatal("date not comparable by day")
	}
	t.Logf("types=%v text=%q", gotTypes, gotText)
}

func testNight30C19TypePolicy(t *testing.T, live *night30Live) {
	if _, err := live.conn.Exec(live.ctx, `CREATE TYPE mood AS ENUM ('happy','sad');
		CREATE TABLE custom_types(e mood, arr mood[], doc jsonb, n numeric);
		INSERT INTO custom_types VALUES ('happy', ARRAY['happy','sad']::mood[], '{"a":1}', 1.25)`); err != nil {
		t.Fatal(err)
	}
	adapter := New()
	snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, "SELECT e, arr, doc, n FROM custom_types", 10)
	if err != nil {
		t.Fatal(err)
	}
	gotTypes := make([]string, len(snap.Columns))
	for i, col := range snap.Columns {
		gotTypes[i] = col.TypeName
	}
	if snap.Rows[0][0].Text != "happy" || snap.Rows[0][2].Text != "map[a:1]" || snap.Rows[0][3].Text != "1.25" {
		t.Fatalf("custom row = %+v", snap.Rows[0])
	}
	for _, typeName := range gotTypes[:3] {
		if strings.HasPrefix(typeName, "int") || strings.HasPrefix(typeName, "numeric") || strings.HasPrefix(typeName, "timestamp") || typeName == "date" {
			t.Fatalf("custom type incorrectly classified as numeric/time: %q", typeName)
		}
	}
	t.Logf("custom_types=%q row=%q", gotTypes, snap.Rows[0])
}

func TestNight30C48HalfHourOffsets(t *testing.T) {
	values := []string{"2024-01-02T01:45:00+05:30", "2024-01-01T16:45:00-03:30", "2024-01-01T20:15:00Z"}
	for _, value := range values {
		cell := core.Cell{Value: value, Text: value}
		if !result.MatchCell(cell, "timestamptz", result.Filter{Op: result.OpEq, Value: "2024-01-01T20:15:00Z"}) {
			t.Fatalf("half-hour/cross-day equality failed: %s", value)
		}
	}
	if result.CompareCells(core.Cell{Value: values[0], Text: values[0]}, core.Cell{Value: values[1], Text: values[1]}, "timestamptz") != 0 {
		t.Fatal("half-hour offsets do not identify the same instant")
	}
}
