package datatransfer

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"opstool/internal/core"
	"opstool/internal/core/sqlident"
)

const ImportPreviewByteLimit = 1 << 20

type SourceFormat uint8

const (
	FormatAuto SourceFormat = iota
	FormatCSV
	FormatXLSX
)

type ImportMode uint8

const (
	ModeCreate ImportMode = iota + 1
	ModeAppend
	ModeReplace
)

type EmptyStringMode uint8

const (
	EmptyAsNull EmptyStringMode = iota
	EmptyAsString
)

type TransactionMode uint8

const (
	TransactionFull TransactionMode = iota
	TransactionPerBatch
)

type SourceOptions struct {
	Path      string
	Format    SourceFormat
	Sheet     string
	Encoding  string
	Delimiter rune
}

type ColumnMapping struct {
	TargetColumn string
}

type NewColumn struct {
	Name      string
	Type      ColumnType
	MaxLength int
}

type PreflightOptions struct {
	Source       SourceOptions
	Target       core.Target
	Schema       string
	Table        string
	Mode         ImportMode
	Mapping      []ColumnMapping
	NewColumns   []NewColumn
	FirstDataRow int
	LastDataRow  int
	PreviewLimit int
	BatchRows    int
	EmptyStrings EmptyStringMode
	Transaction  TransactionMode
}

type TableColumn struct {
	Name       string
	TypeName   string
	Ordinal    int
	Nullable   bool
	HasDefault bool
	Identity   bool
	Generated  bool
	CanInsert  bool
}

type TableDescription struct {
	Exists  bool
	Kind    string
	Columns []TableColumn
}

type TargetInspector interface {
	InspectImportTable(ctx context.Context, target core.Target, secrets core.Secrets, schema, table string) (TableDescription, error)
}

type SourceFingerprint struct {
	Path            string
	Size            int64
	ModTimeUnixNano int64
	SHA256          string
}

type PreviewRow struct {
	SourceLine int
	Values     []string
}

type RowRange struct {
	First int
	Last  int
	Count int
}

type planSnapshot struct {
	Source           SourceFingerprint
	SourceOptions    SourceOptions
	Headers          []string
	Mapping          []ColumnMapping
	Columns          []string
	RowRange         RowRange
	Preview          []PreviewRow
	BlankRows        int
	Target           core.Target
	Schema           string
	Table            string
	Mode             ImportMode
	CreateSQL        string
	TableFingerprint string
	BatchRows        int
	EmptyStrings     EmptyStringMode
	Transaction      TransactionMode
}

// Plan is an immutable, content-bound import plan. Accessors return copies.
type Plan struct {
	id                [32]byte
	source            SourceOptions
	sourceFingerprint SourceFingerprint
	headers           []string
	mapping           []ColumnMapping
	columns           []string
	rowRange          RowRange
	preview           []PreviewRow
	blankRows         int
	target            core.Target
	schema            string
	table             string
	mode              ImportMode
	createSQL         string
	tableFingerprint  string
	batchRows         int
	emptyStrings      EmptyStringMode
	transaction       TransactionMode
}

type Confirmation struct {
	planID        [32]byte
	target        core.Target
	mode          ImportMode
	clearApproved bool
}

type columnAccumulator struct {
	kind      ColumnType
	seen      bool
	maxLength int
	hasNull   bool
}

