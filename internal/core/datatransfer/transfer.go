// Package datatransfer implements streaming import/export primitives (CSV/XLSX/INSERT).
package datatransfer

import (
	"archive/zip"
	"bufio"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqlident"
)

const (
	xlsxMaxColumns           = 1 << 14
	xlsxMaxRows              = 1 << 20
	xlsxMaxSharedStringBytes = 32 << 20
	xlsxMaxSharedStringCount = 1 << 20
	xlsxMaxSharedStringXML   = 64 << 20
)

// DetectDelimiter 根据样本行探测分隔符（默认逗号）。
func DetectDelimiter(sample string) rune {
	counts := map[rune]int{',': 0, '\t': 0, ';': 0, '|': 0}
	inQuote := false
	for _, r := range sample {
		if r == '"' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if _, ok := counts[r]; ok {
			counts[r]++
		}
	}
	best, max := ',', -1
	for _, r := range []rune{',', '\t', ';', '|'} {
		if counts[r] > max {
			best, max = r, counts[r]
		}
	}
	return best
}

// DecodeBytes 自动识别 UTF-8 / BOM / GB18030。
func DecodeBytes(data []byte) (string, string) { return sqlident.DecodeScript(data) }

// ColumnType 内部推断类别。
type ColumnType int

const (
	TypeEmpty ColumnType = iota
	TypeInteger
	TypeDecimal
	TypeDate
	TypeDateTime
	TypeText
)

// InferColumnType 根据样本值推断类型（保守：前导零/超长数字判文本）。
func InferColumnType(values []string) ColumnType {
	if len(values) == 0 {
		return TypeText
	}
	allInt, allDec, allDate, allDateTime := true, true, true, true
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if !isSafeInt(v) {
			allInt = false
		}
		if !strings.ContainsAny(v, ".eE") {
			allDec = false
		} else if _, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", ""), 64); err != nil {
			allDec = false
		}
		if !isDate(v) {
			allDate = false
		}
		if !isDateTime(v) {
			allDateTime = false
		}
	}
	switch {
	case allDateTime:
		return TypeDateTime
	case allDate:
		return TypeDate
	case allInt:
		return TypeInteger
	case allDec:
		return TypeDecimal
	}
	return TypeText
}

func isSafeInt(v string) bool {
	if strings.HasPrefix(v, "0") && len(v) > 1 {
		return false // 前导零编号按文本
	}
	if strings.HasPrefix(v, "+") || strings.HasPrefix(v, "-") {
		v = v[1:]
	}
	if v == "" {
		return false
	}
	for _, r := range v {
		if r < '0' || r > '9' {
			return false
		}
	}
	// 超过 11 位纯数字（订单号/身份证/卡号）保守按文本，避免精度与前导零问题。
	return len(v) <= 11
}

func isDate(v string) bool {
	for _, layout := range []string{"2006-01-02", "2006/01/02", "20060102"} {
		if _, err := time.Parse(layout, v); err == nil {
			return true
		}
	}
	return false
}

func isDateTime(v string) bool {
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", time.RFC3339} {
		if _, err := time.Parse(layout, v); err == nil {
			return true
		}
	}
	return false
}

// ColumnSQLType 将推断类别映射为方言类型。
func ColumnSQLType(dialect string, ct ColumnType, maxLen int) string {
	if maxLen < 1 {
		maxLen = 1
	}
	switch sqlident.Normalize(dialect) {
	case sqlident.MSSQL:
		switch ct {
		case TypeInteger:
			return "BIGINT"
		case TypeDecimal:
			return "DECIMAL(18,4)"
		case TypeDate:
			return "DATE"
		case TypeDateTime:
			return "DATETIME2"
		}
		if maxLen > 4000 {
			return "NVARCHAR(MAX)"
		}
		return fmt.Sprintf("NVARCHAR(%d)", min(4000, maxLen*2+20))
	case sqlident.MySQL:
		switch ct {
		case TypeInteger:
			return "BIGINT"
		case TypeDecimal:
			return "DECIMAL(18,4)"
		case TypeDate:
			return "DATE"
		case TypeDateTime:
			return "DATETIME"
		}
		return fmt.Sprintf("VARCHAR(%d)", min(4000, maxLen+20))
	case sqlident.Oracle:
		switch ct {
		case TypeInteger:
			return "NUMBER(19)"
		case TypeDecimal:
			return "NUMBER(18,4)"
		case TypeDate:
			return "DATE"
		case TypeDateTime:
			return "TIMESTAMP"
		}
		return "VARCHAR2(4000)"
	default:
		switch ct {
		case TypeInteger:
			return "BIGINT"
		case TypeDecimal:
			return "NUMERIC(18,4)"
		case TypeDate:
			return "DATE"
		case TypeDateTime:
			return "TIMESTAMP"
		}
		return "TEXT"
	}
}

