// Package schemacmp 提供只读的数据库表结构快照模型、快照落盘与离线结构比对。
//
// 边界（冻结）：
//   - 只读取数据库目录（catalog），不读取业务数据行，不接受也不落盘任何凭据或连接串；
//   - 快照显式声明「可观测范围」，权限或预算导致的缺口记为 coverage，不得当作全库清单；
//   - 比对只产出结构化差异，不生成也不执行任何迁移 SQL。
package schemacmp

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"opstool/internal/core"
)

// FormatVersion 是快照文件格式版本；读取到更高版本时显式报错，不做猜测兼容。
const FormatVersion = 1

// CoverageStatus 表示某一采集侧（枚举/列/约束/索引/一致性）的可证明程度。
type CoverageStatus string

const (
	// CoverageComplete 表示该侧已在本次范围内完整读取。
	CoverageComplete CoverageStatus = "complete"
	// CoveragePartial 表示已读取但被预算/规模截断，清单不完整。
	CoveragePartial CoverageStatus = "partial"
	// CoverageLimited 表示受权限所限，部分对象或属性不可观测。
	CoverageLimited CoverageStatus = "limited"
	// CoverageUnavailable 表示该侧完全无法读取。
	CoverageUnavailable CoverageStatus = "unavailable"
)

// RelationKindCoverage 生成 relation-kinds 覆盖声明：covered 表示每个对象类型是否纳入枚举。
func RelationKindCoverage(status CoverageStatus, reason string, covered map[string]bool, visible, total int) Coverage {
	extra := make(map[string]int, len(covered))
	for kind, ok := range covered {
		if ok {
			extra[kind] = 1
			continue
		}
		extra[kind] = 0
	}
	return Coverage{Aspect: AspectRelationKinds, Status: status, Reason: reason, Extra: extra, Visible: visible, Total: total}
}

// Valid 报告状态是否为已知取值。
func (c CoverageStatus) Valid() bool {
	switch c {
	case CoverageComplete, CoveragePartial, CoverageLimited, CoverageUnavailable:
		return true
	default:
		return false
	}
}

// Observable 报告该状态下读取到的内容是否可作为「已完整枚举」的依据。
func (c CoverageStatus) Observable() bool { return c == CoverageComplete }

// IdentifierRule 决定同一引擎内对象名的匹配语义。
type IdentifierRule string

const (
	// RuleExact：名称按原始字节精确匹配（PostgreSQL 引号名、SQL Server 二进制排序规则）。
	RuleExact IdentifierRule = "exact-v1"
	// RuleFoldCI：按大小写折叠匹配（SQL Server 明确的 *_CI_* 排序规则）。
	RuleFoldCI IdentifierRule = "fold-case-insensitive-v1"
	// RuleUncertain：排序规则无法证明折叠语义，仅精确匹配可判定，折叠重命名归为无法判定。
	RuleUncertain IdentifierRule = "uncertain-v1"
)

// Coverage 是一条可解释的范围/完整性声明。
type Coverage struct {
	Aspect  string         `json:"aspect"`
	Status  CoverageStatus `json:"status"`
	Reason  string         `json:"reason"`
	Visible int            `json:"visible,omitempty"`
	Total   int            `json:"total,omitempty"`
	Extra   map[string]int `json:"extra,omitempty"`
}

// Column 是列级结构事实（不含任何数据值）。
type Column struct {
	Name     string `json:"name"`
	Position int    `json:"position"`
	DataType string `json:"dataType"`
	RawType  string `json:"rawType,omitempty"`
	// TypeClass 是 provider 侧的类型归类，仅用于界面解释，不进入结构摘要。
	TypeClass    string `json:"typeClass,omitempty"`
	Nullable     bool   `json:"nullable"`
	DefaultRaw   string `json:"defaultRaw,omitempty"`
	DefaultNorm  string `json:"defaultNormalized,omitempty"`
	DefaultKind  string `json:"defaultKind,omitempty"`
	Identity     string `json:"identity,omitempty"`
	Generated    string `json:"generated,omitempty"`
	Computed     string `json:"computed,omitempty"`
	Collation    string `json:"collation,omitempty"`
	Comment      string `json:"comment,omitempty"`
	StorageState string `json:"storageState,omitempty"`
}