func Preflight(ctx context.Context, inspector TargetInspector, secrets core.Secrets, options PreflightOptions) (*Plan, error) {
	if inspector == nil {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "缺少目标表检查器", nil)
	}
	if options.Target.ReadOnly {
		return nil, core.NewError(core.ErrPermission, "datatransfer.preflight", "只读目标不允许导入", nil)
	}
	if options.Target.Driver != core.DriverMSSQL && options.Target.Driver != core.DriverPostgres {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "导入仅支持 SQL Server 和 PostgreSQL", nil)
	}
	if strings.TrimSpace(options.Target.Database) == "" || strings.TrimSpace(options.Schema) == "" || strings.TrimSpace(options.Table) == "" {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "数据库、schema 和表名不能为空", nil)
	}
	if options.Mode != ModeCreate && options.Mode != ModeAppend && options.Mode != ModeReplace {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "导入模式无效", nil)
	}
	if options.Mode != ModeAppend && options.Transaction != TransactionFull {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "新建和清空导入必须使用完整事务", nil)
	}
	if options.Transaction != TransactionFull && options.Transaction != TransactionPerBatch {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "事务模式无效", nil)
	}
	if options.EmptyStrings != EmptyAsNull && options.EmptyStrings != EmptyAsString {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "空字符串模式无效", nil)
	}
	if options.FirstDataRow < 1 {
		options.FirstDataRow = 1
	}
	if options.LastDataRow > 0 && options.LastDataRow < options.FirstDataRow {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "导入行范围无效", nil)
	}
	if options.PreviewLimit <= 0 {
		options.PreviewLimit = 50
	}
	if options.PreviewLimit > 1000 {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight", "预览行数不能超过 1000", nil)
	}
	if options.BatchRows <= 0 {
		options.BatchRows = 500
	}

	source, err := resolveSourceOptions(options.Source)
	if err != nil {
		return nil, err
	}
	fingerprint, err := fingerprintSource(source.Path)
	if err != nil {
		return nil, err
	}
	headers, err := readSourceHeader(ctx, source)
	if err != nil {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.source", "源文件解析失败", err)
	}
	if len(headers) == 0 {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.source", "源文件没有表头", nil)
	}
	seenHeaders := make(map[string]int, len(headers))
	for i, header := range headers {
		if header == "" {
			return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.source", fmt.Sprintf("第 %d 列表头为空", i+1), nil)
		}
		if previous, exists := seenHeaders[header]; exists {
			return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.source", fmt.Sprintf("第 %d 列与第 %d 列表头重复", i+1, previous+1), nil)
		}
		seenHeaders[header] = i
	}
	if len(options.Mapping) != len(headers) {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "列映射数量必须与源列数一致", nil)
	}
	columns := make([]string, 0, len(options.Mapping))
	seenTargets := make(map[string]int, len(options.Mapping))
	for i, mapping := range options.Mapping {
		if mapping.TargetColumn == "" {
			continue
		}
		if previous, exists := seenTargets[mapping.TargetColumn]; exists {
			return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", fmt.Sprintf("第 %d 列与第 %d 列映射到同一目标列", i+1, previous+1), nil)
		}
		seenTargets[mapping.TargetColumn] = i
		columns = append(columns, mapping.TargetColumn)
	}
	if len(columns) == 0 {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "至少需要映射一列", nil)
	}
	if importParameterBudget(string(options.Target.Driver)) < len(columns) {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "目标列数超过单语句参数预算", nil)
	}

	accumulators := make([]columnAccumulator, len(headers))
	preview := make([]PreviewRow, 0, options.PreviewLimit)
	previewBytes := 0
	rowRange := RowRange{First: options.FirstDataRow}
	blankRows := 0
	dataRow := 0
	_, err = walkSource(ctx, source, func(row []string, line int) error {
		dataRow++
		if dataRow < options.FirstDataRow || (options.LastDataRow > 0 && dataRow > options.LastDataRow) {
			return nil
		}
		values, present, err := normalizeSourceRow(row, len(headers), line)
		if err != nil {
			return err
		}
		if allEmpty(values) {
			blankRows++
			return nil
		}
		rowRange.Last = dataRow
		rowRange.Count++
		if len(preview) < options.PreviewLimit {
			rowBytes := 0
			for _, value := range values {
				rowBytes += len(value)
			}
			if previewBytes+rowBytes <= ImportPreviewByteLimit {
				preview = append(preview, PreviewRow{SourceLine: line, Values: append([]string(nil), values...)})
				previewBytes += rowBytes
			}
		}
		for i := range values {
			accumulators[i].observe(values[i], present[i], options.EmptyStrings)
		}
		return nil
	})
	if err != nil {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.source", "源文件解析失败", err)
	}
	afterRead, err := fingerprintSource(source.Path)
	if err != nil {
		return nil, err
	}
	if afterRead.Size != fingerprint.Size || afterRead.SHA256 != fingerprint.SHA256 {
		return nil, core.NewError(core.ErrState, "datatransfer.preflight.source", "预检期间源文件发生变化，请重试", nil)
	}

	description, err := inspector.InspectImportTable(ctx, options.Target, secrets, options.Schema, options.Table)
	if err != nil {
		return nil, err
	}
	createSQL := ""
	if options.Mode == ModeCreate {
		if description.Exists {
			return nil, core.NewError(core.ErrState, "datatransfer.preflight.target", "目标表已存在，请重新预检", nil)
		}
		if rowRange.Count == 0 && len(options.NewColumns) == 0 {
			return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "空源新建表需要显式列类型", nil)
		}
		definitions, err := buildCreateColumns(options.Target.Driver, options.Mapping, columns, options.NewColumns, accumulators)
		if err != nil {
			return nil, err
		}
		createSQL = buildCreateSQL(options.Target.Driver, options.Schema, options.Table, definitions)
	} else {
		if !description.Exists {
			return nil, core.NewError(core.ErrNotFound, "datatransfer.preflight.target", "目标表不存在，请重新预检", nil)
		}
		if description.Kind != "table" {
			return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.target", "导入目标必须是基表", nil)
		}
		if err := validateExistingMapping(description, options.Mapping, accumulators); err != nil {
			return nil, err
		}
	}

	snapshot := planSnapshot{
		Source:           fingerprint,
		SourceOptions:    source,
		Headers:          append([]string(nil), headers...),
		Mapping:          append([]ColumnMapping(nil), options.Mapping...),
		Columns:          append([]string(nil), columns...),
		RowRange:         rowRange,
		Preview:          clonePreview(preview),
		BlankRows:        blankRows,
		Target:           options.Target,
		Schema:           options.Schema,
		Table:            options.Table,
		Mode:             options.Mode,
		CreateSQL:        createSQL,
		TableFingerprint: fingerprintTable(description),
		BatchRows:        options.BatchRows,
		EmptyStrings:     options.EmptyStrings,
		Transaction:      options.Transaction,
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, core.NewError(core.ErrInternal, "datatransfer.preflight", "无法冻结导入计划", err)
	}
	id := sha256.Sum256(encoded)
	return &Plan{
		id:                id,
		source:            source,
		sourceFingerprint: fingerprint,
		headers:           append([]string(nil), headers...),
		mapping:           append([]ColumnMapping(nil), options.Mapping...),
		columns:           append([]string(nil), columns...),
		rowRange:          rowRange,
		preview:           clonePreview(preview),
		blankRows:         blankRows,
		target:            options.Target,
		schema:            options.Schema,
		table:             options.Table,
		mode:              options.Mode,
		createSQL:         createSQL,
		tableFingerprint:  snapshot.TableFingerprint,
		batchRows:         options.BatchRows,
		emptyStrings:      options.EmptyStrings,
		transaction:       options.Transaction,
	}, nil
}

