package sqltext

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"opstool/internal/core/sqlident"
)

type CompletionMode uint8

type Dialect uint8

const (
	DialectPostgres Dialect = iota
	DialectTSQL
	DialectMySQL
	DialectOracle
)

const (
	CompleteStatement CompletionMode = iota
	CompleteExpression
	CompleteRelation
	CompleteMember
	CompleteProcedure
)

type CompletionKind string

const (
	CompletionKeyword   CompletionKind = "keyword"
	CompletionFunction  CompletionKind = "function"
	CompletionProcedure CompletionKind = "procedure"
	CompletionSchema    CompletionKind = "schema"
	CompletionTable     CompletionKind = "table"
	CompletionColumn    CompletionKind = "column"
	CompletionAlias     CompletionKind = "alias"
	CompletionSnippet   CompletionKind = "snippet"
)

type CompletionItem struct {
	Name      string
	Detail    string
	Comment   string
	Table     string
	Schema    string
	Kind      CompletionKind
	Qualifier string
	Key       string
	Database  string
	Signature string
	ObjectOID uint32
	Snippet   string // CompletionSnippet 的展开模板
	Trigger   string // CompletionSnippet 的触发词
}

type CompletionSource struct {
	Schema, Table, Alias string
	// Local sources are CTEs and derived tables, even when their projection is unknown.
	Local   bool
	Columns []string
}

type CompletionContext struct {
	Dialect           Dialect
	Mode              CompletionMode
	Prefix            string
	Quoted            bool
	BracketQuoted     bool
	Start, End, Caret int
	Qualifiers        []string
	Sources           []CompletionSource
	LocalItems        []CompletionItem
}

type completionToken struct {
	from, to, group      int
	text                 string
	name                 string
	word, quoted, opaque bool
	comment, openLiteral bool
}

type completionGroup struct {
	parent, open, close int
	query               bool
	started             bool
}

func nameChar(r rune) bool {
	return r == '_' || r == '$' || r >= utf8.RuneSelf || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func foldPostgresName(s string) string {
	for _, r := range s {
		if r >= 'A' && r <= 'Z' {
			return strings.Map(func(r rune) rune {
				if r >= 'A' && r <= 'Z' {
					return r + ('a' - 'A')
				}
				return r
			}, s)
		}
	}
	return s
}

func quotedName(raw string) string { return strings.ReplaceAll(raw, `""`, `"`) }

func skipBacktickIdent(text string, start int) (int, bool) {
	for i := start + 1; i < len(text); i++ {
		if text[i] == '`' {
			if i+1 < len(text) && text[i+1] == '`' {
				i++
				continue
			}
			return i + 1, true
		}
	}
	return len(text), false
}

func skipBracketIdent(text string, start int) (int, bool) {
	for i := start + 1; i < len(text); i++ {
		if text[i] != ']' {
			continue
		}
		if i+1 < len(text) && text[i+1] == ']' {
			i++
			continue
		}
		return i + 1, true
	}
	return len(text), false
}

func completionTokens(text string, caret int, dialect Dialect) ([]completionToken, []completionGroup) {
	var tokens []completionToken
	groups := []completionGroup{{parent: -1, open: -1, close: len(text), query: true}}
	group := 0
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		start, active := i, group
		t := completionToken{from: start, group: group}
		switch {
		case r == ';' && group == 0:
			if i >= caret {
				return tokens, groups
			}
			tokens = tokens[:0]
			groups = groups[:1]
			i++
			continue
		case strings.HasPrefix(text[i:], "--"):
			i = skipLineComment(text, i)
			// skipLineComment consumes the newline. Keep it outside the opaque span.
			if i > start && text[i-1] == '\n' {
				i--
			}
			t.opaque, t.comment, t.openLiteral = true, true, true
		case strings.HasPrefix(text[i:], "/*"):
			var closed bool
			i, closed = skipBlockComment(text, i)
			t.opaque, t.comment, t.openLiteral = true, true, !closed
		case r == '\'' || ((r == 'E' || r == 'e') && i+1 < len(text) && text[i+1] == '\''):
			padding := 0
			if r != '\'' {
				padding = 1
			}
			var closed bool
			i, closed = skipString(text, i+padding, padding != 0)
			t.opaque, t.openLiteral = true, !closed
		case r == '$' && dollarTagLen(text, i) >= 0:
			var closed bool
			i, closed = skipDollar(text, i, dollarTagLen(text, i))
			t.opaque, t.openLiteral = true, !closed
		case r == '"':
			var closed bool
			i, closed = skipQuotedIdent(text, i)
			end := i
			if closed {
				end--
			}
			t.word, t.quoted, t.name = true, true, quotedName(text[start+1:end])
		case r == '[' && dialect == DialectTSQL:
			var closed bool
			i, closed = skipBracketIdent(text, i)
			end := i
			if closed {
				end--
			}
			t.word, t.quoted, t.name = true, true, strings.ReplaceAll(text[start+1:end], "]]", "]")
		case r == '`' && dialect == DialectMySQL:
			var closed bool
			i, closed = skipBacktickIdent(text, i)
			end := i
			if closed {
				end--
			}
			t.word, t.quoted, t.name = true, true, strings.ReplaceAll(text[start+1:end], "``", "`")
		case r == '(':
			i++
			group = len(groups)
			groups = append(groups, completionGroup{parent: active, open: start, close: len(text)})
		case r == ')':
			i++
			if group != 0 {
				groups[group].close = start
				group = groups[group].parent
				t.group = group
			}
		case nameChar(r):
			i += size
			for i < len(text) {
				next, width := utf8.DecodeRuneInString(text[i:])
				if !nameChar(next) {
					break
				}
				i += width
			}
			t.word = true
			if dialect == DialectOracle {
				t.name = strings.ToUpper(text[start:i])
			} else {
				t.name = foldPostgresName(text[start:i])
			}
		default:
			i += size
		}
		t.to, t.text = i, text[start:i]
		if active != 0 && !groups[active].started && !t.comment {
			groups[active].started = true
			switch t.keyword() {
			case "select", "with", "values", "insert", "update", "delete":
				groups[active].query = true
			}
		}
		tokens = append(tokens, t)
	}
	return tokens, groups
}

