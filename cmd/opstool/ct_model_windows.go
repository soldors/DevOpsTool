package main

// ct_model_windows.go · 新建表设计器：草稿模型、目标冻结、字段/索引/外键/触发器编辑原语。
//
// 设计要点：
//   - 每个设计页（标签）持有独立草稿 ctDraft，互不共享状态；
//   - 打开时冻结目标（连接/库/Schema/方言/只读），切标签或浏览对象树都不改变它；
//   - 所有验证都返回结构化问题（可定位到字段/索引/外键），供页面内联提示与 SQL 预览共用；
//   - 方言能力用 ctCaps 表达：SQL Server / PostgreSQL 完整，MySQL / Oracle 按能力开放。

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/sqlident"
)

// ctTarget 是设计页打开时冻结的建表目标。
type ctTarget struct {
	connection core.Target
	AssetID    string
	AssetName  string
	Database   string
	Schema     string
	Dialect    string // 归一化方言键（mssql/postgres/mysql/oracle）
	Driver     string // 展示用驱动名（SQL Server / PostgreSQL / …）
	ReadOnly   bool
	NodeID     string // 来源树节点（仅用于诊断，不参与目标判定）
}

// ctField 是一个字段定义。
type ctField struct {
	Name     string
	Type     string
	Length   string // 长度或精度
	Scale    string // 小数位
	Nullable bool
	PKOrder  int // 0 = 非主键；>0 = 复合主键中的顺序
	Default  string
	Comment  string
	Identity bool // 标识列 / 自增
}

// ctIndex 是一个索引定义。
type ctIndex struct {
	Name    string
	Unique  bool
	Columns []string
}

// ctForeignKey 是一个外键定义；列映射按下标一一对应（复合列顺序敏感）。
type ctForeignKey struct {
	Name       string
	Columns    []string
	RefSchema  string
	RefTable   string
	RefColumns []string
	OnUpdate   string
	OnDelete   string
}

// ctTrigger 是一个触发器草稿。
type ctTrigger struct {
	Name   string
	Timing string   // BEFORE / AFTER / INSTEAD OF
	Events []string // INSERT / UPDATE / DELETE
	Body   string
}

// 触发器时间点与事件的可选集合（按方言过滤由 ctCaps 决定）。
var ctTriggerTimings = []string{"AFTER", "BEFORE", "INSTEAD OF"}
var ctTriggerEvents = []string{"INSERT", "UPDATE", "DELETE"}

// 外键动作（SQL Server 与 PostgreSQL 的公共子集）。
var ctFKActions = []string{"NO ACTION", "CASCADE", "SET NULL", "SET DEFAULT", "RESTRICT"}

const (
	ctTabFields   = 0
	ctTabIndexes  = 1
	ctTabFKs      = 2
	ctTabTriggers = 3
)

// ctDraft 是一个设计页的完整草稿。
type ctDraft struct {
	Target    ctTarget
	TableName string
	Comment   string

	Fields   []ctField
	Indexes  []ctIndex
	FKs      []ctForeignKey
	Triggers []ctTrigger

	ActiveTab   int
	Filter      string // 字段筛选（只影响显示）
	Selected    int    // 当前选中行（草稿字段下标）
	PreviewOpen bool
	ScrollY     int32 // 字段表格滚动偏移（物理像素）
	// ActiveCellColumn 是当前正在编辑的列键（用于高亮），空表示无。
	ActiveCellColumn string
	// Conflict 表示目标库已存在同名表（应用/预览时给出的只读标记）。
	Conflict bool

	// baseline 是"已保存/刚打开"时的指纹，用于未保存草稿确认。
	baseline [32]byte
}

// ctCaps 描述某方言在设计器内开放的能力。
type ctCaps struct {
	Dialect          string
	Display          string
	Identity         bool // 标识列 / 自增
	ColumnComment    bool // 列注释
	TableComment     bool // 表注释
	UniqueIndex      bool
	ForeignKeys      bool
	ForeignKeysNamed bool // 必须显式约束名
	Triggers         bool
	TriggerMultiline bool // 触发器为多语句/需分隔符，不能单次应用
	OnUpdateAction   bool // 外键 ON UPDATE
	MultiStatementOK bool // 是否可通过既有执行链一次性应用
	MaxIdentifier    int
}