// KeyColumn 是键/索引中的一列，方向与空值位置参与结构比较。
//
// Name 与 Expression 二者其一必填：表达式索引（PostgreSQL）没有列名可引用，
// 只能以目录返回的表达式文本作为事实。
type KeyColumn struct {
	Name       string `json:"name,omitempty"`
	Expression string `json:"expression,omitempty"`
	Position   int    `json:"position"`
	Descending bool   `json:"descending,omitempty"`
	NullsFirst *bool  `json:"nullsFirst,omitempty"`
	Included   bool   `json:"included,omitempty"`
}

// KeyLabel 返回用于展示与匹配的键列标识。
func (k KeyColumn) KeyLabel() string {
	if strings.TrimSpace(k.Name) != "" {
		return k.Name
	}
	if strings.TrimSpace(k.Expression) != "" {
		return "expr(" + k.Expression + ")"
	}
	return ""
}

// Key 是主键或唯一约束。
type Key struct {
	Name             string      `json:"name"`
	Columns          []KeyColumn `json:"columns"`
	NullsNotDistinct *bool       `json:"nullsNotDistinct,omitempty"`
}

// Index 是普通索引（不含约束隐式索引时由 provider 声明）。
type Index struct {
	Name          string      `json:"name"`
	Unique        bool        `json:"unique"`
	Primary       bool        `json:"primary"`
	Method        string      `json:"method,omitempty"`
	Columns       []KeyColumn `json:"columns"`
	Predicate     string      `json:"predicate,omitempty"`
	PredicateNorm string      `json:"predicateNormalized,omitempty"`
	Definition    string      `json:"definition,omitempty"`
	Clustered     *bool       `json:"clustered,omitempty"`
	Valid         *bool       `json:"valid,omitempty"`
	Coverage      []Coverage  `json:"coverage,omitempty"`
}

// ForeignKey 是外键及其引用目标。
type ForeignKey struct {
	Name        string      `json:"name"`
	Columns     []KeyColumn `json:"columns"`
	RefDatabase string      `json:"refDatabase,omitempty"`
	RefSchema   string      `json:"refSchema,omitempty"`
	RefTable    string      `json:"refTable,omitempty"`
	RefColumns  []string    `json:"refColumns"`
	OnDelete    string      `json:"onDelete,omitempty"`
	OnUpdate    string      `json:"onUpdate,omitempty"`
	MatchType   string      `json:"matchType,omitempty"`
	Deferrable  string      `json:"deferrable,omitempty"`
	Enforced    string      `json:"enforced,omitempty"`
	RefInScope  *bool       `json:"refInScope,omitempty"`
	Coverage    []Coverage  `json:"coverage,omitempty"`
}

// Check 是检查约束；表达式仅做可证明等价的降噪。
type Check struct {
	Name     string `json:"name"`
	Expr     string `json:"expression"`
	ExprNorm string `json:"expressionNormalized,omitempty"`
	Enforced string `json:"enforced,omitempty"`
}

// Relation 是一张表（或视图）的完整结构事实。
type Relation struct {
	Schema      string       `json:"schema"`
	Name        string       `json:"name"`
	Kind        string       `json:"kind"`
	RelKind     string       `json:"relKind,omitempty"`
	Columns     []Column     `json:"columns"`
	PrimaryKey  *Key         `json:"primaryKey,omitempty"`
	UniqueKeys  []Key        `json:"uniqueKeys,omitempty"`
	ForeignKeys []ForeignKey `json:"foreignKeys,omitempty"`
	Checks      []Check      `json:"checks,omitempty"`
	Indexes     []Index      `json:"indexes,omitempty"`
	Readable    bool         `json:"readable"`
	Coverage    []Coverage   `json:"coverage,omitempty"`
}

