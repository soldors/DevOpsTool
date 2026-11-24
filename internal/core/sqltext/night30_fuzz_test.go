package sqltext

import (
	"testing"
	"unicode/utf8"
)

func FuzzNight30C55SQL(f *testing.F) {
	for _, seed := range []string{
		`SELECT 1 AS foo$$bar$; SELECT $😀$甲;乙$😀$;`,
		`SELECT $é$甲;乙$é$; SELECT '＄tag＄;';`,
		`SELECT 'unterminated; SELECT 2;`,
		`WITH src AS (SELECT 'a;b') SELECT * FROM src; /* 外 /* 内; */ */`,
		"SELECT '中；文';\r\nSELECT 1； SELECT 2;",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, script string) {
		if len(script) > 1024 || !utf8.ValidString(script) {
			t.Skip()
		}
		stmts := SplitAll(script)
		c7AssertScriptRanges(t, script, stmts)
		c7AssertEveryCursor(t, script, stmts)
	})
}