func (p *Plan) ID() [32]byte { return p.id }

func (p *Plan) Source() SourceOptions { return p.source }

func (p *Plan) SourceFingerprint() SourceFingerprint { return p.sourceFingerprint }

func (p *Plan) Headers() []string { return append([]string(nil), p.headers...) }

func (p *Plan) Mapping() []ColumnMapping { return append([]ColumnMapping(nil), p.mapping...) }

func (p *Plan) Columns() []string { return append([]string(nil), p.columns...) }

func (p *Plan) RowRange() RowRange { return p.rowRange }

func (p *Plan) Preview() []PreviewRow { return clonePreview(p.preview) }

func (p *Plan) BlankRows() int { return p.blankRows }

func (p *Plan) Target() core.Target { return p.target }

func (p *Plan) Schema() string { return p.schema }

func (p *Plan) Table() string { return p.table }

func (p *Plan) Mode() ImportMode { return p.mode }

func (p *Plan) CreateSQL() string { return p.createSQL }

func (p *Plan) TableFingerprint() string { return p.tableFingerprint }

func (p *Plan) BatchRows() int { return p.batchRows }

func (p *Plan) EmptyStrings() EmptyStringMode { return p.emptyStrings }

func (p *Plan) Transaction() TransactionMode { return p.transaction }

func (p *Plan) ValidateTarget(target core.Target) error {
	if p == nil || p.id == ([32]byte{}) {
		return core.NewError(core.ErrInvalid, "datatransfer.plan", "导入计划无效", nil)
	}
	if p.target != target {
		return core.NewError(core.ErrState, "datatransfer.plan", "目标已变化，请重新预检", nil)
	}
	return nil
}

func (p *Plan) ValidateSource() error {
	if p == nil || p.id == ([32]byte{}) {
		return core.NewError(core.ErrInvalid, "datatransfer.plan", "导入计划无效", nil)
	}
	current, err := fingerprintSource(p.source.Path)
	if err != nil {
		return core.NewError(core.ErrState, "datatransfer.plan", "源文件不可读取，请重新预检", err)
	}
	if current.Size != p.sourceFingerprint.Size || current.SHA256 != p.sourceFingerprint.SHA256 {
		return core.NewError(core.ErrState, "datatransfer.plan", "源文件内容已变化，请重新预检", nil)
	}
	return nil
}

