// Package result 在不可变结果快照之上提供排序、筛选与分页视图（G11）。
//
// 契约：
//   - 视图不重跑 SQL：全部操作基于快照内存数据。
//   - 每行有稳定行标识 RowID，排序/筛选/分页不改变标识。
//   - 比较规则（冻结）：
//     NULL 恒为最小（升序最前、降序最后）；
//     数值列按精确十进制比较；可解析值排在不可解析值前，后者按文本比较；
//     时间列按实际时刻比较；可解析值排在不可解析文本前；
//     可解析时间的等值筛选按实际时刻，非法时间文本保留大小写不敏感匹配；
//     文本按 UTF-8 字节序（中文稳定），筛选默认大小写不敏感。
//   - 行缺少某列时按 NULL 参与比较和筛选，不修改快照；导出的缺字段仍为空。
//   - 排序稳定：同值行保持快照原始顺序。
//   - 快照本体只读，视图只维护顺序与子集。
package result

import (
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"
	"time"

	"opstool/internal/core"
)

// RowID 返回快照内第 i 行（原始顺序）的稳定行标识。
func RowID(i int) string { return fmt.Sprintf("r%d", i) }

// SortKey 描述一个排序列。
type SortKey struct {
	Column int  `json:"column"`
	Desc   bool `json:"desc"`
}

// CompareOp 是筛选比较符。
type CompareOp string

const (
	OpEq        CompareOp = "eq"
	OpNe        CompareOp = "ne"
	OpContains  CompareOp = "contains"
	OpPrefix    CompareOp = "prefix"
	OpGt        CompareOp = "gt"
	OpGe        CompareOp = "ge"
	OpLt        CompareOp = "lt"
	OpLe        CompareOp = "le"
	OpIsNull    CompareOp = "is-null"
	OpIsNotNull CompareOp = "is-not-null"
)

// Filter 描述一个筛选条件。
type Filter struct {
	Column int       `json:"column"`
	Op     CompareOp `json:"op"`
	Value  string    `json:"value"`
}

// PageRow 是视图输出的行：稳定标识 + 当前顺序位置 + 单元数据。
type PageRow struct {
	RowID string   `json:"rowId"`
	Index int      `json:"index"` // 原始快照行号
	Cells core.Row `json:"cells"`
}

// View 是快照的排序/筛选视图。
type View struct {
	snap  *core.ResultSnapshot
	order []int // 当前顺序（指向快照行号）
}

// New 基于快照创建视图；初始顺序与快照一致。
func New(snap *core.ResultSnapshot) *View {
	v := &View{snap: snap}
	v.Reset()
	return v
}

// Total 返回当前视图内的行数（筛选后）。
func (v *View) Total() int { return len(v.order) }

// Columns 返回列定义。
func (v *View) Columns() []core.Column { return v.snap.Columns }

// Snapshot 返回底层快照（只读）。
func (v *View) Snapshot() *core.ResultSnapshot { return v.snap }

// Reset 恢复快照原始顺序并清除筛选。
func (v *View) Reset() {
	v.order = make([]int, len(v.snap.Rows))
	for i := range v.order {
		v.order[i] = i
	}
}

