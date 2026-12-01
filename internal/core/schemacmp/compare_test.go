package schemacmp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func mustCompare(t *testing.T, left, right *Snapshot) *Diff {
	t.Helper()
	diff, err := Compare(left, right)
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	return diff
}

func relDiff(t *testing.T, diff *Diff, name string) RelationDiff {
	t.Helper()
	rd, ok := diff.Find(name)
	if !ok {
		t.Fatalf("差异中找不到对象 %q（实际：%+v）", name, diff.Relations)
	}
	return rd
}

func findChange(t *testing.T, rd RelationDiff, aspect, field, target string) Change {
	t.Helper()
	for _, c := range rd.Changes {
		if c.Aspect == aspect && c.Field == field && (target == "" || c.Target == target) {
			return c
		}
	}
	t.Fatalf("找不到差异 %s/%s/%s（实际：%+v）", aspect, field, target, rd.Changes)
	return Change{}
}

func hasField(rd RelationDiff, field string) bool {
	for _, c := range rd.Changes {
		if c.Field == field {
			return true
		}
	}
	return false
}

func hasFields(rd RelationDiff, aspect string) int {
	var n int
	for _, c := range rd.Changes {
		if c.Aspect == aspect {
			n++
		}
	}
	return n
}

func mssqlRelation(schema, name string, cols ...Column) Relation {
	return Relation{Schema: schema, Name: name, Kind: "table", Readable: true, Columns: cols}
}

func TestCompareRejectsCrossEngineAndInvalidInputs(t *testing.T) {
	left := sideSnapshot(t, sideConfig{rels: []Relation{relation("a", column("id", 1, "integer", false, ""))}})
	mssql := sideSnapshot(t, sideConfig{driver: core.DriverMSSQL, rule: RuleFoldCI, engine: "16.0.4085.2",
		rels: []Relation{mssqlRelation("public", "a", column("id", 1, "integer", false, ""))}})
	if _, err := Compare(left, mssql); err == nil {
		t.Fatal("跨引擎对照未被拒绝")
	} else if !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("跨引擎错误类型应为 invalid，实际 %v", err)
	} else if !strings.Contains(err.Error(), "跨引擎") {
		t.Fatalf("跨引擎错误文案不明确：%v", err)
	}
	if _, err := Compare(left, nil); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("缺少快照应报 invalid，实际 %v", err)
	}
	broken := left.Clone()
	broken.FormatVersion = FormatVersion + 1
	if _, err := Compare(broken, left); err == nil {
		t.Fatal("未通过校验的快照应被拒绝")
	}
}

func TestCompareIdenticalStructureIgnoresTimestampAndVersion(t *testing.T) {
	rels := []Relation{
		relation("orders", column("id", 1, "integer", false, ""), column("code", 2, "character varying(50)", true, "'x'::text")),
		relation("items", column("id", 1, "bigint", false, "")),
	}
	left := sideSnapshot(t, sideConfig{rels: rels, at: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), engine: "16.2"})
	right := sideSnapshot(t, sideConfig{rels: rels, at: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), engine: "16.4"})
	diff := mustCompare(t, left, right)
	if diff.HasChanges() {
		t.Fatalf("同结构不同采集时间应无差异：%+v", diff.Relations)
	}
	if diff.Summary.Unchanged != 2 || diff.Total() != 0 {
		t.Fatalf("计数错误：%+v", diff.Summary)
	}
	if left.StructureDigest != right.StructureDigest {
		t.Fatal("结构摘要应随结构而非时间变化")
	}
	if left.ContentDigest == right.ContentDigest {
		t.Fatal("内容摘要应绑定采集时间")
	}
	if !diff.ScopeComparable {
		t.Fatal("同一架构范围应判为可比")
	}
}

func TestCompareColumnChangesAreProven(t *testing.T) {
	left := sideSnapshot(t, sideConfig{rels: []Relation{relation("t",
		column("id", 1, "integer", false, ""),
		column("code", 2, "character varying(50)", false, "'ab'::character varying"),
		column("qty", 3, "numeric(10,2)", true, "0"))}})
	right := sideSnapshot(t, sideConfig{rels: []Relation{relation("t",
		column("id", 1, "integer", false, ""),
		column("code", 2, "character varying(100)", false, "'ab'::character varying"),
		column("qty", 3, "numeric(10,2)", false, "10"))}})
	rd := relDiff(t, mustCompare(t, left, right), "t")
	if rd.Kind != ChangeModified {
		t.Fatalf("判定应为 modified，实际 %s", rd.Kind)
	}
	typ := findChange(t, rd, SideColumns, "type", "code")
	if !typ.Proven {
		t.Fatalf("类型参数变化应可判定：%+v", typ)
	}
	if typ.LeftNorm == typ.RightNorm || !strings.Contains(typ.LeftNorm, "varying(50)") || !strings.Contains(typ.RightNorm, "varying(100)") {
		t.Fatalf("类型参数未按归一值对照：%+v", typ)
	}
	null := findChange(t, rd, SideColumns, "nullable", "qty")
	if !null.Proven || null.Left != "true" || null.Right != "false" {
		t.Fatalf("NULL 变化判定错误：%+v", null)
	}
	def := findChange(t, rd, SideColumns, "default", "qty")
	if !def.Proven || def.Left != "0" || def.Right != "10" {
		t.Fatalf("默认值表达式变化判定错误：%+v", def)
	}
	if rd.ProvenChanges() != 3 {
		t.Fatalf("应恰好 3 条可判定差异：%+v", rd.Changes)
	}
}

func TestCompareColumnOrderChange(t *testing.T) {
	left := sideSnapshot(t, sideConfig{rels: []Relation{relation("t",
		column("a", 1, "integer", false, ""), column("b", 2, "text", true, ""))}})
	right := sideSnapshot(t, sideConfig{rels: []Relation{relation("t",
		column("b", 1, "text", true, ""), column("a", 2, "integer", false, ""))}})
	rd := relDiff(t, mustCompare(t, left, right), "t")
	for _, name := range []string{"a", "b"} {
		change := findChange(t, rd, SideColumns, "position", name)
		if !change.Proven || change.Left == change.Right {
			t.Fatalf("列顺序变化应可判定：%+v", change)
		}
	}
	if hasField(rd, "type") || hasField(rd, "presence") {
		t.Fatalf("仅顺序变化不应报类型或增删差异：%+v", rd.Changes)
	}
}