// ParamsLimit 返回单语句参数上限（SQL Server 2100，其他保守值）。
func ParamsLimit(dialect string) int {
	if sqlident.Normalize(dialect) == sqlident.MSSQL {
		return 2100
	}
	return 65535
}

// BatchRowsForParams 动态收敛每批行数，避免参数超限。
func BatchRowsForParams(cols int, dialect string, requested int) int {
	if cols <= 0 {
		return 1
	}
	limit := ParamsLimit(dialect) - 100 // 预留余量
	if sqlident.Normalize(dialect) == sqlident.MSSQL {
		limit = 2000
	}
	rows := limit / cols
	if rows < 1 {
		rows = 1
	}
	if requested > 0 && requested < rows {
		rows = requested
	}
	return rows
}

// CSVEscape 转义单个 CSV 字段。
func CSVEscape(value string, delim rune) string {
	needs := strings.ContainsRune(value, delim) || strings.ContainsAny(value, "\"\r\n")
	if needs {
		return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
	}
	return value
}

// CSVBatchWriter 流式写 CSV。
type CSVBatchWriter struct {
	w     *bufio.Writer
	delim rune
}

// NewCSVWriter 创建 CSV 写入器；bom 控制 UTF-8 BOM。
func NewCSVWriter(w io.Writer, delim rune, bom bool) *CSVBatchWriter {
	bw := bufio.NewWriterSize(w, 64*1024)
	if bom {
		bw.WriteString("\ufeff")
	}
	return &CSVBatchWriter{w: bw, delim: delim}
}

// WriteRow 写入一行。
func (c *CSVBatchWriter) WriteRow(values []string) error {
	parts := make([]string, len(values))
	for i, v := range values {
		parts[i] = CSVEscape(v, c.delim)
	}
	if _, err := c.w.WriteString(strings.Join(parts, string(c.delim)) + "\r\n"); err != nil {
		return err
	}
	return nil
}

// Flush 刷新缓冲。
func (c *CSVBatchWriter) Flush() error { return c.w.Flush() }

// InsertSQLValue 按方言转义值字面量。
func InsertSQLValue(dialect, value string, numeric bool) string {
	if value == "" {
		return "NULL"
	}
	if numeric {
		return value
	}
	return quoteInsertText(dialect, value)
}

