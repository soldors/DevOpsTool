package sqltext

import (
	"fmt"
	"strings"
)

// StripSQLNoiseDialect removes comments/string literals with dialect-specific
// quoting so write-risk classification cannot be tricked by literals.
func StripSQLNoiseDialect(script, dialect string) string {
	if strings.EqualFold(strings.TrimSpace(dialect), "mysql") || strings.EqualFold(strings.TrimSpace(dialect), "mariadb") {
		return stripMySQLNoise(script)
	}
	return StripSQLNoise(script)
}

func stripMySQLNoise(script string) string {
	var b strings.Builder
	for i := 0; i < len(script); i++ {
		switch {
		case script[i] == '#' || script[i] == '-' && i+1 < len(script) && script[i+1] == '-':
			for i < len(script) && script[i] != '\n' {
				i++
			}
			b.WriteByte('\n')
		case script[i] == '/' && i+1 < len(script) && script[i+1] == '*':
			if end := strings.Index(script[i+2:], "*/"); end >= 0 {
				i += end + 3
			} else {
				i = len(script)
			}
			b.WriteByte(' ')
		case script[i] == '\'' || script[i] == '"' || script[i] == '`':
			q := script[i]
			i++
			for i < len(script) {
				if script[i] == '\\' && i+1 < len(script) {
					i += 2
					continue
				}
				if script[i] == q {
					if i+1 < len(script) && script[i+1] == q {
						i += 2
						continue
					}
					break
				}
				i++
			}
			b.WriteString("''")
		default:
			b.WriteByte(script[i])
		}
	}
	return b.String()
}

// ClassifySQLWriteRisk reports whether a statement performs writes/high-risk
// operations and a human-readable reason.
func ClassifySQLWriteRisk(sqlText, dialect string) (bool, string) {
	d := strings.ToLower(strings.TrimSpace(dialect))
	code := strings.TrimSpace(StripSQLNoiseDialect(sqlText, d))
	upper := strings.ToUpper(code)
	if upper == "" {
		return false, "SQL 为空"
	}
	first := strings.Fields(upper)[0]
	switch first {
	case "SELECT", "SHOW", "EXPLAIN", "DESCRIBE", "DESC":
		if first == "SELECT" && containsKeyword(upper, "INTO") {
			return true, "SELECT INTO 会创建对象"
		}
		if first == "SELECT" && (containsKeyword(upper, "FOR UPDATE") || containsKeyword(upper, "LOCK IN SHARE MODE")) {
			return true, "SELECT 加锁会持有写锁"
		}
		return false, ""
	case "WITH":
		if containsAnyKeyword(upper, []string{"INSERT", "UPDATE", "DELETE", "MERGE"}) {
			return true, "WITH 中夹带写操作"
		}
		return false, ""
	}
	switch d {
	case "mysql", "mariadb":
		if containsAnyKeyword(upper, []string{"REPLACE", "LOAD", "LOCK", "RENAME", "CALL", "HANDLER", "TRUNCATE", "ALTER", "CREATE", "DROP", "GRANT", "REVOKE"}) {
			return true, "MySQL 写入/高危操作：" + first
		}
	case "oracle", "ora":
		if first == "BEGIN" || first == "DECLARE" || strings.HasPrefix(upper, "CREATE ") ||
			strings.HasPrefix(upper, "CREATE OR REPLACE ") || containsAnyKeyword(upper,
			[]string{"MERGE", "CALL", "TRUNCATE", "FLASHBACK", "PURGE", "ALTER SESSION", "ALTER SYSTEM"}) {
			return true, "Oracle PL/SQL/写入/高危操作：" + first
		}
	}
	return true, "非只读语句：" + first
}

// ValidateReadOnlyDialect is the dialect-aware read-only gate used by drivers.
func ValidateReadOnlyDialect(sqlText, dialect string) error {
	if ok, reason := ClassifySQLWriteRisk(sqlText, dialect); ok {
		return fmt.Errorf("只读保护：%s", reason)
	}
	return nil
}

func containsAnyKeyword(upper string, words []string) bool {
	for _, w := range words {
		if containsKeyword(upper, w) {
			return true
		}
	}
	return false
}