// ctCapsFor 返回方言能力表。SQL Server / PostgreSQL 完整开放；
// MySQL / Oracle 先按能力开放（保留生成与打开到 SQL 标签）。
func ctCapsFor(dialect string) ctCaps {
	switch sqlident.Normalize(dialect) {
	case sqlident.MSSQL:
		return ctCaps{Dialect: sqlident.MSSQL, Display: "SQL Server", Identity: true,
			ColumnComment: true, TableComment: true, UniqueIndex: true,
			ForeignKeys: true, ForeignKeysNamed: true, Triggers: true,
			OnUpdateAction: true, MultiStatementOK: true, MaxIdentifier: 128}
	case sqlident.MySQL:
		return ctCaps{Dialect: sqlident.MySQL, Display: "MySQL", Identity: true,
			ColumnComment: true, TableComment: true, UniqueIndex: true,
			ForeignKeys: true, ForeignKeysNamed: true, Triggers: true,
			TriggerMultiline: true, OnUpdateAction: true, MultiStatementOK: false, MaxIdentifier: 64}
	case sqlident.Oracle:
		return ctCaps{Dialect: sqlident.Oracle, Display: "Oracle", Identity: true,
			ColumnComment: true, TableComment: true, UniqueIndex: true,
			ForeignKeys: true, ForeignKeysNamed: true, Triggers: true,
			TriggerMultiline: true, OnUpdateAction: false, MultiStatementOK: false, MaxIdentifier: 128}
	default:
		return ctCaps{Dialect: sqlident.Postgres, Display: "PostgreSQL", Identity: true,
			ColumnComment: true, TableComment: true, UniqueIndex: true,
			ForeignKeys: true, Triggers: true, OnUpdateAction: true,
			MultiStatementOK: true, MaxIdentifier: 63}
	}
}

// ctDialectKey 归一化节点方言，供能力表与 SQL 生成共用。
func ctDialectKey(dialect string) string { return sqlident.Normalize(dialect) }

// ctFieldTypeCatalog 返回某方言常用的类型清单（设计器类型下拉）。
func ctFieldTypeCatalog(dialect string) []string {
	switch ctDialectKey(dialect) {
	case sqlident.MSSQL:
		return []string{"BIGINT", "INT", "SMALLINT", "TINYINT", "BIT", "DECIMAL", "NUMERIC", "MONEY",
			"FLOAT", "REAL", "DATE", "DATETIME2", "DATETIME", "SMALLDATETIME", "TIME",
			"UNIQUEIDENTIFIER", "CHAR", "VARCHAR", "NCHAR", "NVARCHAR", "VARBINARY", "XML", "JSON"}
	case sqlident.MySQL:
		return []string{"BIGINT", "INT", "SMALLINT", "TINYINT", "BIT", "DECIMAL", "DOUBLE", "FLOAT",
			"DATE", "DATETIME", "TIMESTAMP", "TIME", "YEAR", "CHAR", "VARCHAR", "TEXT", "LONGTEXT",
			"BLOB", "JSON", "ENUM"}
	case sqlident.Oracle:
		return []string{"NUMBER", "INTEGER", "FLOAT", "BINARY_FLOAT", "BINARY_DOUBLE", "DATE",
			"TIMESTAMP", "TIMESTAMP WITH TIME ZONE", "CHAR", "VARCHAR2", "NCHAR", "NVARCHAR2",
			"CLOB", "BLOB", "RAW", "XMLTYPE"}
	default:
		return []string{"BIGINT", "INTEGER", "SMALLINT", "BOOLEAN", "NUMERIC", "DECIMAL", "REAL",
			"DOUBLE PRECISION", "DATE", "TIMESTAMP", "TIMESTAMPTZ", "TIME", "UUID", "CHAR",
			"VARCHAR", "TEXT", "BYTEA", "JSONB", "JSON"}
	}
}

