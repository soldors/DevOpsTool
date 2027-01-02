package logdata

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func readCSVFile(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func assertNoTemp(t *testing.T, dir string) {
	t.Helper()
	for _, name := range dirNames(t, dir) {
		if strings.Contains(name, ".tmp-") {
			t.Fatalf("temporary export file left behind: %s", name)
		}
	}
}

type failAfterBackend struct {
	data      []byte
	failAfter int
	read      int
	err       error
}

func (b *failAfterBackend) Size() int64 { return int64(len(b.data)) }
func (b *failAfterBackend) ReadAt(p []byte, off int64) (int, error) {
	if b.read >= b.failAfter {
		return 0, b.err
	}
	if off >= int64(len(b.data)) {
		return 0, io.EOF
	}
	// Small chunks force a second ReadAt so the injected failure is reached.
	limit := p
	if len(limit) > 8 {
		limit = limit[:8]
	}
	n := copy(limit, b.data[off:])
	b.read++
	if off+int64(n) >= int64(len(b.data)) {
		return n, io.EOF
	}
	return n, nil
}

func TestP37ExportAtomic(t *testing.T) {
	// Raw content covers BOM, CRLF/LF, Chinese, invalid UTF-8, formula-like
	// fields, quotes, commas, a >64 KiB record, empty line and no final newline.
	longLine := "ERROR long " + strings.Repeat("y", 70000) + ",tail=保留 needle"
	content := "\xEF\xBB\xBF2026-01-01 00:00:00 INFO 启动 alpha\r\n" +
		"2026-01-01 00:00:01 WARN \"quoted,comma\" needle\r\n" +
		"2026-01-01 00:00:02 ERROR =SUM(A1:B2) needle\n" +
		"2026-01-01 00:00:03 ERROR +1+2 needle\r\n" +
		"2026-01-01 00:00:04 ERROR -2-3 needle\n" +
		"2026-01-01 00:00:05 ERROR @cmd needle\r\n" +
		"2026-01-01 00:00:06 ERROR   = spaced needle\n" +
		"\n" +
		"2026-01-01 00:00:07 INFO invalid \xff\xfe needle\r\n" +
		longLine + "\r\n" +
		"2026-01-01 00:00:08 ERROR final needle no newline"
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "synthetic.log")
	if err := os.WriteFile(srcPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	src, err := Open(srcPath, Options{PageSize: 4})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = src.Close() })

	t.Run("raw all is byte-faithful", func(t *testing.T) {
		out := filepath.Join(dir, "all-raw.log")
		var progress []ExportProgress
		stats, err := src.Export(context.Background(), ExportOptions{
			Format: FormatRaw, Path: out, Progress: func(p ExportProgress) { progress = append(progress, p) },
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, []byte(content)) {
			t.Fatalf("raw export mismatch: got %d bytes want %d", len(got), len(content))
		}
		if stats.Matches != 11 || stats.Bytes != int64(len(content)) || stats.ScannedLines != 11 {
			t.Fatalf("raw stats = %+v", stats)
		}
		if len(progress) < 2 || progress[0].Done || !progress[len(progress)-1].Done {
			t.Fatalf("progress = %+v", progress)
		}
		assertNoTemp(t, dir)
	})

	t.Run("filtered raw preserves original CRLF and order", func(t *testing.T) {
		out := filepath.Join(dir, "filtered-raw.log")
		stats, err := src.Export(context.Background(), ExportOptions{Format: FormatRaw, Query: Query{Text: "needle", Level: FilterError}, Path: out, Overwrite: true})
		if err != nil {
			t.Fatal(err)
		}
		want := "2026-01-01 00:00:02 ERROR =SUM(A1:B2) needle\n" +
			"2026-01-01 00:00:03 ERROR +1+2 needle\r\n" +
			"2026-01-01 00:00:04 ERROR -2-3 needle\n" +
			"2026-01-01 00:00:05 ERROR @cmd needle\r\n" +
			"2026-01-01 00:00:06 ERROR   = spaced needle\n" +
			longLine + "\r\n" +
			"2026-01-01 00:00:08 ERROR final needle no newline"
		got, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Fatalf("filtered raw mismatch:\n got %q\nwant %q", got, want)
		}
		if stats.Matches != 7 {
			t.Fatalf("stats = %+v", stats)
		}
	})

	t.Run("CSV quoting full long fields and formula defusing", func(t *testing.T) {
		out := filepath.Join(dir, "filtered.csv")
		stats, err := src.Export(context.Background(), ExportOptions{
			Format: FormatCSV, Query: Query{Text: "needle"}, Path: out, Overwrite: true,
			Progress: func(ExportProgress) {},
		})
		if err != nil {
			t.Fatal(err)
		}
		rows := readCSVFile(t, out)
		if len(rows) != 1+9 || !reflect.DeepEqual(rows[0], []string{"line", "level", "text"}) {
			t.Fatalf("csv rows=%d header=%v stats=%+v", len(rows), rows[0], stats)
		}
		got := map[string][]string{}
		for _, r := range rows[1:] {
			if len(r) != 3 {
				t.Fatalf("row fields = %v", r)
			}
			got[r[0]] = r
		}
		// First line contains BOM, so its line number is preserved and text is
		// stripped of the BOM for CSV (raw export keeps it).
		wantText := map[string]string{
			"2":  "2026-01-01 00:00:01 WARN \"quoted,comma\" needle",
			"3":  "2026-01-01 00:00:02 ERROR =SUM(A1:B2) needle",
			"4":  "2026-01-01 00:00:03 ERROR +1+2 needle",
			"5":  "2026-01-01 00:00:04 ERROR -2-3 needle",
			"6":  "2026-01-01 00:00:05 ERROR @cmd needle",
			"7":  "2026-01-01 00:00:06 ERROR   = spaced needle",
			"9":  "2026-01-01 00:00:07 INFO invalid \uFFFD needle",
			"10": "ERROR long " + strings.Repeat("y", 70000) + ",tail=保留 needle",
			"11": "2026-01-01 00:00:08 ERROR final needle no newline",
		}
		// Formula prefix is applied to any field starting with = + - @;
		// these full-line texts start with a date, so no prefix is needed.
		for line, want := range wantText {
			row, ok := got[line]
			if !ok {
				t.Fatalf("CSV missing line %s", line)
			}
			if row[2] != want {
				t.Fatalf("CSV line %s text mismatch (len %d vs %d)", line, len(row[2]), len(want))
			}
		}
		if len(got["10"][2]) != len("ERROR long ")+70000+len(",tail=保留 needle") {
			t.Fatalf("long CSV field was truncated: %d", len(got["10"][2]))
		}
		if got["2"][1] != "WARN" || got["3"][1] != "ERROR" || got["10"][1] != "ERROR" {
			t.Fatalf("CSV levels wrong: 2=%v 3=%v 10=%v", got["2"], got["3"], got["10"])
		}
		if rows[len(rows)-1][0] != "11" {
			t.Fatalf("CSV order wrong: last=%v", rows[len(rows)-1])
		}
	})

	t.Run("CSV whole-field formula injection is defused during export", func(t *testing.T) {
		formulaDir := t.TempDir()
		formulaSrc := filepath.Join(formulaDir, "formula.log")
		formulaData := "=1+1 needle\n+cmd needle\n-2 needle\n@SUM needle\n  =space needle\n2026 INFO normal needle\n"
		if err := os.WriteFile(formulaSrc, []byte(formulaData), 0o600); err != nil {
			t.Fatal(err)
		}
		fs, err := Open(formulaSrc, Options{PageSize: 3})
		if err != nil {
			t.Fatal(err)
		}
		defer fs.Close()
		out := filepath.Join(formulaDir, "formula.csv")
		if _, err := fs.Export(context.Background(), ExportOptions{Format: FormatCSV, Query: Query{Text: "needle"}, Path: out}); err != nil {
			t.Fatal(err)
		}
		rows := readCSVFile(t, out)
		want := []string{
			"'=1+1 needle",
			"'+cmd needle",
			"'-2 needle",
			"'@SUM needle",
			"'  =space needle",
			"2026 INFO normal needle",
		}
		if len(rows) != 1+len(want) {
			t.Fatalf("formula rows = %v", rows)
		}
		for i, w := range want {
			if rows[i+1][2] != w {
				t.Fatalf("formula row %d text = %q want %q", i+1, rows[i+1][2], w)
			}
		}
	})

	t.Run("CSV formula prefix in whole field", func(t *testing.T) {
		// Unit-level cases complement the full-line log tests above.
		cases := map[string]string{
			"=1+1":        "'=1+1",
			"+cmd":        "'+cmd",
			"-2":          "'-2",
			"@SUM":        "'@SUM",
			"   =x":       "'   =x",
			"\t=tab":      "'\t=tab",
			"normal":      "normal",
			"":            "",
			"a=b":         "a=b",
			"line\nbreak": "line\nbreak",
		}
		for in, want := range cases {
			if got := defuseCSVFormula(in); got != want {
				t.Errorf("defuse(%q) = %q want %q", in, got, want)
			}
		}
	})

	t.Run("same source and aliases rejected", func(t *testing.T) {
		before, _ := os.ReadFile(srcPath)
		if _, err := src.Export(context.Background(), ExportOptions{Format: FormatRaw, Path: srcPath, Overwrite: true}); !errors.Is(err, ErrSameSource) {
			t.Fatalf("same path err=%v", err)
		}
		if got, _ := os.ReadFile(srcPath); !bytes.Equal(got, before) {
			t.Fatal("source changed after rejected export")
		}
		// Windows path case/clean aliases.
		aliasCase := filepath.Join(dir, "SYNTHETIC.LOG")
		if _, err := src.Export(context.Background(), ExportOptions{Format: FormatCSV, Path: aliasCase, Overwrite: true}); !errors.Is(err, ErrSameSource) {
			t.Fatalf("case alias err=%v", err)
		}
		hard := filepath.Join(dir, "hard-link.log")
		if err := os.Link(srcPath, hard); err == nil {
			if _, err := src.Export(context.Background(), ExportOptions{Format: FormatRaw, Path: hard, Overwrite: true}); !errors.Is(err, ErrSameSource) {
				t.Fatalf("hard-link alias err=%v", err)
			}
			if got, _ := os.ReadFile(srcPath); !bytes.Equal(got, before) {
				t.Fatal("source changed after hard-link export")
			}
			_ = os.Remove(hard)
		}
		sym := filepath.Join(dir, "symlink.log")
		if err := os.Symlink(srcPath, sym); err == nil {
			if _, err := src.Export(context.Background(), ExportOptions{Format: FormatRaw, Path: sym, Overwrite: true}); !errors.Is(err, ErrSameSource) {
				t.Fatalf("symlink alias err=%v", err)
			}
			_ = os.Remove(sym)
		}
		assertNoTemp(t, dir)
	})

	t.Run("overwrite policy preserves existing target on refusal", func(t *testing.T) {
		other := filepath.Join(dir, "other.txt")
		if err := os.WriteFile(other, []byte("old data"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := src.Export(context.Background(), ExportOptions{Format: FormatRaw, Path: other}); !errors.Is(err, ErrTargetExists) {
			t.Fatalf("no-overwrite err=%v", err)
		}
		if got, _ := os.ReadFile(other); string(got) != "old data" {
			t.Fatalf("target changed on refusal: %q", got)
		}
		if _, err := src.Export(context.Background(), ExportOptions{Format: FormatRaw, Path: other, Overwrite: true}); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(other); !bytes.Equal(got, []byte(content)) {
			t.Fatal("explicit overwrite did not replace the other file")
		}
		assertNoTemp(t, dir)
	})

	t.Run("injected write failure preserves old target and removes temp", func(t *testing.T) {
		target := filepath.Join(dir, "write-fail.log")
		if err := os.WriteFile(target, []byte("old-target"), 0o600); err != nil {
			t.Fatal(err)
		}
		var temp string
		boom := errors.New("injected write failure")
		_, err := src.export(context.Background(), ExportOptions{Format: FormatRaw, Path: target, Overwrite: true}, &exportHooks{
			afterTempCreate: func(name string) { temp = name },
			afterWrite: func(matches int64) error {
				if matches == 2 {
					return boom
				}
				return nil
			},
		})
		if !errors.Is(err, boom) {
			t.Fatalf("write failure err=%v", err)
		}
		if temp == "" {
			t.Fatal("temp hook not called")
		}
		if _, err := os.Stat(temp); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temp still exists: %v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "old-target" {
			t.Fatalf("old target damaged: %q", got)
		}
		assertNoTemp(t, dir)
	})

	t.Run("injected replace failure preserves old target and removes temp", func(t *testing.T) {
		target := filepath.Join(dir, "rename-fail.log")
		if err := os.WriteFile(target, []byte("old-target"), 0o600); err != nil {
			t.Fatal(err)
		}
		var temp string
		boom := errors.New("injected replace failure")
		_, err := src.export(context.Background(), ExportOptions{Format: FormatCSV, Path: target, Overwrite: true}, &exportHooks{
			afterTempCreate: func(name string) { temp = name },
			beforeRename: func(tmp, target string) error {
				if _, statErr := os.Stat(tmp); statErr != nil {
					t.Errorf("temp missing before rename: %v", statErr)
				}
				return boom
			},
		})
		if !errors.Is(err, boom) {
			t.Fatalf("replace failure err=%v", err)
		}
		if _, err := os.Stat(temp); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temp still exists: %v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "old-target" {
			t.Fatalf("old target damaged: %q", got)
		}
		assertNoTemp(t, dir)
	})

	t.Run("read failure cleans temp and preserves target", func(t *testing.T) {
		data := []byte("INFO one\nINFO two\nINFO three\n")
		backend := &failAfterBackend{data: data, failAfter: 1, err: errors.New("injected read failure")}
		bad := NewSource(backend, Options{PageSize: 2})
		target := filepath.Join(dir, "read-fail.log")
		if err := os.WriteFile(target, []byte("old-read"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := bad.Export(context.Background(), ExportOptions{Format: FormatRaw, Path: target, Overwrite: true})
		if err == nil || !strings.Contains(err.Error(), "injected read failure") {
			t.Fatalf("read failure err=%v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "old-read" {
			t.Fatalf("old target damaged: %q", got)
		}
		assertNoTemp(t, dir)
		_ = bad.Close()
	})

	t.Run("cancellation preserves target cleans temp and reports canceled", func(t *testing.T) {
		target := filepath.Join(dir, "cancel.log")
		if err := os.WriteFile(target, []byte("old-cancel"), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		var temp string
		_, err := src.export(ctx, ExportOptions{Format: FormatRaw, Query: Query{Text: "needle"}, Path: target, Overwrite: true}, &exportHooks{
			afterTempCreate: func(name string) { temp = name },
			afterWrite: func(matches int64) error {
				if matches == 2 {
					cancel()
				}
				return nil
			},
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel err=%v", err)
		}
		if _, err := os.Stat(temp); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("temp still exists: %v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "old-cancel" {
			t.Fatalf("old target damaged: %q", got)
		}
		assertNoTemp(t, dir)
	})

	t.Run("source change during export fails atomically", func(t *testing.T) {
		changeDir := t.TempDir()
		path := filepath.Join(changeDir, "changing.log")
		if err := os.WriteFile(path, []byte(strings.Repeat("INFO line\n", 20)), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Open(path, Options{PageSize: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		target := filepath.Join(changeDir, "target.log")
		if err := os.WriteFile(target, []byte("old-change"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err = s.export(context.Background(), ExportOptions{Format: FormatRaw, Path: target, Overwrite: true}, &exportHooks{
			afterWrite: func(matches int64) error {
				if matches == 1 {
					return os.WriteFile(path, []byte("INFO truncated\n"), 0o600)
				}
				return nil
			},
		})
		if !errors.Is(err, ErrFileChanged) {
			t.Fatalf("source change err=%v", err)
		}
		if got, _ := os.ReadFile(target); string(got) != "old-change" {
			t.Fatalf("old target damaged: %q", got)
		}
		assertNoTemp(t, changeDir)
	})
}

func TestP37CommitBoundary(t *testing.T) {
	for _, tc := range []struct {
		name string
		want error
	}{
		{"cancel", context.Canceled}, {"late destination", ErrTargetExists}, {"late source", ErrFileChanged}, {"replaced target", ErrTargetExists}, {"same metadata", ErrTargetExists},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := openTestSource(t, []byte("INFO payload\n"), Options{})
			target := filepath.Join(dir, "out.log")
			write := func(path, text string) {
				t.Helper()
				if err := os.WriteFile(path, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			exists := tc.name != "late destination"
			if exists {
				write(target, "old")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			wantText := "old"
			_, err := s.export(ctx, ExportOptions{Path: target, Overwrite: exists}, &exportHooks{beforeRename: func(tmp, path string) error {
				switch tc.name {
				case "cancel":
					cancel()
				case "late source":
					write(s.Path(), "changed")
				case "same metadata":
					orig, err := os.Stat(target)
					if err != nil {
						return err
					}
					wantText = "new"
					replacement := filepath.Join(dir, "replacement.log")
					write(replacement, wantText)
					if err := os.Chtimes(replacement, orig.ModTime(), orig.ModTime()); err != nil {
						return err
					}
					return os.Rename(replacement, target)
				default:
					wantText = "another writer"
					write(target, wantText)
				}
				return nil
			}})
			got, readErr := os.ReadFile(target)
			if !errors.Is(err, tc.want) || readErr != nil || string(got) != wantText {
				t.Fatalf("error=%v destination=%q read=%v", err, got, readErr)
			}
			assertNoTemp(t, dir)
		})
	}
}

func TestP37LongRecordBoundaries(t *testing.T) {
	ctx := context.Background()
	// Place CR and LF in separate chunks and the case-folded search term
	// far beyond the preview. Formula protection must scan past a full chunk.
	head, tail := strings.Repeat(" ", ScanChunkBytes+1)+"=ERROR,\"中文\"", "ärger"
	line := head + strings.Repeat("x", (34*ScanChunkBytes)-1-len(head)-len(tail)) + tail
	data := []byte(line + "\r\nINFO end")
	s := openTestSource(t, data, Options{PageSize: 2})
	if err := s.BuildIndex(ctx, nil); err != nil {
		t.Fatal(err)
	}
	var seen int
	if err := s.walkRecords(ctx, 1, func(r scanRecord) error {
		seen++
		if seen == 1 && (len(r.Content) > ScanChunkBytes+4 || r.size != int64(len(line)) || r.TermLen != 2) {
			t.Fatalf("prefix=%d length=%d terminator=%d", len(r.Content), r.size, r.TermLen)
		}
		return nil
	}); err != nil || seen != 2 {
		t.Fatalf("walk rows=%d err=%v", seen, err)
	}
	p, err := s.Page(1)
	if err != nil || len(p.Lines) != 2 || !p.Lines[0].Truncated || !p.Lines[0].ValidUTF8 || p.Lines[0].ContentLen != int64(len(line)) || p.Lines[1].Offset != int64(len(line)+2) {
		t.Fatalf("page reconstruction: %v", err)
	}
	fi, err := s.ScanFilter(ctx, Query{Text: "ÄRGER"}, 2, nil)
	if err != nil || fi.Matches != 1 {
		t.Fatalf("tail match: %+v %v", fi, err)
	}
	dir := t.TempDir()
	raw, csvPath := filepath.Join(dir, "out.log"), filepath.Join(dir, "out.csv")
	for _, opts := range []ExportOptions{{Path: raw, Format: FormatRaw}, {Path: csvPath, Format: FormatCSV}} {
		if _, err := s.Export(ctx, opts); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := os.ReadFile(raw); err != nil || !bytes.Equal(b, data) {
		t.Fatalf("raw round trip: %d bytes err=%v", len(b), err)
	}
	rows := readCSVFile(t, csvPath)
	if len(rows) != 3 || len(rows[1]) != 3 || rows[1][2] != "'"+line || rows[2][2] != "INFO end" {
		t.Fatal("CSV truncated or formula prefix missing")
	}
	assertNoTemp(t, dir)
}
