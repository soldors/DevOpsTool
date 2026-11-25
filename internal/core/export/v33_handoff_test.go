package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"opstool/internal/core"
)

type v33HandoffFixture struct {
	RunID           core.RunID    `json:"runId"`
	Columns         []core.Column `json:"columns"`
	Rows            []core.Row    `json:"rows"`
	Order           []int         `json:"order"`
	Projection      []int         `json:"projection"`
	IncludeHeader   bool          `json:"includeHeader"`
	ExpectedRecords [][]string    `json:"expectedRecords"`
	ExpectedSHA256  string        `json:"expectedSha256"`
	ExpectedBytes   int           `json:"expectedBytes"`
}

func TestV33C3546Handoff(t *testing.T) {
	t.Run("C3546", func(t *testing.T) {
		fixture := v33LoadHandoffFixture(t)
		path := filepath.Join(t.TempDir(), "handoff.csv")
		service, events := c9NewService()
		id, err := service.StartSync(context.Background(), Request{
			TargetPath: path, Snapshot: v33FixtureSnapshot(fixture), Order: fixture.Order,
			Columns: fixture.Projection, IncludeHeader: fixture.IncludeHeader,
		})
		if err != nil {
			t.Fatal(err)
		}
		service.Close()
		event := c9Terminal(t, events, id)
		if event.State != "succeeded" {
			t.Fatalf("handoff terminal = %+v", event)
		}
		outcome := c9Outcome(t, event)
		data := c9ReadFile(t, path)
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		if digest != fixture.ExpectedSHA256 || outcome.RowsWritten != 3 || outcome.Bytes != int64(len(data)) {
			t.Fatalf("handoff outcome=%+v digest=%s", outcome, digest)
		}
		t.Logf("run=%s transfer=%s state=%s path=%s sha256=%s rows=%d bytes=%d", fixture.RunID, id, event.State, path, digest, outcome.RowsWritten, outcome.Bytes)
	})
	t.Run("C3547", func(t *testing.T) {
		fixture := v33LoadHandoffFixture(t)
		path := filepath.Join(t.TempDir(), "handoff-readback.csv")
		service := NewService(core.NewDispatcher())
		if _, err := service.StartSync(context.Background(), Request{
			TargetPath: path, Snapshot: v33FixtureSnapshot(fixture), Order: fixture.Order,
			Columns: fixture.Projection, IncludeHeader: fixture.IncludeHeader,
		}); err != nil {
			t.Fatal(err)
		}
		service.Close()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(records, fixture.ExpectedRecords) {
			t.Fatalf("independent readback = %q, want %q", records, fixture.ExpectedRecords)
		}
		if len(data) != fixture.ExpectedBytes || fmt.Sprintf("%x", sha256.Sum256(data)) != fixture.ExpectedSHA256 {
			t.Fatalf("readback bytes=%d sha256=%x", len(data), sha256.Sum256(data))
		}
	})
	t.Run("C3548", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "preserved.csv")
		before := c5WriteOldTarget(t, path)
		oldDigest := fmt.Sprintf("%x", sha256.Sum256(before))
		service, events := c9NewService()
		service.replaceFile = func(string, string) error { return errors.New("inject: handoff commit failure") }
		_, err := service.StartSync(context.Background(), Request{TargetPath: path, Snapshot: snap([][]string{{"new"}}, core.Column{Name: "value"}), IncludeHeader: true})
		service.Close()
		if !core.IsKind(err, core.ErrStorage) {
			t.Fatalf("handoff failure = %v", err)
		}
		event := c9Terminal(t, events, c2OnlyTerminalID(t, events))
		entries, readErr := os.ReadDir(dir)
		if readErr != nil {
			t.Fatal(readErr)
		}
		names := v33HandoffNames(entries)
		c5AssertOldTarget(t, path, before)
		if event.State != "failed" || !reflect.DeepEqual(names, []string{"preserved.csv"}) {
			t.Fatalf("failure state=%s files=%v old_sha256=%s", event.State, names, oldDigest)
		}
		t.Logf("state=%s old_sha256=%s files=%v", event.State, oldDigest, names)
	})
	t.Run("C3549", func(t *testing.T) {
		fixture := v33LoadHandoffFixture(t)
		if fixture.RunID != "run-v33-export-handoff" || len(fixture.ExpectedRecords) != 4 {
			t.Fatalf("cross-line fixture = %+v", fixture)
		}
		snapshot := v33FixtureSnapshot(fixture)
		if snapshot.Rows[0][1].Text != "=公式" || snapshot.Rows[0][2].Text != "0.10000000000000001" || len(snapshot.Rows[2]) != 2 {
			t.Fatal("cross-line fixture lost source values")
		}
		t.Logf("cross-line run=%s order=%v columns=%v expected_sha256=%s", fixture.RunID, fixture.Order, fixture.Projection, fixture.ExpectedSHA256)
	})
}

func Example_csvHandoffSample() {
	fixture := v33LoadHandoffFixture(nil)
	fmt.Printf("run=%s records=%d sha256=%s\n", fixture.RunID, len(fixture.ExpectedRecords), fixture.ExpectedSHA256)
	// Output:
	// run=run-v33-export-handoff records=4 sha256=3b9d45f5dcc4b31a45f6b1f98079f83bb6cfccf5c19c2893930bdc3709dd126a
}

func v33LoadHandoffFixture(t *testing.T) v33HandoffFixture {
	data, err := os.ReadFile(filepath.Join("testdata", "v33", "cross_line_sample.json"))
	if err != nil {
		if t == nil {
			panic(err)
		}
		t.Fatal(err)
	}
	var fixture v33HandoffFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		if t == nil {
			panic(err)
		}
		t.Fatal(err)
	}
	return fixture
}

func v33FixtureSnapshot(fixture v33HandoffFixture) *core.ResultSnapshot {
	return &core.ResultSnapshot{RunID: fixture.RunID, Columns: fixture.Columns, Rows: fixture.Rows}
}

func v33HandoffNames(entries []os.DirEntry) []string {
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name()
	}
	return names
}