func TestCompareEquivalentTextIsNotProvenDifference(t *testing.T) {
	// 默认值与检查约束仅在外层括号/空白上不同：可证明等价，保留原文对照但不判定。
	leftRel := relation("t", column("id", 1, "integer", false, "(0)"))
	rightRel := relation("t", column("id", 1, "integer", false, "0  ;"))
	leftRel.Checks = []Check{{Name: "ck_pos", Expr: "((id > 0))"}}
	rightRel.Checks = []Check{{Name: "ck_pos", Expr: "id > 0"}}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{leftRel}}),
		sideSnapshot(t, sideConfig{rels: []Relation{rightRel}})), "t")
	if rd.ProvenChanges() != 0 {
		t.Fatalf("可证明等价的文本差异不应计为可判定变化：%+v", rd.Changes)
	}
	for _, field := range []string{"defaultText", "expressionText"} {
		var found bool
		for _, c := range rd.Changes {
			if c.Field != field {
				continue
			}
			found = true
			if c.Proven {
				t.Fatalf("%s 应标记为不可判定：%+v", field, c)
			}
			if c.LeftNorm != c.RightNorm {
				t.Fatalf("%s 的归一值应相同：%+v", field, c)
			}
			if c.Left == "" || c.Right == "" || c.Left == c.Right {
				t.Fatalf("%s 应保留目录原文对照：%+v", field, c)
			}
		}
		if !found {
			t.Fatalf("缺少 %s 对照项：%+v", field, rd.Changes)
		}
	}
}

// TestCompareChangeTargetsUseEachSideNames 锁住「差异指向正确对象」：
// itemPair 的左右下标分属两侧，名称必须各自取自对应侧的集合，
// 否则差异会指向另一侧的同下标条目，长度不等时直接越界。
func TestCompareChangeTargetsUseEachSideNames(t *testing.T) {
	guard := func(t *testing.T) {
		t.Helper()
		if recovered := recover(); recovered != nil {
			t.Fatalf("Compare panicked: %v", recovered)
		}
	}

	t.Run("insert-at-head", func(t *testing.T) {
		defer guard(t)
		left := sideSnapshot(t, sideConfig{rels: []Relation{relation("t", column("id", 1, "integer", false, ""))}})
		right := sideSnapshot(t, sideConfig{rels: []Relation{relation("t",
			column("extra", 1, "text", true, ""), column("id", 2, "integer", false, ""))}})
		rd := relDiff(t, mustCompare(t, left, right), "t")
		if pos := findChange(t, rd, SideColumns, "position", "id"); pos.Left != "1" || pos.Right != "2" || !pos.Proven {
			t.Fatalf("共享列的位置差异错误：%+v", pos)
		}
		if add := findChange(t, rd, SideColumns, "presence", "extra"); add.Left != "" || add.Right != "text" {
			t.Fatalf("新增列只应带右侧事实：%+v", add)
		}
		rev := relDiff(t, mustCompare(t, right, left), "t")
		if pos := findChange(t, rev, SideColumns, "position", "id"); pos.Left != "2" || pos.Right != "1" {
			t.Fatalf("反向位置差异应镜像：%+v", pos)
		}
		if del := findChange(t, rev, SideColumns, "presence", "extra"); del.Left != "text" || del.Right != "" {
			t.Fatalf("反向删除列只应带左侧事实：%+v", del)
		}
	})

	t.Run("reorder-and-drop", func(t *testing.T) {
		defer guard(t)
		left := sideSnapshot(t, sideConfig{rels: []Relation{relation("t",
			column("b", 1, "text", true, ""), column("a", 2, "integer", false, ""), column("gone", 3, "date", true, ""))}})
		right := sideSnapshot(t, sideConfig{rels: []Relation{relation("t",
			column("a", 1, "integer", false, ""), column("b", 2, "text", true, ""))}})
		rd := relDiff(t, mustCompare(t, left, right), "t")
		for _, want := range []string{"position|a", "position|b", "presence|gone"} {
			var found bool
			for _, c := range rd.Changes {
				if c.Aspect == SideColumns && c.Field+"|"+c.Target == want {
					found = true
				}
			}
			if !found {
				t.Fatalf("缺少 %s 差异：%+v", want, rd.Changes)
			}
		}
		if del := findChange(t, rd, SideColumns, "presence", "gone"); del.Left != "date" || del.Right != "" {
			t.Fatalf("删除列应保留左侧类型：%+v", del)
		}
	})

	t.Run("fold-paired-columns", func(t *testing.T) {
		defer guard(t)
		// 精确规则 vs 不确定规则：折叠配对只作线索，差异名称必须分别是两侧原样。
		mk := func(rule IdentifierRule, cols ...Column) *Snapshot {
			return sideSnapshot(t, sideConfig{driver: core.DriverMSSQL, rule: rule, engine: "16.0.4085.2",
				schema: "dbo", rels: []Relation{mssqlRelation("dbo", "t", cols...)}})
		}
		left := mk(RuleExact, column("Alpha", 1, "int", false, ""), column("beta", 2, "text", true, ""))
		right := mk(RuleUncertain, column("beta", 1, "int", false, ""), column("ALPHA", 2, "int", false, ""))
		rd := relDiff(t, mustCompare(t, left, right), "t")
		pos := findChange(t, rd, SideColumns, "position", "Alpha → ALPHA")
		if pos.Left != "1" || pos.Right != "2" {
			t.Fatalf("折叠配对的位置差异应指向两侧原名：%+v", pos)
		}
		// 另一列不得被当作本列差异的目标（旧实现按右侧下标取左侧名称时会串到 beta）。
		for _, c := range rd.Changes {
			if strings.HasPrefix(c.Target, "beta → ") || strings.HasSuffix(c.Target, " → beta") {
				t.Fatalf("差异指向了另一列：%+v", c)
			}
		}
		findChange(t, relDiff(t, mustCompare(t, right, left), "t"), SideColumns, "position", "ALPHA → Alpha")
	})

	t.Run("fold-paired-subobjects", func(t *testing.T) {
		defer guard(t)
		nullsDistinct := true
		mk := func(rule IdentifierRule, rel Relation) *Snapshot {
			return sideSnapshot(t, sideConfig{driver: core.DriverMSSQL, rule: rule, engine: "16.0.4085.2",
				schema: "dbo", rels: []Relation{rel}})
		}
		keyA := []KeyColumn{{Name: "a", Position: 1}}
		relLeft := mssqlRelation("dbo", "t", column("a", 1, "int", false, ""))
		relLeft.UniqueKeys = []Key{{Name: "uk_keep", Columns: keyA}, {Name: "IX_B", Columns: keyA}}
		relLeft.Checks = []Check{{Name: "aa", Expr: "a > 0"}, {Name: "CK_B", Expr: "a > 0"}}
		relLeft.Indexes = []Index{{Name: "ii", Columns: keyA}, {Name: "IX_C", Columns: keyA}}
		relRight := mssqlRelation("dbo", "t", column("a", 1, "int", false, ""))
		relRight.UniqueKeys = []Key{{Name: "uk_keep", Columns: keyA},
			{Name: "ix_b", Columns: keyA, NullsNotDistinct: &nullsDistinct}}
		relRight.Checks = []Check{{Name: "ck_b", Expr: "a > 5"}}
		relRight.Indexes = []Index{{Name: "ix_c", Unique: true, Columns: keyA}}
		rd := relDiff(t, mustCompare(t, mk(RuleExact, relLeft), mk(RuleUncertain, relRight)), "t")

		// 折叠配对：Target 的第一段必须来自左侧名称集合，第二段来自右侧。
		uk := findChange(t, rd, SideUniqueKeys, "nullsNotDistinct", "IX_B → ix_b")
		if uk.Left != "" || uk.Right != "true" {
			t.Fatalf("唯一键差异内容错位：%+v", uk)
		}
		chk := findChange(t, rd, SideChecks, "expression", "CK_B → ck_b")
		if chk.Left != "a > 0" || chk.Right != "a > 5" {
			t.Fatalf("检查约束差异内容错位：%+v", chk)
		}
		idx := findChange(t, rd, SideIndexes, "unique", "IX_C → ix_c")
		if idx.Left != "false" || idx.Right != "true" {
			t.Fatalf("索引差异内容错位：%+v", idx)
		}
		// 未配对条目按各自侧命名。
		findChange(t, rd, SideChecks, "presence", "aa")
		findChange(t, rd, SideIndexes, "presence", "ii")
		leftNames := map[string]bool{"uk_keep": true, "IX_B": true, "aa": true, "CK_B": true, "ii": true, "IX_C": true}
		rightNames := map[string]bool{"uk_keep": true, "ix_b": true, "ck_b": true, "ix_c": true}
		for _, c := range rd.Changes {
			parts := strings.Split(c.Target, " → ")
			if len(parts) != 2 {
				continue
			}
			if !leftNames[parts[0]] || !rightNames[parts[1]] {
				t.Fatalf("折叠配对差异目标错位：%+v", c)
			}
		}
	})
}

