package tracer

import (
	"os"
	"strings"
	"testing"
)

func TestLoadSnapshotRejectsOversizeBeforeRead(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "oversize-*.json")
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	if err := f.Truncate(MaxSnapshotBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := LoadSnapshot(path); err == nil || !strings.Contains(err.Error(), "过大") {
		t.Fatalf("oversized snapshot not rejected: %v", err)
	}
}
