package main

import "testing"

func TestParseSearchQualifiedIdentity(t *testing.T) {
	cases := []struct {
		hit              searchHit
		schema, table, c string
	}{
		{searchHit{Kind: "TABLE", Qualified: "sales.orders", Name: "orders"}, "sales", "orders", ""},
		{searchHit{Kind: "COLUMN", Qualified: "sales.orders.id", Name: "id"}, "sales", "orders", "id"},
		{searchHit{Kind: "COLUMN", Qualified: "orders.id", Name: "id"}, "", "orders", "id"},
		{searchHit{Kind: "CODE", Qualified: "dbo.p_run", Name: "p_run"}, "dbo", "p_run", ""},
	}
	for _, tc := range cases {
		schema, table, column := parseSearchQualified(tc.hit)
		if schema != tc.schema || table != tc.table || column != tc.c {
			t.Fatalf("%+v => %q %q %q", tc.hit, schema, table, column)
		}
	}
}
