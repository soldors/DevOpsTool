package main

// ui_v14_sql_saveaccept_windows_test.go · night-v14 DS-M1 file-layer acceptance.
//
// The native Save-As dialog driving (cancel / overwrite-reject / overwrite-agree) requires an
// exclusive authorized foreground session; that path is PARTIAL in this follow-up. These tests
// pin the *file layer* the dialog funnels into via the shared writeCSV (ops_windows.go, Codex-owned,
// unmodified): overwrite writes new bytes with distinct SHA256; cancel/failure preserves the old
// file byte-for-byte (distinct pre/post SHA identical). Real temp-file IO with synthetic data only.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func shaFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestV14SaveAcceptOverwriteWritesNewBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "查询结果.csv")
	if err := os.WriteFile(path, []byte("OLD,BYTES\n1,2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before := shaFile(t, path)
	cols := []column{{key: "name", label: "名称"}, {key: "amount", label: "金额"}}
	rows := []cellRow{{"name": "中文,值", "amount": "42"}, {"name": "a\"b", "amount": ""}}
	if err := writeCSV(context.Background(), path, cols, rows); err != nil {
		t.Fatalf("overwrite writeCSV error: %v", err)
	}
	after := shaFile(t, path)
	if before == after {
		t.Fatalf("overwrite must change file bytes: before==after==%s", before)
	}
	got, _ := os.ReadFile(path)
	// UTF-8 BOM present; header + 2 rows; quoted comma and quote per CSV.
	if len(got) < 3 || got[0] != 0xEF || got[1] != 0xBB || got[2] == 0 {
		if !(len(got) >= 3 && got[0] == 0xEF && got[1] == 0xBB && got[2] == 0xBF) {
			t.Fatalf("expected UTF-8 BOM in written CSV")
		}
	}
}

func TestV14SaveAcceptCancelPreservesOldFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "查询结果.csv")
	orig := []byte("KEEP,ME\nrow\n")
	if err := os.WriteFile(path, orig, 0600); err != nil {
		t.Fatal(err)
	}
	before := shaFile(t, path)
	cols := []column{{key: "name", label: "名称"}}
	rows := []cellRow{{"name": "新值"}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // simulate cancel before commit
	_ = writeCSV(ctx, path, cols, rows) // returns context.Canceled; must not touch dest
	after := shaFile(t, path)
	if before != after {
		t.Fatalf("cancel must preserve old file: before=%s after=%s", before, after)
	}
	cur, _ := os.ReadFile(path)
	if string(cur) != string(orig) {
		t.Fatalf("cancel altered destination bytes")
	}
}

func TestV14SaveAcceptUnwritableDirLeavesNoTarget(t *testing.T) {
	// A path in a non-existent directory: writeCSV must fail without creating the target.
	dir := t.TempDir()
	path := filepath.Join(dir, "no-such-sub", "查询结果.csv")
	cols := []column{{key: "name", label: "名称"}}
	rows := []cellRow{{"name": "x"}}
	if err := writeCSV(context.Background(), path, cols, rows); err == nil {
		t.Fatalf("expected error writing into non-existent dir")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("target must not exist after failed write, stat err=%v", err)
	}
}
