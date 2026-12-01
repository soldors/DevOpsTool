package schemacmp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// DigestPrefix 标记摘要算法，便于以后替换算法而不产生歧义。
const DigestPrefix = "sha256:"

// Seal 计算并写入内容摘要与结构摘要。
//
// 两者刻意分离：
//   - ContentDigest 绑定快照的完整字节（含采集时间、来源标识），用于文件回读校验；
//   - StructureDigest 只绑定归一化后的结构事实，采集日期、瞬时 ID、体积统计与
//     自由文本原因都不进入摘要，避免同结构因噪声被判定为差异。
func Seal(snap *Snapshot) error {
	if snap == nil {
		return invalid("schemacmp.seal", "快照为空")
	}
	snap.ContentDigest = ""
	snap.StructureDigest = ""
	content, err := canonicalJSON(snap)
	if err != nil {
		return err
	}
	snap.ContentDigest = digestOf(content)
	structure, err := canonicalJSON(snap.structureProjection())
	if err != nil {
		return err
	}
	snap.StructureDigest = digestOf(structure)
	return nil
}

// digestOf 返回 "sha256:<hex>" 形式的摘要。
func digestOf(payload []byte) string {
	sum := sha256.Sum256(payload)
	return DigestPrefix + hex.EncodeToString(sum[:])
}

func canonicalJSON(value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, invalid("schemacmp.digest", fmt.Sprintf("快照序列化失败: %v", err))
	}
	return data, nil
}

// CanonicalStructureBytes 返回结构投影的规范化字节（不含采集时间、瞬时 ID 与体积统计）。
//
// 用于与独立系统目录查询做对账：同一结构在两次采集中必须产生同一字节。
func CanonicalStructureBytes(snap *Snapshot) ([]byte, error) {
	if snap == nil {
		return nil, invalid("schemacmp.digest", "快照为空")
	}
	return canonicalJSON(snap.structureProjection())
}

// DigestOfBytes 计算任意字节的摘要，供外部对账结果与快照摘要使用同一算法。
func DigestOfBytes(data []byte) string { return digestOf(data) }

// structureProjection 构造结构对照视图：仅保留可比较的结构事实。
func (s *Snapshot) structureProjection() any {
	rule := s.Source.IdentifierRule
	relations := make([]projectionRelation, 0, len(s.Relations))
	for _, rel := range s.Relations {
		p := projectionRelation{
			Key:         s.RelationKey(rel),
			Kind:        rel.Kind,
			Readable:    rel.Readable,
			Columns:     make([]projectionColumn, 0, len(rel.Columns)),
			UniqueKeys:  make([]projectionKey, 0, len(rel.UniqueKeys)),
			ForeignKeys: make([]projectionFK, 0, len(rel.ForeignKeys)),
			Checks:      make([]projectionCheck, 0, len(rel.Checks)),
			Indexes:     make([]projectionIndex, 0, len(rel.Indexes)),
			Coverage:    projectionCoverage(rel.Coverage),
		}
		for _, c := range rel.Columns {
			p.Columns = append(p.Columns, projectionColumn{
				Name: NormalizeIdentifier(rule, c.Name), RawName: c.Name, Position: c.Position,
				DataType: NormalizeType(c.DataType), Nullable: c.Nullable,
				Default: c.DefaultNorm, DefaultKind: c.DefaultKind, Identity: NormalizeExpression(c.Identity),
				Computed:  NormalizeExpression(c.Computed),
				Generated: NormalizeType(c.Generated), Collation: NormalizeType(c.Collation), Comment: c.Comment,
			})
		}
		if rel.PrimaryKey != nil {
			key := projectionKey{Name: NormalizeIdentifier(rule, rel.PrimaryKey.Name), Columns: projectionKeyColumns(rule, rel.PrimaryKey.Columns)}
			if rel.PrimaryKey.NullsNotDistinct != nil {
				value := *rel.PrimaryKey.NullsNotDistinct
				key.NullsNotDistinct = &value
			}
			p.PrimaryKey = &key
		}
		for _, k := range rel.UniqueKeys {
			item := projectionKey{Name: NormalizeIdentifier(rule, k.Name), Columns: projectionKeyColumns(rule, k.Columns)}
			if k.NullsNotDistinct != nil {
				value := *k.NullsNotDistinct
				item.NullsNotDistinct = &value
			}
			p.UniqueKeys = append(p.UniqueKeys, item)
		}
		for _, f := range rel.ForeignKeys {
			p.ForeignKeys = append(p.ForeignKeys, projectionFK{
				Name: NormalizeIdentifier(rule, f.Name), Columns: projectionKeyColumns(rule, f.Columns),
				Ref:        fmt.Sprintf("%s.%s.%s", NormalizeIdentifier(rule, f.RefDatabase), NormalizeIdentifier(rule, f.RefSchema), NormalizeIdentifier(rule, f.RefTable)),
				RefColumns: append([]string(nil), f.RefColumns...), OnDelete: f.OnDelete, OnUpdate: f.OnUpdate,
				MatchType: f.MatchType, Deferrable: f.Deferrable, Enforced: f.Enforced, RefInScope: f.RefInScope,
				Coverage: projectionCoverage(f.Coverage),
			})
		}
		for _, c := range rel.Checks {
			expr := c.ExprNorm
			if expr == "" {
				expr = NormalizeExpression(c.Expr)
			}
			p.Checks = append(p.Checks, projectionCheck{Name: NormalizeIdentifier(rule, c.Name), Expr: expr, Raw: c.Expr, Enforced: c.Enforced})
		}
		for _, i := range rel.Indexes {
			pred := i.PredicateNorm
			if pred == "" {
				pred = NormalizeExpression(i.Predicate)
			}
			p.Indexes = append(p.Indexes, projectionIndex{
				Name: NormalizeIdentifier(rule, i.Name), Unique: i.Unique, Primary: i.Primary,
				Method: NormalizeType(i.Method), Columns: projectionKeyColumns(rule, i.Columns),
				Predicate: pred, Definition: NormalizeExpression(i.Definition), Clustered: i.Clustered, Valid: i.Valid,
				Coverage: projectionCoverage(i.Coverage),
			})
		}
		relations = append(relations, p)
	}
	return projectionSnapshot{
		Version: s.FormatVersion, Rule: string(rule), Schema: NormalizeIdentifier(rule, s.Scope.Schema),
		Relations: relations, Scope: s.Scope.Relations,
		Coverage: projectionCoverage(s.Coverage),
	}
}

