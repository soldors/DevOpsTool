package sqltext

import (
	"reflect"
	"testing"
)

func TestParseEditSelect(t *testing.T) {
	input := "SELECT TOP (20) [id], [patient name] FROM [dbo].[visit.log] WHERE [id] >= 10 ORDER BY [id] FOR UPDATE /* note */ OF [patient name];"
	got, active, err := ParseEditSelect(input, FormatSQLServer)
	if err != nil || !active || got.Schema != "dbo" || got.Table != "visit.log" || !reflect.DeepEqual(got.Columns, []string{"id", "patient name"}) || !reflect.DeepEqual(got.Editable, []string{"patient name"}) {
		t.Fatalf("%+v active=%t err=%v", got, active, err)
	}
	if got.Query != "SELECT TOP (20) [id], [patient name] FROM [dbo].[visit.log] WHERE [id] >= 10 ORDER BY [id]" {
		t.Fatal(got.Query)
	}
	got, active, err = ParseEditSelect(`SELECT id, "Notes" FROM app.visit WHERE id=1 FOR UPDATE OF "Notes"`, FormatOracle)
	if err != nil || !active || got.Schema != "APP" || got.Table != "VISIT" || got.Columns[0] != "ID" || got.Editable[0] != "Notes" {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, text := range []string{
		"SELECT id, upper(name) FROM dbo.t FOR UPDATE",
		"SELECT id, name FROM dbo.t JOIN dbo.t2 ON t.id=t2.id FOR UPDATE",
		"SELECT id, name FROM dbo.t WHERE EXISTS (SELECT id FROM dbo.other) FOR UPDATE",
		"SELECT id FROM dbo.t FOR UPDATE NOWAIT",
		"SELECT id FROM dbo.t FOR UPDATE; UPDATE dbo.t SET id=1",
		"SELECT id INTO dbo.temp FROM dbo.t FOR UPDATE",
		"SELECT id FROM t FOR UPDATE",
	} {
		if _, edit, err := ParseEditSelect(text, FormatSQLServer); !edit || err == nil {
			t.Fatalf("accepted %q", text)
		}
	}
	if _, edit, err := ParseEditSelect("select id from dbo.t where name='for update' -- FOR UPDATE", FormatSQLServer); edit || err != nil {
		t.Fatal("a string or comment started a draft")
	}
}