// ctTypeUsesLength 判断该类型是否需要长度/精度参数。
func ctTypeUsesLength(dialect, typ string) bool {
	base := strings.ToUpper(strings.TrimSpace(typ))
	switch ctDialectKey(dialect) {
	case sqlident.MSSQL, sqlident.MySQL:
		switch base {
		case "CHAR", "VARCHAR", "NCHAR", "NVARCHAR", "VARBINARY", "BINARY", "DECIMAL", "NUMERIC",
			"TIME", "DATETIME2", "DATETIMEOFFSET":
			return true
		}
	case sqlident.Oracle:
		switch base {
		case "CHAR", "VARCHAR2", "NCHAR", "NVARCHAR2", "RAW", "NUMBER", "FLOAT":
			return true
		}
	default:
		switch base {
		case "CHAR", "VARCHAR", "NUMERIC", "DECIMAL", "BIT", "TIME":
			return true
		}
	}
	return false
}

// ctTypeUsesScale 判断是否支持小数位。
func ctTypeUsesScale(dialect, typ string) bool {
	switch strings.ToUpper(strings.TrimSpace(typ)) {
	case "DECIMAL", "NUMERIC", "NUMBER":
		return true
	}
	return false
}

// ctDefaultField 返回适合该方言的初始字段（新增字段时用）。
func ctDefaultField(dialect string, index int) ctField {
	f := ctField{Name: fmt.Sprintf("field_%d", index), Nullable: true}
	switch ctDialectKey(dialect) {
	case sqlident.MSSQL:
		f.Type, f.Length = "NVARCHAR", "200"
	case sqlident.MySQL:
		f.Type, f.Length = "VARCHAR", "200"
	case sqlident.Oracle:
		f.Type, f.Length = "VARCHAR2", "200"
	default:
		f.Type, f.Length = "VARCHAR", "200"
	}
	return f
}

// ctPrimaryKeyFields 返回按主键顺序排序的字段名。
func (dr *ctDraft) ctPrimaryKeyFields() []string {
	type pk struct {
		name  string
		order int
	}
	var list []pk
	for _, f := range dr.Fields {
		if f.PKOrder > 0 && strings.TrimSpace(f.Name) != "" {
			list = append(list, pk{f.Name, f.PKOrder})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].order < list[j].order })
	out := make([]string, 0, len(list))
	for _, p := range list {
		out = append(out, p.name)
	}
	return out
}

// ctFieldByName 按名称（大小写不敏感）查找字段。
func (dr *ctDraft) ctFieldByName(name string) *ctField {
	for i := range dr.Fields {
		if strings.EqualFold(dr.Fields[i].Name, name) {
			return &dr.Fields[i]
		}
	}
	return nil
}

// ctRenumberPK 重新压实主键顺序（删除字段后保持 1..n 连续）。
func (dr *ctDraft) ctRenumberPK() {
	names := dr.ctPrimaryKeyFields()
	for i := range dr.Fields {
		dr.Fields[i].PKOrder = 0
	}
	for i, name := range names {
		if f := dr.ctFieldByName(name); f != nil {
			f.PKOrder = i + 1
		}
	}
}

// ctAddField 追加一个字段并返回其下标。
func (dr *ctDraft) ctAddField(f ctField) int {
	dr.Fields = append(dr.Fields, f)
	return len(dr.Fields) - 1
}

// ctDeleteField 删除指定下标的字段；引用它的索引/外键/主键顺序会同步修正。
func (dr *ctDraft) ctDeleteField(index int) {
	if index < 0 || index >= len(dr.Fields) {
		return
	}
	name := dr.Fields[index].Name
	dr.Fields = append(dr.Fields[:index], dr.Fields[index+1:]...)
	// 索引：去掉该列，空索引删除。
	var indexes []ctIndex
	for _, idx := range dr.Indexes {
		var cols []string
		for _, c := range idx.Columns {
			if !strings.EqualFold(c, name) {
				cols = append(cols, c)
			}
		}
		if len(cols) > 0 {
			idx.Columns = cols
			indexes = append(indexes, idx)
		}
	}
	dr.Indexes = indexes
	// 外键：本地列被删 → 若某外键只剩部分列则整体移除（映射必须成对）。
	var fks []ctForeignKey
	for _, fk := range dr.FKs {
		keep := true
		for _, c := range fk.Columns {
			if strings.EqualFold(c, name) {
				keep = false
			}
		}
		if keep {
			fks = append(fks, fk)
		}
	}
	dr.FKs = fks
	dr.ctRenumberPK()
	if dr.Selected >= len(dr.Fields) {
		dr.Selected = len(dr.Fields) - 1
	}
	if dr.Selected < 0 {
		dr.Selected = 0
	}
}

