//go:build live

package postgres

import (
	"context"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestC3611ObjectTypeCapabilities(t *testing.T) {
	pg15, pg16 := newV34PG(t, 15), newV34PG(t, 16)
	cases := []struct {
		round    string
		kind     browse.ObjectKind
		relation string
		columns  int
	}{
		{"C3611_table", browse.ObjectTable, "metadata", 5},
		{"C3612_view", browse.ObjectView, "metadata_view", 2},
		{"C3613_materialized_view", browse.ObjectMaterializedView, "metadata_mv", 2},
		{"C3614_foreign_table", browse.ObjectForeignTable, "foreign_sample", 2},
	}
	for _, tc := range cases {
		t.Run(tc.round, func(t *testing.T) {
			for _, pg := range []*v34PG{pg15, pg16} {
				page := v34Details(t, pg, tc.kind, tc.relation)
				if page.Object.Kind != tc.kind || len(page.Columns) != tc.columns {
					t.Fatalf("PG%d kind=%s columns=%d", pg.major, page.Object.Kind, len(page.Columns))
				}
				for _, column := range page.Columns {
					if column.Object != page.Object {
						t.Fatalf("PG%d column object mismatch: %+v", pg.major, column.Object)
					}
				}
			}
		})
	}
	t.Run("C3615_unsupported", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			target, secrets := pg.target()
			ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: target.Database, Schema: "catalog", Relation: "unsupported_sequence", Kind: browse.ObjectKind("sequence")}
			_, err := New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{})
			if !core.IsKind(err, core.ErrInvalid) {
				t.Fatalf("PG%d unsupported object error=%v", pg.major, err)
			}
			ref.Kind, ref.Relation = browse.ObjectTable, "metadata_view"
			_, err = New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{})
			if !core.IsKind(err, core.ErrState) {
				t.Fatalf("PG%d stale object kind error=%v", pg.major, err)
			}
		}
	})
	t.Run("C3615_partitioned_table", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			page := v34Details(t, pg, browse.ObjectPartitionedTable, "partitioned_sample")
			if len(page.Columns) != 2 {
				t.Fatalf("PG%d partitioned columns=%d", pg.major, len(page.Columns))
			}
		}
	})
}
