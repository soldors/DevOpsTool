package sqlident

import "testing"

func TestParameterAndDictionarySQL(t *testing.T) {
	for _, d := range []string{MSSQL, Postgres, MySQL, Oracle} {
		if sql := ParameterSQL(d, "dbo", "p"); sql == "" {
			t.Fatalf("%s parameter sql empty", d)
		}
		if sql := DictionarySQL(d, "dbo"); sql == "" {
			t.Fatalf("%s dictionary sql empty", d)
		}
	}
}
