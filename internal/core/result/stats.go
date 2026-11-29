package result

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"opstool/internal/core"
)

// ColumnStats 是一个列的概览统计（仅基于已取回的结果快照）。
type ColumnStats struct {
	Index      int    `json:"index"`      // 1-based 列序
	Key        string `json:"key"`        // 稳定列身份（与 core.Column.Key 一致）
	Name       string `json:"name"`       // 显示名
	TypeName   string `json:"typeName"`   // 数据库类型名
	Rows       int    `json:"rows"`       // 参与统计的行数
	Nulls      int    `json:"nulls"`      // 显式 NULL
	Empty      int    `json:"empty"`      // 空串（非 NULL）
	MaxTextLen int    `json:"maxTextLen"` // 最长原值字符数
	Numeric    int    `json:"numeric"`    // 可解析数值
	NumericBad int    `json:"numericBad"` // 声明数值但不可解析
	Dated      int    `json:"dated"`      // 可解析日期/时间
	JSONValid  int    `json:"jsonValid"`  // 可解析 JSON 字符串
	Sample     string `json:"sample"`     // 首个非 NULL 原值（截断到 64 字符）
}

// Overview 是一次结果快照的概览（不发起任何数据库请求）。
type Overview struct {
	RunID       core.RunID    `json:"runId"`
	TargetAsset core.AssetID  `json:"targetAsset"`
	LoadedRows  int           `json:"loadedRows"`  // 快照中实际行数
	Columns     int           `json:"columns"`     // 列数
	Truncated   bool          `json:"truncated"`   // 快照被预览上限截断
	Sampled     bool          `json:"sampled"`     // 是否做了抽样统计
	SampleLimit int           `json:"sampleLimit"` // 抽样上限（0 表示全量）
	ColumnStats []ColumnStats `json:"columnStats"` // 逐列统计
	Problems    []string      `json:"problems"`    // 统计可读性问题（短行/越界列）
}

// overviewSampleLimit 是统计抽样上限，避免大结果全量扫描。
const overviewSampleLimit = 20000

// BuildOverview 基于已取回快照计算概览；不做数据库访问，不修改快照。
func BuildOverview(snap *core.ResultSnapshot) Overview {
	return buildOverview(snap, nil, nil)
}

// BuildOverviewProjection 按给定行序与列投影计算概览，不复制快照行。
// order/columns 为 nil 时分别表示全部行/全部列；显式空切片表示零行/零列。
func BuildOverviewProjection(snap *core.ResultSnapshot, order []int, columns []int) Overview {
	return buildOverview(snap, order, columns)
}

func buildOverview(snap *core.ResultSnapshot, order []int, columns []int) Overview {
	ov := Overview{}
	if snap == nil {
		return ov
	}
	ov.RunID = snap.RunID
	ov.TargetAsset = snap.Target.AssetID
	rowCount := len(snap.Rows)
	if order != nil {
		rowCount = len(order)
	}
	ov.LoadedRows = rowCount
	ov.Truncated = snap.Truncated
	var selected []core.Column
	if columns == nil {
		selected = snap.Columns
	} else {
		selected = make([]core.Column, len(columns))
		for i, column := range columns {
			if column >= 0 && column < len(snap.Columns) {
				selected[i] = snap.Columns[column]
			}
		}
	}
	ov.Columns = len(selected)
	nameCounts := make(map[string]int, len(selected))
	for _, col := range selected {
		nameCounts[col.Name]++
	}
	ov.ColumnStats = make([]ColumnStats, len(selected))
	for i, col := range selected {
		key := col.Name
		if key == "" {
			key = "col" + itoaSmall(i+1)
		}
		if nameCounts[col.Name] > 1 {
			key = key + "#" + itoaSmall(i+1)
		}
		ov.ColumnStats[i] = ColumnStats{Index: i + 1, Key: key, Name: col.Name, TypeName: col.TypeName}
	}
	limit := rowCount
	if limit > overviewSampleLimit {
		limit = overviewSampleLimit
		ov.Sampled = true
		ov.SampleLimit = overviewSampleLimit
	}
	for position := 0; position < limit; position++ {
		rowIndex := position
		if order != nil {
			rowIndex = order[position]
		}
		if rowIndex < 0 || rowIndex >= len(snap.Rows) {
			continue
		}
		row := snap.Rows[rowIndex]
		for i := range ov.ColumnStats {
			sourceColumn := i
			if columns != nil {
				sourceColumn = columns[i]
			}
			cs := &ov.ColumnStats[i]
			if sourceColumn < 0 || sourceColumn >= len(row) {
				if !containsString(ov.Problems, "short-row") {
					ov.Problems = append(ov.Problems, "short-row")
				}
				continue
			}
			cs.Rows++
			cell := row[sourceColumn]
			if cell.Value == nil {
				cs.Nulls++
				continue
			}
			text := cell.Text
			if text == "" {
				cs.Empty++
				continue
			}
			if n := utf8.RuneCountInString(text); n > cs.MaxTextLen {
				cs.MaxTextLen = n
			}
			if cs.Sample == "" {
				cs.Sample = truncateRunes(text, 64)
			}
			inferred := ""
			if cs.TypeName == "" {
				inferred = inferTypeName(text)
				cs.TypeName = inferred
			}
			if isNumericType(cs.TypeName) || (!isNumericType(cs.TypeName) && inferTypeName(text) == "numeric") {
				if _, ok := compareNumericText(text, text); ok {
					cs.Numeric++
				} else if isNumericType(cs.TypeName) && cell.Value != nil {
					cs.NumericBad++
				}
			}
			if isTimeType(cs.TypeName) && looksLikeTime(text) {
				cs.Dated++
			}
			if looksLikeJSON(text) {
				var value any
				if json.Unmarshal([]byte(text), &value) == nil {
					cs.JSONValid++
				}
			}
		}
	}
	return ov
}

// VisibleOverview 在筛选/排序后按当前可见行计算概览（仍只读快照）。
func (v *View) VisibleOverview() Overview {
	if v == nil {
		return Overview{}
	}
	return buildOverview(v.snap, v.order, nil)
}

func itoaSmall(n int) string {
	if n < 10 {
		return string(rune(0x30 + n))
	}
	return string(rune(0x30+n/10)) + string(rune(0x30+n%10))
}

func columnKeyN(col core.Column, index int) string {
	if col.Name != "" {
		return col.Name
	}
	return "col" + string(rune('1'+index))
}

func containsString(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

func inferTypeName(text string) string {
	if _, ok := compareNumericText(text, text); ok {
		return "numeric"
	}
	if looksLikeTime(text) {
		return "timestamp"
	}
	if looksLikeJSON(text) {
		return "json"
	}
	return "text"
}

func looksLikeTime(text string) bool {
	if len(text) < 10 {
		return false
	}
	// 仅认可常见日期/时间前缀，避免把普通文本判为时间。
	if text[4] != '-' || text[7] != '-' {
		return false
	}
	for i := 0; i < 10; i++ {
		if i == 4 || i == 7 {
			continue
		}
		if text[i] < '0' || text[i] > '9' {
			return false
		}
	}
	return true
}

func looksLikeJSON(text string) bool {
	trimmed := strings.TrimSpace(text)
	if len(trimmed) < 2 {
		return false
	}
	return (trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}') ||
		(trimmed[0] == '[' && trimmed[len(trimmed)-1] == ']')
}

// countSameName 统计同名列个数（用于构造唯一列身份）。
func countSameName(cols []core.Column, name string) int {
	n := 0
	for _, col := range cols {
		if col.Name == name {
			n++
		}
	}
	return n
}