// ctDuplicateField 复制指定字段（名称加 _copy 后缀去重），插入到其后。
func (dr *ctDraft) ctDuplicateField(index int) int {
	if index < 0 || index >= len(dr.Fields) {
		return -1
	}
	f := dr.Fields[index]
	f.Name = dr.ctUniqueFieldName(f.Name + "_copy")
	f.PKOrder = 0 // 复制不带主键顺序，避免复合主键重复
	if f.Identity {
		f.Identity = false // 标识列不可重复
	}
	out := make([]ctField, 0, len(dr.Fields)+1)
	out = append(out, dr.Fields[:index+1]...)
	out = append(out, f)
	out = append(out, dr.Fields[index+1:]...)
	dr.Fields = out
	return index + 1
}

// ctMoveField 上移/下移字段（delta=-1 上移，+1 下移）。
func (dr *ctDraft) ctMoveField(index, delta int) int {
	j := index + delta
	if index < 0 || index >= len(dr.Fields) || j < 0 || j >= len(dr.Fields) {
		return index
	}
	dr.Fields[index], dr.Fields[j] = dr.Fields[j], dr.Fields[index]
	return j
}

// ctUniqueFieldName 生成不与现有字段冲突的名称。
func (dr *ctDraft) ctUniqueFieldName(base string) string {
	base = strings.TrimSpace(base)
	if base == "" {
		base = "field"
	}
	if dr.ctFieldByName(base) == nil {
		return base
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s_%d", base, i)
		if dr.ctFieldByName(candidate) == nil {
			return candidate
		}
	}
}

// ctVisibleFields 返回筛选后的字段下标（筛选只影响显示，不改变草稿顺序）。
func (dr *ctDraft) ctVisibleFields() []int {
	q := strings.ToLower(strings.TrimSpace(dr.Filter))
	out := make([]int, 0, len(dr.Fields))
	for i, f := range dr.Fields {
		if q == "" || strings.Contains(strings.ToLower(f.Name), q) ||
			strings.Contains(strings.ToLower(f.Comment), q) ||
			strings.Contains(strings.ToLower(f.Type), q) {
			out = append(out, i)
		}
	}
	return out
}

// ctIssue 是一条可定位的校验问题。
type ctIssue struct {
	Scope string // table / field / index / fk / trigger
	Name  string // 字段名/索引名等
	Msg   string
}

func (i ctIssue) String() string {
	if i.Name == "" {
		return i.Msg
	}
	return i.Name + "：" + i.Msg
}

// ctReservedWords 是四方言常见保留字（用于标识符校验，允许通过引号转义使用）。
var ctReservedWords = map[string]bool{
	"select": true, "from": true, "where": true, "table": true, "create": true, "insert": true,
	"update": true, "delete": true, "drop": true, "alter": true, "order": true, "group": true,
	"by": true, "user": true, "index": true, "primary": true, "foreign": true, "key": true,
	"constraint": true, "default": true, "null": true, "not": true, "and": true, "or": true,
	"join": true, "on": true, "as": true, "values": true, "into": true, "set": true, "check": true,
	"references": true, "unique": true, "trigger": true, "procedure": true, "function": true,
}

// ctIsReservedWord 判断名称是否为保留字（大小写不敏感）。
func ctIsReservedWord(name string) bool {
	return ctReservedWords[strings.ToLower(strings.TrimSpace(name))]
}

