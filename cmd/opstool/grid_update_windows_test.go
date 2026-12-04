package main

import (
	"database/sql"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

func TestGridUpdateBuildsBoundUpdates(t *testing.T) {
	object := browse.ObjectRef{Schema: "dbo", Relation: "records", Kind: browse.ObjectTable, OID: 42}
	meta := []browse.ColumnDetail{
		{ColumnInfo: core.ColumnInfo{Name: "id", TypeName: "int"}, PrimaryKey: true, Object: object},
		{ColumnInfo: core.ColumnInfo{Name: "Name", TypeName: "nvarchar", Nullable: true}, Object: object},
		{ColumnInfo: core.ColumnInfo{Name: "name", TypeName: "nvarchar", Nullable: true}, Object: object},
	}
	edit := gridEditState{
		selectSQL: sqltext.EditSelect{Editable: []string{"Name"}},
		target:    core.Target{Driver: core.DriverMSSQL},
		result: liveSnapshot(&core.ResultSnapshot{
			Columns: []core.Column{{Name: "id"}, {Name: "Name"}, {Name: "name"}},
			Rows:    []core.Row{{{Value: int64(7), Text: "7"}, {Value: "original", Text: "original"}, {Value: "y", Text: "y"}}},
		}),
		changes: map[gridEditCell]gridEditValue{{0, 1}: {text: "汉字'; !"}},
	}
	if err := edit.bindColumns(meta); err != nil || !edit.allowed[1] || edit.allowed[0] || edit.allowed[2] {
		t.Fatalf("allowed=%v err=%v", edit.allowed, err)
	}
	updates, err := edit.statements()
	if err != nil || len(updates) != 1 {
		t.Fatalf("updates=%v err=%v", updates, err)
	}
	stmt := updates[0]
	if strings.Contains(stmt.SQL, "汉字") || !strings.Contains(stmt.SQL, "[id] = @p2") ||
		!strings.Contains(stmt.SQL, "DATALENGTH") || !strings.Contains(stmt.SQL, "OBJECT_ID") ||
		stmt.Args[0].(sql.NamedArg).Value != "汉字'; !" {
		t.Fatalf("expected parameterized update with original value guard: %+v", stmt)
	}
	edit.selectSQL.Editable = []string{"NAME"}
	if err := edit.bindColumns(meta); err == nil {
		t.Fatal("ambiguous field allowed")
	}
	edit.selectSQL.Editable = []string{"id"}
	if err := edit.bindColumns(meta); err == nil {
		t.Fatal("primary key is editable")
	}
	if val, ok := gridOldValue(core.Cell{Value: float64(1e8), Text: "1e+08"}); !ok || val.text != "100000000" {
		t.Fatal("exact Oracle integer could not be used as a key")
	}
	if _, ok := gridOldValue(core.Cell{Value: float64(1 << 53)}); ok {
		t.Fatal("rounded Oracle integer was accepted")
	}
}
