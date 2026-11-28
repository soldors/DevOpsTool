package mssql

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"strconv"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestObjectPreviewProjectionBoundsCombinedLargeFields(t *testing.T) {
	metadata := []previewColumn{
		{Name: "id", TypeName: "bigint", MaxLength: 8, ID: 1},
		{Name: "text_a", TypeName: "nvarchar", MaxLength: -1, ID: 2},
		{Name: "text_b", TypeName: "nvarchar", MaxLength: -1, ID: 3},
		{Name: "raw", TypeName: "varbinary", MaxLength: -1, ID: 4},
		{Name: "small", TypeName: "nvarchar", MaxLength: 100, ID: 5},
		{Name: "raw_small", TypeName: "varbinary", MaxLength: 128, ID: 6},
	}
	projection, budgets := buildObjectPreviewProjection(metadata)
	if len(budgets) != 3 || !strings.Contains(projection, "LEFT(CONVERT(nvarchar(max)") || !strings.Contains(projection, "LEFT(CONVERT(varbinary(max)") {
		t.Fatalf("large fields are not projected before scan: %q %+v", projection, budgets)
	}
	if strings.Index(projection, "[small]") > strings.Index(projection, "[__opstool_trunc_1]") {
		t.Fatalf("truncation flags must follow all projected source columns: %q", projection)
	}
	encoded := 0
	for _, budget := range budgets {
		switch budget.Kind {
		case "utf16":
			encoded += budget.Limit * 4
		case "binary":
			encoded += budget.Limit*2 + 2
		}
	}
	ordinary := 40 + 100*2 + 128*2 + 2
	headers := len("id") + len("text_a") + len("text_b") + len("raw") + len("small") + len("raw_small")
	if encoded+ordinary+headers > core.PreviewByteLimit {
		t.Fatalf("combined server projection exceeds snapshot budget: encoded=%d ordinary=%d headers=%d", encoded, ordinary, headers)
	}
	share := (core.PreviewByteLimit - headers - ordinary) / len(budgets)
	if budgets[0].Limit != share/4 || budgets[1].Limit != share/4 || budgets[2].Limit != max(0, (share-2)/2) {
		t.Fatalf("ordinary output bytes were not reserved before large fields: %+v", budgets)
	}

	columns := []string{"id", "text_a", "text_b", "raw", "small", "raw_small", "__opstool_trunc_1", "__opstool_trunc_2", "__opstool_trunc_3"}
	types := []string{"bigint", "nvarchar", "nvarchar", "varbinary", "nvarchar", "varbinary", "bit", "bit", "bit"}
	values := []driver.Value{
		int64(1), strings.Repeat("a", budgets[0].Limit), strings.Repeat("b", budgets[1].Limit), bytes.Repeat([]byte{0xAB}, budgets[2].Limit), "small", bytes.Repeat([]byte{0xCD}, 128), true, true, true,
	}
	connector := &previewConnector{permission: []driver.Value{int64(42), "U", true}, metadata: metadata,
		columns: columns, types: types, values: [][]driver.Value{values}}
	snapshot, err := previewAdapter(connector).RunObjectPreview(context.Background(), previewTarget(), nil, previewRequest())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 1 || !snapshot.Truncated || !strings.Contains(snapshot.Notice, "服务端读取预算") || !strings.Contains(snapshot.Notice, "字段截断") {
		t.Fatalf("projected first row semantics: rows=%d truncated=%v notice=%q", len(snapshot.Rows), snapshot.Truncated, snapshot.Notice)
	}
	row := snapshot.Rows[0]
	if len(row) != 6 || row[1].Text != strings.Repeat("a", budgets[0].Limit) || row[2].Text != strings.Repeat("b", budgets[1].Limit) || len(row[3].Text) != budgets[2].Limit*2+2 {
		t.Fatalf("projected values changed: lengths=%d,%d,%d", len(row[1].Text), len(row[2].Text), len(row[3].Text))
	}
	total := headers
	for _, cell := range row {
		total += len(cell.Text)
	}
	if total > core.PreviewByteLimit {
		t.Fatalf("snapshot budget exceeded: %d", total)
	}
}