func TestCompareKeyAndIndexColumnOrder(t *testing.T) {
	build := func(reverse bool) Relation {
		rel := relation("t", column("a", 1, "integer", false, ""), column("b", 2, "integer", false, ""))
		pk := []KeyColumn{{Name: "a", Position: 1}, {Name: "b", Position: 2}}
		uk := []KeyColumn{{Name: "a", Position: 1}, {Name: "b", Position: 2}}
		idx := []KeyColumn{{Name: "a", Position: 1}, {Name: "b", Position: 2, Included: true}}
		if reverse {
			pk = []KeyColumn{{Name: "b", Position: 1}, {Name: "a", Position: 2}}
			uk = []KeyColumn{{Name: "b", Position: 1}, {Name: "a", Position: 2}}
			idx = []KeyColumn{{Name: "b", Position: 1}, {Name: "a", Position: 2, Included: true}}
		}
		rel.PrimaryKey = &Key{Name: "pk_t", Columns: pk}
		rel.UniqueKeys = []Key{{Name: "uk_t", Columns: uk}}
		rel.Indexes = []Index{{Name: "ix_t", Columns: idx}}
		return rel
	}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{build(false)}}),
		sideSnapshot(t, sideConfig{rels: []Relation{build(true)}})), "t")
	pkChange := findChange(t, rd, SidePrimaryKey, "columns", "pk_t")
	if !pkChange.Proven || pkChange.Left == pkChange.Right {
		t.Fatalf("复合主键列顺序未判定：%+v", pkChange)
	}
	ukChange := findChange(t, rd, SideUniqueKeys, "columns", "uk_t")
	if !ukChange.Proven || strings.HasPrefix(ukChange.Left, "a ") == strings.HasPrefix(ukChange.Right, "a ") {
		t.Fatalf("复合唯一键列顺序未判定：%+v", ukChange)
	}
	ixChange := findChange(t, rd, SideIndexes, "columns", "ix_t")
	if !ixChange.Proven || !strings.Contains(ixChange.Left, "include") || !strings.Contains(ixChange.Right, "include") {
		t.Fatalf("索引 INCLUDE 组成未进入对照：%+v", ixChange)
	}
	if hasFields(rd, SideIndexes) != 1 {
		t.Fatalf("索引侧只应有键列差异：%+v", rd.Changes)
	}
}

func TestCompareIndexDirectionNullsAndExpression(t *testing.T) {
	nullsFirst, nullsLast := true, false
	left := relation("t", column("a", 1, "integer", false, ""), column("b", 2, "text", true, ""))
	left.Indexes = []Index{
		{Name: "ix_dir", Columns: []KeyColumn{{Name: "a", Position: 1}}},
		{Name: "ix_nulls", Columns: []KeyColumn{{Name: "a", Position: 1, NullsFirst: &nullsFirst}}},
		{Name: "ix_expr", Columns: []KeyColumn{{Expression: "lower(b)", Position: 1}}},
	}
	right := relation("t", column("a", 1, "integer", false, ""), column("b", 2, "text", true, ""))
	right.Indexes = []Index{
		{Name: "ix_dir", Columns: []KeyColumn{{Name: "a", Position: 1, Descending: true}}},
		{Name: "ix_nulls", Columns: []KeyColumn{{Name: "a", Position: 1, NullsFirst: &nullsLast}}},
		{Name: "ix_expr", Columns: []KeyColumn{{Expression: "upper(b)", Position: 1}}},
	}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{left}}),
		sideSnapshot(t, sideConfig{rels: []Relation{right}})), "t")
	for _, target := range []string{"ix_dir", "ix_nulls", "ix_expr"} {
		change := findChange(t, rd, SideIndexes, "columns", target)
		if !change.Proven || change.Left == change.Right {
			t.Fatalf("索引 %s 的键属性差异未判定：%+v", target, change)
		}
		if target == "ix_dir" && !(strings.Contains(change.Left, "asc") && strings.Contains(change.Right, "desc")) {
			t.Fatalf("索引方向未进入对照文本：%+v", change)
		}
	}
	exprChange := findChange(t, rd, SideIndexes, "columns", "ix_expr")
	if !strings.Contains(exprChange.Left, "expr(lower(b))") || !strings.Contains(exprChange.Right, "expr(upper(b))") {
		t.Fatalf("表达式索引未以表达式文本对照：%+v", exprChange)
	}
	nullsChange := findChange(t, rd, SideIndexes, "columns", "ix_nulls")
	if !strings.Contains(nullsChange.Left, "nulls first") || !strings.Contains(nullsChange.Right, "nulls last") {
		t.Fatalf("NULLS 位置未进入对照：%+v", nullsChange)
	}
}

