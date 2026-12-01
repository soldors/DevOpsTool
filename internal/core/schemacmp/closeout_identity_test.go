package schemacmp

// 收口回归：类型身份（引号内大小写）与未证实折叠配对的证据语义。

import (
	"testing"

	"opstool/internal/core"
)

// 类型归一化必须保留 PostgreSQL 带引号类型名的大小写；采集、比较与结构摘要共用同一规则；
// 内置类型的等价格式仍按大小写/空白归一。
func TestCloseoutQuotedTypeCaseIsIdentity(t *testing.T) {
	if got := NormalizeType(`public."Status"`); got != `public."Status"` {
		t.Fatalf("quoted type case lost: %q", got)
	}
	if NormalizeType(`public."Status"`) == NormalizeType(`public."STATUS"`) {
		t.Fatal("distinct quoted user types collapsed to one normalized form")
	}
	if got := NormalizeType(` "weird  type". "Status" `); got != `"weird  type". "Status"` {
		t.Fatalf("quoted spans changed: %q", got)
	}
	// 内置类型：空白、括号与大小写仍可证明等价。
	for _, tc := range []struct{ in, want string }{
		{" CHARACTER   VARYING ( 50 ) ", "character varying(50)"},
		{"INTEGER", "integer"},
		{"numeric( 10 , 2 )", "numeric(10,2)"},
	} {
		if got := NormalizeType(tc.in); got != tc.want {
			t.Fatalf("NormalizeType(%q)=%q want %q", tc.in, got, tc.want)
		}
	}

	mk := func(typ string) *Snapshot {
		return sideSnapshot(t, sideConfig{rels: []Relation{relation("orders", column("status", 1, typ, false, ""))}})
	}
	left, right := mk(`public."Status"`), mk(`public."STATUS"`)
	if got := left.Relations[0].Columns[0].DataType; got != `public."Status"` {
		t.Fatalf("capture lost quoted type case: %q", got)
	}
	diff := mustCompare(t, left, right)
	if diff.Summary.Modified != 1 || left.StructureDigest == right.StructureDigest {
		t.Fatalf("quoted type identity lost: modified=%d sameDigest=%v", diff.Summary.Modified, left.StructureDigest == right.StructureDigest)
	}
	rd := relDiff(t, diff, "orders")
	if change := findChange(t, rd, SideColumns, "type", ""); !change.Proven || change.Left != `public."Status"` || change.Right != `public."STATUS"` {
		t.Fatalf("quoted type change not reported faithfully: %+v", change)
	}

	// 内置类型的等价写法不得产生差异。
	if diff := mustCompare(t, mk("INTEGER"), mk("integer")); diff.HasChanges() {
		t.Fatalf("builtin type formatting reported as structure change: %+v", diff.Relations)
	}
}

// 关系名或列名仅靠未证实的折叠配对时，依赖该配对的字段差异只能作为对照证据；
// 精确匹配与已证实的大小写不敏感配对仍可报告确定差异。
func TestCloseoutUnprovenFoldPairingIsEvidence(t *testing.T) {
	relSide := func(rule IdentifierRule, name, typ string) *Snapshot {
		return sideSnapshot(t, sideConfig{driver: core.DriverMSSQL, schema: "dbo", rule: rule,
			rels: []Relation{mssqlRelation("dbo", name, column("status", 1, typ, false, ""))}})
	}
	colSide := func(rule IdentifierRule, colName, typ string) *Snapshot {
		return sideSnapshot(t, sideConfig{driver: core.DriverMSSQL, schema: "dbo", rule: rule,
			rels: []Relation{mssqlRelation("dbo", "orders", column(colName, 1, typ, false, ""))}})
	}

	t.Run("relation-name-fold", func(t *testing.T) {
		diff := mustCompare(t, relSide(RuleExact, "Orders", "int"), relSide(RuleUncertain, "orders", "bigint"))
		rd := relDiff(t, diff, "orders")
		if rd.Kind != ChangeIndeterminate || rd.ProvenChanges() != 0 {
			t.Fatalf("unproven relation fold reported structure: kind=%s proved=%d changes=%+v", rd.Kind, rd.ProvenChanges(), rd.Changes)
		}
		if change := findChange(t, rd, SideColumns, "type", ""); change.Proven {
			t.Fatalf("field change dependent on unproven relation pairing is proven: %+v", change)
		}
		if change := findChange(t, rd, SideRelation, "nameCase", ""); change.Proven {
			t.Fatalf("unproven folded name reported proven: %+v", change)
		}
	})

	t.Run("column-name-fold", func(t *testing.T) {
		diff := mustCompare(t, colSide(RuleExact, "Status", "int"), colSide(RuleUncertain, "status", "bigint"))
		rd := relDiff(t, diff, "orders")
		if rd.Kind != ChangeIndeterminate || rd.ProvenChanges() != 0 {
			t.Fatalf("unproven column fold reported structure: kind=%s proved=%d changes=%+v", rd.Kind, rd.ProvenChanges(), rd.Changes)
		}
		if change := findChange(t, rd, SideColumns, "type", ""); change.Proven {
			t.Fatalf("field change dependent on unproven column pairing is proven: %+v", change)
		}
		if change := findChange(t, rd, SideColumns, "nameCase", ""); change.Proven {
			t.Fatalf("unproven folded column name reported proven: %+v", change)
		}
	})

	t.Run("proven-ci-fold-still-decides", func(t *testing.T) {
		diff := mustCompare(t, colSide(RuleFoldCI, "Status", "int"), colSide(RuleFoldCI, "status", "bigint"))
		rd := relDiff(t, diff, "orders")
		if rd.Kind != ChangeModified || rd.ProvenChanges() == 0 {
			t.Fatalf("proven CI fold lost decision: kind=%s proved=%d changes=%+v", rd.Kind, rd.ProvenChanges(), rd.Changes)
		}
		if change := findChange(t, rd, SideColumns, "type", ""); !change.Proven {
			t.Fatalf("proven CI column pairing not decided: %+v", change)
		}
		relDiffCI := mustCompare(t, relSide(RuleFoldCI, "Orders", "int"), relSide(RuleFoldCI, "orders", "bigint"))
		rdCI := relDiff(t, relDiffCI, "orders")
		if rdCI.Kind != ChangeModified || rdCI.ProvenChanges() == 0 {
			t.Fatalf("proven CI relation fold lost decision: kind=%s proved=%d", rdCI.Kind, rdCI.ProvenChanges())
		}
	})

	t.Run("exact-match-still-decides", func(t *testing.T) {
		diff := mustCompare(t, colSide(RuleExact, "status", "int"), colSide(RuleExact, "status", "bigint"))
		rd := relDiff(t, diff, "orders")
		if rd.Kind != ChangeModified || rd.ProvenChanges() != 1 {
			t.Fatalf("exact match not decided: kind=%s proved=%d changes=%+v", rd.Kind, rd.ProvenChanges(), rd.Changes)
		}
	})
}
