package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/soldors/winui/widget"
	"opstool/internal/core/atomicfile"
)

// A part borrows an immutable string, never its parent session. Between
// message records the logical document has one LF. Within a record keep the
// exact original terminators, including the final blank line.
type textPart struct {
	text   string
	first  int
	starts []int
}

type largeTextSource struct {
	parts []textPart
	count int
}

var errViewerBinary = errors.New("内容不是可查看的 UTF-8 文本")

func indexLargeText(ctx context.Context, records []string) (*largeTextSource, error) {
	src := &largeTextSource{parts: make([]textPart, len(records))}
	for k, text := range records {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := &src.parts[k]
		p.text, p.first = text, src.count
		// Store only starts after the first line. Check cancellation even for a
		// single enormous line. Keep a complete rune across scan boundaries.
		breaks := 0
		for i := 0; i < len(text); {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			end := i + min(len(text)-i, 64<<10)
			for end < len(text) && !utf8.RuneStart(text[end]) && end-i < (64<<10)+utf8.UTFMax {
				end++
			}
			if end < len(text) && text[end-1] == '\r' && text[end] == '\n' {
				end++
			}
			chunk := text[i:end]
			if !utf8.ValidString(chunk) || strings.IndexByte(chunk, 0) >= 0 {
				return nil, errViewerBinary
			}
			breaks += strings.Count(chunk, "\n")
			if strings.IndexByte(chunk, '\r') >= 0 {
				breaks += strings.Count(chunk, "\r") - strings.Count(chunk, "\r\n")
			}
			i = end
		}
		// Size the index once. Growing a million-entry slice by append alone
		// creates several times its retained size in temporary arrays.
		if breaks > 0 {
			p.starts = make([]int, 0, breaks)
			for i := 0; i < len(text); i++ {
				if i&65535 <= 1 {
					if err := ctx.Err(); err != nil {
						return nil, err
					}
				}
				switch text[i] {
				case '\r', '\n':
					if text[i] == '\r' && i+1 < len(text) && text[i+1] == '\n' {
						i++
					}
					p.starts = append(p.starts, i+1)
				}
			}
		}
		src.count += len(p.starts) + 1
	}
	return src, nil
}

func (s *largeTextSource) Len() int { return s.count }
func (s *largeTextSource) At(row int) widget.LogEntry {
	if row < 0 || row >= s.count {
		return widget.LogEntry{}
	}
	i := sort.Search(len(s.parts), func(i int) bool { return s.parts[i].first > row }) - 1
	p := &s.parts[i]
	n := row - p.first
	begin, end := 0, len(p.text)
	if n > 0 {
		begin = p.starts[n-1]
	}
	if n < len(p.starts) {
		end = p.starts[n]
	}
	return widget.LogEntry{Text: strings.TrimRight(p.text[begin:end], "\r\n")}
}

// rawRow returns row's visible text (same as At(row).Text) and its original
// terminator bytes: CRLF/LF/CR from the part, an LF between separate message
// parts, or "" for the document's last line. The concatenation of
// content+term over every row is exactly the frozen document representation
// that the viewer's "copy all" uses.
func (s *largeTextSource) rawRow(row int) (content, term string, ok bool) {
	if row < 0 || row >= s.count || len(s.parts) == 0 {
		return "", "", false
	}
	i := sort.Search(len(s.parts), func(i int) bool { return s.parts[i].first > row }) - 1
	if i < 0 || i >= len(s.parts) {
		return "", "", false
	}
	p := &s.parts[i]
	n := row - p.first
	begin, end := 0, len(p.text)
	if n > 0 {
		begin = p.starts[n-1]
	}
	if n < len(p.starts) {
		end = p.starts[n]
		raw := p.text[begin:end]
		content = strings.TrimRight(raw, "\r\n")
		term = raw[len(content):]
		return content, term, true
	}
	// Last line of this message part has no in-part terminator; a following
	// message part is separated by exactly one LF in the frozen document.
	content = p.text[begin:end]
	if i+1 < len(s.parts) {
		term = "\n"
	}
	return content, term, true
}

