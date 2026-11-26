package postgres

import (
	"strconv"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func previewFixture() (browse.ObjectRef, []browse.ColumnDetail) {
	ref := browse.ObjectRef{AssetID: "asset-preview", Driver: core.DriverPostgres, Database: "demo", Schema: "public", Relation: "servers", Kind: browse.ObjectTable}
	return ref, []browse.ColumnDetail{
		{ColumnInfo: core.ColumnInfo{Name: "id", TypeName: "bigint", Position: 1}, Object: ref},
		{ColumnInfo: core.ColumnInfo{Name: "name", TypeName: "text", Position: 2}, Object: ref},
		{ColumnInfo: core.ColumnInfo{Name: "created_at", TypeName: "timestamptz", Position: 3}, Object: ref},
	}
}

func TestC3621PreviewAllColumns(t *testing.T) {
	ref, details := previewFixture()
	preview, err := BuildPreview(ref, details, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := `SELECT "id", "name", "created_at" FROM "public"."servers" LIMIT 10000`
	if preview.SQL != want || len(preview.Columns) != 3 || preview.Limit != 10000 || !preview.ReadOnly || preview.SourceColumnCount != 3 {
		t.Fatalf("preview=%+v want SQL=%q", preview, want)
	}
	if strings.Contains(preview.SQL, "demo") || strings.Contains(preview.SQL, ";") {
		t.Fatalf("preview must not qualify database or add statements: %q", preview.SQL)
	}
}

func TestC3622PreviewExplicitColumns(t *testing.T) {
	ref, details := previewFixture()
	preview, err := BuildPreview(ref, details, []string{"created_at", "id"}, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := `SELECT "created_at", "id" FROM "public"."servers" LIMIT 10`
	if preview.SQL != want || strings.Join(preview.Columns, ",") != "created_at,id" {
		t.Fatalf("preview=%+v want SQL=%q", preview, want)
	}
	if _, err = BuildPreview(ref, details, []string{"missing"}, 10); err == nil || err.Kind != core.ErrInvalid {
		t.Fatalf("missing column error=%v", err)
	}
	if _, err = BuildPreview(ref, details, []string{"id", "id"}, 10); err == nil || err.Kind != core.ErrInvalid {
		t.Fatalf("duplicate column error=%v", err)
	}
}

func TestC3623PreviewEmptySelection(t *testing.T) {
	ref, details := previewFixture()
	preview, err := BuildPreview(ref, details, []string{}, 10)
	if err == nil || err.Kind != core.ErrInvalid || preview != nil {
		t.Fatalf("empty explicit selection preview=%+v err=%v", preview, err)
	}
	preview, err = BuildPreview(ref, details, nil, 10)
	if err != nil || len(preview.Columns) != 3 {
		t.Fatalf("nil selection must mean all columns: %+v %v", preview, err)
	}
}

func TestC3624PreviewFixedLimit(t *testing.T) {
	ref, details := previewFixture()
	for _, limit := range []int{1, 7, 10000} {
		preview, err := BuildPreview(ref, details, []string{"id"}, limit)
		if err != nil {
			t.Fatal(err)
		}
		if preview.Limit != limit || !strings.HasSuffix(preview.SQL, " LIMIT "+strconv.Itoa(limit)) {
			t.Fatalf("limit=%d preview=%+v", limit, preview)
		}
	}
	if _, err := BuildPreview(ref, details, nil, 10001); err == nil || err.Kind != core.ErrInvalid {
		t.Fatalf("oversized limit error=%v", err)
	}
}

func TestC3625PreviewWithoutUsableTarget(t *testing.T) {
	ref, details := previewFixture()
	cases := []browse.ObjectRef{ref, ref, ref, ref, ref}
	cases[0].AssetID = ""
	cases[1].Database = ""
	cases[2].Schema = ""
	cases[3].Relation = ""
	cases[4].Kind = browse.ObjectKind("sequence")
	for i, candidate := range cases {
		if _, err := BuildPreview(candidate, details, nil, 10); err == nil || err.Kind != core.ErrInvalid {
			t.Fatalf("case %d error=%v", i, err)
		}
	}
	other := ref
	other.AssetID = "other-asset"
	details[0].Object = other
	if _, err := BuildPreview(ref, details, nil, 10); err == nil || err.Kind != core.ErrState {
		t.Fatalf("foreign detail error=%v", err)
	}
}
