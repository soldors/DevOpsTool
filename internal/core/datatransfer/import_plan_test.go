package datatransfer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"opstool/internal/core"
)

type fakeImportInspector struct {
	description TableDescription
	err         error
	calls       int
	target      core.Target
	schema      string
	table       string
}

func (f *fakeImportInspector) InspectImportTable(_ context.Context, target core.Target, _ core.Secrets, schema, table string) (TableDescription, error) {
	f.calls++
	f.target = target
	f.schema = schema
	f.table = table
	return f.description, f.err
}

func importTestTarget(driver core.Driver) core.Target {
	return core.Target{AssetID: "asset-import", Driver: driver, Host: "127.0.0.1", Port: 1433, Database: "db", CredentialRef: "cred", TLSMode: core.TLSDisable}
}

func writeImportCSV(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source.csv")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPreflightCreateFreezesMappingPreviewRangeAndIdentifiers(t *testing.T) {
	path := writeImportCSV(t, "id,\"名\"\"字\",day,amount\n1,甲,2026-01-02,12.50\n2,乙,2026-01-03,13.50\n3,丙,2026-01-04,14.50\n")
	inspector := &fakeImportInspector{}
	target := importTestTarget(core.DriverMSSQL)
	plan, err := Preflight(context.Background(), inspector, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: target, Schema: "sales 空间", Table: "order]s", Mode: ModeCreate,
		Mapping:      []ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "名\"字"}, {TargetColumn: "day"}, {TargetColumn: "amount"}},
		FirstDataRow: 2, LastDataRow: 3, PreviewLimit: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if inspector.calls != 1 || plan.RowRange() != (RowRange{First: 2, Last: 3, Count: 2}) {
		t.Fatalf("calls=%d range=%+v", inspector.calls, plan.RowRange())
	}
	preview := plan.Preview()
	if len(preview) != 1 || preview[0].SourceLine != 3 || preview[0].Values[1] != "乙" {
		t.Fatalf("preview=%+v", preview)
	}
	createSQL := plan.CreateSQL()
	for _, fragment := range []string{"CREATE TABLE [sales 空间].[order]]s]", "[id] BIGINT", "[名\"字] NVARCHAR(", "[day] DATE", "[amount] DECIMAL(18,4)"} {
		if !strings.Contains(createSQL, fragment) {
			t.Fatalf("create SQL missing %q: %s", fragment, createSQL)
		}
	}
	headers := plan.Headers()
	headers[0] = "changed"
	mapping := plan.Mapping()
	mapping[0].TargetColumn = "changed"
	preview[0].Values[0] = "changed"
	if plan.Headers()[0] != "id" || plan.Mapping()[0].TargetColumn != "id" || plan.Preview()[0].Values[0] != "2" {
		t.Fatal("plan accessors exposed mutable storage")
	}
}

func TestPreflightRejectsDuplicateHeadersAndIncompleteMapping(t *testing.T) {
	path := writeImportCSV(t, "a,a\n1,2\n")
	inspector := &fakeImportInspector{}
	_, err := Preflight(context.Background(), inspector, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "a"}, {TargetColumn: "b"}},
	})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("duplicate header error=%v", err)
	}
	path = writeImportCSV(t, "a,b\n1,2\n")
	_, err = Preflight(context.Background(), inspector, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "a"}},
	})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("mapping error=%v", err)
	}
}

func TestPreflightAppendValidatesWritableAndRequiredColumns(t *testing.T) {
	path := writeImportCSV(t, "id,required,optional\n1,value,\n")
	base := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
		{Name: "id", TypeName: "integer", Ordinal: 1, Identity: true},
		{Name: "required", TypeName: "text", Ordinal: 2, CanInsert: true},
		{Name: "optional", TypeName: "text", Ordinal: 3, Nullable: true, CanInsert: true},
	}}
	inspector := &fakeImportInspector{description: base}
	options := PreflightOptions{Source: SourceOptions{Path: path}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeAppend,
		Mapping: []ColumnMapping{{TargetColumn: "id"}, {TargetColumn: "required"}, {TargetColumn: "optional"}}}
	if _, err := Preflight(context.Background(), inspector, core.Secrets{}, options); err == nil || !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("identity mapping error=%v", err)
	}
	options.Mapping = []ColumnMapping{{TargetColumn: ""}, {TargetColumn: "required"}, {TargetColumn: "optional"}}
	if _, err := Preflight(context.Background(), inspector, core.Secrets{}, options); err != nil {
		t.Fatal(err)
	}
	options.Mapping = []ColumnMapping{{TargetColumn: ""}, {TargetColumn: ""}, {TargetColumn: "optional"}}
	if _, err := Preflight(context.Background(), inspector, core.Secrets{}, options); err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("missing required mapping error=%v", err)
	}
}

