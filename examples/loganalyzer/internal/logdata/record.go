package logdata

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"unicode"
	"unicode/utf8"
)

func (r scanRecord) long() bool { return int64(len(r.Content)) < r.size }

// Only oversize records need another pass. ReaderAt keeps the offset local
// even when indexing, searching and exporting the same file concurrently.
type recordReader struct {
	ctx     context.Context
	src     *Source
	section *io.SectionReader
}

func (s *Source) recordReader(ctx context.Context, r scanRecord) *recordReader {
	return &recordReader{ctx, s, io.NewSectionReader(s.b, r.Offset, r.size)}
}

func (r *recordReader) Read(dst []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := r.section.Read(dst)
	r.src.bytesRead.Add(int64(n))
	if err == io.EOF {
		if off, _ := r.section.Seek(0, io.SeekCurrent); off < r.section.Size() {
			err = io.ErrUnexpectedEOF
		}
	}
	if n == 0 && err == nil {
		return 0, io.ErrNoProgress
	}
	return n, err
}

func (s *Source) recordText(ctx context.Context, r scanRecord) *bufio.Reader {
	in := bufio.NewReaderSize(s.recordReader(ctx, r), ScanChunkBytes)
	if skip := len(r.Content) - len(lineText(r.Content)); skip > 0 {
		_, _ = in.Discard(skip)
	}
	return in
}

func (s *Source) preview(ctx context.Context, r scanRecord) (Line, error) {
	l := makeLine(r.Number, r.Offset, r.Content, r.TermLen, s.previewLimit)
	if !r.long() {
		return l, nil
	}
	l.ContentLen = r.size
	l.Truncated = true
	// The bounded prefix can end in the middle of a multibyte sequence.
	// Check the actual record rather than classifying that split as invalid.
	in := s.recordText(ctx, r)
	for {
		ch, n, err := in.ReadRune()
		if err == io.EOF {
			l.ValidUTF8 = true
			return l, nil
		}
		if err != nil {
			return Line{}, err
		}
		if ch == utf8.RuneError && n == 1 {
			l.ValidUTF8 = false
			return l, nil
		}
	}
}

// Match across block boundaries without retaining the line or repeatedly
// scanning a long common prefix. The failure table is bounded by query size.
func (s *Source) matchRecord(ctx context.Context, m Matcher, r scanRecord) (bool, error) {
	lv := ParseLevel(r.Content)
	if !r.long() {
		return m.Match(r.Content, lv), nil
	}
	if !m.q.Level.Allows(lv) {
		return false, nil
	}
	if len(m.needle) == 0 {
		return true, nil
	}
	unicodeFold := !m.q.MatchCase && !m.asciiNeedle
	var pattern []rune
	if unicodeFold {
		pattern = []rune(m.foldedUnicode)
	} else {
		pattern = make([]rune, len(m.needle))
		for i, b := range m.needle {
			pattern[i] = rune(b)
		}
	}
	fail := make([]int, len(pattern))
	for i, j := 1, 0; i < len(pattern); i++ {
		for j > 0 && pattern[i] != pattern[j] {
			j = fail[j-1]
		}
		if pattern[i] == pattern[j] {
			j++
		}
		fail[i] = j
	}
	in := s.recordText(ctx, r)
	j := 0
	for {
		var ch rune
		var err error
		if unicodeFold {
			ch, _, err = in.ReadRune()
			ch = unicode.ToLower(ch)
		} else {
			var b byte
			b, err = in.ReadByte()
			if !m.q.MatchCase && b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			ch = rune(b)
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		for j > 0 && ch != pattern[j] {
			j = fail[j-1]
		}
		if ch == pattern[j] {
			j++
		}
		if j == len(pattern) {
			return true, nil
		}
	}
}

// Long text is always quoted. Keep the same formula protection and invalid
// UTF-8 replacement semantics as the short-record CSV writer.
func (s *Source) writeLongCSV(ctx context.Context, out io.Writer, r scanRecord, lv Level) error {
	in := s.recordText(ctx, r)
	protect := false
	for first := true; ; first = false {
		b, err := in.ReadByte()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if b == ' ' {
			continue
		}
		if !first && (b == '\t' || b == '\r' || b == '\n') {
			continue
		}
		protect = defuseCSVFormula(string(b)) != string(b)
		break
	}
	in = s.recordText(ctx, r)
	buf := bufio.NewWriterSize(out, ScanChunkBytes)
	if _, err := fmt.Fprintf(buf, "%d,%s,\"", r.Number, lv.String()); err != nil {
		return err
	}
	if protect {
		if err := buf.WriteByte('\''); err != nil {
			return err
		}
	}
	invalid := false
	for {
		ch, n, err := in.ReadRune()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		bad := ch == utf8.RuneError && n == 1
		if bad && invalid {
			continue
		}
		invalid = bad
		if ch == '"' {
			if err := buf.WriteByte('"'); err != nil {
				return err
			}
		}
		if _, err := buf.WriteRune(ch); err != nil {
			return err
		}
	}
	if _, err := buf.WriteString("\"\n"); err != nil {
		return err
	}
	return buf.Flush()
}