func TestCompareIndexPredicateAndMethod(t *testing.T) {
	left := relation("t", column("a", 1, "integer", false, ""))
	left.Indexes = []Index{{Name: "ix_partial", Method: "btree", Columns: []KeyColumn{{Name: "a", Position: 1}}, Predicate: "(a <> 0)"}}
	right := relation("t", column("a", 1, "integer", false, ""))
	right.Indexes = []Index{{Name: "ix_partial", Method: "hash", Columns: []KeyColumn{{Name: "a", Position: 1}}, Predicate: "a <> 1"}}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{left}}),
		sideSnapshot(t, sideConfig{rels: []Relation{right}})), "t")
	pred := findChange(t, rd, SideIndexes, "predicate", "ix_partial")
	if !pred.Proven || pred.LeftNorm == pred.RightNorm {
		t.Fatalf("过滤谓词差异未判定：%+v", pred)
	}
	method := findChange(t, rd, SideIndexes, "method", "ix_partial")
	if !method.Proven || method.Left != "btree" || method.Right != "hash" {
		t.Fatalf("索引访问方法差异未判定：%+v", method)
	}
}

func TestCompareTruncatedExpressionIsUnproven(t *testing.T) {
	long := strings.Repeat("x", 200)
	left := relation("t", column("a", 1, "integer", false, ""))
	left.Indexes = []Index{{Name: "ix_big", Columns: []KeyColumn{{Name: "a", Position: 1}}, Predicate: "a = '" + long + "'"}}
	left.Coverage = []Coverage{{Aspect: AspectExpressions, Status: CoveragePartial, Reason: "目录文本被截断"}}
	right := relation("t", column("a", 1, "integer", false, ""))
	right.Indexes = []Index{{Name: "ix_big", Columns: []KeyColumn{{Name: "a", Position: 1}}, Predicate: "a = 5"}}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{left}}),
		sideSnapshot(t, sideConfig{rels: []Relation{right}})), "t")
	pred := findChange(t, rd, SideIndexes, "predicate", "ix_big")
	if pred.Proven {
		t.Fatal("表达式文本被截断时不得判定谓词差异")
	}
	if !strings.Contains(pred.Note, "截断") {
		t.Fatalf("应说明不可判定的原因：%+v", pred)
	}
}

func TestCompareForeignKeyTargetChange(t *testing.T) {
	inScope, outScope := true, false
	build := func(table string, known *bool) Relation {
		rel := relation("items", column("order_id", 1, "integer", false, ""))
		rel.ForeignKeys = []ForeignKey{{
			Name: "fk_items_orders", Columns: []KeyColumn{{Name: "order_id", Position: 1}},
			RefSchema: "public", RefTable: table, RefColumns: []string{"id"},
			OnDelete: "CASCADE", RefInScope: known,
		}}
		return rel
	}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{build("orders", &inScope)}}),
		sideSnapshot(t, sideConfig{rels: []Relation{build("orders_v2", &inScope)}})), "items")
	ref := findChange(t, rd, SideForeignKeys, "reference", "fk_items_orders")
	if !ref.Proven || ref.Left == ref.Right {
		t.Fatalf("被引用目标变化应判定：%+v", ref)
	}
	// 引用目标是否落在采集范围内未知/不在范围内时，只作对照。
	unknown := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{build("orders", nil)}}),
		sideSnapshot(t, sideConfig{rels: []Relation{build("orders_v2", &outScope)}})), "items")
	if findChange(t, unknown, SideForeignKeys, "reference", "fk_items_orders").Proven {
		t.Fatal("引用目标不在可比范围内时不得判定")
	}
	// 引用列与动作变化
	action := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{build("orders", &inScope)}}),
		sideSnapshot(t, sideConfig{rels: []Relation{func() Relation {
			r := build("orders_v2", &inScope)
			r.ForeignKeys[0].OnDelete = "NO ACTION"
			r.ForeignKeys[0].RefColumns = []string{"code"}
			return r
		}()}})), "items")
	if !findChange(t, action, SideForeignKeys, "onDelete", "fk_items_orders").Proven {
		t.Fatal("外键删除动作变化应判定")
	}
	if !findChange(t, action, SideForeignKeys, "refColumns", "fk_items_orders").Proven {
		t.Fatal("被引用列变化应判定")
	}
}

func TestCompareAddedRemovedRelations(t *testing.T) {
	left := sideSnapshot(t, sideConfig{rels: []Relation{
		relation("keep", column("id", 1, "integer", false, "")),
		relation("gone", column("id", 1, "integer", false, "")),
		relation("zebra", column("id", 1, "integer", false, "")),
	}})
	right := sideSnapshot(t, sideConfig{rels: []Relation{
		relation("keep", column("id", 1, "integer", false, "")),
		relation("fresh", column("id", 1, "integer", false, "")),
	}})
	diff := mustCompare(t, left, right)
	if diff.Summary.Removed != 2 || diff.Summary.Added != 1 || diff.Summary.Unchanged != 1 {
		t.Fatalf("增删计数错误：%+v", diff.Summary)
	}
	removed := diff.RelationsOf(ChangeRemoved)
	if len(removed) != 2 || removed[0].Name != "gone" || removed[1].Name != "zebra" {
		t.Fatalf("删除项顺序不稳定：%+v", removed)
	}
	if diff.Relations[0].Name != "fresh" || diff.Relations[0].Kind != ChangeAdded {
		t.Fatalf("整体顺序应按匹配键排序：%+v", diff.Relations)
	}
	gone := relDiff(t, diff, "gone")
	if len(gone.Changes) != 1 || gone.Changes[0].Left != "table" || gone.Changes[0].Right != "" || !gone.Changes[0].Proven {
		t.Fatalf("删除项原文对照错误：%+v", gone.Changes)
	}
	fresh := relDiff(t, diff, "fresh")
	if len(fresh.Changes) != 1 || fresh.Changes[0].Right != "table" {
		t.Fatalf("新增项原文对照错误：%+v", fresh.Changes)
	}
	if diff.Summary.LeftRelations != 3 || diff.Summary.RightRelations != 2 {
		t.Fatalf("两侧关系数错误：%+v", diff.Summary)
	}
}