func (p *Plan) ValidateTable(description TableDescription) error {
	if p == nil || p.id == ([32]byte{}) {
		return core.NewError(core.ErrInvalid, "datatransfer.plan", "导入计划无效", nil)
	}
	if fingerprintTable(description) != p.tableFingerprint {
		return core.NewError(core.ErrState, "datatransfer.plan", "目标表结构已变化，请重新预检", nil)
	}
	return nil
}

func (p *Plan) Confirm(target core.Target, clearApproved bool) (*Confirmation, error) {
	if err := p.ValidateTarget(target); err != nil {
		return nil, err
	}
	if p.mode == ModeReplace && !clearApproved {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.confirm", "清空导入需要明确确认", nil)
	}
	return &Confirmation{planID: p.id, target: target, mode: p.mode, clearApproved: clearApproved}, nil
}

func (p *Plan) ValidateConfirmation(confirmation *Confirmation, target core.Target) error {
	if err := p.ValidateTarget(target); err != nil {
		return err
	}
	if confirmation == nil || confirmation.planID != p.id || confirmation.target != target || confirmation.mode != p.mode {
		return core.NewError(core.ErrState, "datatransfer.confirm", "确认已失效，请重新确认", nil)
	}
	if p.mode == ModeReplace && !confirmation.clearApproved {
		return core.NewError(core.ErrInvalid, "datatransfer.confirm", "清空导入需要明确确认", nil)
	}
	return nil
}

func (c *Confirmation) PlanID() [32]byte { return c.planID }

func (c *Confirmation) Target() core.Target { return c.target }

func (c *Confirmation) ClearApproved() bool { return c.clearApproved }

func resolveSourceOptions(options SourceOptions) (SourceOptions, error) {
	if strings.TrimSpace(options.Path) == "" {
		return SourceOptions{}, core.NewError(core.ErrInvalid, "datatransfer.source", "源文件路径不能为空", nil)
	}
	absolute, err := filepath.Abs(options.Path)
	if err != nil {
		return SourceOptions{}, core.NewError(core.ErrInvalid, "datatransfer.source", "源文件路径无效", err)
	}
	options.Path = filepath.Clean(absolute)
	if options.Format == FormatAuto {
		switch strings.ToLower(filepath.Ext(options.Path)) {
		case ".xlsx":
			options.Format = FormatXLSX
		case ".csv":
			options.Format = FormatCSV
		default:
			return SourceOptions{}, core.NewError(core.ErrInvalid, "datatransfer.source", "仅支持 CSV 和 XLSX 源文件", nil)
		}
	}
	if options.Format != FormatCSV && options.Format != FormatXLSX {
		return SourceOptions{}, core.NewError(core.ErrInvalid, "datatransfer.source", "源文件格式无效", nil)
	}
	if options.Format == FormatCSV {
		file, err := os.Open(options.Path)
		if err != nil {
			return SourceOptions{}, core.NewError(core.ErrStorage, "datatransfer.source", "源文件无法打开", err)
		}
		defer file.Close()
		buffer := make([]byte, 64*1024)
		n, readErr := file.Read(buffer)
		if readErr != nil && readErr != io.EOF {
			return SourceOptions{}, core.NewError(core.ErrStorage, "datatransfer.source", "源文件无法读取", readErr)
		}
		text, encoding := DecodeBytes(buffer[:n])
		if encoding == "UTF-8(替换)" {
			return SourceOptions{}, core.NewError(core.ErrInvalid, "datatransfer.source", "源文件编码无效", nil)
		}
		if options.Encoding == "" {
			options.Encoding = encoding
		}
		if options.Delimiter == 0 {
			options.Delimiter = DetectDelimiter(text)
		}
		if options.Delimiter == '"' || options.Delimiter == '\r' || options.Delimiter == '\n' || options.Delimiter == utf8.RuneError {
			return SourceOptions{}, core.NewError(core.ErrInvalid, "datatransfer.source", "CSV 分隔符无效", nil)
		}
	}
	return options, nil
}