func (t completionToken) keyword() string {
	if t.word && !t.quoted {
		return strings.ToLower(t.name)
	}
	return ""
}

// CompletionAt analyzes PostgreSQL SQL and preserves byte offsets for Scintilla.
func CompletionAt(text string, caret int) (CompletionContext, bool) {
	return CompletionAtDialect(text, caret, DialectPostgres)
}

// CompletionAtDialect analyzes SQL using dialect-specific identifier rules.
func CompletionAtDialect(text string, caret int, dialect Dialect) (CompletionContext, bool) {
	if dialect != DialectPostgres && dialect != DialectTSQL && dialect != DialectMySQL && dialect != DialectOracle {
		return CompletionContext{}, false
	}
	if caret < 0 || caret > len(text) || (caret < len(text) && !utf8.RuneStart(text[caret])) {
		return CompletionContext{}, false
	}
	result := CompletionContext{Dialect: dialect, Start: caret, End: caret, Caret: caret}
	tokens, groups := completionTokens(text, caret, dialect)
	if dialect == DialectTSQL {
		tokens = tsqlCompletionStatement(tokens, caret)
	}
	before, group := -1, 0
	for i, t := range tokens {
		switch {
		case t.opaque && caret > t.from && (caret < t.to || (caret == t.to && t.openLiteral)):
			return CompletionContext{}, false
		case t.comment:
			continue
		case t.word && caret >= t.from && caret <= t.to:
			result.Start, result.End, result.Quoted = t.from, t.to, t.quoted
			typed := text[t.from:caret]
			if t.quoted {
				if t.text[0] == '[' {
					result.BracketQuoted = true
					typed = strings.TrimPrefix(typed, "[")
					if caret == t.to {
						if _, closed := skipBracketIdent(text, t.from); closed {
							typed = strings.TrimSuffix(typed, "]")
						}
					}
					typed = strings.ReplaceAll(typed, "]]", "]")
				} else if t.text[0] == '`' {
					typed = strings.TrimPrefix(typed, "`")
					if caret == t.to && len(typed) > 0 && strings.HasSuffix(typed, "`") {
						typed = typed[:len(typed)-1]
					}
					typed = strings.ReplaceAll(typed, "``", "`")
				} else {
					typed = strings.TrimPrefix(typed, `"`)
					if caret == t.to && len(typed) > 0 && strings.HasSuffix(typed, `"`) {
						typed = typed[:len(typed)-1]
					}
					typed = quotedName(typed)
				}
			}
			result.Prefix = typed
			before = i - 1
		case t.to <= caret:
			before = i
		}
	}
	for i := 1; i < len(groups); i++ {
		if groups[i].open < caret && caret <= groups[i].close {
			group = i
		}
	}
	for before >= 0 && tokens[before].comment {
		before--
	}
	for group != 0 && !groups[group].query {
		group = groups[group].parent
	}
	// A partial identifier can follow a chain such as alias. or schema.table.
	for before >= 1 && tokens[before].text == "." && validAlias(tokens[before-1]) {
		result.Qualifiers = append([]string{tokens[before-1].name}, result.Qualifiers...)
		before -= 2
	}
	for before >= 0 && tokens[before].comment {
		before--
	}
	clause, prev := "", ""
	for i := 0; i <= before; i++ {
		t := tokens[i]
		if t.group == group {
			switch t.keyword() {
			case "select", "from", "join", "where", "on", "using", "group", "order", "having",
				"limit", "offset", "returning", "set", "values", "union", "except", "intersect", "into", "update", "call":
				clause = t.keyword()
			}
		}
	}
	if before >= 0 {
		prev = tokens[before].keyword()
	}
	switch {
	case prev == "call":
		result.Mode = CompleteProcedure
	case prev == "from" || prev == "join" || prev == "update" || prev == "into" || prev == "table" || prev == "lateral" || prev == "only":
		result.Mode = CompleteRelation
	case before >= 0 && tokens[before].text == "," && (clause == "from" || clause == "join"):
		result.Mode = CompleteRelation
	case len(result.Qualifiers) > 0:
		result.Mode = CompleteMember
	case clause == "union" || clause == "except" || clause == "intersect":
		result.Mode = CompleteStatement
	case clause != "":
		result.Mode = CompleteExpression
	default:
		result.Mode = CompleteStatement
	}
	scopes := completionAncestors(group, groups)
	ctes := make(map[string][]string)
	var sources []CompletionSource
	var locals []CompletionItem
	for _, scope := range scopes {
		for name, columns := range completionCTEs(tokens, scope, groups) {
			if _, exists := ctes[name]; !exists {
				ctes[name] = columns
			}
		}
	}
	for _, scope := range scopes {
		sources = append(sources, completionSources(completionBranch(tokens, scope, caret), scope, groups, ctes, caret)...)
	}
	switch result.Mode {
	case CompleteRelation:
		for name := range ctes {
			locals = append(locals, CompletionItem{Name: name, Kind: CompletionTable, Detail: "CTE"})
		}
	case CompleteExpression:
		if clause == "update" && len(sources) > 0 && !result.Quoted {
			locals = append(locals, CompletionItem{Name: "SET", Kind: CompletionKeyword})
		}
		if clause == "group" || clause == "order" {
			for _, name := range completionProjection(completionBranch(tokens, group, caret), group) {
				locals = append(locals, CompletionItem{Name: name, Kind: CompletionColumn, Detail: "查询输出"})
			}
		}
	}
	result.Sources, result.LocalItems = sources, locals
	return result, true
}

