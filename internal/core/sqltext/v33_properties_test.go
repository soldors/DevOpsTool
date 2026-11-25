package sqltext

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

func v33AssertScriptProperties(t *testing.T, script string) {
	t.Helper()
	statements := SplitAll(script)
	c7AssertScriptRanges(t, script, statements)
	c7AssertEveryCursor(t, script, statements)
}

func TestV33C3436CounterexamplesAndProperties(t *testing.T) {
	t.Run("C3436", func(t *testing.T) {
		script := "SELECT 1; SELECT 2;"
		halfMaxInt := int(^uint(0)>>1) / 2
		statement, ok := Locate(script, halfMaxInt, halfMaxInt*2)
		v33AssertStatement(t, script, statement, ok, "SELECT 2")
		statement, ok = Locate(script, -halfMaxInt, halfMaxInt)
		v33AssertStatement(t, script, statement, ok, "SELECT 1")
		v33AssertScriptProperties(t, script)
	})
	t.Run("C3437", func(t *testing.T) {
		script := "SELECT '中😀'; SELECT 2;"
		emoji := strings.Index(script, "😀")
		statement, ok := Locate(script, emoji+1, emoji+2)
		if !ok || !utf8.ValidString(statement.Text) {
			t.Fatalf("invalid byte offsets produced %+v, %v", statement, ok)
		}
		v33AssertUTF8Range(t, script, statement)
		v33AssertScriptProperties(t, script)
	})
	t.Run("C3438", func(t *testing.T) {
		seed := "SELECT '中😀'; SELECT $标签$甲;乙$标签$; /* 外 /* 内; */ */ SELECT 3;"
		rng := rand.New(rand.NewSource(20261126))
		tokens := []string{"中", "😀", ";", "'", "/*", "*/", "$标签$", " ", "\n"}
		for iteration := 0; iteration < 200; iteration++ {
			mutated := []byte(seed)
			position := rng.Intn(len(mutated) + 1)
			switch iteration % 3 {
			case 0:
				mutated = append(mutated, 0)
				copy(mutated[position+1:], mutated[position:])
				mutated[position] = tokens[rng.Intn(len(tokens))][0]
			case 1:
				if position < len(mutated) {
					mutated = append(mutated[:position], mutated[position+1:]...)
				}
			case 2:
				if position < len(mutated) {
					mutated[position] = tokens[rng.Intn(len(tokens))][0]
				}
			}
			script := string(mutated)
			if !utf8.ValidString(script) {
				continue
			}
			v33AssertScriptProperties(t, script)
		}
	})
	t.Run("C3439", func(t *testing.T) {
		tokens := []string{"SELECT", " ", "\n", "1", ";", "'", "''", "\"", "列", "😀", "$标签$", "$$", "$1", "--", "/*", "*/", "E", "(", ")", ","}
		rng := rand.New(rand.NewSource(20261127))
		for iteration := 0; iteration < 200; iteration++ {
			var script strings.Builder
			for count := rng.Intn(20) + 1; count > 0; count-- {
				script.WriteString(tokens[rng.Intn(len(tokens))])
			}
			v33AssertScriptProperties(t, script.String())
		}
	})
	t.Run("C3440", func(t *testing.T) {
		original := "SELECT '中😀'; SELECT 22;"
		shortened := "SELECT '中';"
		statement, ok := Locate(shortened, len(original), len(original)+50)
		v33AssertStatement(t, shortened, statement, ok, "SELECT '中'")
		if statement.Start != 0 || statement.End != strings.Index(shortened, ";") {
			t.Fatalf("shortened script range = %+v", statement)
		}
		v33AssertScriptProperties(t, shortened)
	})
}
