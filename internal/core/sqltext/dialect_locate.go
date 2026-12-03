package sqltext

// LocateSQLStatement returns the statement containing cursor (or the nearest
// preceding one) using the dialect-aware splitter.
func LocateSQLStatement(script string, cursor int, dialect string) (Statement, bool) {
	return LocateSQLStatementRange(script, cursor, cursor, dialect)
}

// LocateSQLStatementRange returns the statement intersecting [start,end).
// When the range is empty it behaves like LocateSQLStatement.
func LocateSQLStatementRange(script string, start, end int, dialect string) (Statement, bool) {
	if start < 0 {
		start = 0
	}
	if end < start {
		end = start
	}
	if start > len(script) {
		start = len(script)
	}
	if end > len(script) {
		end = len(script)
	}
	statements := SplitSQLStatements(script, dialect)
	if len(statements) == 0 {
		return Statement{}, false
	}
	if start == end {
		for _, st := range statements {
			if start >= st.Start && start <= st.End {
				return st, true
			}
		}
		for i := len(statements) - 1; i >= 0; i-- {
			if statements[i].End <= start {
				return statements[i], true
			}
		}
		return statements[0], true
	}
	for _, st := range statements {
		if start < st.End && end > st.Start || start == st.Start && end == st.Start {
			return st, true
		}
	}
	for i := len(statements) - 1; i >= 0; i-- {
		if statements[i].End <= start {
			return statements[i], true
		}
	}
	return statements[0], true
}

// StatementTexts returns the text slices of statements, useful for batch execution.
func StatementTexts(statements []Statement) []string {
	out := make([]string, 0, len(statements))
	for _, st := range statements {
		if text := st.Text; text != "" {
			out = append(out, text)
		}
	}
	return out
}