// T-SQL allows SELECT and UPDATE statements to follow each other without
// a semicolon. Consider only top-level statement keywords in those forms.
func tsqlCompletionStatement(tokens []completionToken, caret int) []completionToken {
	start := 0
	statement, previous := "", ""
	setOperator := false
	for i, token := range tokens {
		if token.group != 0 || token.opaque {
			continue
		}
		word := token.keyword()
		switch {
		case statement == "":
			statement = word
		case statement == "with" && (word == "select" || word == "update"):
			statement = word
		case (statement == "select" || statement == "update") && word == "update" && previous != "for",
			(statement == "select" || statement == "update") && word == "select" && !setOperator:
			if token.from > caret {
				return tokens[start:i]
			}
			start, statement = i, word
		}
		switch word {
		case "union", "except", "intersect":
			setOperator = true
		case "all", "distinct":
			// Preserve the pending set operator until its SELECT.
		default:
			setOperator = false
		}
		previous = word
	}
	return tokens[start:]
}

func completionBranch(tokens []completionToken, scope, caret int) []completionToken {
	start := 0
	for i, t := range tokens {
		if t.group != scope {
			continue
		}
		switch t.keyword() {
		case "union", "except", "intersect":
			if t.from >= caret {
				return tokens[start:i]
			}
			start = i + 1
		}
	}
	return tokens[start:]
}