// ctValidateDraft 校验整份草稿，返回全部问题（页面内联提示与预览共用）。
func ctValidateDraft(dr *ctDraft) []ctIssue {
	var issues []ctIssue
	if dr == nil {
		return []ctIssue{{Scope: "table", Msg: "草稿不存在"}}
	}
	caps := ctCapsFor(dr.Target.Dialect)
	table := strings.TrimSpace(dr.TableName)
	switch {
	case table == "":
		issues = append(issues, ctIssue{Scope: "table", Msg: "请输入表名"})
	case len([]rune(table)) > caps.MaxIdentifier:
		issues = append(issues, ctIssue{Scope: "table", Msg: fmt.Sprintf("表名超过 %d 个字符", caps.MaxIdentifier)})
	case strings.ContainsAny(table, " \t\r\n"):
		issues = append(issues, ctIssue{Scope: "table", Msg: "表名不能包含空白字符"})
	}

	if len(dr.Fields) == 0 {
		issues = append(issues, ctIssue{Scope: "field", Msg: "至少需要一个字段"})
	}
	seen := map[string]bool{}
	for i, f := range dr.Fields {
		name := strings.TrimSpace(f.Name)
		label := name
		if label == "" {
			label = fmt.Sprintf("第 %d 个字段", i+1)
		}
		switch {
		case name == "":
			issues = append(issues, ctIssue{Scope: "field", Name: label, Msg: "字段名不能为空"})
		case len([]rune(name)) > caps.MaxIdentifier:
			issues = append(issues, ctIssue{Scope: "field", Name: label,
				Msg: fmt.Sprintf("字段名超过 %d 个字符", caps.MaxIdentifier)})
		case strings.ContainsAny(name, " \t\r\n"):
			issues = append(issues, ctIssue{Scope: "field", Name: label, Msg: "字段名不能包含空白字符"})
		}
		if name != "" {
			key := strings.ToLower(name)
			if seen[key] {
				issues = append(issues, ctIssue{Scope: "field", Name: label, Msg: "字段名重复"})
			}
			seen[key] = true
		}
		if strings.TrimSpace(f.Type) == "" {
			issues = append(issues, ctIssue{Scope: "field", Name: label, Msg: "请选择类型"})
		}
		if f.Identity && !caps.Identity {
			issues = append(issues, ctIssue{Scope: "field", Name: label, Msg: "该方言暂不支持标识列"})
		}
		if f.Comment != "" && !caps.ColumnComment {
			issues = append(issues, ctIssue{Scope: "field", Name: label, Msg: "该方言暂不支持列注释"})
		}
		if f.Nullable && f.PKOrder > 0 {
			issues = append(issues, ctIssue{Scope: "field", Name: label, Msg: "主键列必须为 NOT NULL"})
		}
	}
	if len(dr.ctPrimaryKeyFields()) > 0 {
		orders := map[int]bool{}
		for _, f := range dr.Fields {
			if f.PKOrder <= 0 {
				continue
			}
			if orders[f.PKOrder] {
				issues = append(issues, ctIssue{Scope: "field", Name: f.Name, Msg: "主键顺序重复"})
			}
			orders[f.PKOrder] = true
		}
	}
	for _, idx := range dr.Indexes {
		name := strings.TrimSpace(idx.Name)
		if name == "" {
			issues = append(issues, ctIssue{Scope: "index", Msg: "索引名不能为空"})
			continue
		}
		if len(idx.Columns) == 0 {
			issues = append(issues, ctIssue{Scope: "index", Name: name, Msg: "索引至少需要一列"})
		}
		for _, c := range idx.Columns {
			if dr.ctFieldByName(c) == nil {
				issues = append(issues, ctIssue{Scope: "index", Name: name, Msg: "引用了不存在的字段 " + c})
			}
		}
		if !idx.Unique && !ctCapsFor(dr.Target.Dialect).UniqueIndex {
			issues = append(issues, ctIssue{Scope: "index", Name: name, Msg: "该方言暂不支持索引"})
		}
	}
	for _, fk := range dr.FKs {
		name := strings.TrimSpace(fk.Name)
		label := name
		if label == "" {
			label = "外键"
		}
		if !caps.ForeignKeys {
			issues = append(issues, ctIssue{Scope: "fk", Name: label, Msg: "该方言暂不支持外键"})
			continue
		}
		if len(fk.Columns) == 0 || len(fk.RefColumns) == 0 {
			issues = append(issues, ctIssue{Scope: "fk", Name: label, Msg: "外键需要选择本地列与引用列"})
			continue
		}
		if len(fk.Columns) != len(fk.RefColumns) {
			issues = append(issues, ctIssue{Scope: "fk", Name: label, Msg: "本地列与引用列数量必须一致"})
		}
		for _, c := range fk.Columns {
			if dr.ctFieldByName(c) == nil {
				issues = append(issues, ctIssue{Scope: "fk", Name: label, Msg: "本地列不存在：" + c})
			}
		}
		if strings.TrimSpace(fk.RefTable) == "" {
			issues = append(issues, ctIssue{Scope: "fk", Name: label, Msg: "请选择引用表"})
		}
		if !caps.OnUpdateAction && ctActionIsSet(fk.OnUpdate) {
			issues = append(issues, ctIssue{Scope: "fk", Name: label, Msg: "该方言不支持 ON UPDATE 动作"})
		}
	}
	return issues
}

