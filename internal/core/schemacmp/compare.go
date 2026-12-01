package schemacmp

import (
	"fmt"
	"sort"
	"time"

	"opstool/internal/core"
)

// ChangeKind 是关系级判定结果。
type ChangeKind string

const (
	// ChangeAdded 表示右侧确定不存在该对象（仅在可证明完整时给出）。
	ChangeAdded ChangeKind = "added"
	// ChangeRemoved 表示左侧确定不存在该对象（仅在可证明完整时给出）。
	ChangeRemoved ChangeKind = "removed"
	// ChangeModified 表示同一对象存在结构差异。
	ChangeModified ChangeKind = "modified"
	// ChangeIndeterminate 表示受权限、预算截断或范围影响，无法判定。
	ChangeIndeterminate ChangeKind = "indeterminate"
)

// 变更所属结构面（Change.Aspect）。
const (
	SideScope       = "scope"
	SideRelation    = "relation"
	SideColumns     = "columns"
	SidePrimaryKey  = "primary-key"
	SideUniqueKeys  = "unique-keys"
	SideForeignKeys = "foreign-keys"
	SideChecks      = "checks"
	SideIndexes     = "indexes"
)

// Change 是一条字段级差异。Left/Right 为目录原文，
// LeftNorm/RightNorm 为可证明归一后的对照值。
type Change struct {
	Aspect    string `json:"aspect"`
	Target    string `json:"target,omitempty"`
	Field     string `json:"field"`
	Left      string `json:"left,omitempty"`
	Right     string `json:"right,omitempty"`
	LeftNorm  string `json:"leftNormalized,omitempty"`
	RightNorm string `json:"rightNormalized,omitempty"`
	Proven    bool   `json:"proven"`
	Note      string `json:"note,omitempty"`
}

// RelationDiff 是一张关系在同一引擎对照下的判定结果。
type RelationDiff struct {
	Key       string     `json:"key"`
	Name      string     `json:"name"`
	LeftName  string     `json:"leftName,omitempty"`
	RightName string     `json:"rightName,omitempty"`
	Kind      ChangeKind `json:"kind"`
	Changes   []Change   `json:"changes,omitempty"`
	Reasons   []string   `json:"reasons,omitempty"`
	Evidence  []Coverage `json:"evidence,omitempty"`
}

// ProvenChanges 返回该关系内可证明的差异条数。
func (r RelationDiff) ProvenChanges() int {
	var n int
	for _, c := range r.Changes {
		if c.Proven {
			n++
		}
	}
	return n
}

// Side 是对照中一侧的冻结范围与身份。
type Side struct {
	SnapshotID      string         `json:"snapshotId"`
	CapturedAt      string         `json:"capturedAt"`
	Driver          core.Driver    `json:"driver"`
	EngineVersion   string         `json:"engineVersion,omitempty"`
	Database        string         `json:"database,omitempty"`
	Schema          string         `json:"schema"`
	IdentifierRule  IdentifierRule `json:"identifierRule"`
	Scope           CoverageStatus `json:"scope"`
	Complete        bool           `json:"complete"`
	Relations       int            `json:"relations"`
	ContentDigest   string         `json:"contentDigest,omitempty"`
	StructureDigest string         `json:"structureDigest,omitempty"`
}

// DiffSummary 是差异计数，便于界面概要展示。
type DiffSummary struct {
	LeftRelations  int `json:"leftRelations"`
	RightRelations int `json:"rightRelations"`
	Added          int `json:"added"`
	Removed        int `json:"removed"`
	Modified       int `json:"modified"`
	Indeterminate  int `json:"indeterminate"`
	Unchanged      int `json:"unchanged"`
	ProvenChanges  int `json:"provenChanges"`
	UnprovenItems  int `json:"unprovenItems"`
}

// Diff 是一次确定性同引擎结构对照的结果。
//
// 结果不含时间戳：同一对输入永远产生同一字节，便于归档与复算。
type Diff struct {
	FormatVersion   int            `json:"formatVersion"`
	Left            Side           `json:"left"`
	Right           Side           `json:"right"`
	ScopeComparable bool           `json:"scopeComparable"`
	ScopeChanges    []Change       `json:"scopeChanges,omitempty"`
	Relations       []RelationDiff `json:"relations"`
	Summary         DiffSummary    `json:"summary"`
}

// Total 返回被判定为有变化的关系数（含无法判定）。
func (d *Diff) Total() int {
	if d == nil {
		return 0
	}
	return d.Summary.Added + d.Summary.Removed + d.Summary.Modified + d.Summary.Indeterminate
}

// HasChanges 报告对照是否产生任何关系级或范围级差异。
func (d *Diff) HasChanges() bool {
	if d == nil {
		return false
	}
	return d.Total() != 0 || len(d.ScopeChanges) != 0
}

// RelationsOf 按判定类型筛选关系差异，保持原有稳定顺序。
func (d *Diff) RelationsOf(kind ChangeKind) []RelationDiff {
	if d == nil {
		return nil
	}
	var out []RelationDiff
	for _, rel := range d.Relations {
		if rel.Kind == kind {
			out = append(out, rel)
		}
	}
	return out
}

// Find 按匹配键或任一侧名称查找关系差异。
func (d *Diff) Find(name string) (RelationDiff, bool) {
	if d == nil {
		return RelationDiff{}, false
	}
	for _, rel := range d.Relations {
		if rel.Key == name || rel.LeftName == name || rel.RightName == name {
			return rel, true
		}
	}
	return RelationDiff{}, false
}