func completionAncestors(group int, groups []completionGroup) []int {
	var out []int
	for group >= 0 && len(out) < 16 {
		if groups[group].query {
			out = append(out, group)
		}
		group = groups[group].parent
	}
	return out
}

func completionProjection(tokens []completionToken, group int) []string {
	var result []string
	var field []completionToken
	selecting := false
	flush := func() {
		if n := len(field); n > 0 && field[n-1].word {
			last := field[n-1]
			switch {
			case n == 1 || field[n-2].text == "." || field[n-2].keyword() == "as":
				result = append(result, last.name)
			case n > 1 && last.from > field[n-2].to && (field[n-2].word || field[n-2].text == ")") && validAlias(last):
				result = append(result, last.name)
			}
		}
		field = nil
	}
	for _, t := range tokens {
		if t.group != group || t.opaque {
			continue
		}
		if !selecting {
			selecting = t.keyword() == "select"
			continue
		}
		switch {
		case t.keyword() == "from" || t.keyword() == "union" || t.keyword() == "where":
			flush()
			return result
		case t.text == ",":
			flush()
		case t.keyword() != "distinct" && t.keyword() != "all":
			field = append(field, t)
		}
	}
	flush()
	return result
}

func completionCTEs(tokens []completionToken, group int, groups []completionGroup) map[string][]string {
	out := make(map[string][]string)
	top := completionTop(tokens, group)
	if len(top) == 0 || top[0].keyword() != "with" {
		return out
	}
	i := 1
	if i < len(top) && top[i].keyword() == "recursive" {
		i++
	}
	for i < len(top) && top[i].word {
		name := top[i].name
		i++
		var columns []string
		if i+1 < len(top) && top[i].text == "(" && top[i+1].text == ")" {
			child := completionChild(group, top[i].from, groups)
			for _, item := range completionTop(tokens, child) {
				if item.word {
					columns = append(columns, item.name)
				}
			}
			i += 2
		}
		if i >= len(top) || top[i].keyword() != "as" {
			break
		}
		i++
		for i < len(top) && (top[i].keyword() == "not" || top[i].keyword() == "materialized") {
			i++
		}
		if i+1 >= len(top) || top[i].text != "(" || top[i+1].text != ")" {
			break
		}
		if len(columns) == 0 {
			child := completionChild(group, top[i].from, groups)
			columns = completionProjection(tokens, child)
		}
		out[name] = columns
		i += 2
		if i >= len(top) || top[i].text != "," {
			break
		}
		i++
	}
	return out
}

func completionChild(parent, start int, groups []completionGroup) int {
	for i := parent + 1; i < len(groups); i++ {
		if groups[i].parent == parent && groups[i].open == start {
			return i
		}
	}
	return -1
}

func completionTop(tokens []completionToken, group int) []completionToken {
	var out []completionToken
	for _, t := range tokens {
		if t.group == group && !t.opaque {
			out = append(out, t)
		}
	}
	return out
}

func validAlias(t completionToken) bool {
	if !t.word {
		return false
	}
	switch t.keyword() {
	case "select", "from", "join", "left", "right", "inner", "outer", "full", "cross", "natural",
		"where", "on", "using", "as", "and", "or", "group", "order", "limit", "offset",
		"fetch", "having", "window", "set", "returning", "values", "union", "except", "intersect",
		"lateral", "only", "tablesample", "for", "with", "by":
		return false
	}
	first, _ := utf8.DecodeRuneInString(t.name)
	return t.quoted || !unicode.IsDigit(first)
}

