package mssql

import "testing"

func TestFormatMSSQLParamType(t *testing.T) {
	cases := []struct {
		name      string
		typ       string
		maxLen    int64
		precision int
		scale     int
		want      string
	}{
		{"nvarchar 100 bytes -> 50", "nvarchar", 100, 0, 0, "nvarchar(50)"},
		{"nchar 20 -> 10", "nchar", 20, 0, 0, "nchar(10)"},
		{"nvarchar -1 -> MAX", "nvarchar", -1, 0, 0, "Nvarchar(MAX)"},
		{"varchar -1 -> MAX", "varchar", -1, 0, 0, "varchar(MAX)"},
		{"varchar 80", "varchar", 80, 0, 0, "varchar(80)"},
		{"decimal 18,4", "decimal", 0, 18, 4, "decimal(18,4)"},
		{"int passthrough", "int", 0, 0, 0, "int"},
		{"datetime2(7)", "datetime2", 0, 0, 7, "datetime2(7)"},
	}
	for _, tc := range cases {
		got := formatMSSQLParamType(tc.typ, tc.maxLen, tc.precision, tc.scale)
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, got, tc.want)
		}
	}
}
