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
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"opstool/internal/core/sqlident"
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
	if sqlident.Normalize(dialect) == sqlident.MySQL {
		return "'" + strings.ReplaceAll(value, `\`, `\\`) + "'"
	}
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// BuildInsertBatches 按行数上限生成多值 INSERT；Oracle 使用 INSERT ALL。
func BuildInsertBatches(dialect, schema, table string, columns []string, rows [][]string, batchRows int) []string {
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
	for start := 0; start < len(rows); start += batchRows {
		end := min(len(rows), start+batchRows)
		var b strings.Builder
		if oracle {
			b.WriteString("INSERT ALL\n")
			for _, row := range rows[start:end] {
				b.WriteString("  INTO " + quotedTable + " (" + strings.Join(quotedCols, ", ") + ") VALUES (")
				vals := make([]string, len(columns))
				for i := range columns {
					v := ""
					if i < len(row) {
						v = row[i]
					}
					vals[i] = InsertSQLValue(dialect, v, false)
				}
				b.WriteString(strings.Join(vals, ", ") + ")\n")
			}
			b.WriteString("SELECT 1 FROM dual;\n")
		} else {
			b.WriteString("INSERT INTO " + quotedTable + " (" + strings.Join(quotedCols, ", ") + ") VALUES\n")
			for i, row := range rows[start:end] {
				vals := make([]string, len(columns))
				for j := range columns {
					v := ""
					if j < len(row) {
						v = row[j]
					}
					vals[j] = InsertSQLValue(dialect, v, false)
				}
				b.WriteString("(" + strings.Join(vals, ", ") + ")")
				if i != end-start-1 {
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
	line := 0
	for {
		row, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return header, err
		}
		line++
		if line == 1 && firstRowHeader {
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
	for _, f := range zr.File {
		if f.Name == "xl/_rels/workbook.xml.rels" {
			data, _ := readZipFile(f)
			var doc struct {
				Relationships []struct {
					ID     string `xml:"Id,attr"`
					Target string `xml:"Target,attr"`
				} `xml:"Relationship"`
			}
			xml.Unmarshal(data, &doc)
			for _, r := range doc.Relationships {
				target := strings.TrimPrefix(r.Target, "/xl/")
				rels[r.ID] = "xl/" + target
			}
		}
	}
	var sheets []XLSXSheet
	for _, f := range zr.File {
		if f.Name != "xl/workbook.xml" {
			continue
		}
		data, _ := readZipFile(f)
		var doc struct {
			Sheets []struct {
				Name string `xml:"name,attr"`
				RID  string `xml:"id,attr"`
			} `xml:"sheets>sheet"`
		}
		xml.Unmarshal(data, &doc)
		for _, s := range doc.Sheets {
			sheets = append(sheets, XLSXSheet{Name: s.Name, Path: rels[s.RID]})
		}
	}
	if len(sheets) == 0 {
		sheets = append(sheets, XLSXSheet{Name: "Sheet1", Path: "xl/worksheets/sheet1.xml"})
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
	var shared []string
	var sheetFile *zip.File
	sheets, _ := XLSXSheets(path)
	sheetPath := ""
	for _, s := range sheets {
		if sheet == "" || s.Name == sheet {
			sheetPath = s.Path
			break
		}
	}
	for _, f := range zr.File {
		switch f.Name {
		case "xl/sharedStrings.xml":
			data, _ := readZipFile(f)
			var doc struct {
				SI []struct {
					T string `xml:"t"`
					R []struct {
						T string `xml:"t"`
					} `xml:"r"`
				} `xml:"si"`
			}
			xml.Unmarshal(data, &doc)
			for _, si := range doc.SI {
				text := si.T
				for _, r := range si.R {
					text += r.T
				}
				shared = append(shared, text)
			}
		default:
			if f.Name == sheetPath {
				sheetFile = f
			}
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
	inCell, inValue := false, false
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
				cur = nil
			case "c":
				cellType = ""
				cellValue = ""
				for _, a := range t.Attr {
					if a.Name.Local == "t" {
						cellType = a.Value
					}
				}
				inCell = true
			case "v":
				inValue = true
			case "t":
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
					if idx, err := strconv.Atoi(strings.TrimSpace(cellValue)); err == nil && idx >= 0 && idx < len(shared) {
						cellValue = shared[idx]
					}
				}
				cur = append(cur, cellValue)
				inCell = false
			case "row":
				line++
				if line == 1 && len(cur) > 0 {
					header = cleanHeaders(cur)
					cur = nil
					continue
				}
				if len(cur) > 0 {
					if err := fn(cur, line); err != nil {
						return header, err
					}
				}
				cur = nil
			}
		}
	}
	_ = inCell
	return header, nil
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

// errPreviewComplete 仅用于在凑满预览行数后提前结束流式读取。
var errPreviewComplete = errors.New("preview complete")

// CSVStream 是已探测编码和分隔符的 CSV 逐行读取器；Close 释放文件。
type CSVStream struct {
	file     *os.File
	reader   io.Reader
	Delim    rune
	Encoding string
}

// OpenCSVStream 探测编码/分隔符并返回可按行读取的流。GB18030 使用流式解码，
// 不会为预览或导入把整个文件读入内存。
func OpenCSVStream(path string) (*CSVStream, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	sample := make([]byte, 64*1024)
	n, err := io.ReadFull(f, sample)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		f.Close()
		return nil, err
	}
	sample = sample[:n]
	text, enc := DecodeBytes(sample)
	delim := DetectDelimiter(text)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	var reader io.Reader = f
	if enc == "GB18030" {
		reader = transform.NewReader(f, simplifiedchinese.GB18030.NewDecoder())
	}
	return &CSVStream{file: f, reader: reader, Delim: delim, Encoding: enc}, nil
}

// Read 逐行回调（首行作为表头跳过），返回表头。
func (s *CSVStream) Read(fn func(row []string, line int) error) ([]string, error) {
	return StreamCSV(s.reader, s.Delim, true, fn)
}

// Close 关闭底层文件。
func (s *CSVStream) Close() error { return s.file.Close() }

// ImportCSVFile 打开 CSV 并按探测编码/分隔符流式回填前 50 行用于预览。
func ImportCSVFile(path string) (headers []string, preview [][]string, enc string, delim rune, err error) {
	stream, err := OpenCSVStream(path)
	if err != nil {
		return nil, nil, "", 0, err
	}
	defer stream.Close()
	headers, err = stream.Read(func(row []string, _ int) error {
		if len(preview) >= 50 {
			return errPreviewComplete
		}
		preview = append(preview, append([]string(nil), row...))
		return nil
	})
	if errors.Is(err, errPreviewComplete) {
		err = nil
	}
	return headers, preview, stream.Encoding, stream.Delim, err
}

// PreviewImport 读取 CSV/XLSX 前 limit 行，返回表头、预览行、分隔符和编码。
// XLSX 的 sheet 为空时读取第一张工作表。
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
	if strings.HasSuffix(strings.ToLower(path), ".xlsx") {
		headers, err = StreamXLSX(path, sheet, collect)
	} else {
		var stream *CSVStream
		stream, err = OpenCSVStream(path)
		if err == nil {
			defer stream.Close()
			delim, encoding = stream.Delim, stream.Encoding
			headers, err = stream.Read(collect)
		}
	}
	if errors.Is(err, errPreviewComplete) {
		err = nil
	}
	return
}

// EnsureDir 为导出路径确保目录存在。
func EnsureDir(path string) error { return os.MkdirAll(filepath.Dir(path), 0o755) }