func completionSources(tokens []completionToken, group int, groups []completionGroup, ctes map[string][]string, caret int) []CompletionSource {
	top := completionTop(tokens, group)
	var result []CompletionSource
	fromList := false
	for i := 0; i+1 < len(top); i++ {
		t := top[i]
		switch t.keyword() {
		case "from", "join":
			fromList = true
		case "where", "having", "group", "order", "on", "using", "limit", "union", "returning", "set":
			fromList = false
		}
		if t.keyword() != "from" && t.keyword() != "join" && t.keyword() != "update" &&
			t.keyword() != "into" && !(t.text == "," && fromList) {
			continue
		}
		j := i + 1
		for j < len(top) && (top[j].keyword() == "only" || top[j].keyword() == "lateral") {
			j++
		}
		if j >= len(top) {
			continue
		}
		var s CompletionSource
		switch {
		case top[j].text == "(" && j+1 < len(top) && top[j+1].text == ")":
			s.Local = true
			s.Columns = completionProjection(tokens, completionChild(group, top[j].from, groups))
			j += 2
		case validAlias(top[j]):
			s.Table = top[j].name
			j++
			if j+1 < len(top) && top[j].text == "." && validAlias(top[j+1]) {
				s.Schema, s.Table = s.Table, top[j+1].name
				j += 2
			}
			if j < len(top) && top[j].text == "(" && t.keyword() != "into" {
				// A set-returning function is not a table lookup.
				s.Local = true
				if j+1 < len(top) && top[j+1].text == ")" {
					j += 2
				}
			} else if columns, ok := ctes[s.Table]; ok && s.Schema == "" {
				s.Local, s.Columns = true, columns
			}
		default:
			continue
		}
		if j < len(top) && top[j].keyword() == "as" {
			j++
		}
		if t.keyword() != "into" && j < len(top) && validAlias(top[j]) {
			// 光标正在输入的词（如 wh|）不能被误判为表别名。
			if !(top[j].from <= caret && caret <= top[j].to) {
				s.Alias = top[j].name
			}
		}
		if s.Alias == "" {
			s.Alias = s.Table
		}
		if s.Alias != "" {
			result = append(result, s)
		}
		i = j - 1
	}
	return result
}

// CompletionSources resolves a qualifier against the nearest query scope or
// returns the visible sources for an unqualified expression.
func (c CompletionContext) CompletionSources() []CompletionSource {
	if c.Mode != CompleteMember {
		if c.Mode == CompleteExpression {
			return c.Sources
		}
		return nil
	}
	n := len(c.Qualifiers)
	if n == 0 {
		return nil
	}
	name := c.Qualifiers[n-1]
	for _, s := range c.Sources {
		if (n == 1 && name == s.Alias) || (n >= 2 && name == s.Table && c.Qualifiers[n-2] == s.Schema) {
			return []CompletionSource{s}
		}
	}
	// With no binding, a qualified expression may still name a catalog relation.
	source := CompletionSource{Table: name, Alias: name}
	if n >= 2 {
		source.Schema = c.Qualifiers[n-2]
	}
	return []CompletionSource{source}
}