func quoteInsertText(dialect, value string) string {
	if sqlident.Normalize(dialect) == sqlident.MySQL {
		value = strings.ReplaceAll(value, `\`, `\\`)
	}
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// BuildInsertBatches 按行数上限生成多值 INSERT；Oracle 使用 INSERT ALL。
func BuildInsertBatches(dialect, schema, table string, columns []string, rows [][]string, batchRows int) []string {
	return buildInsertBatches(dialect, schema, table, columns, len(rows), batchRows, func(i, j int) string {
		if j >= len(rows[i]) {
			return "NULL"
		}
		return InsertSQLValue(dialect, rows[i][j], false)
	})
}

// BuildInsertCellBatches preserves empty text and SQL NULL as distinct literals.
func BuildInsertCellBatches(dialect, schema, table string, columns []string, rows []core.Row, batchRows int) []string {
	prefix := ""
	if sqlident.Normalize(dialect) == sqlident.MSSQL {
		prefix = "N"
	}
	return buildInsertBatches(dialect, schema, table, columns, len(rows), batchRows, func(i, j int) string {
		if j >= len(rows[i]) || rows[i][j].Value == nil {
			return "NULL"
		}
		return prefix + quoteInsertText(dialect, rows[i][j].Text)
	})
}

func buildInsertBatches(dialect, schema, table string, columns []string, rowCount, batchRows int, literal func(int, int) string) []string {
	if batchRows < 1 {
		batchRows = 1
	}
	quotedTable := sqlident.QuoteQualified(dialect, schema, table)
	quotedCols := make([]string, len(columns))
	for i, c := range columns {
		quotedCols[i] = sqlident.QuoteIdent(dialect, c)
	}
	var out []string
	oracle := sqlident.Normalize(dialect) == sqlident.Oracle
	for start := 0; start < rowCount; start += batchRows {
		end := min(rowCount, start+batchRows)
		var b strings.Builder
		if oracle {
			b.WriteString("INSERT ALL\n")
			for i := start; i < end; i++ {
				b.WriteString("  INTO " + quotedTable + " (" + strings.Join(quotedCols, ", ") + ") VALUES (")
				vals := make([]string, len(columns))
				for j := range columns {
					vals[j] = literal(i, j)
				}
				b.WriteString(strings.Join(vals, ", ") + ")\n")
			}
			b.WriteString("SELECT 1 FROM dual;\n")
		} else {
			b.WriteString("INSERT INTO " + quotedTable + " (" + strings.Join(quotedCols, ", ") + ") VALUES\n")
			for i := start; i < end; i++ {
				vals := make([]string, len(columns))
				for j := range columns {
					vals[j] = literal(i, j)
				}
				b.WriteString("(" + strings.Join(vals, ", ") + ")")
				if i != end-1 {
					b.WriteString(",\n")
				} else {
					b.WriteString(";\n")
				}
			}
		}
		out = append(out, b.String())
	}
	return out
}

// StreamCSV 逐行读取 CSV（自动处理引号内换行）。
func StreamCSV(r io.Reader, delim rune, firstRowHeader bool, fn func(row []string, line int) error) ([]string, error) {
	cr := csv.NewReader(bufio.NewReaderSize(r, 64*1024))
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	var header []string
	record := 0
	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return header, err
		}
		record++
		line := record
		if len(row) > 0 {
			line, _ = cr.FieldPos(0)
		}
		if record == 1 && firstRowHeader {
			header = cleanHeaders(row)
			continue
		}
		if err := fn(row, line); err != nil {
			return header, err
		}
	}
	return header, nil
}

func cleanHeaders(row []string) []string {
	out := make([]string, len(row))
	for i, h := range row {
		h = strings.TrimPrefix(h, "\ufeff")
		out[i] = strings.TrimSpace(h)
	}
	return out
}

// XLSXSheet 工作表信息。
type XLSXSheet struct {
	Name string
	Path string
}

// XLSXSheets 列出工作簿中的工作表。
func XLSXSheets(path string) ([]XLSXSheet, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	rels := map[string]string{}
	var workbook []byte
	for _, f := range zr.File {
		switch f.Name {
		case "xl/_rels/workbook.xml.rels":
			data, err := readZipFile(f)
			if err != nil {
				return nil, err
			}
			var doc struct {
				Relationships []struct {
					ID     string `xml:"Id,attr"`
					Target string `xml:"Target,attr"`
				} `xml:"Relationship"`
			}
			if err := xml.Unmarshal(data, &doc); err != nil {
				return nil, err
			}
			for _, r := range doc.Relationships {
				target := strings.TrimSpace(r.Target)
				if strings.HasPrefix(target, "/") {
					target = strings.TrimPrefix(target, "/")
				} else {
					target = pathpkg.Join("xl", target)
				}
				rels[r.ID] = pathpkg.Clean(target)
			}
		case "xl/workbook.xml":
			workbook, err = readZipFile(f)
			if err != nil {
				return nil, err
			}
		}
	}
	if workbook == nil {
		return nil, fmt.Errorf("XLSX 缺少 workbook.xml")
	}
	var doc struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			RID  string `xml:"id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(workbook, &doc); err != nil {
		return nil, err
	}
	if len(doc.Sheets) == 0 {
		return nil, fmt.Errorf("XLSX 没有工作表")
	}
	sheets := make([]XLSXSheet, 0, len(doc.Sheets))
	for _, s := range doc.Sheets {
		target := rels[s.RID]
		if target == "" {
			return nil, fmt.Errorf("XLSX 工作表 %s 缺少关系路径", s.Name)
		}
		sheets = append(sheets, XLSXSheet{Name: s.Name, Path: target})
	}
	return sheets, nil
}

func readZipFile(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(rc)
}

// StreamXLSX 逐行读取工作表（一个 sheet），header 首行。
func StreamXLSX(path, sheet string, fn func(row []string, line int) error) ([]string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	shared, err := openXLSXSharedStrings(&zr.Reader)
	if err != nil {
		return nil, err
	}
	if shared != nil {
		defer shared.Close()
	}
	sheets, err := XLSXSheets(path)
	if err != nil {
		return nil, err
	}
	sheetPath := ""
	for _, s := range sheets {
		if sheet == "" || s.Name == sheet {
			sheetPath = s.Path
			break
		}
	}
	if sheetPath == "" {
		return nil, fmt.Errorf("找不到工作表 %s", sheet)
	}
	var sheetFile *zip.File
	for _, f := range zr.File {
		if f.Name == sheetPath {
			sheetFile = f
			break
		}
	}
	if sheetFile == nil {
		return nil, fmt.Errorf("找不到工作表 %s", sheet)
	}
	rc, err := sheetFile.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	dec := xml.NewDecoder(rc)
	var header []string
	line := 0
	var cur []string
	var cellType, cellValue string
	cellColumn := 0
	inValue := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return header, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				line++
				for _, a := range t.Attr {
					if a.Name.Local == "r" {
						n, err := strconv.Atoi(a.Value)
						if err != nil || n < 1 || n > xlsxMaxRows {
							return header, fmt.Errorf("XLSX 行号无效")
						}
						line = n
					}
				}
				if line > xlsxMaxRows {
					return header, fmt.Errorf("XLSX 行号无效")
				}
				cur = nil
			case "c":
				cellType = ""
				cellValue = ""
				cellColumn = len(cur)
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "t":
						cellType = a.Value
					case "r":
						column, ok := excelColumnIndex(a.Value)
						if !ok {
							return header, fmt.Errorf("XLSX 单元格坐标无效")
						}
						cellColumn = column
					}
				}
				if cellColumn >= xlsxMaxColumns {
					return header, fmt.Errorf("XLSX 单元格坐标无效")
				}
				if cellColumn >= len(cur) {
					cur = append(cur, make([]string, cellColumn-len(cur)+1)...)
				}
			case "v", "t":
				inValue = true
			}
		case xml.CharData:
			if inValue {
				cellValue += string(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v", "t":
				inValue = false
			case "c":
				if cellType == "s" {
					idx, err := strconv.Atoi(strings.TrimSpace(cellValue))
					if err != nil || shared == nil || idx < 0 {
						return header, fmt.Errorf("XLSX 共享字符串索引无效")
					}
					value, getErr := shared.Get(idx)
					if getErr != nil {
						return header, getErr
					}
					cellValue = value
				}
				cur[cellColumn] = cellValue
			case "row":
				if line == 1 {
					header = cleanHeaders(cur)
					cur = nil
					continue
				}
				if len(cur) < len(header) {
					cur = append(cur, make([]string, len(header)-len(cur))...)
				}
				if err := fn(cur, line); err != nil {
					return header, err
				}
				cur = nil
			}
		}
	}
	return header, nil
}

