package sqltext

import (
	"strings"
)

// SplitSQLStatements splits a script using dialect-specific lexical rules.
// Oracle ordinary SQL loses its trailing semicolon; PL/SQL blocks keep inner
// semicolons and terminate at a standalone "/" line or EOF. MySQL understands
// backtick identifiers, '#' comments and backslash-escaped string literals.
func SplitSQLStatements(script, dialect string) []Statement {
	d := strings.ToLower(strings.TrimSpace(dialect))
	switch d {
	case "mssql", "sqlserver", "tsql":
		return SplitAllDialect(script, DialectTSQL)
	case "oracle", "ora":
		return splitOracleStatements(script)
	case "mysql", "mariadb":
		return splitMySQLStatements(script)
	}
	return SplitAll(script)
}

func splitMySQLStatements(script string) []Statement {
	var out []Statement
	start := -1
	inSingle, inDouble, inBacktick, inLine, inBlock := false, false, false, false, false
	for i := 0; i < len(script); i++ {
		c := script[i]
		if inLine {
			if c == '\n' {
				inLine = false
			}
			continue
		}
		if inBlock {
			if c == '*' && i+1 < len(script) && script[i+1] == '/' {
				inBlock = false
				i++
			}
			continue
		}
		if inSingle || inDouble || inBacktick {
			if c == '\\' && !inBacktick && i+1 < len(script) {
				i++
				continue
			}
			switch {
			case inSingle && c == '\'':
				if i+1 < len(script) && script[i+1] == '\'' {
					i++
					continue
				}
				inSingle = false
			case inDouble && c == '"':
				if i+1 < len(script) && script[i+1] == '"' {
					i++
					continue
				}
				inDouble = false
			case inBacktick && c == '`':
				if i+1 < len(script) && script[i+1] == '`' {
					i++
					continue
				}
				inBacktick = false
			}
			continue
		}
		switch {
		case c == '#' || c == '-' && i+1 < len(script) && script[i+1] == '-':
			inLine = true
		case c == '/' && i+1 < len(script) && script[i+1] == '*':
			inBlock = true
			i++
		case c == '\'':
			inSingle = true
			if start < 0 {
				start = i
			}
		case c == '"':
			inDouble = true
			if start < 0 {
				start = i
			}
		case c == '`':
			inBacktick = true
			if start < 0 {
				start = i
			}
		case c == ';':
			if start < 0 {
				start = i + 1
				continue
			}
			text := strings.TrimSpace(script[start:i])
			if text != "" {
				out = append(out, Statement{Start: start, End: i, Text: text})
			}
			start = i + 1
		default:
			if start < 0 && !isSQLSpace(c) {
				start = i
			}
		}
	}
	if start >= 0 {
		if text := strings.TrimSpace(script[start:]); text != "" {
			out = append(out, Statement{Start: start, End: len(script), Text: text})
		}
	}
	return out
}

func splitOracleStatements(script string) []Statement {
	var out []Statement
	start := 0
	i := 0
	inSingle, inDouble, inLine, inBlock := false, false, false, false
	for i < len(script) {
		c := script[i]
		if inLine {
			if c == '\n' {
				inLine = false
			}
			i++
			continue
		}
		if inBlock {
			if c == '*' && i+1 < len(script) && script[i+1] == '/' {
				inBlock = false
				i += 2
				continue
			}
			i++
			continue
		}
		if inSingle || inDouble {
			if inSingle && c == '\'' {
				if i+1 < len(script) && script[i+1] == '\'' {
					i += 2
					continue
				}
				inSingle = false
			} else if inDouble && c == '"' {
				if i+1 < len(script) && script[i+1] == '"' {
					i += 2
					continue
				}
				inDouble = false
			}
			i++
			continue
		}
		switch {
		case c == '-' && i+1 < len(script) && script[i+1] == '-':
			inLine = true
			i += 2
		case c == '/' && i+1 < len(script) && script[i+1] == '*':
			inBlock = true
			i += 2
		case c == '\'':
			inSingle = true
			i++
		case c == '"':
			inDouble = true
			i++
		case c == ';' || c == '/':
			text := strings.TrimSpace(script[start:i])
			if text == "" {
				start = i + 1
				i++
				continue
			}
			block := oraclePLSQLBlock(text)
			// PL/SQL keeps semicolons; ordinary SQL is cut at top-level ';'.
			if c == ';' && !block {
				out = append(out, Statement{Start: start, End: i, Text: trimOracleSemicolon(text)})
				start = i + 1
				i++
				continue
			}
			if c == '/' && block {
				if !standaloneSlashLine(script, i) {
					i++
					continue
				}
				out = append(out, Statement{Start: start, End: i, Text: strings.TrimSpace(text)})
				start = i + 1
				i++
				continue
			}
			i++
		default:
			i++
		}
	}
	if text := strings.TrimSpace(script[start:]); text != "" {
		if oraclePLSQLBlock(text) {
			out = append(out, Statement{Start: start, End: len(script), Text: text})
		} else {
			out = append(out, Statement{Start: start, End: len(script), Text: trimOracleSemicolon(text)})
		}
	}
	return out
}

func trimOracleSemicolon(text string) string {
	text = strings.TrimSpace(text)
	for strings.HasSuffix(text, ";") {
		text = strings.TrimSpace(strings.TrimSuffix(text, ";"))
	}
	return text
}

func oraclePLSQLBlock(text string) bool {
	upper := strings.ToUpper(strings.TrimSpace(text))
	for _, prefix := range []string{"BEGIN", "DECLARE"} {
		if upper == prefix || strings.HasPrefix(upper, prefix+" ") || strings.HasPrefix(upper, prefix+"\n") || strings.HasPrefix(upper, prefix+"\t") {
			return true
		}
	}
	for _, prefix := range []string{
		"CREATE PROCEDURE", "CREATE OR REPLACE PROCEDURE", "CREATE FUNCTION", "CREATE OR REPLACE FUNCTION",
		"CREATE TRIGGER", "CREATE OR REPLACE TRIGGER", "CREATE PACKAGE", "CREATE OR REPLACE PACKAGE",
		"CREATE PACKAGE BODY", "CREATE OR REPLACE PACKAGE BODY",
	} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	return false
}

func isSQLSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == '\v'
}

func standaloneSlashLine(script string, pos int) bool {
	lineStart := strings.LastIndexByte(script[:pos], '\n') + 1
	if strings.TrimSpace(script[lineStart:pos]) != "" {
		return false
	}
	lineEnd := len(script)
	if end := strings.IndexByte(script[pos:], '\n'); end >= 0 {
		lineEnd = pos + end
	}
	return strings.TrimSpace(script[pos+1:lineEnd]) == ""
}
