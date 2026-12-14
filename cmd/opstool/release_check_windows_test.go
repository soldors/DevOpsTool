package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseWorkspaceStartup(t *testing.T) {
	dir := t.TempDir()
	for _, busy := range []bool{false, true} {
		if busy {
			lease, err := claimWorkspaceGroup(dir, false)
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Close()
		}
		if err := checkWorkspaceStartup(dir); err != nil {
			t.Fatal(err)
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != map[bool]int{false: 0, true: 1}[busy] {
			t.Fatalf("unexpected workspace changes: %v %v", files, err)
		}
		if busy {
			if f, err := claimWorkspaceGroup(dir, false); err == nil {
				f.Close()
				t.Fatal("lost the active workspace lock")
			}
		}
	}
	blocked := t.TempDir()
	if err := os.Mkdir(filepath.Join(blocked, ".opstool-instances"), 0700); err != nil {
		t.Fatal(err)
	}
	if checkWorkspaceStartup(blocked) == nil {
		t.Fatal("inaccessible instance file passed")
	}
}
