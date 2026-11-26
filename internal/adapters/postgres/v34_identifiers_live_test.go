//go:build live

package postgres

import (
	"context"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestC3616IdentifierRenderingAndExecution(t *testing.T) {
	pg15, pg16 := newV34PG(t, 15), newV34PG(t, 16)
	cases := []struct {
		round  string
		column string
		quoted string
		value  string
	}{
		{"C3616_space", "full name", `"full name"`, "space value"},
		{"C3617_quote", `quote"col`, `"quote""col"`, "quote value"},
		{"C3618_reserved", "select", `"select"`, "7"},
		{"C3619_unicode", "中文 列", `"中文 列"`, "unicode value"},
		{"C3620_mixed_case", "MixedCase", `"MixedCase"`, "case value"},
	}
	for _, tc := range cases {
		t.Run(tc.round, func(t *testing.T) {
			for _, pg := range []*v34PG{pg15, pg16} {
				target, secrets := pg.target()
				ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: target.Database, Schema: "odd schema", Relation: `odd" table`, Kind: browse.ObjectTable}
				page, err := New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{Limit: 20})
				if err != nil {
					t.Fatal(err)
				}
				preview, previewErr := BuildPreview(ref, page.Columns, []string{tc.column}, 5)
				if previewErr != nil {
					t.Fatal(previewErr)
				}
				wantSQL := `SELECT ` + tc.quoted + ` FROM "odd schema"."odd"" table" LIMIT 5`
				if preview.SQL != wantSQL {
					t.Fatalf("PG%d SQL=%q want=%q", pg.major, preview.SQL, wantSQL)
				}
				snapshot, err := New().RunQuery(context.Background(), target, secrets, preview.SQL, preview.Limit)
				if err != nil {
					t.Fatalf("PG%d execute preview: %v", pg.major, err)
				}
				if len(snapshot.Rows) != 1 || len(snapshot.Rows[0]) != 1 || snapshot.Rows[0][0].Text != tc.value || snapshot.Permission != core.PermissionReadOnly {
					t.Fatalf("PG%d snapshot=%+v", pg.major, snapshot)
				}
			}
		})
	}
}