func fingerprintSource(path string) (SourceFingerprint, error) {
	file, err := os.Open(path)
	if err != nil {
		return SourceFingerprint{}, core.NewError(core.ErrStorage, "datatransfer.source", "源文件无法打开", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return SourceFingerprint{}, core.NewError(core.ErrStorage, "datatransfer.source", "源文件状态读取失败", err)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return SourceFingerprint{}, core.NewError(core.ErrStorage, "datatransfer.source", "源文件校验失败", err)
	}
	return SourceFingerprint{Path: path, Size: info.Size(), ModTimeUnixNano: info.ModTime().UnixNano(), SHA256: hex.EncodeToString(hash.Sum(nil))}, nil
}

type sourceReadCloser struct {
	io.Reader
	io.Closer
}

func openSourceReader(source SourceOptions) (io.ReadCloser, error) {
	file, err := os.Open(source.Path)
	if err != nil {
		return nil, core.NewError(core.ErrStorage, "datatransfer.source", "源文件无法打开", err)
	}
	reader := bufio.NewReaderSize(file, 64*1024)
	switch strings.ToUpper(source.Encoding) {
	case "UTF-8 BOM":
		if _, err := reader.Discard(3); err != nil {
			_ = file.Close()
			return nil, core.NewError(core.ErrInvalid, "datatransfer.source", "源文件 BOM 无效", err)
		}
	case "UTF-8":
	case "GB18030":
		decoder := simplifiedchinese.GB18030.NewDecoder()
		return &sourceReadCloser{Reader: transform.NewReader(reader, decoder), Closer: file}, nil
	default:
		_ = file.Close()
		return nil, core.NewError(core.ErrInvalid, "datatransfer.source", "不支持的源文件编码", nil)
	}
	return &sourceReadCloser{Reader: reader, Closer: file}, nil
}

var errSourceHeaderRead = errors.New("source header read")

func readSourceHeader(ctx context.Context, source SourceOptions) ([]string, error) {
	if source.Format == FormatXLSX {
		header, err := StreamXLSX(source.Path, source.Sheet, func([]string, int) error { return errSourceHeaderRead })
		if errors.Is(err, errSourceHeaderRead) {
			return header, nil
		}
		return header, err
	}
	reader, err := openSourceReader(source)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	cr := csv.NewReader(reader)
	cr.Comma = source.Delimiter
	cr.FieldsPerRecord = -1
	row, err := cr.Read()
	if err == io.EOF {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return cleanHeaders(row), nil
}

func walkSource(ctx context.Context, source SourceOptions, fn func(row []string, line int) error) ([]string, error) {
	if source.Format == FormatXLSX {
		return StreamXLSX(source.Path, source.Sheet, func(row []string, line int) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return fn(row, line)
		})
	}
	reader, err := openSourceReader(source)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	cr := csv.NewReader(reader)
	cr.Comma = source.Delimiter
	cr.FieldsPerRecord = -1
	var header []string
	record := 0
	for {
		row, err := cr.Read()
		if err == io.EOF {
			return header, nil
		}
		if err != nil {
			return header, err
		}
		if err := ctx.Err(); err != nil {
			return header, err
		}
		record++
		line := record
		if len(row) > 0 {
			line, _ = cr.FieldPos(0)
		}
		if record == 1 {
			header = cleanHeaders(row)
			continue
		}
		if err := fn(row, line); err != nil {
			return header, err
		}
	}
}

func normalizeSourceRow(row []string, width int, line int) ([]string, []bool, error) {
	if len(row) > width {
		return nil, nil, core.NewError(core.ErrInvalid, "datatransfer.source", fmt.Sprintf("源文件第 %d 行列数超过表头", line), nil)
	}
	values := make([]string, width)
	present := make([]bool, width)
	copy(values, row)
	for i := range row {
		present[i] = true
	}
	return values, present, nil
}

func allEmpty(values []string) bool {
	for _, value := range values {
		if value != "" {
			return false
		}
	}
	return true
}

func clonePreview(rows []PreviewRow) []PreviewRow {
	out := make([]PreviewRow, len(rows))
	for i, row := range rows {
		out[i] = PreviewRow{SourceLine: row.SourceLine, Values: append([]string(nil), row.Values...)}
	}
	return out
}

func (a *columnAccumulator) observe(value string, present bool, emptyMode EmptyStringMode) {
	if !present || (value == "" && emptyMode == EmptyAsNull) {
		a.hasNull = true
		return
	}
	kind := TypeText
	if value != "" {
		kind = InferColumnType([]string{value})
	}
	if !a.seen {
		a.kind = kind
		a.seen = true
	} else {
		a.kind = mergeColumnType(a.kind, kind)
	}
	if length := utf8.RuneCountInString(value); length > a.maxLength {
		a.maxLength = length
	}
}

func mergeColumnType(left, right ColumnType) ColumnType {
	if left == TypeEmpty {
		return right
	}
	if right == TypeEmpty || left == right {
		return left
	}
	if (left == TypeInteger && right == TypeDecimal) || (left == TypeDecimal && right == TypeInteger) {
		return TypeDecimal
	}
	if (left == TypeDate && right == TypeDateTime) || (left == TypeDateTime && right == TypeDate) {
		return TypeDateTime
	}
	return TypeText
}

type createColumn struct {
	name string
	sql  string
}

func buildCreateColumns(driver core.Driver, mapping []ColumnMapping, columns []string, supplied []NewColumn, accumulators []columnAccumulator) ([]createColumn, error) {
	byName := make(map[string]NewColumn, len(supplied))
	for _, column := range supplied {
		if column.Name == "" || column.Type < TypeInteger || column.Type > TypeText {
			return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "新建列定义无效", nil)
		}
		if _, exists := byName[column.Name]; exists {
			return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "新建列定义重复", nil)
		}
		byName[column.Name] = column
	}
	definitions := make([]createColumn, 0, len(columns))
	columnIndex := 0
	for sourceIndex, item := range mapping {
		if item.TargetColumn == "" {
			continue
		}
		definition, suppliedColumn := byName[item.TargetColumn]
		if !suppliedColumn {
			if len(supplied) > 0 {
				return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "新建列定义与映射不一致", nil)
			}
			definition = NewColumn{Name: item.TargetColumn, Type: TypeText, MaxLength: accumulators[sourceIndex].maxLength}
			if accumulators[sourceIndex].seen {
				definition.Type = accumulators[sourceIndex].kind
			}
		}
		if definition.Name != columns[columnIndex] {
			return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "新建列定义与映射不一致", nil)
		}
		columnIndex++
		sqlType := ColumnSQLType(string(driver), definition.Type, definition.MaxLength)
		if driver == core.DriverMSSQL && definition.Type == TypeText && definition.MaxLength > 4000 {
			sqlType = "NVARCHAR(MAX)"
		}
		definitions = append(definitions, createColumn{name: definition.Name, sql: sqlType})
	}
	if len(supplied) > 0 && len(definitions) != len(supplied) {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "新建列定义与映射不一致", nil)
	}
	if len(definitions) == 0 {
		return nil, core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", "新建表至少需要一列", nil)
	}
	return definitions, nil
}

