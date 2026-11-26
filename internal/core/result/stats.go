package result

import (
	"encoding/json"
	"strings"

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
	ov := Overview{}
	if snap == nil {
		return ov
	}
	ov.RunID = snap.RunID
	ov.TargetAsset = snap.Target.AssetID
	ov.LoadedRows = len(snap.Rows)
	ov.Columns = len(snap.Columns)
	ov.Truncated = snap.Truncated
	cols := snap.Columns
	ov.ColumnStats = make([]ColumnStats, len(cols))
	for i, col := range cols {
		// core.Column 只有名称与类型：以名称作为稳定列身份，重名时追加列序以保持唯一。
		key := col.Name
		if key == "" {
			key = "col" + itoaSmall(i+1)
		}
		if countSameName(cols, col.Name) > 1 {
			key = key + "#" + itoaSmall(i+1)
		}
		ov.ColumnStats[i] = ColumnStats{Index: i + 1, Key: key, Name: col.Name, TypeName: col.TypeName}
	}
	limit := len(snap.Rows)
	if limit > overviewSampleLimit {
		limit = overviewSampleLimit
		ov.Sampled = true
		ov.SampleLimit = overviewSampleLimit
	}
	for r := 0; r < limit; r++ {
		row := snap.Rows[r]
		for i := range ov.ColumnStats {
			cs := &ov.ColumnStats[i]
			if i >= len(row) {
				if !containsString(ov.Problems, "short-row") {
					ov.Problems = append(ov.Problems, "short-row")
				}
				continue
			}
			cs.Rows++
			cell := row[i]
			if cell.Value == nil {
				cs.Nulls++
				continue
			}
			text := cell.Text
			if text == "" {
				cs.Empty++
				continue
			}
			if n := len([]rune(text)); n > cs.MaxTextLen {
				cs.MaxTextLen = n
			}
			if cs.Sample == "" {
				cs.Sample = truncateRunes(text, 64)
			}
			if cs.TypeName == "" {
				cs.TypeName = inferTypeName(text)
			}
			if isNumericType(cs.TypeName) || inferTypeName(text) == "numeric" {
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
				var v any
				if json.Unmarshal([]byte(text), &v) == nil {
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
	rows := v.Rows()
	snap := &core.ResultSnapshot{
		RunID:     v.snap.RunID,
		Target:    v.snap.Target,
		Columns:   v.snap.Columns,
		Rows:      make([]core.Row, 0, len(rows)),
		Truncated: v.snap.Truncated,
	}
	for _, pr := range rows {
		if pr.Index >= 0 && pr.Index < len(v.snap.Rows) {
			snap.Rows = append(snap.Rows, v.snap.Rows[pr.Index])
		}
	}
	ov := BuildOverview(snap)
	ov.SampleLimit = 0
	return ov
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