// Scope 声明本次快照实际覆盖了什么、以及能否证明完整。
type Scope struct {
	Mode            string         `json:"mode"`
	Schema          string         `json:"schema"`
	Relations       CoverageStatus `json:"relations"`
	RelationTotal   int            `json:"relationTotal"`
	RelationVisible int            `json:"relationVisible"`
	Notes           []Coverage     `json:"notes,omitempty"`
}

// Source 是来源标识（不含任何凭据、主机或连接串）。
type Source struct {
	Driver          core.Driver    `json:"driver"`
	EngineVersion   string         `json:"engineVersion,omitempty"`
	Database        string         `json:"database,omitempty"`
	CatalogIdentity string         `json:"catalogIdentity,omitempty"`
	IdentifierRule  IdentifierRule `json:"identifierRule"`
	Collation       string         `json:"collation,omitempty"`
	Consistency     string         `json:"consistencyMode,omitempty"`
	ProviderOp      string         `json:"providerOp,omitempty"`
}

// Stats 是快照规模，便于界面展示与预算核对。
type Stats struct {
	Relations      int   `json:"relations"`
	Columns        int   `json:"columns"`
	Indexes        int   `json:"indexes"`
	Constraints    int   `json:"constraints"`
	BytesEstimate  int64 `json:"bytesEstimate"`
	CatalogQueries int   `json:"catalogQueries"`
}

// Snapshot 是一份不可变的结构快照。
//
// 字段顺序即文件顺序：stats 刻意排在 relations 之前，使 Inspect 只读文件头部
// 也能拿到关系数（大快照的关系数组会超出头部读取上限）。
type Snapshot struct {
	FormatVersion   int        `json:"formatVersion"`
	SnapshotID      string     `json:"snapshotId"`
	CapturedAt      time.Time  `json:"capturedAt"`
	Source          Source     `json:"source"`
	Scope           Scope      `json:"scope"`
	Coverage        []Coverage `json:"coverage,omitempty"`
	Stats           Stats      `json:"stats"`
	Relations       []Relation `json:"relations"`
	ContentDigest   string     `json:"contentDigest,omitempty"`
	StructureDigest string     `json:"structureDigest,omitempty"`
}

// Clone 返回深拷贝，避免调用方改动已冻结的快照。
func (s *Snapshot) Clone() *Snapshot {
	if s == nil {
		return nil
	}
	out := *s
	out.Coverage = cloneCoverage(s.Coverage)
	out.Scope.Notes = cloneCoverage(s.Scope.Notes)
	out.Relations = make([]Relation, len(s.Relations))
	for i, rel := range s.Relations {
		c := rel
		c.Columns = append([]Column(nil), rel.Columns...)
		c.UniqueKeys = cloneKeys(rel.UniqueKeys)
		c.ForeignKeys = cloneForeignKeys(rel.ForeignKeys)
		c.Checks = append([]Check(nil), rel.Checks...)
		c.Indexes = cloneIndexes(rel.Indexes)
		c.Coverage = cloneCoverage(rel.Coverage)
		if rel.PrimaryKey != nil {
			key := *rel.PrimaryKey
			key.Columns = append([]KeyColumn(nil), rel.PrimaryKey.Columns...)
			c.PrimaryKey = &key
		}
		out.Relations[i] = c
	}
	return &out
}

func cloneKeys(src []Key) []Key {
	if src == nil {
		return nil
	}
	out := make([]Key, len(src))
	for i, k := range src {
		out[i] = k
		out[i].Columns = append([]KeyColumn(nil), k.Columns...)
	}
	return out
}

func cloneForeignKeys(src []ForeignKey) []ForeignKey {
	if src == nil {
		return nil
	}
	out := make([]ForeignKey, len(src))
	for i, f := range src {
		out[i] = f
		out[i].Columns = append([]KeyColumn(nil), f.Columns...)
		out[i].RefColumns = append([]string(nil), f.RefColumns...)
		out[i].Coverage = cloneCoverage(f.Coverage)
	}
	return out
}