func buildCreateSQL(driver core.Driver, schema, table string, columns []createColumn) string {
	quoted := make([]string, len(columns))
	for i, column := range columns {
		quoted[i] = sqlident.QuoteIdent(string(driver), column.name) + " " + column.sql
	}
	return "CREATE TABLE " + sqlident.QuoteQualified(string(driver), schema, table) + " (" + strings.Join(quoted, ", ") + ")"
}

func validateExistingMapping(description TableDescription, mapping []ColumnMapping, accumulators []columnAccumulator) error {
	byName := make(map[string]TableColumn, len(description.Columns))
	for _, column := range description.Columns {
		byName[column.Name] = column
	}
	mapped := make(map[string]struct{}, len(mapping))
	for sourceIndex, item := range mapping {
		if item.TargetColumn == "" {
			continue
		}
		column, exists := byName[item.TargetColumn]
		if !exists {
			return core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", fmt.Sprintf("目标列 %s 不存在", item.TargetColumn), nil)
		}
		if column.Identity || column.Generated || !column.CanInsert {
			return core.NewError(core.ErrPermission, "datatransfer.preflight.mapping", fmt.Sprintf("目标列 %s 不可写", column.Name), nil)
		}
		if accumulators[sourceIndex].hasNull && !column.Nullable && !column.HasDefault {
			return core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", fmt.Sprintf("目标列 %s 不允许 NULL 或缺少值", column.Name), nil)
		}
		mapped[column.Name] = struct{}{}
	}
	for _, column := range description.Columns {
		if column.Identity || column.Generated || column.Nullable || column.HasDefault {
			continue
		}
		if _, exists := mapped[column.Name]; !exists {
			return core.NewError(core.ErrInvalid, "datatransfer.preflight.mapping", fmt.Sprintf("必填目标列 %s 未映射", column.Name), nil)
		}
	}
	return nil
}

func fingerprintTable(description TableDescription) string {
	encoded, _ := json.Marshal(struct {
		Exists  bool
		Kind    string
		Columns []TableColumn
	}{Exists: description.Exists, Kind: description.Kind, Columns: description.Columns})
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}

func importParameterBudget(driver string) int {
	if sqlident.Normalize(driver) == sqlident.MSSQL {
		return 2000
	}
	return 65435
}