type foldInfo struct {
	enabled bool
	proven  bool
}

// Compare 对照两份同引擎快照。
//
// 判定原则：
//   - 对象按稳定名称归属（先精确、再按可证明的折叠语义），不使用 OID 等瞬时标识；
//   - 只有当缺席一侧能证明清单完整时，缺席才判为 added/removed；
//   - 权限受限、预算截断、采集中断、范围不等、语义未证明的差异一律归为无法判定；
//   - 仅对可证明等价的文本变化降噪，其余保留目录原文对照。
func Compare(left, right *Snapshot) (*Diff, error) {
	if left == nil || right == nil {
		return nil, invalid("schemacmp.compare", "对照需要两份快照")
	}
	if err := left.Validate(); err != nil {
		return nil, err
	}
	if err := right.Validate(); err != nil {
		return nil, err
	}
	if left.Source.Driver != right.Source.Driver {
		return nil, core.NewError(core.ErrInvalid, "schemacmp.compare",
			fmt.Sprintf("跨引擎结构比较不受支持：%s 与 %s（首版仅 PostgreSQL↔PostgreSQL、SQL Server↔SQL Server）",
				left.Source.Driver, right.Source.Driver), nil)
	}
	fold := foldMode(left.Source.IdentifierRule, right.Source.IdentifierRule)
	c := &comparer{fold: fold, leftRule: left.Source.IdentifierRule, rightRule: right.Source.IdentifierRule}
	diff := &Diff{FormatVersion: FormatVersion, Left: sideOf(left), Right: sideOf(right)}

	schemaLeft := left.Scope.Schema
	schemaRight := right.Scope.Schema
	switch {
	case schemaLeft == schemaRight:
		diff.ScopeComparable = true
	case fold.enabled && foldKey(schemaLeft) == foldKey(schemaRight):
		diff.ScopeComparable = true
		diff.ScopeChanges = append(diff.ScopeChanges, Change{
			Aspect: SideScope, Field: "schema", Left: schemaLeft, Right: schemaRight, Proven: fold.proven,
			Note: "架构名仅在大小写折叠后相同，按排序规则语义视为同一范围",
		})
	default:
		diff.ScopeComparable = false
		diff.ScopeChanges = append(diff.ScopeChanges, Change{
			Aspect: SideScope, Field: "schema", Left: schemaLeft, Right: schemaRight, Proven: false,
			Note: "两侧架构不同，缺席对象不能判定为新增或删除",
		})
	}
	if left.Source.Database != right.Source.Database {
		diff.ScopeChanges = append(diff.ScopeChanges, Change{
			Aspect: SideScope, Field: "database", Left: left.Source.Database, Right: right.Source.Database, Proven: false,
			Note: "两个库的结构对照仅作差异展示，缺席项不判定为删除",
		})
	}
	if !left.Complete() {
		diff.ScopeChanges = append(diff.ScopeChanges, Change{
			Aspect: SideScope, Field: "left-scope", Left: string(left.Scope.Relations), Proven: false,
			Note: "左侧范围无法证明完整，新增项可能被误判为删除",
		})
	}
	if !right.Complete() {
		diff.ScopeChanges = append(diff.ScopeChanges, Change{
			Aspect: SideScope, Field: "right-scope", Right: string(right.Scope.Relations), Proven: false,
			Note: "右侧范围无法证明完整，缺席项不判定为删除",
		})
	}

	leftRels, rightRels := left.Relations, right.Relations
	c.scopeComparable = diff.ScopeComparable
	pairs, leftOnly, rightOnly := matchRelations(leftRels, rightRels, fold)
	for _, p := range pairs {
		c.compareRelation(diff, leftRels[p.left], rightRels[p.right], p.proven)
	}
	for _, i := range leftOnly {
		c.absentRelation(diff, leftRels[i], right, ChangeRemoved)
	}
	for _, i := range rightOnly {
		c.absentRelation(diff, rightRels[i], left, ChangeAdded)
	}
	sort.SliceStable(diff.Relations, func(i, j int) bool {
		if diff.Relations[i].Key != diff.Relations[j].Key {
			return diff.Relations[i].Key < diff.Relations[j].Key
		}
		return diff.Relations[i].Kind < diff.Relations[j].Kind
	})
	finalizeDiff(diff)
	return diff, nil
}

// foldMode 决定两侧名称是否允许折叠匹配，以及折叠匹配是否可作为判定依据。
func foldMode(left, right IdentifierRule) foldInfo {
	switch {
	case left == RuleFoldCI && right == RuleFoldCI:
		return foldInfo{enabled: true, proven: true}
	case left == RuleExact && right == RuleExact:
		return foldInfo{}
	default:
		// 任一侧为 uncertain，或两侧规则不同：折叠匹配只作为线索。
		return foldInfo{enabled: true, proven: false}
	}
}

func foldKey(value string) string {
	return NormalizeIdentifier(RuleFoldCI, value)
}

func sideOf(snap *Snapshot) Side {
	return Side{
		SnapshotID: snap.SnapshotID, CapturedAt: snap.CapturedAt.UTC().Format(time.RFC3339),
		Driver: snap.Source.Driver, EngineVersion: snap.Source.EngineVersion,
		Database: snap.Source.Database, Schema: snap.Scope.Schema,
		IdentifierRule: snap.Source.IdentifierRule, Scope: snap.Scope.Relations,
		Complete: snap.Complete(), Relations: len(snap.Relations),
		ContentDigest: snap.ContentDigest, StructureDigest: snap.StructureDigest,
	}
}
