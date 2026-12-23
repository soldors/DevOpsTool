package schemacmp

import (
	"fmt"
	"reflect"
	"testing"
)

func buildRenameMaps2000() (left, right map[int]string) {
	const n = 2000
	left = make(map[int]string, n)
	right = make(map[int]string, n)
	// 800 unique rename pairs.
	for i := 0; i < 800; i++ {
		sig := fmt.Sprintf("uniq-%04d", i)
		left[i] = sig
		right[1000+i] = sig
	}
	// Ambiguous duplicate signatures on both sides cannot be paired.
	left[800], left[801] = "dup", "dup"
	right[800], right[801] = "dup", "dup"
	// Empty signatures: leftOnly retains them, rightOnly excludes them.
	left[802] = ""
	right[802] = ""
	// Unique left vs duplicate right: no pair.
	left[803] = "rightdup"
	right[803], right[804] = "rightdup", "rightdup"
	// Duplicate left vs unique right: no pair.
	left[804], left[805] = "leftdup", "leftdup"
	right[805] = "leftdup"
	for i := 0; i < n; i++ {
		if _, ok := left[i]; !ok {
			left[i] = fmt.Sprintf("rem-%04d", i)
		}
		if _, ok := right[i]; !ok {
			right[i] = fmt.Sprintf("add-%04d", i)
		}
	}
	return left, right
}

func TestMatchRenamesLargeScaleAndOrder(t *testing.T) {
	left, right := buildRenameMaps2000()
	renames, leftOnly, rightOnly := matchRenames(left, right)

	if len(renames) != 800 {
		t.Fatalf("renames=%d want 800", len(renames))
	}
	for k := 0; k < 800; k++ {
		if renames[k] != [2]int{k, 1000 + k} {
			t.Fatalf("rename[%d]=%v want [%d %d]", k, renames[k], k, 1000+k)
		}
	}
	wantLeftOnly := make([]int, 0, 1200)
	for i := 800; i < 2000; i++ {
		wantLeftOnly = append(wantLeftOnly, i)
	}
	if !reflect.DeepEqual(leftOnly, wantLeftOnly) {
		t.Fatalf("leftOnly mismatch: len=%d first/last=%v/%v", len(leftOnly), leftOnly[:min(4, len(leftOnly))], leftOnly[len(leftOnly)-min(4, len(leftOnly)):])
	}
	var wantRightOnly []int
	for j := 0; j < 2000; j++ {
		if j >= 1000 && j < 1800 {
			continue // paired by unique signature
		}
		if right[j] == "" {
			continue // empty right signature excluded from rightOnly
		}
		wantRightOnly = append(wantRightOnly, j)
	}
	if !reflect.DeepEqual(rightOnly, wantRightOnly) {
		t.Fatalf("rightOnly mismatch: len=%d want=%d", len(rightOnly), len(wantRightOnly))
	}

	// Empty and degenerate inputs keep identical boundary semantics.
	renames, leftOnly, rightOnly = matchRenames(nil, nil)
	if len(renames) != 0 || len(leftOnly) != 0 || len(rightOnly) != 0 {
		t.Fatalf("nil maps produced %v %v %v", renames, leftOnly, rightOnly)
	}
	renames, leftOnly, rightOnly = matchRenames(map[int]string{1: ""}, map[int]string{2: ""})
	if len(renames) != 0 || !reflect.DeepEqual(leftOnly, []int{1}) || len(rightOnly) != 0 {
		t.Fatalf("empty signature semantics changed: %v %v %v", renames, leftOnly, rightOnly)
	}
}

var matchRenamesBenchmarkSink int

func BenchmarkMatchRenames2000(b *testing.B) {
	left, right := buildRenameMaps2000()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		renames, leftOnly, rightOnly := matchRenames(left, right)
		matchRenamesBenchmarkSink = len(renames) + len(leftOnly) + len(rightOnly)
	}
}