var statementWords = strings.Fields("SELECT WITH VALUES EXPLAIN SHOW INSERT UPDATE DELETE CREATE ALTER DROP TRUNCATE BEGIN COMMIT ROLLBACK SET CALL")
var expressionWords = strings.Fields("AS FROM WHERE JOIN LEFT RIGHT INNER OUTER FULL CROSS ON USING GROUP HAVING ORDER BY LIMIT OFFSET FETCH DISTINCT ALL AND OR NOT IS NULL TRUE FALSE CASE WHEN THEN ELSE END IN EXISTS BETWEEN LIKE ILIKE UNION INTERSECT EXCEPT ASC DESC NULLS FIRST LAST RETURNING OVER PARTITION FILTER")
var postgresFunctions = strings.Fields("ABS ARRAY_AGG AVG BTRIM CAST CEIL COALESCE CONCAT CONCAT_WS COUNT CURRENT_SCHEMA DATE_PART DATE_TRUNC EXTRACT FLOOR GREATEST JSON_AGG JSON_BUILD_OBJECT JSONB_AGG JSONB_BUILD_OBJECT LAG LEAD LEAST LENGTH LOWER LPAD LTRIM MAX MIN NOW NULLIF POSITION RANK REGEXP_REPLACE REPLACE ROUND ROW_NUMBER RPAD RTRIM SPLIT_PART STRING_AGG SUBSTRING SUM TO_CHAR TO_DATE TRIM UPPER")
var tsqlStatementWords = strings.Fields("SELECT WITH VALUES INSERT UPDATE DELETE CREATE ALTER DROP TRUNCATE BEGIN COMMIT ROLLBACK SET EXEC EXECUTE DECLARE PRINT USE DBCC GO TOP")
var tsqlExpressionWords = strings.Fields("AS FROM WHERE JOIN LEFT RIGHT INNER OUTER FULL CROSS ON USING GROUP HAVING ORDER BY TOP OFFSET FETCH DISTINCT ALL AND OR NOT IS NULL TRUE FALSE CASE WHEN THEN ELSE END IN EXISTS BETWEEN LIKE UNION INTERSECT EXCEPT ASC DESC OUTPUT OVER PARTITION")
var tsqlFunctions = strings.Fields("ABS AVG CAST CEILING CHARINDEX COALESCE CONVERT COUNT CURRENT_TIMESTAMP DATALENGTH DATEADD DATEDIFF DATENAME DATEPART DAY GETDATE ISNULL LAG LEN LOWER LTRIM MAX MIN MONTH NEWID NULLIF RANK REPLACE ROUND ROW_NUMBER RTRIM SOUNDEX SPACE SQRT STUFF SUBSTRING SUM SYSDATETIME SYSUTCDATETIME UPPER YEAR")

// Suggest ranks exact prefixes ahead of fuzzy matches and keeps candidates
// tied to the clause where they are valid.
func (c CompletionContext) Suggest(metadata []CompletionItem, limit int) []CompletionItem {
	if limit <= 0 {
		return nil
	}
	all := append(append([]CompletionItem(nil), c.LocalItems...), metadata...)
	if c.Mode == CompleteExpression {
		for _, source := range c.Sources {
			// 未显式声明别名的原表名不作为「别名」候选。
			if source.Alias == "" || source.Alias == source.Table {
				continue
			}
			all = append(all, CompletionItem{Name: source.Alias, Kind: CompletionAlias, Detail: source.Table})
		}
	}
	if c.Mode == CompleteExpression || c.Mode == CompleteMember {
		sources := c.CompletionSources()
		for _, source := range sources {
			for _, col := range source.Columns {
				item := CompletionItem{Name: col, Kind: CompletionColumn, Detail: source.Alias}
				if c.Mode == CompleteExpression && len(sources) > 1 {
					item.Qualifier = source.Alias
				}
				all = append(all, item)
			}
		}
	}
	if !c.Quoted {
		statements, expressions, functions, functionDetail := statementWords, expressionWords, postgresFunctions, "PostgreSQL"
		if c.Dialect == DialectTSQL {
			statements, expressions, functions, functionDetail = tsqlStatementWords, tsqlExpressionWords, tsqlFunctions, "T-SQL"
		}
		switch c.Mode {
		case CompleteStatement:
			for _, word := range statements {
				all = append(all, CompletionItem{Name: word, Kind: CompletionKeyword})
			}
		case CompleteExpression:
			for _, word := range expressions {
				all = append(all, CompletionItem{Name: word, Kind: CompletionKeyword})
			}
			for _, word := range functions {
				all = append(all, CompletionItem{Name: word, Kind: CompletionFunction, Detail: functionDetail})
			}
		case CompleteRelation:
			if c.Dialect == DialectPostgres && len(c.Qualifiers) == 0 && c.Prefix != "" {
				for _, word := range []string{"LATERAL", "ONLY"} {
					all = append(all, CompletionItem{Name: word, Kind: CompletionKeyword})
				}
			}
		}
	}
	type ranked struct {
		item            CompletionItem
		match, priority int
		order           int
	}
	prefix := strings.ToLower(c.Prefix)
	seen := make(map[[3]string]bool)
	matches := make([]ranked, 0, len(all))
	for order, item := range all {
		if item.Name == "" {
			continue
		}
		if c.Dialect == DialectPostgres && !c.Quoted && item.Kind == CompletionFunction && item.Detail == "pg_catalog" {
			upper := strings.ToUpper(item.Name)
			for _, builtin := range postgresFunctions {
				if builtin == upper {
					item.Name, item.Detail = builtin, "PostgreSQL"
					break
				}
			}
		}
		name := strings.ToLower(item.Name)
		if c.Quoted {
			name = item.Name
		}
		query := prefix
		if c.Quoted {
			query = c.Prefix
		}
		match := completionMatch(name, query)
		if match < 0 {
			continue
		}
		keyName := item.Name
		if item.Kind == CompletionFunction && item.Detail == "PostgreSQL" {
			keyName = strings.ToLower(item.Name)
		}
		identity := keyName
		if item.Key != "" {
			identity = item.Key
		}
		key := [3]string{string(item.Kind), identity, item.Qualifier}
		if seen[key] {
			continue
		}
		seen[key] = true
		priority := 1
		switch item.Kind {
		case CompletionAlias, CompletionColumn, CompletionTable:
			priority = 0
		case CompletionKeyword:
			priority = 2
		}
		matches = append(matches, ranked{item: item, match: match, priority: priority, order: order})
	}
	sort.SliceStable(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		if a.match != b.match {
			return a.match < b.match
		}
		if a.priority != b.priority {
			return a.priority < b.priority
		}
		if a.item.Key != "" && b.item.Key != "" {
			return a.order < b.order
		}
		if a.item.Name != b.item.Name {
			return a.item.Name < b.item.Name
		}
		return a.item.Detail < b.item.Detail
	})
	out := make([]CompletionItem, 0, min(limit, len(matches)))
	for _, entry := range matches[:min(limit, len(matches))] {
		out = append(out, entry.item)
	}
	return out
}