func ctActionIsSet(a string) bool {
	a = strings.ToUpper(strings.TrimSpace(a))
	return a != "" && a != "NO ACTION"
}

// ctDraftFingerprint 生成草稿的稳定指纹（用于未保存检测）。
func ctDraftFingerprint(dr *ctDraft) [32]byte {
	if dr == nil {
		return [32]byte{}
	}
	var b strings.Builder
	b.WriteString(dr.Target.AssetID + "\x1f" + dr.Target.Database + "\x1f" + dr.Target.Schema + "\x1f")
	b.WriteString(dr.Target.Dialect + "\x1f" + dr.TableName + "\x1f" + dr.Comment + "\x1f")
	for _, f := range dr.Fields {
		fmt.Fprintf(&b, "%s\x1e%s\x1e%s\x1e%s\x1e%t\x1e%d\x1e%s\x1e%s\x1e%t\x1d",
			f.Name, f.Type, f.Length, f.Scale, f.Nullable, f.PKOrder, f.Default, f.Comment, f.Identity)
	}
	for _, idx := range dr.Indexes {
		fmt.Fprintf(&b, "%s\x1e%t\x1e%s\x1d", idx.Name, idx.Unique, strings.Join(idx.Columns, "\x1e"))
	}
	for _, fk := range dr.FKs {
		fmt.Fprintf(&b, "%s\x1e%s\x1e%s\x1e%s\x1e%s\x1e%s\x1e%s\x1d", fk.Name,
			strings.Join(fk.Columns, "\x1e"), fk.RefSchema, fk.RefTable,
			strings.Join(fk.RefColumns, "\x1e"), fk.OnUpdate, fk.OnDelete)
	}
	for _, tr := range dr.Triggers {
		fmt.Fprintf(&b, "%s\x1e%s\x1e%s\x1e%s\x1d", tr.Name, tr.Timing,
			strings.Join(tr.Events, "\x1e"), tr.Body)
	}
	return sha256.Sum256([]byte(b.String()))
}

// ctDraftDirty 判断草稿相对基线是否有未保存修改。
func ctDraftDirty(dr *ctDraft) bool {
	if dr == nil {
		return false
	}
	if dr.baseline == ([32]byte{}) {
		return false
	}
	return ctDraftFingerprint(dr) != dr.baseline
}

// ctMarkBaseline 把当前指纹记为基线。
func ctMarkBaseline(dr *ctDraft) {
	if dr == nil {
		return
	}
	dr.baseline = ctDraftFingerprint(dr)
}

// ctNewDraft 依据树节点创建草稿：冻结目标并给一个合理初值（含主键字段）。
func ctNewDraft(t *ctTarget) *ctDraft {
	dr := &ctDraft{Target: *t, TableName: "new_table", ActiveTab: ctTabFields}
	caps := ctCapsFor(t.Dialect)
	id := ctField{Name: "id", Nullable: false, PKOrder: 1}
	switch ctDialectKey(t.Dialect) {
	case sqlident.MSSQL:
		id.Type, id.Identity = "BIGINT", caps.Identity
	case sqlident.MySQL:
		id.Type, id.Identity = "BIGINT", caps.Identity
	case sqlident.Oracle:
		id.Type = "NUMBER"
		id.Length, id.Scale, id.Identity = "19", "0", caps.Identity
	default:
		id.Type, id.Identity = "BIGINT", caps.Identity
	}
	dr.Fields = append(dr.Fields, id)
	ctMarkBaseline(dr)
	return dr
}

// ctSummary 返回字段/索引/外键/触发器数量摘要（标签页徽标与状态栏用）。
func (dr *ctDraft) ctSummary() (fields, indexes, fks, triggers int) {
	if dr == nil {
		return 0, 0, 0, 0
	}
	return len(dr.Fields), len(dr.Indexes), len(dr.FKs), len(dr.Triggers)
}