func readXLSXSharedStrings(zr *zip.Reader) ([]string, error) {
	return readXLSXSharedStringsBounded(zr, xlsxMaxSharedStringBytes, xlsxMaxSharedStringCount, xlsxMaxSharedStringXML)
}

func readXLSXSharedStringsBounded(zr *zip.Reader, maxBytes, maxCount, maxXMLBytes int) ([]string, error) {
	var file *zip.File
	for _, f := range zr.File {
		if f.Name == "xl/sharedStrings.xml" {
			file = f
			break
		}
	}
	if file == nil {
		return nil, nil
	}
	if file.UncompressedSize64 > uint64(maxXMLBytes) {
		return nil, fmt.Errorf("XLSX 共享字符串 XML 超出预算")
	}
	rc, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	limited := &xlsxBudgetReader{reader: rc, remaining: int64(maxXMLBytes)}
	dec := xml.NewDecoder(bufio.NewReaderSize(limited, 64*1024))
	var shared []string
	var current strings.Builder
	sharedBytes := 0
	inItem, inText, inPhonetic := false, false, false
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return shared, nil
		}
		if err != nil {
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			switch value.Name.Local {
			case "si":
				current.Reset()
				inItem = true
				inText = false
				inPhonetic = false
			case "rPh":
				inPhonetic = true
			case "t":
				inText = true
			}
		case xml.CharData:
			if inItem && inText && !inPhonetic {
				if sharedBytes+len(value) > maxBytes {
					return nil, fmt.Errorf("XLSX 共享字符串超出预算")
				}
				current.Write(value)
				sharedBytes += len(value)
			}
		case xml.EndElement:
			switch value.Name.Local {
			case "t":
				inText = false
			case "rPh":
				inPhonetic = false
			case "si":
				if len(shared) >= maxCount {
					return nil, fmt.Errorf("XLSX 共享字符串数量超出预算")
				}
				shared = append(shared, current.String())
				inItem = false
			}
		}
	}
}