var postgresReserved = " all analyse analyze and any array as asc asymmetric authorization binary both case cast check collate collation column concurrently constraint create cross current_catalog current_date current_role current_schema current_time current_timestamp current_user default deferrable desc distinct do else end except false fetch for foreign freeze from full grant group having ilike in initially inner intersect into is isnull join lateral leading left like limit localtime localtimestamp natural not notnull null offset on only or order outer overlaps placing primary references returning right select session_user similar some symmetric table tablesample then to trailing true union unique user using variadic verbose when where window with "

func CompletionIdentifier(name string, forceQuote bool) string {
	if !forceQuote && name != "" && !strings.Contains(postgresReserved, " "+name+" ") {
		simple := true
		for i, r := range name {
			if r != '_' && (r < 'a' || r > 'z') && !(i > 0 && r >= '0' && r <= '9') {
				simple = false
				break
			}
		}
		if simple {
			return name
		}
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// Identifier 按上下文方言生成合规标识符引用。
// 默认走"按需转义"：普通标识符插入裸名称，只有特殊字符/数字开头/保留字
// 才套方言引号（重写 forceQuote=true 时强制加引号）。
func (c CompletionContext) Identifier(name string, forceQuote bool) string {
	dialect := ""
	switch c.Dialect {
	case DialectTSQL:
		dialect = "mssql"
	case DialectMySQL:
		dialect = "mysql"
	case DialectOracle:
		dialect = "oracle"
	default:
		dialect = "postgres"
	}
	if forceQuote {
		return sqlident.QuoteIdent(dialect, name)
	}
	return sqlident.QuoteIdentIfNeeded(name, dialect)
}

func completionMatch(name, prefix string) int {
	if name == prefix {
		return 0
	}
	if strings.HasPrefix(name, prefix) {
		return 1
	}
	if utf8.RuneCountInString(prefix) >= 2 && strings.Contains(name, prefix) {
		return 2
	}
	return -1
}