func cloneIndexes(src []Index) []Index {
	if src == nil {
		return nil
	}
	out := make([]Index, len(src))
	for i, idx := range src {
		out[i] = idx
		out[i].Columns = append([]KeyColumn(nil), idx.Columns...)
		out[i].Coverage = cloneCoverage(idx.Coverage)
	}
	return out
}

func cloneCoverage(src []Coverage) []Coverage {
	if src == nil {
		return nil
	}
	out := make([]Coverage, len(src))
	for i, c := range src {
		out[i] = c
		if c.Extra != nil {
			out[i].Extra = make(map[string]int, len(c.Extra))
			for k, v := range c.Extra {
				out[i].Extra[k] = v
			}
		}
	}
	return out
}

// NormalizeIdentifier 按来源规则生成用于匹配与排序的键。
func NormalizeIdentifier(rule IdentifierRule, value string) string {
	switch rule {
	case RuleFoldCI:
		return strings.Map(foldRune, value)
	case RuleExact, RuleUncertain:
		return value
	default:
		return value
	}
}

func foldRune(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + ('a' - 'A')
	}
	return r
}

// RelationKey 返回关系的匹配键（schema + name，按来源规则归一）。
func (s *Snapshot) RelationKey(rel Relation) string {
	rule := s.Source.IdentifierRule
	return NormalizeIdentifier(rule, rel.Schema) + "\x00" + NormalizeIdentifier(rule, rel.Name)
}

// Sort 把关系与子对象固定排序，保证同一输入产生同一字节与同一差异顺序。
func (s *Snapshot) Sort() {
	rule := s.Source.IdentifierRule
	sort.SliceStable(s.Relations, func(i, j int) bool {
		a, b := s.Relations[i], s.Relations[j]
		ak, bk := NormalizeIdentifier(rule, a.Schema)+"\x00"+NormalizeIdentifier(rule, a.Name), NormalizeIdentifier(rule, b.Schema)+"\x00"+NormalizeIdentifier(rule, b.Name)
		if ak != bk {
			return ak < bk
		}
		return a.Name < b.Name
	})
	for i := range s.Relations {
		rel := &s.Relations[i]
		sort.SliceStable(rel.Columns, func(a, b int) bool {
			if rel.Columns[a].Position != rel.Columns[b].Position {
				return rel.Columns[a].Position < rel.Columns[b].Position
			}
			return rel.Columns[a].Name < rel.Columns[b].Name
		})
		sort.SliceStable(rel.UniqueKeys, func(a, b int) bool {
			if rel.UniqueKeys[a].Name != rel.UniqueKeys[b].Name {
				return NormalizeIdentifier(rule, rel.UniqueKeys[a].Name) < NormalizeIdentifier(rule, rel.UniqueKeys[b].Name)
			}
			return rel.UniqueKeys[a].Name < rel.UniqueKeys[b].Name
		})
		sort.SliceStable(rel.ForeignKeys, func(a, b int) bool {
			if rel.ForeignKeys[a].Name != rel.ForeignKeys[b].Name {
				return NormalizeIdentifier(rule, rel.ForeignKeys[a].Name) < NormalizeIdentifier(rule, rel.ForeignKeys[b].Name)
			}
			return rel.ForeignKeys[a].Name < rel.ForeignKeys[b].Name
		})
		sort.SliceStable(rel.Checks, func(a, b int) bool {
			if rel.Checks[a].Name != rel.Checks[b].Name {
				return NormalizeIdentifier(rule, rel.Checks[a].Name) < NormalizeIdentifier(rule, rel.Checks[b].Name)
			}
			return rel.Checks[a].Name < rel.Checks[b].Name
		})
		sort.SliceStable(rel.Indexes, func(a, b int) bool {
			if rel.Indexes[a].Name != rel.Indexes[b].Name {
				return NormalizeIdentifier(rule, rel.Indexes[a].Name) < NormalizeIdentifier(rule, rel.Indexes[b].Name)
			}
			return rel.Indexes[a].Name < rel.Indexes[b].Name
		})
		for j := range rel.Indexes {
			keyOrder(rel.Indexes[j].Columns)
		}
		if rel.PrimaryKey != nil {
			keyOrder(rel.PrimaryKey.Columns)
		}
		for j := range rel.UniqueKeys {
			keyOrder(rel.UniqueKeys[j].Columns)
		}
		for j := range rel.ForeignKeys {
			keyOrder(rel.ForeignKeys[j].Columns)
		}
	}
	sort.SliceStable(s.Coverage, func(i, j int) bool { return coverageLess(s.Coverage[i], s.Coverage[j]) })
	sort.SliceStable(s.Scope.Notes, func(i, j int) bool { return coverageLess(s.Scope.Notes[i], s.Scope.Notes[j]) })
}