func TestObjectPreviewSnapshotExactByteLimit(t *testing.T) {
	for _, tt := range []struct {
		name      string
		extra     int
		rows      int
		truncated bool
	}{
		{name: "exact", rows: 1},
		{name: "over", extra: 1, truncated: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			value := strings.Repeat("x", core.PreviewByteLimit-len("payload")+tt.extra)
			connector := &previewConnector{columns: []string{"payload"}, types: []string{"nvarchar"}, values: [][]driver.Value{{value}}}
			db := sql.OpenDB(connector)
			defer db.Close()
			rows, err := db.QueryContext(context.Background(), "data")
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			snapshot, err := buildObjectPreviewSnapshot(context.Background(), rows, previewTarget(), "data", 10, time.Now(), nil,
				[]core.Column{{Name: "payload", TypeName: "nvarchar"}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Rows) != tt.rows || snapshot.Truncated != tt.truncated {
				t.Fatalf("exact snapshot boundary: %+v", snapshot)
			}
			if tt.truncated && !strings.Contains(snapshot.Notice, "快照字节上限") {
				t.Fatalf("missing snapshot budget notice: %+v", snapshot)
			}
		})
	}
}

func TestObjectPreviewProjectionUTF8AndSentinelFlags(t *testing.T) {
	metadata := []previewColumn{
		{Name: "utf8", TypeName: "varchar", MaxLength: -1, ID: 1},
		{Name: "unicode", TypeName: "nvarchar", MaxLength: -1, ID: 2},
	}
	projection, budgets := buildObjectPreviewProjection(metadata)
	if len(budgets) != 2 || budgets[0].Kind != "bytes" || budgets[1].Kind != "utf16" {
		t.Fatalf("text field budgets: %+v", budgets)
	}
	headers := len("utf8") + len("unicode")
	if budgets[0].Limit*4+budgets[1].Limit*4+headers > core.PreviewByteLimit {
		t.Fatalf("UTF-8 projection can exceed the snapshot budget: %+v", budgets)
	}
	for _, tt := range []struct {
		name, conversion string
		limit            int
	}{
		{name: "utf8", conversion: "varchar", limit: budgets[0].Limit},
		{name: "unicode", conversion: "nvarchar", limit: budgets[1].Limit},
	} {
		prefix := "LEFT(CONVERT(" + tt.conversion + "(max), [" + tt.name + "]), "
		want := "DATALENGTH(" + prefix + strconv.Itoa(tt.limit+1) + ")) > DATALENGTH(" + prefix + strconv.Itoa(tt.limit) + "))"
		if !strings.Contains(projection, want) {
			t.Fatalf("missing sentinel truncation check for %s: %q", tt.name, projection)
		}
	}
	values := []driver.Value{
		strings.Repeat("😀", budgets[0].Limit), strings.Repeat("😀", budgets[1].Limit), true, true,
	}
	connector := &previewConnector{permission: []driver.Value{int64(42), "U", true}, metadata: metadata,
		columns: []string{"utf8", "unicode", "__opstool_trunc_0", "__opstool_trunc_1"},
		types:   []string{"varchar", "nvarchar", "bit", "bit"}, values: [][]driver.Value{values}}
	snapshot, err := previewAdapter(connector).RunObjectPreview(context.Background(), previewTarget(), nil, previewRequest())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 1 || !snapshot.Truncated || !strings.Contains(snapshot.Notice, "字段截断") {
		t.Fatalf("UTF-8 projected row semantics: rows=%d notice=%q", len(snapshot.Rows), snapshot.Notice)
	}
	total := headers + len(snapshot.Rows[0][0].Text) + len(snapshot.Rows[0][1].Text)
	if total > core.PreviewByteLimit {
		t.Fatalf("UTF-8 snapshot budget exceeded: %d", total)
	}
}

func TestObjectPreviewCancellationDuringRowRead(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	connector := &previewConnector{permission: []driver.Value{int64(42), "U", true},
		columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{{int64(1)}},
		onNext: func() { close(entered); <-release }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := previewAdapter(connector).RunObjectPreview(ctx, previewTarget(), nil, previewRequest())
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("preview did not start reading rows")
	}
	cancel()
	close(release)
	if err := <-done; !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("read cancellation: %v", err)
	}
}