// TestCompareAbsenceRespectsCollectedRelationKinds 说明缺席判定必须落在对照快照
// 实际采集的对象类型上：仅采表的一侧既不能证明视图被删除，也不能证明视图被新增。
func TestCompareAbsenceRespectsCollectedRelationKinds(t *testing.T) {
	kindNote := func(status CoverageStatus, covered map[string]bool, visible, total int) Coverage {
		return RelationKindCoverage(status, "按请求仅采集表，视图未纳入枚举", covered, visible, total)
	}
	ordersView := relation("orders_view", column("id", 1, "integer", false, ""))
	ordersView.Kind = "view"
	rev := func(name string) Relation { return relation(name, column("id", 1, "integer", false, "")) }

	t.Run("declared-kinds", func(t *testing.T) {
		left := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders"), rev("gone_table"), ordersView}})
		right := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders")}, notes: []Coverage{
			kindNote(CoveragePartial, map[string]bool{"table": true, "view": false}, 1, 1)}})
		diff := mustCompare(t, left, right)
		if diff.Summary.Removed != 1 || diff.Summary.Indeterminate != 1 || diff.Summary.Added != 0 {
			t.Fatalf("未采集视图的一侧不得支撑视图删除判定：%+v", diff.Summary)
		}
		removed := relDiff(t, diff, "gone_table")
		if removed.Kind != ChangeRemoved || len(removed.Changes) != 1 || !removed.Changes[0].Proven {
			t.Fatalf("已完整采集的表仍应判定删除：%+v", removed)
		}
		rd := relDiff(t, diff, "orders_view")
		if rd.Kind != ChangeIndeterminate || len(rd.Changes) != 0 {
			t.Fatalf("视图缺席只能是未采集：%+v", rd)
		}
		if !strings.Contains(strings.Join(rd.Reasons, "|"), "未把 view 类型纳入") {
			t.Fatalf("应说明类型采集面：%+v", rd.Reasons)
		}
		var evidenced bool
		for _, cv := range rd.Evidence {
			if cv.Aspect == AspectRelationKinds && cv.Extra["view"] == 0 && cv.Extra["table"] == 1 {
				evidenced = true
			}
		}
		if !evidenced {
			t.Fatalf("缺少可核对的类型覆盖证据：%+v", rd.Evidence)
		}
		// 反向同理：视图的「新增」也不可证明，表的增删照旧判定。
		backward := mustCompare(t, right, left)
		if backward.Summary.Added != 1 || backward.Summary.Indeterminate != 1 || backward.Summary.Removed != 0 {
			t.Fatalf("反向判定应随采集类型变化：%+v", backward.Summary)
		}
		if relDiff(t, backward, "gone_table").Kind != ChangeAdded {
			t.Fatalf("表的新增应可判定：%+v", backward.Relations)
		}
	})

	t.Run("declared-kinds-on-empty-side", func(t *testing.T) {
		// 声明覆盖表但架构内一张表都没有：空清单 + 类型声明才是删除依据，不能因未观测到类型而全体失效。
		left := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders"), ordersView}})
		right := sideSnapshot(t, sideConfig{rels: nil, notes: []Coverage{
			kindNote(CoveragePartial, map[string]bool{"table": true, "view": false}, 0, 0)}})
		diff := mustCompare(t, left, right)
		if diff.Summary.Removed != 1 || diff.Summary.Indeterminate != 1 {
			t.Fatalf("表应判定删除、视图应无法判定：%+v", diff.Summary)
		}
	})

	t.Run("undeclared-kinds-fall-back-to-observed", func(t *testing.T) {
		// 只声明「不完整」而未列出类型：保守取对照侧已观测到的类型。
		left := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders"), ordersView}})
		right := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders")}, notes: []Coverage{
			{Aspect: AspectRelationKinds, Status: CoveragePartial, Reason: "按请求仅采集表"}}})
		diff := mustCompare(t, left, right)
		if diff.Summary.Removed != 0 || diff.Summary.Indeterminate != 1 {
			t.Fatalf("未列出类型时不得判定视图删除：%+v", diff.Summary)
		}
	})

	t.Run("complete-kind-coverage", func(t *testing.T) {
		left := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders"), ordersView}})
		right := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders")}, notes: []Coverage{
			kindNote(CoverageComplete, map[string]bool{"table": true, "view": true}, 1, 1)}})
		diff := mustCompare(t, left, right)
		if diff.Summary.Removed != 1 || diff.Summary.Indeterminate != 0 {
			t.Fatalf("已声明采集视图时缺席即为删除：%+v", diff.Summary)
		}
	})

	t.Run("no-kind-declaration", func(t *testing.T) {
		left := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders"), ordersView}})
		right := sideSnapshot(t, sideConfig{rels: []Relation{rev("orders")}})
		diff := mustCompare(t, left, right)
		if diff.Summary.Removed != 1 {
			t.Fatalf("未声明类型限制时按全类型采集处理：%+v", diff.Summary)
		}
	})
}

