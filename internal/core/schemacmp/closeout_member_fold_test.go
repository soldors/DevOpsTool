package schemacmp

// 收口回归：唯一约束/外键/CHECK/索引名称仅靠未证实折叠配对时，其字段差异只作对照证据；
// 精确匹配与两侧都已证实的 CI 折叠仍可判定，同一关系的其他独立差异也仍可判 modified。

import (
	"testing"

	"opstool/internal/core"
)

var closeoutMemberKinds = []string{"unique-key", "foreign-key", "check", "index"}

// closeoutMemberSnapshot 构造只含一个成员对象的 MSSQL 关系快照。
func closeoutMemberSnapshot(t *testing.T, kind string, rule IdentifierRule, name, key, filter, onDelete string, unique bool) *Snapshot {
	t.Helper()
	rel := mssqlRelation("dbo", "orders", column("a", 1, "int", false, ""), column("b", 2, "int", false, ""))
	cols := []KeyColumn{{Name: key, Position: 1}}
	switch kind {
	case "unique-key":
		rel.UniqueKeys = []Key{{Name: name, Columns: cols}}
	case "foreign-key":
		rel.ForeignKeys = []ForeignKey{{Name: name, Columns: cols, RefSchema: "dbo", RefTable: "reference",
			RefColumns: []string{"id"}, OnDelete: onDelete}}
	case "check":
		rel.Checks = []Check{{Name: name, Expr: filter}}
	case "index":
		rel.Indexes = []Index{{Name: name, Columns: cols, Unique: unique}}
	default:
		t.Fatalf("unknown member kind %q", kind)
	}
	return sideSnapshot(t, sideConfig{driver: core.DriverMSSQL, schema: "dbo", rule: rule, rels: []Relation{rel}})
}

func closeoutMemberAspect(kind string) string {
	switch kind {
	case "unique-key":
		return SideUniqueKeys
	case "foreign-key":
		return SideForeignKeys
	case "check":
		return SideChecks
	default:
		return SideIndexes
	}
}

func TestCloseoutUnprovenMemberFoldPairingIsEvidence(t *testing.T) {
	for _, kind := range closeoutMemberKinds {
		t.Run(kind, func(t *testing.T) {
			left := closeoutMemberSnapshot(t, kind, RuleExact, "Member", "a", "a > 0", "NO ACTION", false)
			right := closeoutMemberSnapshot(t, kind, RuleUncertain, "member", "b", "a > 1", "CASCADE", true)
			rd := relDiff(t, mustCompare(t, left, right), "orders")
			if rd.Kind != ChangeIndeterminate || rd.ProvenChanges() != 0 {
				t.Fatalf("unproven %s pairing gave kind=%s proved=%d changes=%+v", kind, rd.Kind, rd.ProvenChanges(), rd.Changes)
			}
			for _, change := range rd.Changes {
				if change.Aspect == closeoutMemberAspect(kind) && change.Field != "nameCase" && change.Proven {
					t.Fatalf("%s field change dependent on unproven pairing is proven: %+v", kind, change)
				}
			}
		})
	}
}

func TestCloseoutMemberFoldDecisivePairings(t *testing.T) {
	for _, kind := range closeoutMemberKinds {
		t.Run(kind+"/exact", func(t *testing.T) {
			left := closeoutMemberSnapshot(t, kind, RuleExact, "member", "a", "a > 0", "NO ACTION", false)
			right := closeoutMemberSnapshot(t, kind, RuleExact, "member", "b", "a > 1", "CASCADE", true)
			rd := relDiff(t, mustCompare(t, left, right), "orders")
			if rd.Kind != ChangeModified || rd.ProvenChanges() == 0 {
				t.Fatalf("exact %s pairing lost decision: kind=%s proved=%d changes=%+v", kind, rd.Kind, rd.ProvenChanges(), rd.Changes)
			}
		})
		t.Run(kind+"/proven-ci", func(t *testing.T) {
			left := closeoutMemberSnapshot(t, kind, RuleFoldCI, "Member", "a", "a > 0", "NO ACTION", false)
			right := closeoutMemberSnapshot(t, kind, RuleFoldCI, "member", "b", "a > 1", "CASCADE", true)
			rd := relDiff(t, mustCompare(t, left, right), "orders")
			if rd.Kind != ChangeModified || rd.ProvenChanges() == 0 {
				t.Fatalf("proven CI %s pairing lost decision: kind=%s proved=%d changes=%+v", kind, rd.Kind, rd.ProvenChanges(), rd.Changes)
			}
		})
	}
}

// 同一关系里：折叠未证实的唯一键只作证据，精确匹配的 CHECK 差异仍可把关系判为 modified。
func TestCloseoutMemberFoldKeepsIndependentChanges(t *testing.T) {
	mk := func(rule IdentifierRule, ukName, ukKey, expr string) *Snapshot {
		rel := mssqlRelation("dbo", "orders", column("a", 1, "int", false, ""), column("b", 2, "int", false, ""))
		rel.UniqueKeys = []Key{{Name: ukName, Columns: []KeyColumn{{Name: ukKey, Position: 1}}}}
		rel.Checks = []Check{{Name: "order_check", Expr: expr}}
		return sideSnapshot(t, sideConfig{driver: core.DriverMSSQL, schema: "dbo", rule: rule, rels: []Relation{rel}})
	}
	rd := relDiff(t, mustCompare(t, mk(RuleExact, "Member", "a", "a > 0"), mk(RuleUncertain, "member", "b", "a > 1")), "orders")
	if rd.Kind != ChangeModified {
		t.Fatalf("independent proven check did not keep relation modified: kind=%s changes=%+v", rd.Kind, rd.Changes)
	}
	for _, change := range rd.Changes {
		switch {
		case change.Aspect == SideUniqueKeys && change.Field != "nameCase":
			if change.Proven {
				t.Fatalf("unproven unique-key difference reported proven: %+v", change)
			}
		case change.Aspect == SideChecks && change.Field == "expression":
			if !change.Proven {
				t.Fatalf("exact check difference lost proof: %+v", change)
			}
		}
	}
}