// Sort 按多列稳定排序；非法列号返回 ErrInvalid。
func (v *View) Sort(keys []SortKey) error {
	for _, k := range keys {
		if k.Column < 0 || k.Column >= len(v.snap.Columns) {
			return core.NewError(core.ErrInvalid, "result.sort", "排序列不存在", nil)
		}
	}
	if len(keys) == 0 {
		return nil
	}
	// 等价数值与时间共享秩，避免排序比较器重复解析文本。
	ranksByKey := make([][]int, len(keys))
	for keyIndex, key := range keys {
		typeName := v.snap.Columns[key.Column].TypeName
		unique := make(map[sortCellKey]int)
		values := make([]preparedSortValue, 0)
		ranks := make([]int, len(v.order))
		for position, rowIndex := range v.order {
			cell := cellAt(v.snap.Rows[rowIndex], key.Column)
			cellKey := sortCellKey{text: cell.Text, null: cell.Value == nil}
			valueIndex, ok := unique[cellKey]
			if !ok {
				valueIndex = len(values)
				unique[cellKey] = valueIndex
				values = append(values, prepareSortValue(cell, typeName))
			}
			ranks[position] = valueIndex
		}
		valueOrder := make([]int, len(values))
		for i := range valueOrder {
			valueOrder[i] = i
		}
		sort.Slice(valueOrder, func(i, j int) bool {
			return comparePreparedSortValues(values[valueOrder[i]], values[valueOrder[j]]) < 0
		})
		equivalenceRanks := make([]int, len(values))
		rank := 0
		for i, valueIndex := range valueOrder {
			if i > 0 && comparePreparedSortValues(values[valueOrder[i-1]], values[valueIndex]) != 0 {
				rank++
			}
			equivalenceRanks[valueIndex] = rank
		}
		for position := range ranks {
			ranks[position] = equivalenceRanks[ranks[position]]
		}
		ranksByKey[keyIndex] = ranks
	}
	sort.Stable(rankedOrder{order: v.order, ranks: ranksByKey, keys: keys})
	return nil
}

type rankedOrder struct {
	order []int
	ranks [][]int
	keys  []SortKey
}

func (r rankedOrder) Len() int { return len(r.order) }

func (r rankedOrder) Less(x, y int) bool {
	for keyIndex, key := range r.keys {
		left, right := r.ranks[keyIndex][x], r.ranks[keyIndex][y]
		if left == right {
			continue
		}
		if key.Desc {
			return left > right
		}
		return left < right
	}
	return false
}

func (r rankedOrder) Swap(x, y int) {
	r.order[x], r.order[y] = r.order[y], r.order[x]
	for _, ranks := range r.ranks {
		ranks[x], ranks[y] = ranks[y], ranks[x]
	}
}

type sortCellKey struct {
	text string
	null bool
}

type preparedSortValue struct {
	text      string
	null      bool
	numeric   decimalValue
	numericOK bool
	instant   time.Time
	instantOK bool
}

func prepareSortValue(cell core.Cell, typeName string) preparedSortValue {
	value := preparedSortValue{text: cell.Text, null: cell.Value == nil}
	if value.null {
		return value
	}
	if isNumericType(typeName) {
		value.numeric, value.numericOK = parseDecimal(cell.Text)
	} else if isTimeTypeCell(typeName, cell) {
		value.instant, value.instantOK = parseTime(cell.Text)
	}
	return value
}

func comparePreparedSortValues(a, b preparedSortValue) int {
	switch {
	case a.null && b.null:
		return 0
	case a.null:
		return -1
	case b.null:
		return 1
	}
	if a.numericOK && b.numericOK {
		return a.numeric.compare(b.numeric)
	}
	if a.numericOK {
		return -1
	}
	if b.numericOK {
		return 1
	}
	if a.instantOK && b.instantOK {
		return a.instant.Compare(b.instant)
	}
	if a.instantOK {
		return -1
	}
	if b.instantOK {
		return 1
	}
	return strings.Compare(a.text, b.text)
}

// Filter 串联追加筛选（作用于当前顺序的子集）。
func (v *View) Filter(filters []Filter) error {
	for _, f := range filters {
		if f.Column < 0 || f.Column >= len(v.snap.Columns) {
			return core.NewError(core.ErrInvalid, "result.filter", "筛选取不存在", nil)
		}
	}
	typeName := func(col int) string {
		if col < len(v.snap.Columns) {
			return v.snap.Columns[col].TypeName
		}
		return ""
	}
	kept := v.order[:0]
	for _, rowIdx := range v.order {
		ok := true
		for _, f := range filters {
			if !MatchCell(cellAt(v.snap.Rows[rowIdx], f.Column), typeName(f.Column), f) {
				ok = false
				break
			}
		}
		if ok {
			kept = append(kept, rowIdx)
		}
	}
	v.order = kept
	return nil
}