func TestCompareAbsenceIsIndeterminateWhenOtherSideIncomplete(t *testing.T) {
	shared := relation("keep", column("id", 1, "integer", false, ""))
	cases := []struct {
		name     string
		scope    CoverageStatus
		contains string
	}{
		{"permission-limited", CoverageLimited, "权限"},
		{"budget-truncated", CoveragePartial, "预算"},
		{"catalog-invisible", CoverageUnavailable, "不可见"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			left := sideSnapshot(t, sideConfig{rels: []Relation{shared, relation("only-left", column("id", 1, "integer", false, ""))}})
			right := sideSnapshot(t, sideConfig{scope: tc.scope, rels: []Relation{shared, relation("only-right", column("id", 1, "integer", false, ""))}})
			diff := mustCompare(t, left, right)
			if diff.Summary.Removed != 0 {
				t.Fatalf("对照侧不完整时不得判为删除：%+v", diff.Summary)
			}
			if diff.Summary.Indeterminate != 1 {
				t.Fatalf("only-left 应判为无法判定：%+v", diff.Summary)
			}
			// 完整一侧作为对照侧时，另一侧确实可见的新增对象仍可判为新增。
			if diff.Summary.Added != 1 {
				t.Fatalf("only-right 应判为新增：%+v", diff.Summary)
			}
			rd := relDiff(t, diff, "only-left")
			if rd.Kind != ChangeIndeterminate || len(rd.Changes) != 0 {
				t.Fatalf("无法判定项不应给出字段差异：%+v", rd)
			}
			reasons := strings.Join(rd.Reasons, "|")
			if !strings.Contains(reasons, "完整") || !strings.Contains(reasons, tc.contains) {
				t.Fatalf("缺席原因未说明 %q：%+v", tc.contains, rd.Reasons)
			}
			var evidenced bool
			for _, cv := range rd.Evidence {
				if !cv.Status.Observable() {
					evidenced = true
				}
			}
			if !evidenced {
				t.Fatalf("缺少可核对的 coverage 证据：%+v", rd.Evidence)
			}
			reverse := mustCompare(t, right, left)
			if reverse.Summary.Removed != 1 || reverse.Summary.Indeterminate != 1 || reverse.Summary.Added != 0 {
				t.Fatalf("方向反转后判定应随对照侧变化：%+v", reverse.Summary)
			}
		})
	}
}

func TestCompareBudgetTruncationBlocksRemovalClaim(t *testing.T) {
	rels := []Relation{
		relation("a", column("id", 1, "integer", false, "")),
		relation("b", column("id", 1, "integer", false, "")),
		relation("c", column("id", 1, "integer", false, "")),
	}
	full := sideSnapshot(t, sideConfig{rels: rels})
	provider := &fakeProvider{
		source:  postgresSource(),
		scope:   &ScopeObservation{Enumeration: CoverageComplete, Total: len(rels), Visible: len(rels), Reason: "完整枚举"},
		rels:    rels,
		queries: 5,
	}
	truncated, err := Capture(context.Background(), provider, CaptureRequest{
		Target: baseTarget(core.DriverPostgres), Schema: "public", Budget: Budget{MaxObjects: 2},
		Now: func() time.Time { return time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if truncated.Complete() || len(truncated.Relations) != 2 {
		t.Fatalf("截断快照应只含 2 个对象并声明不完整：%+v %+v", truncated.Relations, truncated.Coverage)
	}
	diff := mustCompare(t, full, truncated)
	if diff.Summary.Removed != 0 || diff.Summary.Indeterminate != 1 {
		t.Fatalf("被截断一侧不得支撑删除判定：%+v", diff.Summary)
	}
	if !strings.Contains(strings.Join(relDiff(t, diff, "c").Reasons, "|"), "预算") {
		t.Fatalf("应说明预算截断：%+v", relDiff(t, diff, "c"))
	}
	reverse := mustCompare(t, truncated, full)
	if reverse.Summary.Added != 0 || reverse.Summary.Indeterminate != 1 {
		t.Fatalf("反向同理：%+v", reverse.Summary)
	}
}

func TestCompareRelationCoverageLimitsFieldProven(t *testing.T) {
	left := relation("t", column("id", 1, "integer", false, ""), column("extra", 2, "text", true, ""))
	right := relation("t", column("id", 1, "integer", true, ""))
	left.Coverage = []Coverage{{Aspect: AspectColumns, Status: CoverageLimited, Reason: "列级权限：部分列不可观测"}}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{left}}),
		sideSnapshot(t, sideConfig{rels: []Relation{right}})), "t")
	if findChange(t, rd, SideColumns, "nullable", "id").Proven {
		t.Fatal("列结构未证明完整时不得判定 NULL 变化")
	}
	if findChange(t, rd, SideColumns, "presence", "extra").Proven {
		t.Fatal("列结构未证明完整时不得判定删除列")
	}
	if rd.ProvenChanges() != 0 {
		t.Fatalf("应全部为对照项：%+v", rd.Changes)
	}
}

func TestCompareUnreadableRelationHasNoProvenInternalChanges(t *testing.T) {
	left := relation("hidden", column("id", 1, "integer", false, ""))
	left.Readable = false
	left.Coverage = []Coverage{{Aspect: AspectColumns, Status: CoverageUnavailable, Reason: "无 SELECT 权限"},
		{Aspect: AspectIndexes, Status: CoverageUnavailable, Reason: "无 SELECT 权限"}}
	right := relation("hidden", column("id", 1, "bigint", false, ""))
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{left}}),
		sideSnapshot(t, sideConfig{rels: []Relation{right}})), "hidden")
	if rd.ProvenChanges() != 0 {
		t.Fatalf("不可读关系的内部差异不可判定：%+v", rd.Changes)
	}
	if findChange(t, rd, SideRelation, "readable", "hidden").Proven {
		t.Fatal("可见性差异应标为不可判定")
	}
	if !strings.Contains(findChange(t, rd, SideColumns, "type", "id").Note, "未证明完整") {
		t.Fatalf("应说明列结构未证明完整：%+v", rd.Changes)
	}
	if rd.Kind != ChangeIndeterminate {
		t.Fatalf("差异全部不可证明时应按无法判定归类：%s", rd.Kind)
	}
	if !strings.Contains(strings.Join(rd.Reasons, "|"), "无法证明") {
		t.Fatalf("应给出无法判定的原因：%v", rd.Reasons)
	}
	if len(rd.Evidence) == 0 {
		t.Fatalf("应携带关系内部不可观测的覆盖证据：%+v", rd.Evidence)
	}

	// 对照：只要存在一处可证明差异，关系仍按「修改」归类。
	visible := relation("mixed", column("id", 1, "integer", false, ""))
	visible.Kind = "view"
	hiddenAgain := relation("mixed", column("id", 1, "integer", false, ""))
	hiddenAgain.Readable = false
	hiddenAgain.Coverage = []Coverage{{Aspect: AspectColumns, Status: CoverageUnavailable, Reason: "无 SELECT 权限"}}
	mixed := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{visible}}),
		sideSnapshot(t, sideConfig{rels: []Relation{hiddenAgain}})), "mixed")
	if mixed.Kind != ChangeModified || mixed.ProvenChanges() == 0 {
		t.Fatalf("含可证明差异的关系应仍按修改归类：%+v", mixed)
	}
}

