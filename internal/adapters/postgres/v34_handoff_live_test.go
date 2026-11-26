//go:build live

package postgres

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestC3646ConsumerHandoff(t *testing.T) {
	pg15, pg16 := newV34PG(t, 15), newV34PG(t, 16)
	t.Run("C3646_minimal_input", func(t *testing.T) {
		target, secrets := pg16.target()
		ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: target.Database, Schema: "catalog", Relation: "metadata", Kind: browse.ObjectTable}
		page, err := New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		preview, previewErr := BuildPreview(ref, page.Columns, []string{"id"}, 1)
		if previewErr != nil {
			t.Fatal(previewErr)
		}
		if preview.SQL != `SELECT "id" FROM "catalog"."metadata" LIMIT 1` || len(page.Columns) != 5 {
			t.Fatalf("minimal page=%+v preview=%+v", page, preview)
		}
	})
	t.Run("C3647_dual_version_raw", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			page := v34Details(t, pg, browse.ObjectTable, "metadata")
			preview, previewErr := BuildPreview(page.Object, page.Columns, []string{"id", "amount", "happened_at"}, 25)
			if previewErr != nil {
				t.Fatal(previewErr)
			}
			raw, err := json.Marshal(struct {
				Version int               `json:"version"`
				Page    browse.ColumnPage `json:"page"`
				Preview *Preview          `json:"preview"`
			}{Version: pg.major, Page: page, Preview: preview})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), `"rawTypeName"`) || !strings.Contains(string(raw), `"typeModifier"`) || !strings.Contains(string(raw), `"readOnly":true`) {
				t.Fatalf("PG%d raw contract=%s", pg.major, raw)
			}
			t.Logf("PG%d raw=%s", pg.major, raw)
		}
	})
	t.Run("C3648_error_enum", func(t *testing.T) {
		target, secrets := pg16.target()
		ref := v34ResourceRef(t, pg16, "metadata")
		unsupported := ref
		unsupported.Kind = browse.ObjectKind("sequence")
		_, invalidErr := New().ColumnsForRef(context.Background(), target, secrets, unsupported, core.Paging{})
		missing := ref
		missing.Relation = "missing_object"
		_, missingErr := New().ColumnsForRef(context.Background(), target, secrets, missing, core.Paging{})
		pg16.exec(t, `REVOKE SELECT ON catalog.metadata FROM v34_ro`)
		_, permissionErr := New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{})
		pg16.exec(t, `GRANT SELECT ON catalog.metadata TO v34_ro`)
		if !core.IsKind(invalidErr, core.ErrInvalid) || !core.IsKind(missingErr, core.ErrNotFound) || !core.IsKind(permissionErr, core.ErrPermission) {
			t.Fatalf("invalid=%v missing=%v permission=%v", invalidErr, missingErr, permissionErr)
		}
	})
	t.Run("C3649_stable_identity", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			first := v34Details(t, pg, browse.ObjectTable, "metadata")
			second := v34Details(t, pg, browse.ObjectTable, "metadata")
			if first.Object.Key() != second.Object.Key() || first.Object.Key() == "" {
				t.Fatalf("PG%d unstable object key", pg.major)
			}
			for i := range first.Columns {
				if first.Columns[i].Key() != second.Columns[i].Key() {
					t.Fatalf("PG%d unstable column key %d", pg.major, i)
				}
			}
			raw, err := json.Marshal(first.Object)
			if err != nil {
				t.Fatal(err)
			}
			var decoded browse.ObjectRef
			if err := json.Unmarshal(raw, &decoded); err != nil || decoded != first.Object {
				t.Fatalf("PG%d identity roundtrip=%s err=%v", pg.major, raw, err)
			}
			t.Logf("PG%d objectKey=%s identity=%s", pg.major, first.Object.Key(), raw)
		}
	})
	t.Run("C3650_consumer_fixture", func(t *testing.T) {
		preview := v34PreviewFor(t, pg16, "empty_table", browse.ObjectTable, nil)
		v34AssertSuccessfulPreview(t, pg16, preview, 0)
	})
}