type xlsxBudgetReader struct {
	reader    io.Reader
	remaining int64
}

func (r *xlsxBudgetReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.remaining <= 0 {
		var probe [1]byte
		n, err := r.reader.Read(probe[:])
		if n > 0 {
			return 0, fmt.Errorf("XLSX 共享字符串 XML 超出预算")
		}
		if err == io.EOF {
			return 0, io.EOF
		}
		if err != nil {
			return 0, err
		}
		return 0, fmt.Errorf("XLSX 共享字符串 XML 超出预算")
	}
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.reader.Read(p)
	r.remaining -= int64(n)
	return n, err
}

func excelColumnIndex(ref string) (int, bool) {
	column := 0
	index := 0
	for index < len(ref) {
		c := ref[index]
		if c >= 'A' && c <= 'Z' {
			column = column*26 + int(c-'A'+1)
		} else if c >= 'a' && c <= 'z' {
			column = column*26 + int(c-'a'+1)
		} else {
			break
		}
		if column > xlsxMaxColumns {
			return 0, false
		}
		index++
	}
	if index == 0 || index == len(ref) {
		return 0, false
	}
	row := 0
	for ; index < len(ref); index++ {
		c := ref[index]
		if c < '0' || c > '9' {
			return 0, false
		}
		row = row*10 + int(c-'0')
		if row > xlsxMaxRows {
			return 0, false
		}
	}
	if row < 1 {
		return 0, false
	}
	return column - 1, true
}