func TestCompareRenameIsUnproven(t *testing.T) {
	left := relation("t", column("a", 1, "integer", false, ""), column("b", 2, "text", true, ""))
	left.Indexes = []Index{{Name: "ix_old", Columns: []KeyColumn{{Name: "a", Position: 1}}}}
	left.UniqueKeys = []Key{{Name: "uq_old", Columns: []KeyColumn{{Name: "b", Position: 1}}}}
	left.Checks = []Check{{Name: "ck_old", Expr: "a > 0"}}
	left.ForeignKeys = []ForeignKey{{Name: "fk_old", Columns: []KeyColumn{{Name: "a", Position: 1}},
		RefSchema: "public", RefTable: "other", RefColumns: []string{"id"}}}
	right := relation("t", column("a", 1, "integer", false, ""), column("b", 2, "text", true, ""))
	right.Indexes = []Index{{Name: "ix_new", Columns: []KeyColumn{{Name: "a", Position: 1}}}}
	right.UniqueKeys = []Key{{Name: "uq_new", Columns: []KeyColumn{{Name: "b", Position: 1}}}}
	right.Checks = []Check{{Name: "ck_new", Expr: "a > 0"}}
	right.ForeignKeys = []ForeignKey{{Name: "fk_new", Columns: []KeyColumn{{Name: "a", Position: 1}},
		RefSchema: "public", RefTable: "other", RefColumns: []string{"id"}}}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{left}}),
		sideSnapshot(t, sideConfig{rels: []Relation{right}})), "t")
	for _, aspect := range []string{SideIndexes, SideUniqueKeys, SideChecks, SideForeignKeys} {
		var count int
		for _, c := range rd.Changes {
			if c.Aspect != aspect {
				continue
			}
			count++
			if c.Field != "rename" || c.Proven {
				t.Fatalf("%s 的等定义异名对象应仅作 rename 对照：%+v", aspect, c)
			}
			if !strings.Contains(c.Target, "→") {
				t.Fatalf("rename 对照应标明两侧名称：%+v", c)
			}
		}
		if count != 1 {
			t.Fatalf("%s 应产生 1 条 rename 对照，实际 %d：%+v", aspect, count, rd.Changes)
		}
	}
	if rd.ProvenChanges() != 0 {
		t.Fatalf("重命名不得计入可判定差异：%+v", rd.Changes)
	}
	// 列改名同现也不判定。
	colLeft := relation("c1", column("x", 1, "integer", false, ""))
	colRight := relation("c1", column("y", 1, "integer", false, ""))
	rd = relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{colLeft}}),
		sideSnapshot(t, sideConfig{rels: []Relation{colRight}})), "c1")
	if rd.ProvenChanges() != 0 || !hasField(rd, "rename") {
		t.Fatalf("列改名不得判定为增删：%+v", rd.Changes)
	}
}

func TestCompareAmbiguousRenamesStayAddedAndRemoved(t *testing.T) {
	// 同签名出现两次时无法一一配对，必须回到增删判定。
	left := relation("t", column("a", 1, "integer", false, ""))
	left.Indexes = []Index{
		{Name: "ix_1", Columns: []KeyColumn{{Name: "a", Position: 1}}},
		{Name: "ix_2", Columns: []KeyColumn{{Name: "a", Position: 1}}},
	}
	right := relation("t", column("a", 1, "integer", false, ""))
	right.Indexes = []Index{
		{Name: "ix_3", Columns: []KeyColumn{{Name: "a", Position: 1}}},
		{Name: "ix_4", Columns: []KeyColumn{{Name: "a", Position: 1}}},
	}
	rd := relDiff(t, mustCompare(t, sideSnapshot(t, sideConfig{rels: []Relation{left}}),
		sideSnapshot(t, sideConfig{rels: []Relation{right}})), "t")
	if hasField(rd, "rename") {
		t.Fatalf("歧义配对不得判为重命名：%+v", rd.Changes)
	}
	var added, removed int
	for _, c := range rd.Changes {
		if c.Aspect != SideIndexes || c.Field != "presence" {
			continue
		}
		if c.Left != "" {
			removed++
		} else {
			added++
		}
	}
	if added != 2 || removed != 2 {
		t.Fatalf("应各 2 条增删：%+v", rd.Changes)
	}
}

func TestCompareCaseFoldRules(t *testing.T) {
	ciSide := func(name string, rule IdentifierRule) *Snapshot {
		return sideSnapshot(t, sideConfig{driver: core.DriverMSSQL, rule: rule, engine: "16.0.4085.2", schema: "dbo",
			rels: []Relation{mssqlRelation("dbo", name, column("id", 1, "int", false, ""))}})
	}
	if diff := mustCompare(t, ciSide("Orders", RuleFoldCI), ciSide("orders", RuleFoldCI)); diff.HasChanges() {
		t.Fatalf("CI 排序规则下大小写不同应视为同一对象：%+v", diff.Relations)
	}
	// exact vs exact：大小写不同即为不同对象。
	diff := mustCompare(t, ciSide("Orders", RuleExact), ciSide("orders", RuleExact))
	if diff.Summary.Added != 1 || diff.Summary.Removed != 1 {
		t.Fatalf("精确规则下大小写不同应各自增删：%+v", diff.Summary)
	}
	// exact vs uncertain：折叠匹配只作线索。
	mixed := mustCompare(t, ciSide("orders", RuleExact), ciSide("Orders", RuleUncertain))
	rd := relDiff(t, mixed, "orders")
	if findChange(t, rd, SideRelation, "nameCase", "orders → Orders").Proven {
		t.Fatal("标识符规则不一致时折叠匹配不得判定")
	}
	if rd.ProvenChanges() != 0 {
		t.Fatalf("折叠匹配的差异应全部为对照项：%+v", rd.Changes)
	}
	if mixed.Summary.Added != 0 || mixed.Summary.Removed != 0 {
		t.Fatalf("折叠匹配不得同时报增删：%+v", mixed.Summary)
	}
}