func keyOrder(cols []KeyColumn) {
	sort.SliceStable(cols, func(i, j int) bool { return cols[i].Position < cols[j].Position })
}

func coverageLess(a, b Coverage) bool {
	if a.Aspect != b.Aspect {
		return a.Aspect < b.Aspect
	}
	if a.Status != b.Status {
		return a.Status < b.Status
	}
	return a.Reason < b.Reason
}

// Validate 拒绝结构不完整或可能泄露越界语义的快照。
func (s *Snapshot) Validate() error {
	if s == nil {
		return invalid("schemacmp.validate", "快照为空")
	}
	if s.FormatVersion != FormatVersion {
		return invalid("schemacmp.validate", fmt.Sprintf("未知的快照格式版本 %d（本版本支持 %d）", s.FormatVersion, FormatVersion))
	}
	switch s.Source.Driver {
	case core.DriverPostgres, core.DriverMSSQL:
	default:
		return invalid("schemacmp.validate", "仅支持 PostgreSQL 与 SQL Server 结构快照")
	}
	switch s.Source.IdentifierRule {
	case RuleExact, RuleFoldCI, RuleUncertain:
	default:
		return invalid("schemacmp.validate", "未知的标识符匹配规则")
	}
	if !s.Scope.Relations.Valid() {
		return invalid("schemacmp.validate", "未知的目录枚举状态")
	}
	if strings.ContainsRune(s.Scope.Schema, 0) {
		return invalid("schemacmp.validate", "架构名包含非法字符")
	}
	seen := make(map[string]struct{}, len(s.Relations))
	for i := range s.Relations {
		rel := &s.Relations[i]
		if rel.Name == "" || strings.ContainsRune(rel.Name, 0) || strings.ContainsRune(rel.Schema, 0) {
			return invalid("schemacmp.validate", "对象名非法")
		}
		key := s.RelationKey(*rel)
		if _, dup := seen[key]; dup {
			return invalid("schemacmp.validate", fmt.Sprintf("存在重复的对象标识 %s", rel.Name))
		}
		seen[key] = struct{}{}
		if err := validateRelation(rel); err != nil {
			return err
		}
	}
	for _, c := range s.Coverage {
		if !c.Status.Valid() {
			return invalid("schemacmp.validate", "未知的覆盖状态")
		}
	}
	return nil
}

