package logdata

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

type bytesBackend struct{ data []byte }

func (b *bytesBackend) Size() int64 { return int64(len(b.data)) }
func (b *bytesBackend) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= int64(len(b.data)) {
		return 0, io.EOF
	}
	n := copy(p, b.data[off:])
	if off+int64(n) < int64(len(b.data)) {
		return n, nil
	}
	return n, io.EOF
}

func writeSynthetic(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic.log")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func openTestSource(t *testing.T, data []byte, opts Options) *Source {
	t.Helper()
	src, err := Open(writeSynthetic(t, data), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = src.Close() })
	return src
}

func collectPages(t *testing.T, src *Source) []Line {
	t.Helper()
	var out []Line
	for page := 1; ; page++ {
		p, err := src.Page(page)
		if err != nil {
			t.Fatalf("page %d: %v", page, err)
		}
		out = append(out, p.Lines...)
		if !p.More {
			return out
		}
		if page > 10000 {
			t.Fatal("page loop did not terminate")
		}
	}
}

func TestP37PageBoundaries(t *testing.T) {
	t.Run("empty file", func(t *testing.T) {
		src := openTestSource(t, nil, Options{PageSize: 3})
		if err := src.BuildIndex(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if st := src.IndexStats(); st.Done != true || st.Lines != 0 {
			t.Fatalf("index stats = %+v", st)
		}
		p, err := src.Page(1)
		if err != nil || len(p.Lines) != 0 || p.More {
			t.Fatalf("empty page: %+v err=%v", p, err)
		}
		fi, err := src.ScanFilter(context.Background(), Query{}, 2, nil)
		if err != nil || fi.Matches != 0 || fi.Done != true || fi.PageCount() != 0 {
			t.Fatalf("empty filter: %+v err=%v", fi, err)
		}
		if _, err := src.Page(0); !errors.Is(err, ErrInvalidPage) {
			t.Fatalf("page 0 err=%v", err)
		}
	})

	t.Run("BOM empty lines and mixed terminators", func(t *testing.T) {
		data := []byte("\xEF\xBB\xBF第一行\r\n\n第三行\n尾行无换行")
		src := openTestSource(t, data, Options{PageSize: 2})
		var walked []WalkLine
		if err := src.Walk(context.Background(), 1, func(wl WalkLine) error {
			cp := append([]byte(nil), wl.Content...)
			walked = append(walked, WalkLine{Number: wl.Number, Offset: wl.Offset, Content: cp, TermLen: wl.TermLen})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if len(walked) != 4 {
			t.Fatalf("walked %d lines, want 4", len(walked))
		}
		wantTerms := []int{2, 1, 1, 0}
		for i, w := range walked {
			if w.Number != int64(i+1) || w.TermLen != wantTerms[i] {
				t.Fatalf("line %d = %+v, want term %d", i+1, w, wantTerms[i])
			}
		}
		if !bytes.HasPrefix(walked[0].Content, []byte{0xEF, 0xBB, 0xBF}) {
			t.Fatal("Walk must preserve raw BOM for byte-faithful export")
		}
		if err := src.BuildIndex(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		p1, err := src.Page(1)
		if err != nil {
			t.Fatal(err)
		}
		if len(p1.Lines) != 2 || !p1.More || p1.Lines[0].Text != "第一行" ||
			p1.Lines[0].Level != LevelUnknown || !p1.Lines[0].ValidUTF8 ||
			p1.Lines[1].Text != "" || p1.Lines[1].Number != 2 {
			t.Fatalf("page1 = %+v", p1.Lines)
		}
		p2, err := src.Page(2)
		if err != nil {
			t.Fatal(err)
		}
		if len(p2.Lines) != 2 || p2.More || p2.Lines[0].Text != "第三行" ||
			p2.Lines[1].Text != "尾行无换行" || p2.Lines[1].TermLen != 0 {
			t.Fatalf("page2 = %+v more=%v", p2.Lines, p2.More)
		}
		p3, err := src.Page(3)
		if err != nil || len(p3.Lines) != 0 || p3.More {
			t.Fatalf("beyond end page = %+v err=%v", p3, err)
		}
		// A trailing newline terminates the last record; it does not create an
		// extra empty record.
		one := openTestSource(t, []byte("only\n"), Options{PageSize: 5})
		if lines := collectPages(t, one); len(lines) != 1 || lines[0].Text != "only" || lines[0].TermLen != 1 {
			t.Fatalf("trailing newline lines = %+v", lines)
		}
	})

	t.Run("scanner chunk boundaries and UTF-8 preview trimming", func(t *testing.T) {
		// CR at byte 65535 and LF at 65536 cross the 64 KiB read boundary.
		line1 := strings.Repeat("b", ScanChunkBytes-1)
		data := []byte(line1 + "\r\n下一行\n")
		src := openTestSource(t, data, Options{PageSize: 5})
		p, err := src.Page(1)
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Lines) != 2 || p.Lines[0].ContentLen != int64(len(line1)) ||
			p.Lines[0].TermLen != 2 || p.Lines[0].Text != line1 ||
			p.Lines[1].Text != "下一行" || p.Lines[1].TermLen != 1 || p.More {
			t.Fatalf("cross-chunk CRLF page: %+v", p.Lines)
		}
		// A multi-byte rune split by the preview limit is trimmed, never
		// replaced by a spurious partial-rune replacement character.
		line2 := strings.Repeat("x", 4094) + "中文内容" + strings.Repeat("y", 100)
		src2 := openTestSource(t, []byte(line2+"\n"), Options{PreviewLimit: 4096, PageSize: 5})
		p2, err := src2.Page(1)
		if err != nil {
			t.Fatal(err)
		}
		if len(p2.Lines) != 1 || !p2.Lines[0].Truncated || len(p2.Lines[0].Text) != 4094 ||
			!utf8.ValidString(p2.Lines[0].Text) || !p2.Lines[0].ValidUTF8 {
			t.Fatalf("rune-boundary preview len=%d truncated=%v valid=%v", len(p2.Lines[0].Text), p2.Lines[0].Truncated, p2.Lines[0].ValidUTF8)
		}
		// A long line with a multi-byte rune straddling the default 64 KiB
		// preview limit is still scanned as one complete record.
		long := strings.Repeat("a", DefaultPreviewLimit-2) + "中文边界" + strings.Repeat("z", 100)
		src3 := openTestSource(t, []byte(long+"\n"), Options{PageSize: 5})
		p3, err := src3.Page(1)
		if err != nil || len(p3.Lines) != 1 {
			t.Fatalf("long page err=%v p=%+v", err, p3)
		}
		if !p3.Lines[0].Truncated || len(p3.Lines[0].Text) != DefaultPreviewLimit-2 || !utf8.ValidString(p3.Lines[0].Text) {
			t.Fatalf("default preview len=%d truncated=%v", len(p3.Lines[0].Text), p3.Lines[0].Truncated)
		}
		matches, err := src3.CollectMatchPage(context.Background(), Query{Text: "中文边界"}, 1, 5)
		if err != nil || len(matches) != 1 || matches[0].Number != 1 || !matches[0].Truncated {
			t.Fatalf("match beyond preview = %+v err=%v", matches, err)
		}
	})

	t.Run("invalid UTF-8 long line and sparse index", func(t *testing.T) {
		long := "ERROR " + strings.Repeat("x", 70000) + "NEEDLE_AFTER_PREVIEW\r\n"
		data := "INFO 正常启动\n" + "WARN 无效字节 \xff\xfe 结束\n" + long + "FATAL 无尾换行"
		src := openTestSource(t, []byte(data), Options{PageSize: 2, IndexStride: 1, CacheLimit: 2048})
		if err := src.BuildIndex(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if st := src.IndexStats(); !st.Done || st.Lines != 4 || st.Points < 4 {
			t.Fatalf("index stats = %+v", st)
		}
		lines := collectPages(t, src)
		if len(lines) != 4 {
			t.Fatalf("pages gave %d lines", len(lines))
		}
		if lines[1].Text != "WARN 无效字节 \uFFFD 结束" || lines[1].ValidUTF8 || lines[1].Level != LevelWarn {
			t.Fatalf("invalid utf8 line = %+v", lines[1])
		}
		if !lines[2].Truncated || len(lines[2].Text) > DefaultPreviewLimit || lines[2].Level != LevelError {
			t.Fatalf("long line preview = len %d truncated %v level %v", len(lines[2].Text), lines[2].Truncated, lines[2].Level)
		}
		if strings.Contains(lines[2].Text, "NEEDLE_AFTER_PREVIEW") {
			t.Fatal("preview unexpectedly contains text after 64 KiB")
		}
		if lines[3].TermLen != 0 || lines[3].Level != LevelFatal || lines[3].Text != "FATAL 无尾换行" {
			t.Fatalf("last line = %+v", lines[3])
		}
		matches, err := src.CollectMatchPage(context.Background(), Query{Text: "NEEDLE_AFTER_PREVIEW"}, 1, 2)
		if err != nil || len(matches) != 1 || matches[0].Number != 3 || !matches[0].Truncated {
			t.Fatalf("match beyond preview = %+v err=%v", matches, err)
		}
		// Start from a mid-file sparse checkpoint and verify global line numbers.
		var got []int64
		if err := src.Walk(context.Background(), 3, func(wl WalkLine) error {
			got = append(got, wl.Number)
			if wl.Number == 3 && !bytes.Contains(wl.Content, []byte("NEEDLE_AFTER_PREVIEW")) {
				return errors.New("full line was truncated for Walk")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if fmt.Sprint(got) != "[3 4]" {
			t.Fatalf("walk from 3 = %v", got)
		}
	})

	t.Run("page cache bounded and LRU eviction", func(t *testing.T) {
		var b strings.Builder
		for i := 0; i < 37; i++ {
			fmt.Fprintf(&b, "INFO line-%02d payload\n", i)
		}
		src := openTestSource(t, []byte(b.String()), Options{PageSize: 5, IndexStride: 4, PreviewLimit: 64, CacheLimit: 900})
		if err := src.BuildIndex(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
		if st := src.IndexStats(); st.Points != 10 || st.Lines != 37 {
			t.Fatalf("index points=%d lines=%d, want 10/37", st.Points, st.Lines)
		}
		all := collectPages(t, src)
		if len(all) != 37 {
			t.Fatalf("collected %d lines", len(all))
		}
		for i, l := range all {
			if l.Number != int64(i+1) || l.Text != fmt.Sprintf("INFO line-%02d payload", i) || l.Level != LevelInfo {
				t.Fatalf("line[%d] = %+v", i, l)
			}
		}
		cs := src.CacheStats()
		if cs.Bytes > 900 || cs.Peak > 900 || cs.Peak == 0 || cs.Evictions == 0 || cs.Entries == 0 {
			t.Fatalf("cache stats = %+v", cs)
		}
		before := cs
		_, _ = src.Page(1)
		_, _ = src.Page(1)
		after := src.CacheStats()
		if after.Hits < before.Hits+1 {
			t.Fatalf("expected cache hits: before=%+v after=%+v", before, after)
		}
		// Walking from a line covered by a sparse checkpoint is identical to a
		// full walk.
		var walked []string
		if err := src.Walk(context.Background(), 18, func(wl WalkLine) error {
			walked = append(walked, fmt.Sprintf("%d:%s", wl.Number, string(wl.Content)))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if len(walked) != 20 || walked[0] != "18:INFO line-17 payload" || walked[19] != "37:INFO line-36 payload" {
			t.Fatalf("walk from checkpoint = %v", walked)
		}
	})

	t.Run("386 literals and virtual offset above 2 GiB", func(t *testing.T) {
		const highOffset int64 = 3<<30 + 12345
		const highLine int64 = 3_000_000_000
		content := []byte("high offset line\n")
		b := &windowBackend{size: highOffset + int64(len(content)), off: highOffset, data: content}
		// 386 cannot address page index 3e9 through int, so use Walk for the
		// line-number case and Page for a page index that still fits 32-bit int.
		src := NewSource(b, Options{PageSize: 1})
		src.index = indexState{points: []checkpoint{{Line: 1, Offset: 0}, {Line: highLine, Offset: highOffset}}, done: true, lines: highLine}
		var gotLine int64
		var gotOffset int64
		var gotText string
		if err := src.Walk(context.Background(), highLine, func(wl WalkLine) error {
			gotLine, gotOffset, gotText = wl.Number, wl.Offset, string(wl.Content)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if gotLine != highLine || gotOffset != highOffset || gotText != "high offset line" {
			t.Fatalf("high Walk = line %d offset %d text %q", gotLine, gotOffset, gotText)
		}
		const pageLine int64 = 1_500_000_000
		src.index = indexState{points: []checkpoint{{Line: 1, Offset: 0}, {Line: pageLine, Offset: highOffset}}, done: true, lines: pageLine}
		p, err := src.Page(int(pageLine))
		if err != nil {
			t.Fatal(err)
		}
		if len(p.Lines) != 1 || p.Lines[0].Number != pageLine || p.Lines[0].Offset != highOffset || p.Lines[0].Text != "high offset line" {
			t.Fatalf("high Page = %+v", p.Lines)
		}
		if p.More {
			t.Fatal("high page should end at file size")
		}
	})
}

type windowBackend struct {
	size int64
	off  int64
	data []byte
}

func (b *windowBackend) Size() int64 { return b.size }
func (b *windowBackend) ReadAt(p []byte, off int64) (int, error) {
	if off < b.off {
		return 0, io.ErrUnexpectedEOF
	}
	rel := off - b.off
	if rel >= int64(len(b.data)) {
		return 0, io.EOF
	}
	n := copy(p, b.data[rel:])
	if rel+int64(n) >= int64(len(b.data)) {
		return n, io.EOF
	}
	return n, nil
}

func TestP37SearchAndFilter(t *testing.T) {
	longLine := "2026-01-01T00:00:09Z ERROR 超长 " + strings.Repeat("x", 70000) + " needle_tail"
	lines := []string{
		"2026-01-01T00:00:00Z INFO 启动服务 alpha",
		"2026-01-01T00:00:01Z DEBUG cache预热 Alpha",
		"2026-01-01T00:00:02Z WARN 磁盘使用率 warning",
		"2026-01-01T00:00:03Z ERROR 请求失败 Needle",
		"2026-01-01T00:00:04Z FATAL 数据库不可用",
		"2026-01-01T00:00:05Z 没有等级标记的信息",
		"continuation stack frame with needle lower",
		"continuation line with 中文关键词",
		"[INFO] bracket form needle",
		longLine,
	}
	data := "\xEF\xBB\xBF" + strings.Join(lines, "\r\n") + "\n"
	src := openTestSource(t, []byte(data), Options{PageSize: 3, IndexStride: 4})

	if lv := ParseLevel([]byte("2026-01-01 [WARNING] x")); lv != LevelWarn {
		t.Fatalf("WARNING parse = %v", lv)
	}
	if ParseLevel([]byte("INFORMATION")) != LevelUnknown || ParseLevel([]byte("ERROR_CODE")) != LevelUnknown {
		t.Fatal("level tokens must be standalone")
	}
	if ParseLevel([]byte("\xEF\xBB\xBFerror: boom")) != LevelError {
		t.Fatal("BOM-prefixed level not parsed")
	}
	if !NewMatcher(Query{Text: "ÄRGER"}).Match([]byte("prefix ärger suffix"), LevelUnknown) {
		t.Fatal("Unicode case-insensitive match failed")
	}

	type scanCase struct {
		name    string
		q       Query
		want    int64
		numbers []int64
	}
	cases := []scanCase{
		{"all", Query{}, 10, []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}},
		{"needle insensitive", Query{Text: "needle"}, 4, []int64{4, 7, 9, 10}},
		{"needle sensitive lower", Query{Text: "needle", MatchCase: true}, 3, []int64{7, 9, 10}},
		{"Needle sensitive", Query{Text: "Needle", MatchCase: true}, 1, []int64{4}},
		{"INFO level", Query{Level: FilterInfo}, 2, []int64{1, 9}},
		{"DEBUG level", Query{Level: FilterDebug}, 1, []int64{2}},
		{"WARN level", Query{Level: FilterWarn}, 1, []int64{3}},
		{"ERROR level", Query{Level: FilterError}, 2, []int64{4, 10}},
		{"FATAL level", Query{Level: FilterFatal}, 1, []int64{5}},
		{"UNKNOWN level", Query{Level: FilterUnknown}, 3, []int64{6, 7, 8}},
		{"combined", Query{Text: "needle", Level: FilterError}, 2, []int64{4, 10}},
		{"combined info", Query{Text: "needle", Level: FilterInfo}, 1, []int64{9}},
		{"chinese", Query{Text: "中文关键词"}, 1, []int64{8}},
		{"after preview", Query{Text: "needle_tail"}, 1, []int64{10}},
		{"no match", Query{Text: "完全不存在的关键字"}, 0, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var progress []FilterProgress
			fi, err := src.ScanFilter(context.Background(), tc.q, 2, func(p FilterProgress) { progress = append(progress, p) })
			if err != nil {
				t.Fatal(err)
			}
			if !fi.Done || fi.Matches != tc.want || int(fi.ScannedLines) != len(lines) || fi.PageSize != 2 {
				t.Fatalf("filter = %+v, want matches %d", fi, tc.want)
			}
			if len(progress) < 2 || progress[0].Done || !progress[len(progress)-1].Done {
				t.Fatalf("progress must start incomplete and end done: %+v", progress)
			}
			if tc.want == 0 {
				if fi.PageCount() != 0 {
					t.Fatalf("no-match pages = %v", fi.Pages)
				}
				got, err := src.CollectMatchPage(context.Background(), tc.q, 1, 2)
				if err != nil || len(got) != 0 {
					t.Fatalf("no-match collect = %+v err=%v", got, err)
				}
				return
			}
			if fi.PageCount() != int((tc.want+1)/2) {
				t.Fatalf("pages = %v count %d want %d", fi.Pages, fi.PageCount(), (tc.want+1)/2)
			}
			var got []int64
			for page := 1; page <= fi.PageCount(); page++ {
				start, ok := fi.PageStart(page)
				if !ok {
					t.Fatalf("missing page start %d", page)
				}
				pageLines, err := src.CollectMatchPage(context.Background(), tc.q, start, 2)
				if err != nil {
					t.Fatalf("collect page %d: %v", page, err)
				}
				for _, l := range pageLines {
					got = append(got, l.Number)
					if l.Number == 10 {
						if !l.Truncated || len(l.Text) > DefaultPreviewLimit || strings.Contains(l.Text, "needle_tail") {
							t.Fatalf("long-page preview truncated=%v len=%d", l.Truncated, len(l.Text))
						}
					}
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(tc.numbers) {
				t.Fatalf("matched lines = %v want %v", got, tc.numbers)
			}
		})
	}

	// Full unfiltered paging through the same file keeps source order and page
	// starts; every preview stays bounded and long-line truncation is explicit.
	fi, err := src.ScanFilter(context.Background(), Query{}, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if fi.PageCount() != 4 || fi.Matches != 10 {
		t.Fatalf("unfiltered filter = %+v", fi)
	}
	var seen []int64
	for page := 1; page <= fi.PageCount(); page++ {
		start, _ := fi.PageStart(page)
		pl, err := src.CollectMatchPage(context.Background(), Query{}, start, 3)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range pl {
			seen = append(seen, l.Number)
			if l.Truncated && len(l.Text) > DefaultPreviewLimit {
				t.Fatalf("preview exceeded limit: %d", len(l.Text))
			}
		}
	}
	if fmt.Sprint(seen) != "[1 2 3 4 5 6 7 8 9 10]" {
		t.Fatalf("unfiltered page order = %v", seen)
	}
}

type resizeBackend struct {
	bytesBackend
	onRead func()
}

func (b *resizeBackend) ReadAt(buf []byte, off int64) (int, error) {
	if b.onRead != nil {
		f := b.onRead
		b.onRead = nil
		f()
	}
	return b.bytesBackend.ReadAt(buf, off)
}
func TestP37InFlightPageSize(t *testing.T) {
	b := &resizeBackend{bytesBackend: bytesBackend{data: []byte("a\nb\nc\n")}}
	s := NewSource(b, Options{PageSize: 1})
	defer s.Close()
	b.onRead = func() {
		if err := s.SetPageSize(2); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Page(1); err != nil {
		t.Fatal(err)
	}
	p, err := s.Page(1)
	if err != nil || len(p.Lines) != 2 {
		t.Fatalf("page from previous grid: %+v err=%v", p, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.PageContext(ctx, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled cache hit: %v", err)
	}
}