// WriteXLSXStream 流式写 XLSX：header + 逐行回调；长纯数字按文本写入。
func WriteXLSXStream(path, sheetName string, header []string, writeRows func(emit func(row []string) error) error) error {
	sheetName = sanitizeSheetName(sheetName)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	add := func(name string, fn func(io.Writer) error) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		return fn(w)
	}
	content := `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`
	if err := add("[Content_Types].xml", func(w io.Writer) error { _, err := io.WriteString(w, content); return err }); err != nil {
		return err
	}
	rels := `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`
	if err := add("_rels/.rels", func(w io.Writer) error { _, err := io.WriteString(w, rels); return err }); err != nil {
		return err
	}
	workbook := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="%s" sheetId="1" r:id="rId1"/></sheets></workbook>`, xmlEscape(sheetName))
	if err := add("xl/workbook.xml", func(w io.Writer) error { _, err := io.WriteString(w, workbook); return err }); err != nil {
		return err
	}
	wbRels := `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`
	if err := add("xl/_rels/workbook.xml.rels", func(w io.Writer) error { _, err := io.WriteString(w, wbRels); return err }); err != nil {
		return err
	}
	styles := `<?xml version="1.0" encoding="UTF-8"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="1"><fill><patternFill patternType="none"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf/></cellStyleXfs><cellXfs count="2"><xf fontId="0"/><xf fontId="1" applyFont="1"/></cellXfs></styleSheet>`
	if err := add("xl/styles.xml", func(w io.Writer) error { _, err := io.WriteString(w, styles); return err }); err != nil {
		return err
	}
	if err := add("xl/worksheets/sheet1.xml", func(w io.Writer) error {
		bw := bufio.NewWriterSize(w, 64*1024)
		defer bw.Flush()
		bw.WriteString(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><sheetData>`)
		rowIndex := 1
		writeRow := func(row []string, headerRow bool) error {
			bw.WriteString(fmt.Sprintf(`<row r="%d">`, rowIndex))
			for i, v := range row {
				ref := fmt.Sprintf("%s%d", excelColumn(i), rowIndex)
				if headerRow {
					bw.WriteString(`<c r="` + ref + `" t="inlineStr" s="1"><is><t>` + xmlEscape(v) + `</t></is></c>`)
					continue
				}
				if isLongDigits(v) {
					bw.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t>` + xmlEscape(v) + `</t></is></c>`)
				} else if _, err := strconv.ParseFloat(v, 64); err == nil && v != "" && !strings.HasPrefix(v, "0") && len(v) <= 15 {
					bw.WriteString(`<c r="` + ref + `"><v>` + xmlEscape(v) + `</v></c>`)
				} else {
					bw.WriteString(`<c r="` + ref + `" t="inlineStr"><is><t>` + xmlEscape(v) + `</t></is></c>`)
				}
			}
			bw.WriteString(`</row>`)
			rowIndex++
			return nil
		}
		if err := writeRow(header, true); err != nil {
			return err
		}
		if err := writeRows(func(row []string) error { return writeRow(row, false) }); err != nil {
			return err
		}
		bw.WriteString(`</sheetData></worksheet>`)
		return nil
	}); err != nil {
		return err
	}
	return zw.Close()
}

func sanitizeSheetName(name string) string {
	replacer := strings.NewReplacer(`:`, "_", `\`, "_", `/`, "_", `?`, "_", `*`, "_", `[`, "_", `]`, "_")
	name = strings.TrimSpace(replacer.Replace(name))
	if name == "" {
		name = "Sheet1"
	}
	if len([]rune(name)) > 31 {
		name = string([]rune(name)[:31])
	}
	return name
}

func isLongDigits(v string) bool {
	if len(v) <= 11 {
		return false
	}
	for _, r := range v {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func excelColumn(i int) string {
	name := ""
	for i >= 0 {
		name = string(rune('A'+i%26)) + name
		i = i/26 - 1
	}
	return name
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	return s
}

// errPreviewComplete 仅用于凑满预览行数后提前结束流式读取。
var errPreviewComplete = errors.New("preview complete")

// CSVStream 是已探测编码和分隔符的 CSV 逐行读取器；Close 释放文件。
type CSVStream struct {
	reader   io.ReadCloser
	Delim    rune
	Encoding string
}

// OpenCSVStream 探测编码/分隔符并返回可按行读取的 CSV 流。
func OpenCSVStream(path string) (*CSVStream, error) {
	source, err := resolveSourceOptions(SourceOptions{Path: path})
	if err != nil {
		return nil, err
	}
	if source.Format != FormatCSV {
		return nil, fmt.Errorf("不是 CSV 文件")
	}
	reader, err := openSourceReader(source)
	if err != nil {
		return nil, err
	}
	return &CSVStream{reader: reader, Delim: source.Delimiter, Encoding: source.Encoding}, nil
}

// Read 逐行回调（首行作为表头跳过），返回表头。
func (s *CSVStream) Read(fn func(row []string, line int) error) ([]string, error) {
	return StreamCSV(s.reader, s.Delim, true, fn)
}

// Close 关闭底层文件或解码器。
func (s *CSVStream) Close() error { return s.reader.Close() }

// PreviewImport 读取 CSV/XLSX 前 limit 行，返回表头、预览行、分隔符和编码。
func PreviewImport(path, sheet string, limit int) (headers []string, rows [][]string, delim rune, encoding string, err error) {
	if limit < 0 {
		limit = 0
	}
	collect := func(row []string, _ int) error {
		if len(rows) >= limit {
			return errPreviewComplete
		}
		rows = append(rows, append([]string(nil), row...))
		return nil
	}
	source, err := resolveSourceOptions(SourceOptions{Path: path, Sheet: sheet})
	if err != nil {
		return nil, nil, 0, "", err
	}
	switch source.Format {
	case FormatXLSX:
		headers, err = StreamXLSX(path, sheet, collect)
	default:
		stream, openErr := OpenCSVStream(path)
		if openErr != nil {
			return nil, nil, 0, "", openErr
		}
		defer stream.Close()
		delim, encoding = stream.Delim, stream.Encoding
		headers, err = stream.Read(collect)
	}
	if errors.Is(err, errPreviewComplete) {
		err = nil
	}
	return headers, rows, delim, encoding, err
}

// ImportCSVFile 打开 CSV，流式解析并只保留前 50 行用于预览。
func ImportCSVFile(path string) (headers []string, preview [][]string, enc string, delim rune, err error) {
	source, err := resolveSourceOptions(SourceOptions{Path: path})
	if err != nil {
		return nil, nil, "", 0, err
	}
	reader, err := openSourceReader(source)
	if err != nil {
		return nil, nil, "", 0, err
	}
	defer reader.Close()
	headers, err = StreamCSV(reader, source.Delimiter, true, func(row []string, line int) error {
		if len(preview) >= 50 {
			return errPreviewComplete
		}
		preview = append(preview, append([]string(nil), row...))
		return nil
	})
	if errors.Is(err, errPreviewComplete) {
		err = nil
	}
	return headers, preview, source.Encoding, source.Delimiter, err
}

// EnsureDir 为导出路径确保目录存在。
func EnsureDir(path string) error { return os.MkdirAll(filepath.Dir(path), 0o755) }