// Page 返回当前顺序中 [offset, offset+limit) 的行；
// 越界收敛：offset<0 归零，超尾返回空，limit<=0 返回空。
func (v *View) Page(offset, limit int) []PageRow {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || offset >= len(v.order) {
		return nil
	}
	end := len(v.order)
	if limit < len(v.order)-offset {
		end = offset + limit
	}
	out := make([]PageRow, 0, end-offset)
	for _, rowIdx := range v.order[offset:end] {
		out = append(out, PageRow{
			RowID: RowID(rowIdx),
			Index: rowIdx,
			Cells: v.snap.Rows[rowIdx],
		})
	}
	return out
}

// Rows 返回当前顺序的全部行（导出使用，G12）。
func (v *View) Rows() []PageRow {
	if len(v.order) == 0 {
		return nil
	}
	return v.Page(0, len(v.order))
}

// Order 返回当前可见行序的副本，避免导出前构造 PageRow 数组。
func (v *View) Order() []int {
	out := make([]int, len(v.order))
	copy(out, v.order)
	return out
}

// RowIndexOf 报告 RowID 在当前顺序中的位置（显示行号）。
func (v *View) RowIndexOf(id string) (int, bool) {
	for pos, rowIdx := range v.order {
		if RowID(rowIdx) == id {
			return pos, true
		}
	}
	return -1, false
}

func cellAt(row core.Row, column int) core.Cell {
	if column < 0 || column >= len(row) {
		return core.Cell{}
	}
	return row[column]
}

// CompareCells 冻结比较规则：
// NULL < 一切；数值列按精确十进制比较；时间列按实际时刻比较。
// 可解析值小于不可解析值，不可解析值按 UTF-8 字节序比较。
// 返回 -1/0/1。
func CompareCells(a, b core.Cell, typeName string) int {
	aNull, bNull := a.Value == nil, b.Value == nil
	switch {
	case aNull && bNull:
		return 0
	case aNull:
		return -1 // NULL 恒为最小
	case bNull:
		return 1
	}
	if isNumericType(typeName) {
		return compareNumericTextTotal(a.Text, b.Text)
	}
	if isTimeTypeCell(typeName, a) {
		return compareTimeText(a.Text, b.Text)
	}
	return strings.Compare(a.Text, b.Text)
}

// MatchCell 冻结筛选规则：NULL 只响应 IsNull/IsNotNull；
// 文本类匹配默认大小写不敏感；数值与时间的关系比较沿用排序总序，
// 可解析时间等值按实际时刻，不可解析文本等值保留大小写不敏感。
func MatchCell(c core.Cell, typeName string, f Filter) bool {
	switch f.Op {
	case OpIsNull:
		return c.Value == nil
	case OpIsNotNull:
		return c.Value != nil
	}
	if c.Value == nil {
		return false // NULL 与具体值比较一律不匹配
	}
	switch f.Op {
	case OpEq, OpNe:
		if isNumericType(typeName) {
			if cmp, ok := compareNumericText(c.Text, f.Value); ok {
				if f.Op == OpEq {
					return cmp == 0
				}
				return cmp != 0
			}
		}
		if isTimeTypeCell(typeName, c) {
			at, aok := parseTime(c.Text)
			bt, bok := parseTime(f.Value)
			if aok && bok {
				cmp := at.Compare(bt)
				if f.Op == OpEq {
					return cmp == 0
				}
				return cmp != 0
			}
		}
		eq := strings.EqualFold(c.Text, f.Value)
		if f.Op == OpEq {
			return eq
		}
		return !eq
	case OpContains:
		return strings.Contains(strings.ToLower(c.Text), strings.ToLower(f.Value))
	case OpPrefix:
		return strings.HasPrefix(strings.ToLower(c.Text), strings.ToLower(f.Value))
	case OpGt, OpGe, OpLt, OpLe:
		var cmp int
		switch {
		case isNumericType(typeName):
			cmp = compareNumericTextTotal(c.Text, f.Value)
		case isTimeTypeCell(typeName, c):
			cmp = compareTimeText(c.Text, f.Value)
		default:
			cmp = strings.Compare(c.Text, f.Value)
		}
		switch f.Op {
		case OpGt:
			return cmp > 0
		case OpGe:
			return cmp >= 0
		case OpLt:
			return cmp < 0
		case OpLe:
			return cmp <= 0
		}
	}
	return false
}