// WriteTextRange implements widget.TextRangeWriter for character selections.
// It streams original row bytes plus original CRLF/LF terminators and trailing
// blank lines without constructing the whole selection in memory.
func (s *largeTextSource) WriteTextRange(ctx context.Context, dst io.Writer, startLine, startByte, endLine, endByte int, opt widget.SelectionWriteOptions) (int64, error) {
	if dst == nil {
		return 0, errors.New("winui: nil text range destination")
	}
	if s == nil || s.count == 0 {
		return 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	startLine = max(0, min(startLine, s.count-1))
	endLine = max(0, min(endLine, s.count-1))
	if startLine > endLine {
		startLine, endLine = endLine, startLine
		startByte, endByte = endByte, startByte
	}
	if startLine == endLine && startByte > endByte {
		startByte, endByte = endByte, startByte
	}
	chunk := opt.ChunkBytes
	if chunk <= 0 {
		chunk = 32 << 10
	}
	buf := make([]byte, chunk)
	var written int64
	writeAll := func(p []byte) error {
		for len(p) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := dst.Write(p)
			if n < 0 || n > len(p) {
				return io.ErrShortWrite
			}
			written += int64(n)
			p = p[n:]
			if err != nil {
				return err
			}
			if n == 0 {
				return io.ErrShortWrite
			}
		}
		return nil
	}
	writeString := func(text string) error {
		for len(text) > 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
			take := min(len(text), chunk)
			copy(buf, text[:take])
			if err := writeAll(buf[:take]); err != nil {
				return err
			}
			text = text[take:]
		}
		return nil
	}
	for row := startLine; row <= endLine; row++ {
		if err := ctx.Err(); err != nil {
			return written, err
		}
		content, term, ok := s.rawRow(row)
		if !ok {
			continue
		}
		if row == startLine && row == endLine {
			lo, hi := max(0, min(startByte, len(content))), max(0, min(endByte, len(content)))
			if hi < lo {
				lo, hi = hi, lo
			}
			if err := writeString(content[lo:hi]); err != nil {
				return written, err
			}
			break
		}
		if row == startLine {
			lo := max(0, min(startByte, len(content)))
			if err := writeString(content[lo:]); err != nil {
				return written, err
			}
			if err := writeString(term); err != nil {
				return written, err
			}
			continue
		}
		if row == endLine {
			hi := max(0, min(endByte, len(content)))
			if err := writeString(content[:hi]); err != nil {
				return written, err
			}
			break
		}
		if err := writeString(content); err != nil {
			return written, err
		}
		if err := writeString(term); err != nil {
			return written, err
		}
	}
	return written, ctx.Err()
}

// A negative start means the entire document. The selected range is
// inclusive and has the TextView contract (LF between selected lines).
type largeTextRange struct {
	src        *largeTextSource
	start, end int
}

func (r largeTextRange) write(ctx context.Context, dst io.Writer) error {
	if r.start >= 0 {
		_, err := widget.WriteSelectionTo(ctx, dst, r.src, r.start, r.end, widget.SelectionWriteOptions{})
		return err
	}
	for i, p := range r.src.parts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if i != 0 {
			if n, err := io.WriteString(dst, "\n"); err != nil {
				return err
			} else if n != 1 {
				return io.ErrShortWrite
			}
		}
		for s := p.text; len(s) > 0; {
			if err := ctx.Err(); err != nil {
				return err
			}
			chunk := s[:min(len(s), 32<<10)]
			n, err := io.WriteString(dst, chunk)
			if err != nil {
				return err
			}
			if n != len(chunk) {
				return io.ErrShortWrite
			}
			s = s[n:]
		}
	}
	return ctx.Err()
}

const largeTextCopyLimit = 4 << 20

func (r largeTextRange) copyText(ctx context.Context) (string, bool) {
	if r.start >= 0 {
		// Bound work even when there are many empty lines.
		if r.end-r.start > largeTextCopyLimit {
			return "", false
		}
		var b cappedText
		if r.write(ctx, &b) != nil {
			return "", false
		}
		return b.buf.String(), true
	}
	var size int
	for i, p := range r.src.parts {
		if ctx.Err() != nil {
			return "", false
		}
		if i > 0 {
			size++
		}
		if len(p.text) > largeTextCopyLimit-size {
			return "", false
		}
		size += len(p.text)
	}
	if len(r.src.parts) == 1 {
		return r.src.parts[0].text, true
	}
	var b strings.Builder
	b.Grow(size)
	if r.write(ctx, &b) != nil {
		return "", false
	}
	return b.String(), true
}

type cappedText struct{ buf strings.Builder }

func (b *cappedText) Write(p []byte) (int, error) {
	if len(p) > largeTextCopyLimit-b.buf.Len() {
		return 0, io.ErrShortWrite
	}
	return b.buf.Write(p)
}

// Never truncate an existing file on a failed, short or canceled write.
// The caller claims publication exactly once, racing only against cancellation.
func saveLargeText(path string, write func(io.Writer) error, claim func() bool) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".opstool-text-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	buf := bufio.NewWriterSize(f, 64<<10)
	err = write(buf)
	if err == nil {
		err = buf.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if !claim() {
		return context.Canceled
	}
	return atomicfile.Replace(name, path)
}