func validateRelation(rel *Relation) error {
	if len(rel.Columns) > maxColumnsPerRelation || len(rel.Indexes) > maxChildrenPerRelation ||
		len(rel.UniqueKeys)+len(rel.ForeignKeys)+len(rel.Checks) > maxChildrenPerRelation {
		return invalid("schemacmp.validate", fmt.Sprintf("关系 %s 的子对象数量超过上限", rel.Name))
	}
	positions := make(map[int]struct{}, len(rel.Columns))
	for _, col := range rel.Columns {
		if col.Name == "" || strings.ContainsRune(col.Name, 0) {
			return invalid("schemacmp.validate", fmt.Sprintf("关系 %s 存在非法列名", rel.Name))
		}
		if col.Position < 1 {
			return invalid("schemacmp.validate", fmt.Sprintf("关系 %s 的列序号非法", rel.Name))
		}
		if _, dup := positions[col.Position]; dup {
			return invalid("schemacmp.validate", fmt.Sprintf("关系 %s 存在重复列序号 %d", rel.Name, col.Position))
		}
		positions[col.Position] = struct{}{}
	}
	for _, c := range rel.Coverage {
		if !c.Status.Valid() {
			return invalid("schemacmp.validate", fmt.Sprintf("关系 %s 存在非法覆盖状态", rel.Name))
		}
	}
	if rel.PrimaryKey != nil {
		if err := validateKeyColumns(rel.Name, rel.PrimaryKey.Columns); err != nil {
			return err
		}
	}
	for _, k := range rel.UniqueKeys {
		if err := validateKeyColumns(rel.Name, k.Columns); err != nil {
			return err
		}
	}
	for _, f := range rel.ForeignKeys {
		if err := validateKeyColumns(rel.Name, f.Columns); err != nil {
			return err
		}
	}
	for _, i := range rel.Indexes {
		if err := validateKeyColumns(rel.Name, i.Columns); err != nil {
			return err
		}
	}
	return nil
}

// validateKeyColumns 要求每个键列要么引用列名，要么携带目录返回的表达式文本。
func validateKeyColumns(relation string, cols []KeyColumn) error {
	for _, col := range cols {
		if strings.TrimSpace(col.Name) == "" && strings.TrimSpace(col.Expression) == "" {
			return invalid("schemacmp.validate", fmt.Sprintf("关系 %s 存在既无列名也无表达式的键列", relation))
		}
		if strings.ContainsRune(col.Name, 0) || strings.ContainsRune(col.Expression, 0) {
			return invalid("schemacmp.validate", fmt.Sprintf("关系 %s 的键列标识非法", relation))
		}
		if col.Position < 1 {
			return invalid("schemacmp.validate", fmt.Sprintf("关系 %s 的键列序号非法", relation))
		}
	}
	return nil
}

// Complete 报告快照是否可作为「完整结构事实」参与删除判定。
func (s *Snapshot) Complete() bool {
	if s == nil {
		return false
	}
	if !s.Scope.Relations.Observable() {
		return false
	}
	for _, c := range s.Coverage {
		if c.Aspect == AspectBudget || c.Aspect == AspectEnumeration || c.Aspect == AspectConsistency {
			if !c.Status.Observable() {
				return false
			}
		}
	}
	return true
}

// RelationIssues 汇总关系内部不可完整判定的侧（列/约束/索引/一致性）。
func (rel Relation) RelationIssues() []Coverage {
	var out []Coverage
	for _, c := range rel.Coverage {
		switch c.Aspect {
		case AspectColumns, AspectPrimaryKeys, AspectUniqueKeys, AspectForeignKeys, AspectChecks, AspectIndexes, AspectConsistency, AspectBudget:
			if !c.Status.Observable() {
				out = append(out, c)
			}
		}
	}
	return out
}

// 采集侧名称（coverage.aspect）——文档与界面共用，避免拼写漂移。
const (
	AspectEnumeration   = "relations-enumeration"
	AspectColumns       = "columns"
	AspectPrimaryKeys   = "primary-keys"
	AspectUniqueKeys    = "unique-keys"
	AspectForeignKeys   = "foreign-keys"
	AspectChecks        = "checks"
	AspectIndexes       = "indexes"
	AspectExpressions   = "expressions"
	AspectConsistency   = "consistency"
	AspectBudget        = "budget"
	AspectCatalogAccess = "catalog-access"
	// AspectRelationKinds 声明本次采集实际覆盖了哪些对象类型。
	// Extra 以类型名为键：1=该类型已完整枚举，0=未纳入采集。
	// 只有被枚举的类型才能把「对照侧缺席」判为新增/删除。
	AspectRelationKinds = "relation-kinds"
)
