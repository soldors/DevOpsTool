package schemacmp

import (
	"context"
	"errors"
	"testing"
)

func TestSchemaCompareIndependentReview(t *testing.T) {
	t.Run("column-insert-before-match", func(t *testing.T) {
		defer func() {
			if recovered := recover(); recovered != nil {
				t.Fatalf("Compare panicked: %v", recovered)
			}
		}()
		left := relation("orders", column("id", 1, "integer", false, ""))
		right := relation("orders", column("extra", 1, "text", true, ""), column("id", 2, "integer", false, ""))
		diff, err := Compare(sideSnapshot(t, sideConfig{rels: []Relation{left}}), sideSnapshot(t, sideConfig{rels: []Relation{right}}))
		if err != nil {
			t.Fatal(err)
		}
		rd, ok := diff.Find("orders")
		if !ok {
			t.Fatalf("missing orders diff: %+v", diff.Summary)
		}
		for _, change := range rd.Changes {
			if change.Field == "position" && change.Target == "id" {
				return
			}
		}
		t.Fatalf("missing id position change: %+v", rd.Changes)
	})

	t.Run("tables-only-does-not-prove-view-removal", func(t *testing.T) {
		rels := fixtureRelations(t)
		left := sideSnapshot(t, sideConfig{rels: rels})
		right := sideSnapshot(t, sideConfig{rels: rels[:1], notes: []Coverage{
			{Aspect: "relation-kinds", Status: CoveragePartial, Reason: "requested tables only"},
		}})
		diff, err := Compare(left, right)
		if err != nil {
			t.Fatal(err)
		}
		rd, ok := diff.Find("orders_view")
		if !ok || rd.Kind != ChangeIndeterminate {
			t.Fatalf("tables-only snapshot classified omitted view as %q, summary=%+v", rd.Kind, diff.Summary)
		}
	})

	t.Run("expression-literal-whitespace", func(t *testing.T) {
		left := relation("orders", column("code", 1, "text", false, ""))
		right := relation("orders", column("code", 1, "text", false, ""))
		left.Checks = []Check{{Name: "orders_check", Expr: "CHECK (code = 'a  b')"}}
		right.Checks = []Check{{Name: "orders_check", Expr: "CHECK (code = 'a b')"}}
		a := sideSnapshot(t, sideConfig{rels: []Relation{left}})
		b := sideSnapshot(t, sideConfig{rels: []Relation{right}})
		diff, err := Compare(a, b)
		if err != nil {
			t.Fatal(err)
		}
		rd, ok := diff.Find("orders")
		if !ok || rd.Kind != ChangeModified || a.StructureDigest == b.StructureDigest {
			t.Fatalf("semantically different checks: kind=%q sameStructureDigest=%t summary=%+v", rd.Kind, a.StructureDigest == b.StructureDigest, diff.Summary)
		}
	})

	t.Run("failed-save-preserves-destination", func(t *testing.T) {
		path := tempPath(t, "data.json")
		if _, err := Save(context.Background(), path, fixtureSnapshot(t), SaveOptions{}); err != nil {
			t.Fatal(err)
		}
		before := readFileString(t, path)
		replacement := sideSnapshot(t, sideConfig{rels: []Relation{relation("other", column("id", 1, "integer", false, ""))}})
		_, err := Save(context.Background(), path, replacement, SaveOptions{Overwrite: true, Limits: Limits{MaxDepth: 1}})
		if !errors.Is(err, ErrOverLimit) {
			t.Fatalf("expected depth failure, got %v", err)
		}
		if readFileString(t, path) != before {
			t.Fatalf("failed Save replaced destination: %v", err)
		}
	})
}