func TestPreflightNullEmptyAndShortRowRules(t *testing.T) {
	description := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
		{Name: "required", TypeName: "text", Ordinal: 1, CanInsert: true},
		{Name: "optional", TypeName: "text", Ordinal: 2, Nullable: true, CanInsert: true},
	}}
	options := PreflightOptions{Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeAppend,
		Mapping: []ColumnMapping{{TargetColumn: "required"}, {TargetColumn: "optional"}}}
	options.Source = SourceOptions{Path: writeImportCSV(t, "required,optional\n,value\n")}
	if _, err := Preflight(context.Background(), &fakeImportInspector{description: description}, core.Secrets{}, options); err == nil {
		t.Fatal("empty-as-null required column accepted")
	}
	options.EmptyStrings = EmptyAsString
	if _, err := Preflight(context.Background(), &fakeImportInspector{description: description}, core.Secrets{}, options); err != nil {
		t.Fatalf("empty string rejected: %v", err)
	}
	options.EmptyStrings = EmptyAsNull
	options.Source = SourceOptions{Path: writeImportCSV(t, "required,optional\nonly\n")}
	if _, err := Preflight(context.Background(), &fakeImportInspector{description: description}, core.Secrets{}, options); err != nil {
		t.Fatalf("short nullable row rejected: %v", err)
	}
	description.Columns[1].Nullable = false
	if _, err := Preflight(context.Background(), &fakeImportInspector{description: description}, core.Secrets{}, options); err == nil {
		t.Fatal("short required row accepted")
	}
}

func TestPreflightSourceTargetTableAndConfirmationInvalidation(t *testing.T) {
	path := writeImportCSV(t, "a\n1\n")
	description := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{{Name: "a", TypeName: "integer", Ordinal: 1, Nullable: true, CanInsert: true}}}
	inspector := &fakeImportInspector{description: description}
	target := importTestTarget(core.DriverPostgres)
	options := PreflightOptions{Source: SourceOptions{Path: path}, Target: target, Schema: "public", Table: "t", Mode: ModeAppend,
		Mapping: []ColumnMapping{{TargetColumn: "a"}}}
	plan, err := Preflight(context.Background(), inspector, core.Secrets{}, options)
	if err != nil {
		t.Fatal(err)
	}
	confirmation, err := plan.Confirm(target, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.ValidateConfirmation(confirmation, target); err != nil {
		t.Fatal(err)
	}
	changedTarget := target
	changedTarget.Database = "other"
	if err := plan.ValidateTarget(changedTarget); err == nil {
		t.Fatal("target drift accepted")
	}
	if err := plan.ValidateConfirmation(confirmation, changedTarget); err == nil {
		t.Fatal("confirmation accepted for another target")
	}
	description.Columns[0].TypeName = "text"
	if err := plan.ValidateTable(description); err == nil {
		t.Fatal("table drift accepted")
	}
	if err := os.WriteFile(path, []byte("a\n2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := plan.ValidateSource(); err == nil {
		t.Fatal("source drift accepted")
	}
}

func TestPreflightClearConfirmationIsPlanBound(t *testing.T) {
	path := writeImportCSV(t, "a\n1\n")
	description := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{{Name: "a", TypeName: "integer", Ordinal: 1, Nullable: true, CanInsert: true}}}
	target := importTestTarget(core.DriverPostgres)
	options := PreflightOptions{Source: SourceOptions{Path: path}, Target: target, Schema: "public", Table: "t", Mode: ModeReplace,
		Mapping: []ColumnMapping{{TargetColumn: "a"}}}
	plan, err := Preflight(context.Background(), &fakeImportInspector{description: description}, core.Secrets{}, options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.Confirm(target, false); err == nil {
		t.Fatal("clear import confirmed without approval")
	}
	confirmation, err := plan.Confirm(target, true)
	if err != nil {
		t.Fatal(err)
	}
	options.Mapping[0].TargetColumn = "a"
	options.BatchRows = 1
	other, err := Preflight(context.Background(), &fakeImportInspector{description: description}, core.Secrets{}, options)
	if err != nil {
		t.Fatal(err)
	}
	if plan.ID() == other.ID() {
		t.Fatal("different confirmation options produced the same plan")
	}
	if err := other.ValidateConfirmation(confirmation, target); err == nil {
		t.Fatal("clear confirmation transferred to another plan")
	}
}

func TestPreflightPreviewByteLimitDoesNotRetainOversizedRows(t *testing.T) {
	path := writeImportCSV(t, "value\n"+strings.Repeat("x", ImportPreviewByteLimit+1)+"\n")
	plan, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "value"}}, PreviewLimit: 50,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.RowRange().Count != 1 || len(plan.Preview()) != 0 {
		t.Fatalf("range=%+v preview=%d", plan.RowRange(), len(plan.Preview()))
	}
}