func TestCompareSchemaMismatchKeepsAbsenceUnproven(t *testing.T) {
	left := sideSnapshot(t, sideConfig{rels: []Relation{relation("t", column("id", 1, "integer", false, ""))}})
	right := sideSnapshot(t, sideConfig{schema: "sales", rels: []Relation{
		mssqlRelation("sales", "t", column("id", 1, "integer", false, ""))}})
	diff := mustCompare(t, left, right)
	if diff.ScopeComparable {
		t.Fatal("不同架构不得判为可比范围")
	}
	if diff.Summary.Added != 0 || diff.Summary.Removed != 0 {
		t.Fatalf("范围不等时缺席不得判为增删：%+v", diff.Summary)
	}
	if diff.Summary.Indeterminate != 2 || len(diff.Relations) != 2 {
		t.Fatalf("应给出两条无法判定：%+v", diff.Summary)
	}
	for _, rd := range diff.Relations {
		if len(rd.Changes) != 0 {
			t.Fatalf("范围不等时不应产生字段差异：%+v", rd.Changes)
		}
		if !strings.Contains(strings.Join(rd.Reasons, "|"), "架构范围不等") {
			t.Fatalf("应说明范围不可比：%+v", rd.Reasons)
		}
	}
	schemaChange := false
	for _, c := range diff.ScopeChanges {
		if c.Aspect == SideScope && c.Field == "schema" {
			schemaChange = true
			if c.Proven {
				t.Fatalf("架构不同属范围差异，不得判定为结构变化：%+v", c)
			}
		}
	}
	if !schemaChange {
		t.Fatalf("应记录范围级差异：%+v", diff.ScopeChanges)
	}
}

func TestCompareDifferentDatabaseIsRecordedUnproven(t *testing.T) {
	left := sideSnapshot(t, sideConfig{database: "sales", rels: []Relation{relation("t", column("id", 1, "integer", false, ""))}})
	right := sideSnapshot(t, sideConfig{database: "staging", rels: []Relation{relation("t", column("id", 1, "integer", false, ""))}})
	diff := mustCompare(t, left, right)
	if len(diff.ScopeChanges) == 0 {
		t.Fatal("不同库对照应记录范围差异")
	}
	for _, c := range diff.ScopeChanges {
		if c.Proven {
			t.Fatalf("不同库的差异只能作对照：%+v", c)
		}
	}
	if diff.Left.Database != "sales" || diff.Right.Database != "staging" {
		t.Fatalf("Side 未冻结来源：%+v %+v", diff.Left, diff.Right)
	}
	if diff.Left.CapturedAt == "" || diff.Right.SnapshotID == "" {
		t.Fatalf("Side 应冻结采集身份：%+v %+v", diff.Left, diff.Right)
	}
}

func TestCompareIsDeterministicAcrossInputOrder(t *testing.T) {
	build := func(reverse bool) *Snapshot {
		rels := []Relation{
			relation("orders", column("id", 1, "integer", false, "")),
			relation("items", column("id", 1, "bigint", false, "")),
			relation("only-left", column("id", 1, "integer", false, "")),
		}
		if reverse {
			rels = []Relation{rels[2], rels[0], rels[1]}
		}
		return sideSnapshot(t, sideConfig{rels: rels})
	}
	left := build(false)
	right := sideSnapshot(t, sideConfig{rels: []Relation{
		relation("orders", column("id", 1, "bigint", false, "")),
		relation("items", column("id", 1, "bigint", false, "")),
		relation("only-right", column("id", 1, "integer", false, "")),
	}})
	first := mustCompare(t, left, right)
	second := mustCompare(t, build(true), right)
	// 快照身份（SnapshotID）按采集时刻生成，不进入差异顺序判定：只比对差异本体。
	leftBytes, err := json.Marshal(struct {
		Relations []RelationDiff `json:"relations"`
		Summary   DiffSummary    `json:"summary"`
		Scope     []Change       `json:"scope"`
	}{first.Relations, first.Summary, first.ScopeChanges})
	if err != nil {
		t.Fatal(err)
	}
	rightBytes, err := json.Marshal(struct {
		Relations []RelationDiff `json:"relations"`
		Summary   DiffSummary    `json:"summary"`
		Scope     []Change       `json:"scope"`
	}{second.Relations, second.Summary, second.ScopeChanges})
	if err != nil {
		t.Fatal(err)
	}
	if string(leftBytes) != string(rightBytes) {
		t.Fatalf("同一结构在不同输入顺序下产生了不同差异字节：%v vs %v", first.Relations, second.Relations)
	}
	if left.StructureDigest != build(false).StructureDigest {
		t.Fatal("快照顺序不应影响结构摘要")
	}
	if first.Total() != 3 {
		t.Fatalf("应有 3 条关系级判定：%+v", first.Summary)
	}
	if self := mustCompare(t, left, left.Clone()); self.HasChanges() {
		t.Fatalf("自反应无差异：%+v", self.Relations)
	}
}

func TestCompareReportsViewKindChange(t *testing.T) {
	view := relation("v", column("id", 1, "integer", false, ""))
	view.Kind = "view"
	left := sideSnapshot(t, sideConfig{rels: []Relation{view}})
	right := sideSnapshot(t, sideConfig{rels: []Relation{relation("v", column("id", 1, "integer", false, ""))}})
	rd := relDiff(t, mustCompare(t, left, right), "v")
	kind := findChange(t, rd, SideRelation, "kind", "v")
	if !kind.Proven || kind.Left != "view" || kind.Right != "table" {
		t.Fatalf("关系类型变化判定错误：%+v", kind)
	}
}

func TestCompareNoMigrationSQLIsProduced(t *testing.T) {
	left := sideSnapshot(t, sideConfig{rels: []Relation{relation("t", column("id", 1, "integer", false, ""))}})
	right := sideSnapshot(t, sideConfig{rels: []Relation{relation("t",
		column("id", 1, "bigint", false, ""), column("added", 2, "text", true, ""))}})
	payload, err := json.Marshal(mustCompare(t, left, right))
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"ALTER ", "CREATE ", "DROP ", "UPDATE ", "INSERT ", "EXEC "} {
		if strings.Contains(string(payload), forbidden) {
			t.Fatalf("差异结果包含疑似迁移 SQL：%s", forbidden)
		}
	}
}