func isNumericType(typeName string) bool {
	typeName = strings.ToLower(typeName)
	switch {
	case strings.HasPrefix(typeName, "int"), strings.HasPrefix(typeName, "float"),
		strings.HasPrefix(typeName, "numeric"), strings.HasPrefix(typeName, "decimal"),
		typeName == "bigint", typeName == "serial", typeName == "bigserial", typeName == "money", typeName == "smallmoney", typeName == "oid":
		return true
	}
	return false
}

func isTimeTypeCell(typeName string, cell core.Cell) bool {
	if strings.EqualFold(typeName, "timestamp") || strings.EqualFold(typeName, "rowversion") {
		if _, ok := cell.Value.([]byte); ok {
			return false
		}
	}
	return isTimeType(typeName)
}

func isTimeType(typeName string) bool {
	typeName = strings.ToLower(typeName)
	if typeName == "rowversion" {
		return false
	}
	return typeName == "date" || typeName == "time" || typeName == "datetime" ||
		typeName == "datetime2" || typeName == "smalldatetime" || typeName == "datetimeoffset" ||
		typeName == "interval" || strings.HasPrefix(typeName, "timestamp") || strings.HasPrefix(typeName, "timestamptz")
}

func compareTimeText(a, b string) int {
	at, aok := parseTime(a)
	bt, bok := parseTime(b)
	switch {
	case aok && bok:
		return at.Compare(bt)
	case aok:
		return -1
	case bok:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func compareNumericText(a, b string) (int, bool) {
	av, aok := parseDecimal(a)
	if !aok {
		return 0, false
	}
	bv, bok := parseDecimal(b)
	if !bok {
		return 0, false
	}
	return av.compare(bv), true
}

func compareNumericTextTotal(a, b string) int {
	av, aok := parseDecimal(a)
	bv, bok := parseDecimal(b)
	if aok && bok {
		return av.compare(bv)
	}
	switch {
	case aok && !bok:
		return -1
	case !aok && bok:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

type decimalValue struct {
	negative bool
	zero     bool
	whole    string
	frac     string
	order    int64
	orderBig *big.Int
}

func parseDecimal(text string) (decimalValue, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return decimalValue{}, false
	}
	negative := false
	if text[0] == '+' || text[0] == '-' {
		negative = text[0] == '-'
		text = text[1:]
		if text == "" {
			return decimalValue{}, false
		}
	}
	mantissa := text
	var exponent int64
	var exponentBig *big.Int
	if index := strings.IndexAny(text, "eE"); index >= 0 {
		mantissa = text[:index]
		exponentText := text[index+1:]
		parsed, err := strconv.ParseInt(exponentText, 10, 64)
		if err == nil {
			exponent = parsed
		} else {
			if !isDecimalExponent(exponentText) {
				return decimalValue{}, false
			}
			exponentBig, _ = new(big.Int).SetString(exponentText, 10)
		}
	}
	if strings.Count(mantissa, ".") > 1 {
		return decimalValue{}, false
	}
	whole, frac := mantissa, ""
	if index := strings.IndexByte(mantissa, '.'); index >= 0 {
		whole, frac = mantissa[:index], mantissa[index+1:]
	}
	if whole == "" && frac == "" {
		return decimalValue{}, false
	}
	for i := 0; i < len(mantissa); i++ {
		if c := mantissa[i]; c != '.' && (c < '0' || c > '9') {
			return decimalValue{}, false
		}
	}

	originalFracLen := len(frac)
	whole = strings.TrimLeft(whole, "0")
	if whole == "" {
		frac = strings.TrimLeft(frac, "0")
	}
	if whole == "" && frac == "" {
		return decimalValue{zero: true}, true
	}

	trimmedFrac := strings.TrimRight(frac, "0")
	removed := len(frac) - len(trimmedFrac)
	frac = trimmedFrac
	if whole != "" && frac == "" {
		trimmedWhole := strings.TrimRight(whole, "0")
		removed += len(whole) - len(trimmedWhole)
		whole = trimmedWhole
	}
	value := decimalValue{
		negative: negative,
		whole:    whole,
		frac:     frac,
	}
	digits := int64(len(whole) + len(frac))
	fraction := int64(originalFracLen)
	trimmed := int64(removed)
	if exponentBig != nil {
		value.orderBig = decimalOrder(exponent, exponentBig, digits, fraction, trimmed)
		return value, true
	}
	order, ok := addInt64(exponent, digits)
	if ok {
		order, ok = subInt64(order, fraction)
	}
	if ok {
		order, ok = addInt64(order, trimmed)
	}
	if ok {
		value.order = order
	} else {
		value.orderBig = decimalOrder(exponent, nil, digits, fraction, trimmed)
	}
	return value, true
}

func isDecimalExponent(text string) bool {
	if text == "" {
		return false
	}
	index := 0
	if text[0] == '+' || text[0] == '-' {
		index++
	}
	start := index
	for index < len(text) && text[index] >= '0' && text[index] <= '9' {
		index++
	}
	return index > start && index == len(text)
}

func decimalOrder(exponent int64, exponentBig *big.Int, digits, fraction, trimmed int64) *big.Int {
	order := new(big.Int)
	if exponentBig != nil {
		order.Set(exponentBig)
	} else {
		order.SetInt64(exponent)
	}
	order.Add(order, big.NewInt(digits))
	order.Sub(order, big.NewInt(fraction))
	order.Add(order, big.NewInt(trimmed))
	return order
}

func addInt64(a, b int64) (int64, bool) {
	const maxInt64 = int64(1<<63 - 1)
	const minInt64 = -maxInt64 - 1
	if b > 0 && a > maxInt64-b || b < 0 && a < minInt64-b {
		return 0, false
	}
	return a + b, true
}

func subInt64(a, b int64) (int64, bool) {
	const maxInt64 = int64(1<<63 - 1)
	const minInt64 = -maxInt64 - 1
	if b > 0 && a < minInt64+b || b < 0 && a > maxInt64+b {
		return 0, false
	}
	return a - b, true
}

func compareDecimalOrder(a, b decimalValue) int {
	switch {
	case a.orderBig != nil && b.orderBig != nil:
		return a.orderBig.Cmp(b.orderBig)
	case a.orderBig != nil:
		return -big.NewInt(b.order).Cmp(a.orderBig)
	case b.orderBig != nil:
		return big.NewInt(a.order).Cmp(b.orderBig)
	case a.order < b.order:
		return -1
	case a.order > b.order:
		return 1
	default:
		return 0
	}
}

func (a decimalValue) compare(b decimalValue) int {
	if a.zero || b.zero {
		switch {
		case a.zero && b.zero:
			return 0
		case a.zero:
			if b.negative {
				return 1
			}
			return -1
		default:
			if a.negative {
				return -1
			}
			return 1
		}
	}
	if a.negative != b.negative {
		if a.negative {
			return -1
		}
		return 1
	}
	cmp := compareDecimalOrder(a, b)
	if cmp == 0 {
		length := max(len(a.whole)+len(a.frac), len(b.whole)+len(b.frac))
		for i := 0; i < length; i++ {
			left, right := a.digit(i), b.digit(i)
			if left < right {
				cmp = -1
				break
			}
			if left > right {
				cmp = 1
				break
			}
		}
	}
	if a.negative {
		return -cmp
	}
	return cmp
}

func (a decimalValue) digit(index int) byte {
	if index >= len(a.whole)+len(a.frac) {
		return '0'
	}
	if index < len(a.whole) {
		return a.whole[index]
	}
	return a.frac[index-len(a.whole)]
}

var timeFormats = []string{
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02T15:04:05Z07:00",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02",
}

func parseTime(text string) (time.Time, bool) {
	text = strings.TrimSpace(text)
	for _, layout := range timeFormats {
		if ts, err := time.Parse(layout, text); err == nil {
			return ts, true
		}
	}
	return time.Time{}, false
}
