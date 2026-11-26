package sqltext

import (
	"strings"
	"testing"
)

func v33AssertDiagnostic(t *testing.T, script string, kind, message string) Diagnostic {
	t.Helper()
	diagnostics := Diagnose(script)
	if len(diagnostics) != 1 {
		t.Fatalf("diagnostics = %+v, want one %s", diagnostics, kind)
	}
	diagnostic := diagnostics[0]
	if string(diagnostic.Kind) != kind || diagnostic.Message == "" || diagnostic.Start < 0 || diagnostic.End > len(script) || diagnostic.End <= diagnostic.Start {
		t.Fatalf("diagnostic = %+v, want kind %s and valid range", diagnostic, kind)
	}
	if message != "" && !strings.Contains(diagnostic.Message, message) {
		t.Fatalf("diagnostic message = %q, want substring %q", diagnostic.Message, message)
	}
	return diagnostic
}

func TestV33C3421Diagnostics(t *testing.T) {
	t.Run("C3421", func(t *testing.T) {
		script := "SELECT 1;\nSELECT '未闭合"
		diagnostic := v33AssertDiagnostic(t, script, "unclosed_string", "字符串")
		if diagnostic.Start != strings.LastIndex(script, "'") || diagnostic.End != len(script) {
			t.Fatalf("string diagnostic range = %+v", diagnostic)
		}
	})
	t.Run("C3422", func(t *testing.T) {
		script := "SELECT 1;\n/* outer /* inner */"
		diagnostic := v33AssertDiagnostic(t, script, "unclosed_block_comment", "块注释")
		if diagnostic.Start != strings.Index(script, "/*") || diagnostic.End != len(script) {
			t.Fatalf("comment diagnostic range = %+v", diagnostic)
		}
	})
	t.Run("C3423", func(t *testing.T) {
		script := "SELECT 1;\nSELECT $标签$正文"
		diagnostic := v33AssertDiagnostic(t, script, "unclosed_dollar_quote", "dollar")
		if diagnostic.Start != strings.Index(script, "$标签$") || diagnostic.End != len(script) {
			t.Fatalf("dollar diagnostic range = %+v", diagnostic)
		}
	})
	t.Run("C3424", func(t *testing.T) {
		script := "; SELECT 1;;"
		diagnostics := Diagnose(script)
		if len(diagnostics) != 2 {
			t.Fatalf("empty-statement diagnostics = %+v", diagnostics)
		}
		for i, diagnostic := range diagnostics {
			if string(diagnostic.Kind) != "empty_statement" || script[diagnostic.Start:diagnostic.End] != ";" {
				t.Fatalf("empty diagnostic %d = %+v", i, diagnostic)
			}
		}
		if diagnostics[0].Start != 0 || diagnostics[1].Start != strings.LastIndex(script, ";") {
			t.Fatalf("empty diagnostic ranges = %+v", diagnostics)
		}
		if statements := SplitAll(script); len(statements) != 1 || statements[0].Text != "SELECT 1" {
			t.Fatalf("diagnostics changed legacy splitting: %+v", statements)
		}
	})
	t.Run("C3425", func(t *testing.T) {
		script := "-- lead\n\\dt\nSELECT 1;"
		diagnostic := v33AssertDiagnostic(t, script, "unknown_directive", "指令")
		if script[diagnostic.Start:diagnostic.End] != `\dt` || diagnostic.Start != strings.Index(script, `\`) || diagnostic.End != strings.Index(script, "\nSELECT") {
			t.Fatalf("directive diagnostic range = %+v", diagnostic)
		}
		if statements := SplitAll(script); len(statements) != 1 || statements[0].Text != "\\dt\nSELECT 1" {
			t.Fatalf("diagnostics changed legacy splitting: %+v", statements)
		}
	})
}