func projectionCoverage(src []Coverage) []projectionCoverageItem {
	out := make([]projectionCoverageItem, 0, len(src))
	for _, c := range src {
		if c.Aspect != AspectColumns && c.Aspect != AspectPrimaryKeys && c.Aspect != AspectUniqueKeys &&
			c.Aspect != AspectForeignKeys && c.Aspect != AspectChecks && c.Aspect != AspectIndexes &&
			c.Aspect != AspectBudget && c.Aspect != AspectConsistency && c.Aspect != AspectExpressions &&
			c.Aspect != AspectEnumeration && c.Aspect != AspectCatalogAccess {
			continue
		}
		out = append(out, projectionCoverageItem{Aspect: c.Aspect, Status: string(c.Status)})
	}
	return out
}

func projectionKeyColumns(rule IdentifierRule, cols []KeyColumn) []projectionKeyColumn {
	out := make([]projectionKeyColumn, 0, len(cols))
	for _, c := range cols {
		nulls := -1
		if c.NullsFirst != nil {
			nulls = 0
			if *c.NullsFirst {
				nulls = 1
			}
		}
		out = append(out, projectionKeyColumn{
			Name: NormalizeIdentifier(rule, c.Name), Expression: NormalizeExpression(c.Expression),
			Position: c.Position, Descending: c.Descending, Nulls: nulls, Included: c.Included,
		})
	}
	return out
}

type projectionSnapshot struct {
	Version   int                      `json:"v"`
	Rule      string                   `json:"rule"`
	Schema    string                   `json:"schema"`
	Relations []projectionRelation     `json:"relations"`
	Scope     CoverageStatus           `json:"scope"`
	Coverage  []projectionCoverageItem `json:"coverage"`
}

type projectionCoverageItem struct {
	Aspect string `json:"a"`
	Status string `json:"s"`
}

type projectionRelation struct {
	Key         string                   `json:"key"`
	Kind        string                   `json:"kind"`
	Readable    bool                     `json:"readable"`
	PrimaryKey  *projectionKey           `json:"pk,omitempty"`
	UniqueKeys  []projectionKey          `json:"uk"`
	ForeignKeys []projectionFK           `json:"fk"`
	Checks      []projectionCheck        `json:"check"`
	Indexes     []projectionIndex        `json:"index"`
	Columns     []projectionColumn       `json:"columns"`
	Coverage    []projectionCoverageItem `json:"coverage"`
}

type projectionColumn struct {
	Name        string `json:"name"`
	RawName     string `json:"raw"`
	Position    int    `json:"pos"`
	DataType    string `json:"type"`
	Nullable    bool   `json:"nullable"`
	Default     string `json:"default"`
	DefaultKind string `json:"defaultKind"`
	Identity    string `json:"identity"`
	Computed    string `json:"computed,omitempty"`
	Generated   string `json:"generated"`
	Collation   string `json:"collation"`
	Comment     string `json:"comment"`
}

type projectionKeyColumn struct {
	Name       string `json:"name"`
	Expression string `json:"expr,omitempty"`
	Position   int    `json:"pos"`
	Descending bool   `json:"desc"`
	Nulls      int    `json:"nulls"`
	Included   bool   `json:"inc"`
}

type projectionKey struct {
	Name             string                `json:"name"`
	Columns          []projectionKeyColumn `json:"columns"`
	NullsNotDistinct *bool                 `json:"nnd,omitempty"`
}

type projectionFK struct {
	Name       string                   `json:"name"`
	Columns    []projectionKeyColumn    `json:"columns"`
	Ref        string                   `json:"ref"`
	RefColumns []string                 `json:"refColumns"`
	OnDelete   string                   `json:"onDelete"`
	OnUpdate   string                   `json:"onUpdate"`
	MatchType  string                   `json:"match"`
	Deferrable string                   `json:"deferrable"`
	Enforced   string                   `json:"enforced"`
	RefInScope *bool                    `json:"refInScope,omitempty"`
	Coverage   []projectionCoverageItem `json:"coverage"`
}

type projectionCheck struct {
	Name     string `json:"name"`
	Expr     string `json:"expr"`
	Raw      string `json:"raw"`
	Enforced string `json:"enforced"`
}

type projectionIndex struct {
	Name       string                   `json:"name"`
	Unique     bool                     `json:"unique"`
	Primary    bool                     `json:"primary"`
	Method     string                   `json:"method"`
	Columns    []projectionKeyColumn    `json:"columns"`
	Predicate  string                   `json:"predicate"`
	Definition string                   `json:"definition"`
	Clustered  *bool                    `json:"clustered,omitempty"`
	Valid      *bool                    `json:"valid,omitempty"`
	Coverage   []projectionCoverageItem `json:"coverage"`
}