func TestPreflightSkipsBlankRowsAndReportsTheirCount(t *testing.T) {
	path := writeImportCSV(t, "a,b\n1,2\n\n,\n3,4\n")
	plan, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "a"}, {TargetColumn: "b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.RowRange().Count != 2 || plan.BlankRows() != 1 {
		t.Fatalf("range=%+v blank=%d", plan.RowRange(), plan.BlankRows())
	}
}

func TestPreflightRejectsRowsWiderThanHeader(t *testing.T) {
	path := writeImportCSV(t, "a,b\n1,2,3\n")
	_, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "a"}, {TargetColumn: "b"}},
	})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("wide row error=%v", err)
	}
}

func TestPreflightParsingEncodingAndEmptySource(t *testing.T) {
	encoded, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("名称,值\n中文,\"带引号\"\"值\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "gb18030.csv")
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: importTestTarget(core.DriverMSSQL), Schema: "dbo", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "名称"}, {TargetColumn: "值"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Source().Encoding != "GB18030" || plan.Preview()[0].Values[0] != "中文" {
		t.Fatalf("encoding=%s preview=%+v", plan.Source().Encoding, plan.Preview())
	}

	emptyPath := writeImportCSV(t, "a,b\n")
	description := TableDescription{Exists: true, Kind: "table", Columns: []TableColumn{
		{Name: "a", TypeName: "integer", Ordinal: 1, Nullable: true, CanInsert: true},
		{Name: "b", TypeName: "text", Ordinal: 2, Nullable: true, CanInsert: true},
	}}
	emptyPlan, err := Preflight(context.Background(), &fakeImportInspector{description: description}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: emptyPath}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeAppend,
		Mapping: []ColumnMapping{{TargetColumn: "a"}, {TargetColumn: "b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if emptyPlan.RowRange().Count != 0 || len(emptyPlan.Preview()) != 0 {
		t.Fatalf("empty plan=%+v", emptyPlan.RowRange())
	}
	if _, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: emptyPath}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "a"}, {TargetColumn: "b"}},
	}); err == nil {
		t.Fatal("empty create accepted without explicit types")
	}
	if _, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: emptyPath}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "a"}, {TargetColumn: "b"}}, NewColumns: []NewColumn{{Name: "a", Type: TypeInteger}, {Name: "b", Type: TypeText, MaxLength: 20}},
	}); err != nil {
		t.Fatalf("empty create with types rejected: %v", err)
	}
}

func TestPreflightRejectsTailErrorsReadOnlyAndOversizeMapping(t *testing.T) {
	badPath := writeImportCSV(t, "a,b\n1,\"unterminated\n")
	if _, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: badPath}, Target: importTestTarget(core.DriverPostgres), Schema: "public", Table: "t", Mode: ModeCreate,
		Mapping: []ColumnMapping{{TargetColumn: "a"}, {TargetColumn: "b"}},
	}); err == nil {
		t.Fatal("tail parse error was ignored")
	}
	readOnly := importTestTarget(core.DriverPostgres)
	readOnly.ReadOnly = true
	inspector := &fakeImportInspector{}
	if _, err := Preflight(context.Background(), inspector, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: writeImportCSV(t, "a\n1\n")}, Target: readOnly, Schema: "public", Table: "t", Mode: ModeAppend,
		Mapping: []ColumnMapping{{TargetColumn: "a"}},
	}); err == nil || !core.IsKind(err, core.ErrPermission) || inspector.calls != 0 {
		t.Fatalf("readonly err=%v calls=%d", err, inspector.calls)
	}
	headers := make([]string, 2001)
	mapping := make([]ColumnMapping, 2001)
	for i := range headers {
		headers[i] = "c" + strings.Repeat("x", i%3) + string(rune(0x4e00+i%1000))
		mapping[i].TargetColumn = headers[i]
	}
	path := writeImportCSV(t, strings.Join(headers, ",")+"\n"+strings.TrimSuffix(strings.Repeat("1,", len(headers)), ",")+"\n")
	if _, err := Preflight(context.Background(), &fakeImportInspector{}, core.Secrets{}, PreflightOptions{
		Source: SourceOptions{Path: path}, Target: importTestTarget(core.DriverMSSQL), Schema: "dbo", Table: "t", Mode: ModeCreate, Mapping: mapping,
	}); err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("oversize mapping error=%v", err)
	}
}
