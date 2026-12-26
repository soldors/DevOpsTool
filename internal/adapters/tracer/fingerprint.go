package tracer

import (
	"sort"
	"strconv"
	"strings"
)

// Normalize 把 SQL 归一化为指纹：字符串字面量、数字字面量、IN 列表都归约为占位符。
//
// 目标是把「同一形状、不同常量」的 SQL 合并成一条，用于 Top SQL 聚合。
// Oracle 侧优先用 SQL_ID（服务端已归一化），此函数作为两引擎的通用兜底。
func Normalize(sql string) string {
	s := strings.TrimSpace(sql)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case c == '\'':
			// 字符串字面量：跳过直到配对的 '（'' 为转义）。
			b.WriteString("?")
			i++
			for i < len(runes) {
				if runes[i] == '\'' {
					if i+1 < len(runes) && runes[i+1] == '\'' {
						i += 2
						continue
					}
					break
				}
				i++
			}
		case c == '-' && i+1 < len(runes) && runes[i+1] == '-':
			// 行注释：整行丢弃（保留换行）。
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
			if i < len(runes) {
				b.WriteRune('\n')
			}
		case c == '/' && i+1 < len(runes) && runes[i+1] == '*':
			i += 2
			for i+1 < len(runes) && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			i++ // 跳过闭合的 '/'
			b.WriteRune(' ')
		case isDigit(c) || (c == '.' && i+1 < len(runes) && isDigit(runes[i+1])):
			b.WriteString("?")
			for i+1 < len(runes) && (isDigit(runes[i+1]) || runes[i+1] == '.') {
				i++
			}
		case c == '@' && i+1 < len(runes) && runes[i+1] == '@':
			b.WriteRune(c)
		default:
			b.WriteRune(c)
		}
	}
	out := strings.Join(strings.Fields(strings.ToLower(b.String())), " ")
	// 后续把 IN (?, ?, ?) 这类列表压成 IN (?)。
	return collapseInList(out)
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// collapseInList 把连续的 `in (?, ?, ?)` 压成 `in (?)`，以及 `values (?, ?), (?, ?)` 的重复组。
func collapseInList(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if strings.HasPrefix(s[i:], "in (") {
			b.WriteString("in (")
			i += 4
			// 吃到匹配的右括号，中间若全是 ? 与逗号则压为一个 ?。
			j, depth, onlyPlaceholders := i, 1, true
			for j < len(s) && depth > 0 {
				switch s[j] {
				case '(':
					depth++
				case ')':
					depth--
				case '?', ',', ' ':
				default:
					onlyPlaceholders = false
				}
				if depth == 0 {
					break
				}
				j++
			}
			if onlyPlaceholders && j > i {
				b.WriteString("?)")
				i = j + 1
				continue
			}
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return collapseValueTuples(b.String())
}

func placeholderTupleAt(s string, i int) (int, bool) {
	if i >= len(s) || s[i] != '(' {
		return 0, false
	}
	depth, marks := 0, 0
	for j := i; j < len(s); j++ {
		switch s[j] {
		case '(':
			depth++
			if depth > 1 {
				return 0, false
			}
		case ')':
			depth--
			if depth == 0 {
				return j + 1, marks > 0
			}
		case '?':
			marks++
		case ',', ' ', '\t', '\n':
		default:
			return 0, false
		}
	}
	return 0, false
}

// collapseValueTuples 把连续只含占位符的 `values (?, ?), (?, ?), ...` 归约为单组元组。
func collapseValueTuples(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], "values") &&
			(i == 0 || !(s[i-1] >= 'a' && s[i-1] <= 'z' || s[i-1] >= '0' && s[i-1] <= '9' || s[i-1] == '_')) &&
			(i+6 == len(s) || !(s[i+6] >= 'a' && s[i+6] <= 'z' || s[i+6] >= '0' && s[i+6] <= '9' || s[i+6] == '_')) {
			j := i + 6
			for j < len(s) && (s[j] == ' ' || s[j] == '\t' || s[j] == '\n' || s[j] == '\r') {
				j++
			}
			if end, ok := placeholderTupleAt(s, j); ok {
				groupEnd := end
				for {
					k := groupEnd
					for k < len(s) && (s[k] == ' ' || s[k] == '\t' || s[k] == '\n' || s[k] == '\r') {
						k++
					}
					if k >= len(s) || s[k] != ',' {
						break
					}
					k++
					for k < len(s) && (s[k] == ' ' || s[k] == '\t' || s[k] == '\n' || s[k] == '\r') {
						k++
					}
					next, ok := placeholderTupleAt(s, k)
					if !ok {
						break
					}
					groupEnd = next
				}
				b.WriteString(s[i:end])
				i = groupEnd
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// Fingerprint 返回事件的聚合键：优先 SQLID，其次归一化 SQL。
func Fingerprint(ev TraceEvent) string {
	if ev.Fingerprint != "" {
		return ev.Fingerprint
	}
	if ev.SQLID != "" {
		if ev.Engine == EngineOracle && (ev.InstanceID != 0 || ev.Raw["CON_ID"] != "") {
			return "sqlid:" + ev.SQLID + "@" + itoa(ev.InstanceID) + "/" + ev.Raw["CON_ID"]
		}
		return "sqlid:" + ev.SQLID
	}
	if n := Normalize(ev.SQL); n != "" {
		return "sql:" + n
	}
	return ""
}

// TopSQL 是单个指纹的聚合统计。
type TopSQL struct {
	Fingerprint  string
	SQLID        string
	Database     string
	Schema       string
	Sample       string // 示例 SQL（第一条原文）
	Calls        int64
	TotalMS      float64
	MaxMS        float64
	TotalLogical int64
	Errors       int64
	LastAt       int64 // unix 毫秒，便于排序稳定
}

// AvgMS 返回平均耗时。
func (t TopSQL) AvgMS() float64 {
	if t.Calls <= 0 {
		return 0
	}
	return t.TotalMS / float64(t.Calls)
}

// AggregateTopSQL 按指纹聚合事件，返回按总耗时降序的列表。
func AggregateTopSQL(events []TraceEvent) []TopSQL {
	idx := make(map[string]int, len(events))
	out := make([]TopSQL, 0, len(events)/4+1)
	for _, ev := range events {
		if ev.OracleSample == "会话采样" || ev.OracleSample == OraclePreviousSample {
			continue
		} // 同一执行会被反复观测，不能当作独立调用累加。
		fp := Fingerprint(ev)
		if fp == "" {
			continue
		}
		i, ok := idx[fp]
		if !ok {
			i = len(out)
			idx[fp] = i
			out = append(out, TopSQL{
				Fingerprint: fp,
				SQLID:       ev.SQLID,
				Database:    ev.Database,
				Schema:      ev.Schema,
				Sample:      strings.TrimSpace(ev.SQL),
			})
		}
		t := &out[i]
		calls := int64(1)
		if ev.Engine == EngineOracle && ev.OracleSample != "" {
			calls = ev.Executions
		}
		t.Calls += calls
		t.TotalMS += ev.DurationMS
		if ev.ComparisonMS() > t.MaxMS {
			t.MaxMS = ev.ComparisonMS()
		}
		t.TotalLogical += maxInt64(ev.LogicalReads, ev.BufferGets)
		if ev.Error {
			t.Errors++
		}
		if ms := ev.At.UnixMilli(); ms > t.LastAt {
			t.LastAt = ms
		}
		if t.Sample == "" && ev.SQL != "" {
			t.Sample = strings.TrimSpace(ev.SQL)
		}
		if t.SQLID == "" {
			t.SQLID = ev.SQLID
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].TotalMS != out[b].TotalMS {
			return out[a].TotalMS > out[b].TotalMS
		}
		return out[a].Calls > out[b].Calls
	})
	return out
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// itoa 是内部使用的整数转字符串（避免在多处重复 strconv 调用）。
func itoa(v int64) string { return strconv.FormatInt(v, 10) }
